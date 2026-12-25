package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"apiPos/internal/accounting"
	"apiPos/internal/apperror"
	"apiPos/internal/auth"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/kds"
	"apiPos/internal/realtime"
	"apiPos/internal/repository"
	saleservice "apiPos/internal/sale"
	"apiPos/internal/selforder"
)

type Service struct {
	repos        *repository.Repositories
	key          []byte
	keyErr       error
	providers    map[string]Provider
	posting      *accounting.PostingService
	publicAppURL string
}

func NewService(repos *repository.Repositories, encryptionKey, publicAppURL string) *Service {
	key, err := parseEncryptionKey(encryptionKey)
	return &Service{
		repos: repos, key: key, keyErr: err,
		providers: map[string]Provider{ProviderMidtrans: NewMidtrans(nil)},
		posting:   accounting.NewPostingService(repos.DB()), publicAppURL: strings.TrimRight(strings.TrimSpace(publicAppURL), "/"),
	}
}

type AccountStatus struct {
	Provider         string `json:"provider"`
	Environment      string `json:"environment"`
	Available        bool   `json:"available"`
	Configured       bool   `json:"configured"`
	Enabled          bool   `json:"enabled"`
	Active           bool   `json:"active"`
	ServerKeyHint    string `json:"server_key_hint,omitempty"`
	ClientKeyHint    string `json:"client_key_hint,omitempty"`
	SignatureKeyHint string `json:"signature_key_hint,omitempty"`
}

type CheckoutResponse struct {
	StoreID      string  `json:"-"`
	AttemptID    string  `json:"attempt_id"`
	SaleID       string  `json:"sale_id"`
	Provider     string  `json:"provider"`
	Environment  string  `json:"environment"`
	Status       string  `json:"status"`
	Amount       float64 `json:"amount"`
	Currency     string  `json:"currency"`
	ClientKey    string  `json:"client_key,omitempty"`
	SnapJSURL    string  `json:"snap_js_url,omitempty"`
	SnapToken    string  `json:"snap_token,omitempty"`
	RedirectURL  string  `json:"redirect_url,omitempty"`
	ExpiresAt    string  `json:"expires_at,omitempty"`
	Transitioned bool    `json:"-"`
}

type NotificationResult struct {
	Attempt      *gormdb.PaymentAttempt
	Transitioned bool
}

func (s *Service) ListAccounts(ctx context.Context) ([]AccountStatus, error) {
	storeID, _, err := storeFromClaims(ctx)
	if err != nil {
		return nil, err
	}
	var accounts []gormdb.PaymentGatewayAccount
	if err := s.repos.DB().WithContext(ctx).Where("store_id = ?", storeID).Find(&accounts).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to list payment gateway settings", err)
	}
	byKey := make(map[string]gormdb.PaymentGatewayAccount, len(accounts))
	for _, account := range accounts {
		byKey[account.Provider+":"+account.Environment] = account
	}
	result := make([]AccountStatus, 0, 6)
	for _, provider := range []string{ProviderMidtrans, ProviderXendit, ProviderDOKU} {
		for _, environment := range []string{EnvironmentSandbox, EnvironmentProduction} {
			status := AccountStatus{Provider: provider, Environment: environment, Available: provider == ProviderMidtrans}
			if account, ok := byKey[provider+":"+environment]; ok {
				status.Configured = len(account.EncryptedCredentials) > 0
				status.Enabled = account.Enabled
				status.Active = account.Active && account.ConnectionVerifiedAt != nil
				status.ServerKeyHint = account.ServerKeyHint
				status.ClientKeyHint = account.ClientKeyHint
				status.SignatureKeyHint = account.SignatureKeyHint
			}
			result = append(result, status)
		}
	}
	return result, nil
}

// RefundPaidSale requests a Midtrans refund for the QRIS portion of a paid sale.
func (s *Service) RefundPaidSale(ctx context.Context, saleID, storeID string, amount float64, reason string) (string, error) {
	saleUUID, err := uuid.Parse(saleID)
	if err != nil || strings.TrimSpace(reason) == "" || math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 || amount > 9999999999999.99 {
		return "", apperror.Wrap(apperror.ErrInvalidRequest, "Invalid provider refund request", nil)
	}
	amountMinor := decimal.NewFromFloat(amount).Round(0).IntPart()
	if amountMinor <= 0 || float64(amountMinor) > 9999999999999.99 {
		return "", apperror.Wrap(apperror.ErrInvalidRequest, "Provider refund amount is outside the supported IDR range", nil)
	}
	amount = float64(amountMinor)
	storeUUID, err := uuid.Parse(storeID)
	if err != nil {
		return "", apperror.Wrap(apperror.ErrInvalidRequest, "Invalid store ID", nil)
	}
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return "", apperror.Wrap(apperror.ErrUnauthorized, "Authentication required", nil)
	}
	createdBy, err := uuid.Parse(claims.UserID)
	if err != nil {
		return "", apperror.Wrap(apperror.ErrUnauthorized, "Authentication required", nil)
	}
	var attempt gormdb.PaymentAttempt
	if err := s.repos.DB().WithContext(ctx).
		Where("sale_id = ? AND store_id = ? AND provider = ? AND status = ?", saleUUID, storeUUID, ProviderMidtrans, "PAID").
		Order("created_at DESC").First(&attempt).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", apperror.Wrap(apperror.ErrFailedPrecondition, "No successful Midtrans payment was found for this sale", nil)
		}
		return "", apperror.Wrap(apperror.ErrInternal, "Failed to load Midtrans payment for refund", err)
	}
	provider := s.providers[attempt.Provider]
	if provider == nil {
		return "", apperror.Wrap(apperror.ErrFailedPrecondition, "Payment provider adapter is unavailable", nil)
	}
	credentials, err := s.credentialsFor(ctx, storeUUID, attempt.Provider, attempt.Environment)
	if err != nil {
		return "", err
	}
	orderID := attempt.InternalOrderID
	if attempt.ProviderTransactionID != nil && strings.TrimSpace(*attempt.ProviderTransactionID) != "" {
		orderID = *attempt.ProviderTransactionID
	}
	refundKey := ""
	err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var sale gormdb.Sale
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND store_id = ?", saleUUID, storeUUID).First(&sale).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperror.Wrap(apperror.ErrFailedPrecondition, "Only a paid sale can be refunded through the provider", nil)
			}
			return apperror.Wrap(apperror.ErrInternal, "Failed to lock sale for refund", err)
		}
		if sale.Status != "PAID" {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Only a paid sale can be refunded through the provider", nil)
		}
		var prior gormdb.SaleRefund
		err := tx.Where("sale_id = ? AND payment_method = 'QRIS' AND status IN ?", saleUUID, []string{"PENDING", "COMPLETED"}).Order("created_at DESC").First(&prior).Error
		if err == nil && prior.Status == "COMPLETED" {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "A QRIS refund has already been requested for this sale", nil)
		}
		if err == nil {
			if decimal.NewFromFloat(prior.Amount).Cmp(decimal.NewFromFloat(amount)) != 0 || prior.Reason != strings.TrimSpace(reason) || prior.ProviderRefundID == "" {
				return apperror.Wrap(apperror.ErrFailedPrecondition, "A pending QRIS refund must be retried with the same amount and reason", nil)
			}
			refundKey = prior.ProviderRefundID
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return apperror.Wrap(apperror.ErrInternal, "Failed to inspect refund history", err)
		}
		refundKey = uuid.NewString()
		row := gormdb.SaleRefund{
			StoreID: storeUUID, SaleID: saleUUID, Amount: amount, PaymentMethod: "QRIS",
			Provider: ProviderMidtrans, ProviderRefundID: refundKey, Status: "PENDING",
			Reason: strings.TrimSpace(reason), CreatedBy: createdBy,
		}
		if err := tx.Create(&row).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to record provider refund request", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	refundID, err := provider.Refund(ctx, credentials, attempt.Environment, RefundInput{
		OrderID: orderID, RefundKey: refundKey, Amount: amountMinor, Reason: strings.TrimSpace(reason),
	})
	if err != nil {
		return "", apperror.Wrap(apperror.ErrFailedPrecondition, "Payment provider could not accept the refund", err)
	}
	return refundID, nil
}

func (s *Service) SaveAccount(ctx context.Context, provider, environment string, credentials Credentials) error {
	storeID, claims, err := storeFromClaims(ctx)
	if err != nil {
		return err
	}
	if claims.RoleName != "admin" {
		return apperror.Wrap(apperror.ErrForbidden, "Only the store admin can configure payment gateways", nil)
	}
	if provider != ProviderMidtrans || !validEnvironment(environment) {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Unsupported payment gateway or environment", nil)
	}
	if strings.TrimSpace(credentials.MerchantID) == "" || strings.TrimSpace(credentials.ServerKey) == "" || strings.TrimSpace(credentials.ClientKey) == "" {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Midtrans Merchant ID, Server Key, and Client Key are required", nil)
	}
	if strings.TrimSpace(credentials.SignatureSecretKey) == "" {
		credentials.SignatureSecretKey = credentials.ServerKey
	}
	if s.keyErr != nil {
		return apperror.Wrap(apperror.ErrFailedPrecondition, "Payment credential encryption is not configured", s.keyErr)
	}
	ciphertext, err := encryptCredentials(s.key, credentials)
	if err != nil {
		return apperror.Wrap(apperror.ErrInternal, "Failed to encrypt payment gateway credentials", err)
	}
	account := gormdb.PaymentGatewayAccount{
		StoreID: storeID, Provider: provider, Environment: environment, Enabled: true,
		EncryptedCredentials: ciphertext, ServerKeyHint: keyHint(credentials.ServerKey),
		ClientKeyHint: keyHint(credentials.ClientKey), SignatureKeyHint: keyHint(credentials.SignatureSecretKey),
	}
	err = s.repos.DB().WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "store_id"}, {Name: "provider"}, {Name: "environment"}},
		DoUpdates: clause.AssignmentColumns([]string{"encrypted_credentials", "server_key_hint", "client_key_hint", "signature_key_hint", "enabled", "active", "connection_verified_at", "updated_at"}),
	}).Create(&account).Error
	if err != nil {
		return apperror.Wrap(apperror.ErrInternal, "Failed to save payment gateway credentials", err)
	}
	return nil
}

func (s *Service) ActivateAccount(ctx context.Context, provider, environment string) error {
	storeID, claims, err := storeFromClaims(ctx)
	if err != nil {
		return err
	}
	if claims.RoleName != "admin" {
		return apperror.Wrap(apperror.ErrForbidden, "Only the store admin can activate a payment gateway", nil)
	}
	if provider != ProviderMidtrans || !validEnvironment(environment) {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Unsupported payment gateway or environment", nil)
	}
	if s.keyErr != nil {
		return apperror.Wrap(apperror.ErrFailedPrecondition, "Payment credential encryption is not configured", nil)
	}
	var probedAccount gormdb.PaymentGatewayAccount
	if err := s.repos.DB().WithContext(ctx).
		Where("store_id = ? AND provider = ? AND environment = ? AND enabled = TRUE", storeID, provider, environment).
		First(&probedAccount).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Configure this provider before activating it", nil)
		}
		return apperror.Wrap(apperror.ErrInternal, "Failed to load payment gateway credentials", err)
	}
	credentials, err := decryptCredentials(s.key, probedAccount.EncryptedCredentials)
	if err != nil {
		return apperror.Wrap(apperror.ErrFailedPrecondition, "Payment gateway credentials could not be read", nil)
	}
	providerAdapter := s.providers[provider]
	if providerAdapter == nil {
		return apperror.Wrap(apperror.ErrFailedPrecondition, "Payment provider adapter is unavailable", nil)
	}
	if err := verifyProviderConnection(ctx, providerAdapter, credentials, environment); err != nil {
		return err
	}

	err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var store gormdb.Store
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", storeID).First(&store).Error; err != nil {
			return err
		}
		var account gormdb.PaymentGatewayAccount
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("store_id = ? AND provider = ? AND environment = ? AND enabled = TRUE", storeID, provider, environment).
			First(&account).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperror.Wrap(apperror.ErrFailedPrecondition, "Configure this provider before activating it", nil)
			}
			return err
		}
		if !bytes.Equal(account.EncryptedCredentials, probedAccount.EncryptedCredentials) {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Payment gateway credentials changed during verification; activate again", nil)
		}
		if err := tx.Model(&gormdb.PaymentGatewayAccount{}).Where("store_id = ?", storeID).Update("active", false).Error; err != nil {
			return err
		}
		return tx.Model(&account).Updates(map[string]any{
			"active": true, "connection_verified_at": time.Now(),
		}).Error
	})
	if err != nil {
		var appErr *apperror.AppError
		if errors.As(err, &appErr) {
			return err
		}
		return apperror.Wrap(apperror.ErrInternal, "Failed to activate payment gateway", err)
	}
	return nil
}

func verifyProviderConnection(ctx context.Context, provider Provider, credentials Credentials, environment string) error {
	orderID := "CONNECTION-CHECK-" + uuid.NewString()
	status, err := provider.GetStatus(ctx, credentials, environment, orderID)
	if errors.Is(err, ErrTransactionNotFound) {
		return nil
	}
	if err != nil {
		return apperror.Wrap(apperror.ErrFailedPrecondition, "Payment gateway authentication or connection check failed", nil)
	}
	if status == nil || status.OrderID != orderID || !matchesMerchant(credentials, status) {
		return apperror.Wrap(apperror.ErrFailedPrecondition, "Payment gateway returned an unexpected connection check result", nil)
	}
	return nil
}

func (s *Service) InitiatePOS(ctx context.Context, saleID string) (*CheckoutResponse, error) {
	storeID, _, err := storeFromClaims(ctx)
	if err != nil {
		return nil, err
	}
	return s.initiate(ctx, saleID, storeID, false)
}

func (s *Service) InitiatePublic(ctx context.Context, orderToken string) (*CheckoutResponse, error) {
	if strings.TrimSpace(orderToken) == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Order token is required", nil)
	}
	var sale gormdb.Sale
	if err := s.repos.DB().WithContext(ctx).Where("order_token = ? AND order_source = ?", orderToken, "SELF_ORDER").First(&sale).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.Wrap(apperror.ErrNotFound, "Order not found", nil)
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load order", err)
	}
	return s.initiate(ctx, sale.ID.String(), sale.StoreID, true)
}

// CancelPublicCheckoutForCashier stops any active QRIS checkout before a self-order is handed to the cashier.
func (s *Service) CancelPublicCheckoutForCashier(ctx context.Context, orderToken string) error {
	var sale gormdb.Sale
	if err := s.repos.DB().WithContext(ctx).
		Where("order_token = ? AND order_source = ?", strings.TrimSpace(orderToken), "SELF_ORDER").First(&sale).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperror.Wrap(apperror.ErrNotFound, "Order not found", nil)
		}
		return apperror.Wrap(apperror.ErrInternal, "Failed to load order", err)
	}
	if sale.Status == "PAID" {
		return nil
	}
	if sale.Status != "PENDING" {
		return apperror.Wrap(apperror.ErrFailedPrecondition, "Order is not awaiting payment", nil)
	}

	var attempts []gormdb.PaymentAttempt
	if err := s.repos.DB().WithContext(ctx).
		Where("sale_id = ? AND store_id = ? AND status IN ?", sale.ID, sale.StoreID, []string{"CREATING", "PENDING"}).
		Order("created_at DESC").Find(&attempts).Error; err != nil {
		return apperror.Wrap(apperror.ErrInternal, "Failed to load online checkout", err)
	}
	for i := range attempts {
		attempt := &attempts[i]
		if attempt.Status == "CREATING" {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Online checkout is still being created; try again shortly", nil)
		}
		provider := s.providers[attempt.Provider]
		if provider == nil {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Payment provider adapter is unavailable", nil)
		}
		credentials, err := s.credentialsFor(ctx, attempt.StoreID, attempt.Provider, attempt.Environment)
		if err != nil {
			return err
		}

		if err := provider.Cancel(ctx, credentials, attempt.Environment, attempt.InternalOrderID); err != nil {
			refreshed, refreshErr := s.refresh(ctx, attempt)
			if refreshErr != nil {
				return refreshErr
			}
			if refreshed.Status == "PAID" || refreshed.Status == "CANCELLED" || refreshed.Status == "EXPIRED" || refreshed.Status == "FAILED" || refreshed.Status == "REFUNDED" {
				continue
			}
			return apperror.Wrap(apperror.ErrFailedPrecondition, "QRIS checkout is still active; complete or cancel it before paying at the cashier", nil)
		}

		status, err := provider.GetStatus(ctx, credentials, attempt.Environment, attempt.InternalOrderID)
		if err != nil {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Could not confirm QRIS cancellation; cashier payment is blocked to prevent a duplicate charge", nil)
		}
		if status == nil || status.OrderID != attempt.InternalOrderID || !matchesMerchant(credentials, status) || !matchesExpected(attempt, status) {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Provider status does not match payment attempt", nil)
		}
		if _, err := s.applyProviderStatus(ctx, attempt, status); err != nil {
			return err
		}
		next, err := normalizeStatus(status)
		if err != nil {
			return err
		}
		if next == "PENDING" {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "QRIS checkout is still active; cashier payment is blocked to prevent a duplicate charge", nil)
		}
	}
	return nil
}

func (s *Service) initiate(ctx context.Context, saleID string, storeID uuid.UUID, public bool) (*CheckoutResponse, error) {
	if _, err := uuid.Parse(saleID); err != nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid sale ID", nil)
	}
	var sale gormdb.Sale
	if err := s.repos.DB().WithContext(ctx).Where("id = ? AND store_id = ?", saleID, storeID).First(&sale).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.Wrap(apperror.ErrNotFound, "Sale not found", nil)
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load sale", err)
	}
	if public && sale.OrderSource != "SELF_ORDER" {
		return nil, apperror.Wrap(apperror.ErrNotFound, "Order not found", nil)
	}
	amount, err := checkoutAmount(&sale)
	if err != nil {
		return nil, err
	}

	attempt, err := s.startOrReuseAttempt(ctx, &sale, amount)
	if err != nil {
		return nil, err
	}
	credentials, err := s.credentialsFor(ctx, attempt.StoreID, attempt.Provider, attempt.Environment)
	if err != nil {
		return nil, err
	}
	provider, ok := s.providers[attempt.Provider]
	if !ok {
		return nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Payment provider adapter is unavailable", nil)
	}

	if attempt.Status == "PENDING" {
		return s.checkoutResponse(attempt, credentials), nil
	}
	status, statusErr := provider.GetStatus(ctx, credentials, attempt.Environment, attempt.InternalOrderID)
	if statusErr == nil {
		if !matchesMerchant(credentials, status) {
			return nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Provider merchant does not match payment attempt", nil)
		}
		transitioned, err := s.applyProviderStatus(ctx, attempt, status)
		if err != nil {
			return nil, err
		}
		attempt, err = s.reloadAttempt(ctx, attempt.ID, attempt.StoreID)
		if err != nil {
			return nil, err
		}
		response := s.checkoutResponse(attempt, credentials)
		response.Transitioned = transitioned
		return response, nil
	}
	if !errors.Is(statusErr, ErrTransactionNotFound) {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to reconcile payment with provider", statusErr)
	}
	if attempt.Status != "CREATING" {
		return s.checkoutResponse(attempt, credentials), nil
	}
	input := CheckoutInput{
		OrderID: attempt.InternalOrderID, Amount: amount.IntPart(), Currency: attempt.Currency,
		ExpiresAt: attempt.ExpiresAt,
		FinishURL: s.callbackURL("success", attempt, &sale, public),
		ErrorURL:  s.callbackURL("failure", attempt, &sale, public),
	}
	if public {
		if sale.CustomerID != uuid.Nil {
			var customer gormdb.Customer
			if err := s.repos.DB().WithContext(ctx).Where("id = ? AND store_id = ?", sale.CustomerID, sale.StoreID).First(&customer).Error; err != nil {
				return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load order customer", err)
			}
			input.CustomerName, input.CustomerPhone = customer.Name, customer.Phone
		}
		var items []gormdb.SaleItem
		if err := s.repos.DB().WithContext(ctx).Preload("Product").Preload("ProductSKU").
			Where("sale_id = ? AND store_id = ?", sale.ID, sale.StoreID).Order("created_at ASC").Find(&items).Error; err != nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load order items", err)
		}
		input.Items = midtransCheckoutItems(&sale, items)
	}
	input.EnabledPayments = []string{"other_qris"}
	result, err := provider.CreateCheckout(ctx, credentials, attempt.Environment, input)
	if err != nil {
		var ambiguous *AmbiguousError
		if !errors.As(err, &ambiguous) {
			_ = s.setAttemptStatus(ctx, attempt, "FAILED", "create_failed", "")
			return nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Payment provider could not create checkout", nil)
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Payment provider response is pending reconciliation; retry the same checkout", nil)
	}
	if err := s.repos.DB().WithContext(ctx).Model(&gormdb.PaymentAttempt{}).
		Where("id = ? AND store_id = ? AND status = ?", attempt.ID, attempt.StoreID, "CREATING").
		Updates(map[string]any{"status": "PENDING", "checkout_token": result.Token, "checkout_url": result.RedirectURL}).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Checkout was created but could not be saved; retry to reconcile", err)
	}
	attempt, err = s.reloadAttempt(ctx, attempt.ID, attempt.StoreID)
	if err != nil {
		return nil, err
	}
	return s.checkoutResponse(attempt, credentials), nil
}

func midtransCheckoutItems(sale *gormdb.Sale, saleItems []gormdb.SaleItem) []CheckoutItem {
	items := make([]CheckoutItem, 0, len(saleItems)+4)
	var detailTotal int64
	for _, saleItem := range saleItems {
		name := saleItem.Product.Name
		id := saleItem.ProductID.String()
		if saleItem.ProductSKUID != nil {
			id = saleItem.ProductSKUID.String()
			if saleItem.ProductSKU.SKU != "" {
				name += " (" + saleItem.ProductSKU.SKU + ")"
			}
		}
		if strings.TrimSpace(name) == "" {
			name = "Order item"
		}
		price := int64(math.Round(saleItem.UnitPrice))
		items = append(items, CheckoutItem{ID: id, Name: midtransItemName(name), Price: price, Quantity: saleItem.Quantity})
		detailTotal += price * int64(saleItem.Quantity)
	}
	addAdjustment := func(name string, amount float64) {
		price := int64(math.Round(amount))
		if price == 0 {
			return
		}
		items = append(items, CheckoutItem{Name: name, Price: price, Quantity: 1})
		detailTotal += price
	}
	addAdjustment("Tax", sale.Tax)
	addAdjustment("Service charge", sale.ServiceCharge)
	addAdjustment("Discount", -sale.Discount)
	if adjustment := int64(math.Round(sale.GrandTotal)) - detailTotal; adjustment != 0 {
		addAdjustment("Order adjustment", float64(adjustment))
	}
	return items
}

func midtransItemName(name string) string {
	runes := []rune(strings.TrimSpace(name))
	if len(runes) > 50 {
		runes = runes[:50]
	}
	return string(runes)
}

func (s *Service) startOrReuseAttempt(ctx context.Context, sale *gormdb.Sale, amount decimal.Decimal) (*gormdb.PaymentAttempt, error) {
	var result *gormdb.PaymentAttempt
	err := s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var lockedSale gormdb.Sale
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND store_id = ?", sale.ID, sale.StoreID).First(&lockedSale).Error; err != nil {
			return err
		}
		if lockedSale.CashierPaymentRequested {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Order is waiting for cashier payment", nil)
		}
		lockedAmount, err := checkoutAmount(&lockedSale)
		if err != nil {
			return err
		}
		amount = lockedAmount
		var existing gormdb.PaymentAttempt
		err = tx.Where("sale_id = ? AND store_id = ? AND status IN ?", sale.ID, sale.StoreID, []string{"CREATING", "PENDING"}).
			Order("created_at DESC").First(&existing).Error
		if err == nil {
			if accounting.COGSMoney(existing.ExpectedAmount).Cmp(amount) != 0 {
				return apperror.Wrap(apperror.ErrFailedPrecondition, "Sale total changed after online checkout started", nil)
			}
			if lockedSale.OrderSource == "SELF_ORDER" && (existing.ExpiresAt == nil || !time.Now().Before(*existing.ExpiresAt)) {
				return apperror.Wrap(apperror.ErrFailedPrecondition, "Online checkout has expired", nil)
			}
			result = &existing
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var method gormdb.StorePaymentMethod
		if err := tx.Where("store_id = ? AND code = ? AND enabled = TRUE", sale.StoreID, "QRIS").First(&method).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperror.Wrap(apperror.ErrFailedPrecondition, "QRIS is disabled for this store", nil)
			}
			return err
		}
		var expiresAt *time.Time
		if lockedSale.OrderSource == "SELF_ORDER" {
			if selforder.PaymentExpiredAt(lockedSale.CreatedAt, time.Now()) {
				return apperror.Wrap(apperror.ErrFailedPrecondition, "Order has expired, please submit again", nil)
			}
			expires := time.Now().Add(selforder.SelfOrderCashierPaymentTimeout)
			expiresAt = &expires
		}
		var account gormdb.PaymentGatewayAccount
		if err := tx.Where("store_id = ? AND active = TRUE AND enabled = TRUE AND connection_verified_at IS NOT NULL", sale.StoreID).First(&account).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperror.Wrap(apperror.ErrFailedPrecondition, "Online payment is not configured for this store", nil)
			}
			return err
		}
		if _, ok := s.providers[account.Provider]; !ok {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Active payment provider is not available", nil)
		}
		attempt := &gormdb.PaymentAttempt{
			StoreID: sale.StoreID, SaleID: sale.ID, Provider: account.Provider,
			Environment: account.Environment, InternalOrderID: "POS-" + uuid.NewString(),
			Status: "CREATING", ExpectedAmount: amount.InexactFloat64(), Currency: "IDR", ExpiresAt: expiresAt,
		}
		if err := tx.Create(attempt).Error; err != nil {
			return err
		}
		result = attempt
		return nil
	})
	if err != nil {
		var appErr *apperror.AppError
		if errors.As(err, &appErr) {
			return nil, err
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to create payment attempt", err)
	}
	return result, nil
}

func (s *Service) RefreshPOS(ctx context.Context, attemptID string) (*CheckoutResponse, error) {
	storeID, _, err := storeFromClaims(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(attemptID); err != nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid payment attempt ID", nil)
	}
	var attempt gormdb.PaymentAttempt
	if err := s.repos.DB().WithContext(ctx).Where("id = ? AND store_id = ?", attemptID, storeID).First(&attempt).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.Wrap(apperror.ErrNotFound, "Payment attempt not found", nil)
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load payment attempt", err)
	}
	return s.refresh(ctx, &attempt)
}

func (s *Service) RefreshPublic(ctx context.Context, orderToken string) (*CheckoutResponse, error) {
	var sale gormdb.Sale
	if err := s.repos.DB().WithContext(ctx).Where("order_token = ? AND order_source = ?", orderToken, "SELF_ORDER").First(&sale).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrNotFound, "Order not found", nil)
	}
	var attempt gormdb.PaymentAttempt
	if err := s.repos.DB().WithContext(ctx).Where("sale_id = ? AND store_id = ?", sale.ID, sale.StoreID).Order("created_at DESC").First(&attempt).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrNotFound, "Payment attempt not found", nil)
	}
	return s.refresh(ctx, &attempt)
}

func (s *Service) refresh(ctx context.Context, attempt *gormdb.PaymentAttempt) (*CheckoutResponse, error) {
	credentials, err := s.credentialsFor(ctx, attempt.StoreID, attempt.Provider, attempt.Environment)
	if err != nil {
		return nil, err
	}
	provider := s.providers[attempt.Provider]
	if provider == nil {
		return nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Payment provider adapter is unavailable", nil)
	}
	transitioned := false
	reconcile := canReconcileAttempt(attempt.Status)
	if !reconcile && (attempt.Status == "PAID" || attempt.Status == "REFUNDED") {
		var count int64
		err := s.repos.DB().WithContext(ctx).Model(&gormdb.SaleRefund{}).
			Where("store_id = ? AND sale_id = ? AND payment_method = ? AND provider = ? AND reference = ? AND status = ?",
				attempt.StoreID, attempt.SaleID, "QRIS", ProviderMidtrans, latePaymentRefundReference(attempt.ID), "PENDING").
			Count(&count).Error
		if err != nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "Failed to inspect late payment refund", err)
		}
		reconcile = count > 0
	}
	if reconcile {
		status, err := provider.GetStatus(ctx, credentials, attempt.Environment, attempt.InternalOrderID)
		if err == nil {
			if !matchesMerchant(credentials, status) {
				return nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Provider merchant does not match payment attempt", nil)
			}
			transitioned, err = s.applyProviderStatus(ctx, attempt, status)
			if err != nil {
				return nil, err
			}
		} else if !errors.Is(err, ErrTransactionNotFound) {
			return nil, apperror.Wrap(apperror.ErrInternal, "Failed to check payment status", err)
		}
	}
	attempt, err = s.reloadAttempt(ctx, attempt.ID, attempt.StoreID)
	if err != nil {
		return nil, err
	}
	response := s.checkoutResponse(attempt, credentials)
	response.Transitioned = transitioned
	return response, nil
}

func (s *Service) HandleNotification(ctx context.Context, body []byte) (*NotificationResult, error) {
	var ref struct {
		OrderID string `json:"order_id"`
	}
	if err := json.Unmarshal(body, &ref); err != nil || ref.OrderID == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid provider notification", nil)
	}
	var attempt gormdb.PaymentAttempt
	if err := s.repos.DB().WithContext(ctx).
		Where("provider = ? AND internal_order_id = ?", ProviderMidtrans, ref.OrderID).First(&attempt).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.Wrap(apperror.ErrNotFound, "Payment attempt not found", nil)
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to find payment attempt", err)
	}
	credentials, err := s.credentialsFor(ctx, attempt.StoreID, attempt.Provider, attempt.Environment)
	if err != nil {
		return nil, err
	}
	provider := s.providers[attempt.Provider]
	notification, err := provider.VerifyNotification(credentials, body)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrForbidden, "Provider notification verification failed", err)
	}
	if notification.OrderID != attempt.InternalOrderID || !matchesMerchant(credentials, notification) || !matchesExpected(&attempt, notification) {
		return nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Provider notification does not match payment attempt", nil)
	}
	transitioned, err := s.applyProviderStatus(ctx, &attempt, notification)
	if err != nil {
		return nil, err
	}
	updated, err := s.reloadAttempt(ctx, attempt.ID, attempt.StoreID)
	if err != nil {
		return nil, err
	}
	return &NotificationResult{Attempt: updated, Transitioned: transitioned}, nil
}

func (s *Service) applyProviderStatus(ctx context.Context, attempt *gormdb.PaymentAttempt, status *ProviderStatus) (bool, error) {
	if status.OrderID != attempt.InternalOrderID || !matchesExpected(attempt, status) {
		return false, apperror.Wrap(apperror.ErrFailedPrecondition, "Provider status does not match payment attempt", nil)
	}
	refundTransitioned, err := s.applyConfirmedRefunds(ctx, attempt, status.Refunds)
	if err != nil {
		return false, err
	}
	next, err := normalizeStatus(status)
	if err != nil {
		return refundTransitioned, err
	}
	transitioned := false
	saleCancelled := false
	if next == "PAID" {
		transitioned, err = s.finalize(ctx, attempt, status)
	} else {
		err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var current gormdb.PaymentAttempt
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND store_id = ?", attempt.ID, attempt.StoreID).First(&current).Error; err != nil {
				return err
			}
			if next == "EXPIRED" || next == "CANCELLED" {
				var otherActiveAttempts int64
				if err := tx.Model(&gormdb.PaymentAttempt{}).
					Where("sale_id = ? AND store_id = ? AND id <> ? AND status IN ? AND expires_at > ?",
						current.SaleID, current.StoreID, current.ID, []string{"CREATING", "PENDING"}, time.Now().Add(-selforder.GatewayNotificationGracePeriod)).
					Count(&otherActiveAttempts).Error; err != nil {
					return err
				}
				if otherActiveAttempts == 0 {
					cancelled, err := saleservice.NewService(s.repos).CancelPendingSaleTx(ctx, tx, current.SaleID, current.StoreID,
						"QRIS payment expired or was cancelled", "PAYMENT_GATEWAY_"+next)
					if err != nil {
						return err
					}
					saleCancelled = cancelled
				}
			}
			canApply := canReconcileAttempt(current.Status) || (next == "REFUNDED" && current.Status != "PAID" && current.Status != "REFUNDED")
			if !canApply ||
				(current.Status == next && current.ProviderStatus == status.Status && transactionIDValue(current.ProviderTransactionID) == status.TransactionID) {
				return nil
			}
			if err := tx.Model(&current).Updates(map[string]any{
				"status": next, "provider_status": status.Status, "provider_transaction_id": nullableTransactionID(status.TransactionID),
			}).Error; err != nil {
				return err
			}
			transitioned = true
			return nil
		})
	}
	if err != nil {
		return false, apperror.Wrap(apperror.ErrInternal, "Failed to update payment attempt", err)
	}
	if err := s.retryLatePaymentRefund(ctx, attempt, status.TransactionID); err != nil {
		return refundTransitioned || transitioned, err
	}
	if saleCancelled {
		transitioned = true
		realtime.PublishFromContext(ctx, realtime.Event{
			Event: realtime.EventSaleCancelled, Resource: "sales", ResourceID: attempt.SaleID.String(), StoreID: attempt.StoreID.String(),
		})
		realtime.Publish(realtime.Event{Event: realtime.EventKDSTicketUpdated, Resource: "kds_tickets", StoreID: attempt.StoreID.String()})
		realtime.PublishFromContext(ctx, realtime.Event{
			Event: realtime.EventInventoryAdjusted, Resource: "sales", ResourceID: attempt.SaleID.String(), StoreID: attempt.StoreID.String(),
		})
	}
	return refundTransitioned || transitioned, nil
}

func (s *Service) applyConfirmedRefunds(ctx context.Context, attempt *gormdb.PaymentAttempt, refunds []ProviderRefund) (bool, error) {
	transitioned := false
	for _, refund := range refunds {
		if strings.TrimSpace(refund.RefundKey) == "" || strings.TrimSpace(refund.BankConfirmedAt) == "" {
			continue
		}
		result := s.repos.DB().WithContext(ctx).Model(&gormdb.SaleRefund{}).
			Where("store_id = ? AND sale_id = ? AND provider = ? AND provider_refund_id = ? AND status = ?",
				attempt.StoreID, attempt.SaleID, ProviderMidtrans, refund.RefundKey, "PENDING").
			Update("status", "COMPLETED")
		if result.Error != nil {
			return false, apperror.Wrap(apperror.ErrInternal, "Failed to update provider refund status", result.Error)
		}
		transitioned = transitioned || result.RowsAffected > 0
	}
	return transitioned, nil
}

func (s *Service) finalize(ctx context.Context, attempt *gormdb.PaymentAttempt, status *ProviderStatus) (bool, error) {
	if status.StatusCode != "200" {
		return false, nil
	}
	transitioned := false
	orderSource := ""
	ticketsCreated := false
	latePayment := false
	err := s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var current gormdb.PaymentAttempt
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND store_id = ?", attempt.ID, attempt.StoreID).First(&current).Error; err != nil {
			return err
		}
		if current.Status == "PAID" {
			return nil
		}
		var sale gormdb.Sale
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND store_id = ?", current.SaleID, current.StoreID).First(&sale).Error; err != nil {
			return err
		}
		orderSource = sale.OrderSource
		if sale.Status != "PENDING" {
			// Keep the provider charge and queue an idempotent refund when the sale
			// was already closed by another payment, cancellation, or refund.
			if err := ensureLatePaymentRefund(tx, &sale, &current); err != nil {
				return err
			}
			current.Status = "PAID"
			current.ProviderStatus = status.Status
			current.ProviderTransactionID = transactionIDPointer(status.TransactionID)
			latePayment = true
			transitioned = true
			return tx.Model(&current).Updates(map[string]any{
				"status": current.Status, "provider_status": current.ProviderStatus,
				"provider_transaction_id": current.ProviderTransactionID,
			}).Error
		}
		paid := gormdb.Payment{
			SaleID: sale.ID, StoreID: sale.StoreID, PaymentMethod: paymentMethod(status.PaymentType),
			Amount: current.ExpectedAmount, Reference: status.TransactionID, PaidAt: time.Now(),
		}
		if err := tx.Create(&paid).Error; err != nil {
			return err
		}
		if err := tx.Model(&sale).Where("id = ? AND store_id = ? AND status = ?", sale.ID, sale.StoreID, "PENDING").Update("status", "PAID").Error; err != nil {
			return err
		}
		sale.Status = "PAID"
		created, err := kds.CreateTicketsTx(tx, &sale)
		if err != nil {
			return err
		}
		ticketsCreated = created
		var items []gormdb.SaleItem
		if err := tx.Where("sale_id = ? AND store_id = ?", sale.ID, sale.StoreID).Find(&items).Error; err != nil {
			return err
		}
		if _, err := s.posting.PostSale(ctx, tx, &sale, items, []gormdb.Payment{paid}); err != nil {
			return err
		}
		if err := tx.Model(&gormdb.ShiftItem{}).Where("sale_id = ? AND store_id = ? AND direction = ?", sale.ID, sale.StoreID, "OUT").
			Update("payment_method", paid.PaymentMethod).Error; err != nil {
			return err
		}
		if err := tx.Model(&current).Updates(map[string]any{
			"status": "PAID", "provider_status": status.Status,
			"provider_transaction_id": nullableTransactionID(status.TransactionID),
		}).Error; err != nil {
			return err
		}
		transitioned = true
		return nil
	})
	if err != nil {
		return false, apperror.Wrap(apperror.ErrInternal, "Failed to finalize provider payment", err)
	}
	if transitioned && !latePayment {
		if ticketsCreated {
			realtime.Publish(realtime.Event{Event: realtime.EventKDSTicketCreated, Resource: "kds_tickets", StoreID: attempt.StoreID.String()})
		}
		realtime.Publish(realtime.Event{
			Event: realtime.EventSaleCreated, Resource: "sales", ResourceID: attempt.SaleID.String(), StoreID: attempt.StoreID.String(),
			Data: map[string]any{"order_source": orderSource, "status": "PAID", "provider": attempt.Provider},
		})
		realtime.Publish(realtime.Event{Event: realtime.EventInventoryAdjusted, Resource: "sales", ResourceID: attempt.SaleID.String(), StoreID: attempt.StoreID.String()})
	}
	return transitioned, nil
}

const latePaymentRefundReason = "Payment settled after sale was closed"

func latePaymentRefundReference(attemptID uuid.UUID) string {
	return "late-payment:" + attemptID.String()
}

func ensureLatePaymentRefund(tx *gorm.DB, sale *gormdb.Sale, attempt *gormdb.PaymentAttempt) error {
	reference := latePaymentRefundReference(attempt.ID)
	var prior gormdb.SaleRefund
	err := tx.Where("store_id = ? AND sale_id = ? AND provider = ? AND reference = ?", sale.StoreID, sale.ID, ProviderMidtrans, reference).
		First(&prior).Error
	if err == nil {
		return nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return apperror.Wrap(apperror.ErrInternal, "Failed to inspect late payment refund", err)
	}
	createdBy := sale.CashierID
	if createdBy == uuid.Nil {
		var owner gormdb.User
		if err := tx.Table("users").Select("users.id").Joins("JOIN roles ON roles.id = users.role_id").
			Where("users.store_id = ? AND roles.name = ?", sale.StoreID, "admin").Order("users.created_at ASC").First(&owner).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Could not identify the store actor for late payment refund", err)
		}
		createdBy = owner.ID
	}
	refund := gormdb.SaleRefund{
		StoreID: sale.StoreID, SaleID: sale.ID, Amount: attempt.ExpectedAmount, PaymentMethod: "QRIS",
		Reference: reference, Provider: ProviderMidtrans, ProviderRefundID: uuid.NewString(), Status: "PENDING",
		Reason: latePaymentRefundReason, CreatedBy: createdBy,
	}
	if err := tx.Create(&refund).Error; err != nil {
		return apperror.Wrap(apperror.ErrInternal, "Failed to queue refund for late provider payment", err)
	}
	return nil
}

func (s *Service) retryLatePaymentRefund(ctx context.Context, attempt *gormdb.PaymentAttempt, providerTransactionID string) error {
	var refund gormdb.SaleRefund
	if err := s.repos.DB().WithContext(ctx).
		Where("store_id = ? AND sale_id = ? AND payment_method = ? AND provider = ? AND reference = ? AND status = ?",
			attempt.StoreID, attempt.SaleID, "QRIS", ProviderMidtrans, latePaymentRefundReference(attempt.ID), "PENDING").
		First(&refund).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return apperror.Wrap(apperror.ErrInternal, "Failed to load late payment refund", err)
	}
	credentials, err := s.credentialsFor(ctx, attempt.StoreID, attempt.Provider, attempt.Environment)
	if err != nil {
		return apperror.Wrap(apperror.ErrInternal, "Could not load payment credentials for late settlement refund", err)
	}
	provider := s.providers[attempt.Provider]
	if provider == nil {
		return apperror.Wrap(apperror.ErrInternal, "Payment provider adapter is unavailable for late settlement refund", nil)
	}
	orderID := attempt.InternalOrderID
	if strings.TrimSpace(providerTransactionID) != "" {
		orderID = providerTransactionID
	}
	amount := decimal.NewFromFloat(refund.Amount).Round(0).IntPart()
	refundID, err := provider.Refund(ctx, credentials, attempt.Environment, RefundInput{
		OrderID: orderID, RefundKey: refund.ProviderRefundID, Amount: amount, Reason: refund.Reason,
	})
	if err != nil {
		return apperror.Wrap(apperror.ErrInternal, "Could not refund provider payment received after sale closure", err)
	}
	if refundID != refund.ProviderRefundID {
		return apperror.Wrap(apperror.ErrInternal, "Payment provider returned a different refund reference", nil)
	}
	return nil
}

func nullableTransactionID(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func transactionIDPointer(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func transactionIDValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (s *Service) setAttemptStatus(ctx context.Context, attempt *gormdb.PaymentAttempt, status, providerStatus, transactionID string) error {
	return s.repos.DB().WithContext(ctx).Model(&gormdb.PaymentAttempt{}).
		Where("id = ? AND store_id = ? AND status = ?", attempt.ID, attempt.StoreID, "CREATING").
		Updates(map[string]any{"status": status, "provider_status": providerStatus, "provider_transaction_id": nullableTransactionID(transactionID)}).Error
}

func (s *Service) credentialsFor(ctx context.Context, storeID uuid.UUID, provider, environment string) (Credentials, error) {
	if s.keyErr != nil {
		return Credentials{}, apperror.Wrap(apperror.ErrFailedPrecondition, "Payment credential encryption is not configured", s.keyErr)
	}
	var account gormdb.PaymentGatewayAccount
	if err := s.repos.DB().WithContext(ctx).
		Where("store_id = ? AND provider = ? AND environment = ? AND enabled = TRUE", storeID, provider, environment).
		First(&account).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return Credentials{}, apperror.Wrap(apperror.ErrFailedPrecondition, "Payment provider credentials are unavailable", nil)
		}
		return Credentials{}, apperror.Wrap(apperror.ErrInternal, "Failed to load payment provider credentials", err)
	}
	credentials, err := decryptCredentials(s.key, account.EncryptedCredentials)
	if err != nil {
		return Credentials{}, apperror.Wrap(apperror.ErrInternal, "Payment provider credentials could not be read", err)
	}
	return credentials, nil
}

func (s *Service) reloadAttempt(ctx context.Context, id, storeID uuid.UUID) (*gormdb.PaymentAttempt, error) {
	var attempt gormdb.PaymentAttempt
	if err := s.repos.DB().WithContext(ctx).Where("id = ? AND store_id = ?", id, storeID).First(&attempt).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to reload payment attempt", err)
	}
	return &attempt, nil
}

func (s *Service) checkoutResponse(attempt *gormdb.PaymentAttempt, credentials Credentials) *CheckoutResponse {
	if attempt == nil {
		return nil
	}
	response := &CheckoutResponse{
		StoreID: attempt.StoreID.String(), AttemptID: attempt.ID.String(), SaleID: attempt.SaleID.String(), Provider: attempt.Provider,
		Environment: attempt.Environment, Status: attempt.Status, Amount: attempt.ExpectedAmount,
		Currency: attempt.Currency,
	}
	if attempt.Provider == ProviderMidtrans {
		response.ClientKey = credentials.ClientKey
		if attempt.Environment == EnvironmentProduction {
			response.SnapJSURL = "https://app.midtrans.com/snap/snap.js"
		} else {
			response.SnapJSURL = "https://app.sandbox.midtrans.com/snap/snap.js"
		}
		response.SnapToken = attempt.CheckoutToken
		response.RedirectURL = attempt.CheckoutURL
	}
	if attempt.ExpiresAt != nil {
		response.ExpiresAt = attempt.ExpiresAt.Format(time.RFC3339)
	}
	return response
}

func matchesExpected(attempt *gormdb.PaymentAttempt, status *ProviderStatus) bool {
	amount, err := decimal.NewFromString(strings.TrimSpace(status.Amount))
	return err == nil && amount.Equal(accounting.COGSMoney(attempt.ExpectedAmount)) && strings.EqualFold(status.Currency, attempt.Currency)
}

func matchesMerchant(credentials Credentials, status *ProviderStatus) bool {
	return status.MerchantID != "" && status.MerchantID == credentials.MerchantID
}

func normalizeStatus(status *ProviderStatus) (string, error) {
	switch strings.ToLower(status.Status) {
	case "settlement":
		return "PAID", nil
	case "capture":
		if status.FraudStatus == "" || status.FraudStatus == "accept" {
			return "PAID", nil
		}
		return "PENDING", nil
	case "pending", "authorize":
		return "PENDING", nil
	case "deny", "failure":
		return "FAILED", nil
	case "expire":
		return "EXPIRED", nil
	case "cancel":
		return "CANCELLED", nil
	case "refund", "partial_refund":
		return "REFUNDED", nil
	default:
		return "", apperror.Wrap(apperror.ErrFailedPrecondition, "Provider returned an unsupported payment status", nil)
	}
}

func paymentMethod(providerMethod string) string {
	switch strings.ToLower(providerMethod) {
	case "qris":
		return "QRIS"
	case "credit_card":
		return "CARD"
	case "bank_transfer", "echannel", "permata", "bca_va":
		return "BANK_TRANSFER"
	case "gopay", "shopeepay", "dana", "ovo", "linkaja":
		return "EWALLET"
	default:
		return "OTHER"
	}
}

func storeFromClaims(ctx context.Context) (uuid.UUID, *auth.Claims, error) {
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return uuid.Nil, nil, apperror.ErrUnauthorized
	}
	storeID, err := uuid.Parse(claims.StoreID)
	if err != nil || storeID == uuid.Nil || claims.RoleName == "superadmin" {
		return uuid.Nil, claims, apperror.ErrForbidden
	}
	return storeID, claims, nil
}

func validEnvironment(environment string) bool {
	return environment == EnvironmentSandbox || environment == EnvironmentProduction
}

func (s *Service) callbackURL(result string, attempt *gormdb.PaymentAttempt, sale *gormdb.Sale, public bool) string {
	if s.publicAppURL == "" || attempt == nil || sale == nil {
		return ""
	}
	if !public && result == "success" {
		return s.publicAppURL + "/pos/?attempt_id=" + url.QueryEscape(attempt.ID.String())
	}
	query := url.Values{}
	if public {
		if sale.OrderToken == nil {
			return ""
		}
		query.Set("order_token", sale.OrderToken.String())
	} else {
		query.Set("attempt_id", attempt.ID.String())
	}
	return s.publicAppURL + "/payment/return/" + result + "?" + query.Encode()
}

func canReconcileAttempt(status string) bool {
	return status == "CREATING" || status == "PENDING"
}

func checkoutAmount(sale *gormdb.Sale) (decimal.Decimal, error) {
	if sale.Status != "PENDING" {
		return decimal.Zero, apperror.Wrap(apperror.ErrFailedPrecondition, "Sale is not awaiting payment", nil)
	}
	amount := accounting.COGSMoney(sale.GrandTotal)
	if !amount.IsPositive() || amount.Round(0).Cmp(amount) != 0 {
		return decimal.Zero, apperror.Wrap(apperror.ErrInvalidRequest, "Midtrans IDR checkout requires a positive whole-rupiah sale total", nil)
	}
	return amount, nil
}
