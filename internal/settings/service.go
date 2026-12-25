package settings

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"apiPos/internal/accounting"
	"apiPos/internal/apperror"
	"apiPos/internal/auth"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/repository"
)

// DefaultTaxRate is applied when a store has not customized its settings yet.
// It matches the historical POS default so existing behaviour is unchanged.
const DefaultTaxRate = 11.00

var paymentMethodCodes = []string{"CASH", "CARD", "BANK_TRANSFER", "QRIS", "OTHER"}

type PaymentMethodUpdate struct {
	Code      string
	Enabled   bool
	AccountID string
}

type PaymentMethodStatus struct {
	Code            string
	Enabled         bool
	Available       bool
	RequiresGateway bool
	AccountID       string
}

// UpdateParams carries the full desired settings state (upsert semantics).
type UpdateParams struct {
	TaxRate              float64
	ServiceChargeRate    float64
	ServiceChargeTaxable bool
	MaxDiscountRate      float64
	ReceiptHeader        string
	ReceiptFooter        string
	// ReceiptFooterAlign: "left", "center" or "right" (empty = center).
	ReceiptFooterAlign string
	ShowStoreName      bool
	ShowStoreContact   bool
	ShowCashier        bool
	ShowCustomer       bool
	ShowItemSKU        bool
	ShowItemBarcode    bool
	ShowDiscount       bool
	ShowTax            bool
	ShowPayment        bool
	ShowChange         bool
	ShowKitchenPrint   bool
	// SelfOrderEnabled toggles self ordering (dine-in via QR table) for the
	// store. When false, table QR codes resolve to FAILED_PRECONDITION.
	SelfOrderEnabled bool
	PaymentMethods   []PaymentMethodUpdate
}

// validFooterAligns lists the allowed receipt footer alignments.
var validFooterAligns = map[string]bool{"": true, "left": true, "center": true, "right": true}

// Service handles per-store settings business logic.
type Service struct {
	repos *repository.Repositories
}

// NewService creates a new settings Service
func NewService(repos *repository.Repositories) *Service {
	return &Service{repos: repos}
}

// SettingsStoreID returns the tenant scope from the authenticated user, or an
// error when the user is not bound to a store (e.g. superadmin).
func (s *Service) SettingsStoreID(ctx context.Context) (string, error) {
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return "", apperror.Wrap(apperror.ErrUnauthorized, "Authentication required", nil)
	}
	if claims.StoreID == "" {
		return "", apperror.Wrap(apperror.ErrNotFound, "Store settings not found for this account", nil)
	}
	if _, err := uuid.Parse(claims.StoreID); err != nil {
		return "", apperror.Wrap(apperror.ErrInvalidRequest, "Invalid store on account", err)
	}
	return claims.StoreID, nil
}

// GetSettings returns the settings for the authenticated user's store,
// falling back to defaults when the store has not saved settings yet.
func (s *Service) GetSettings(ctx context.Context) (*gormdb.StoreSetting, error) {
	storeID, err := s.SettingsStoreID(ctx)
	if err != nil {
		return nil, err
	}

	setting, err := s.repos.Settings.GetByStoreID(ctx, storeID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return defaultSetting(storeID), nil
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to get store settings", err)
	}
	return setting, nil
}

// UpdateSettings validates and upserts settings for the authenticated user's
// store. Only admin & manager roles may change settings.
func (s *Service) UpdateSettings(ctx context.Context, params UpdateParams) (*SaveResult, error) {
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return nil, apperror.Wrap(apperror.ErrUnauthorized, "Authentication required", nil)
	}
	if claims.StoreID == "" {
		return nil, apperror.Wrap(apperror.ErrForbidden, "Account is not bound to a store", nil)
	}
	if claims.RoleName != "admin" && claims.RoleName != "manager" {
		return nil, apperror.Wrap(apperror.ErrForbidden, "Only admin or manager can change store settings", nil)
	}

	if params.TaxRate < 0 || params.TaxRate > 100 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Tax rate must be between 0 and 100", nil)
	}
	if params.ServiceChargeRate < 0 || params.ServiceChargeRate > 100 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Service charge rate must be between 0 and 100", nil)
	}
	if params.MaxDiscountRate < 0 || params.MaxDiscountRate > 100 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Maximum discount rate must be between 0 and 100", nil)
	}
	if !validFooterAligns[params.ReceiptFooterAlign] {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Footer align must be left, center or right", nil)
	}
	align := params.ReceiptFooterAlign
	if align == "" {
		align = "center"
	}

	storeID, err := s.SettingsStoreID(ctx)
	if err != nil {
		return nil, err
	}
	var methodRows []gormdb.StorePaymentMethod
	if params.PaymentMethods != nil {
		if s.repos.PaymentMethod == nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "Payment method repository is unavailable", nil)
		}
		if err := validatePaymentMethodUpdates(params.PaymentMethods); err != nil {
			return nil, err
		}
		for _, method := range params.PaymentMethods {
			if method.Code == "QRIS" && method.Enabled {
				ready, err := s.repos.PaymentMethod.HasActiveGateway(ctx, storeID)
				if err != nil {
					return nil, apperror.Wrap(apperror.ErrInternal, "Failed to check payment gateway", err)
				}
				if !ready {
					return nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Configure and activate a payment gateway before enabling QRIS", nil)
				}
			}
		}
		for _, method := range params.PaymentMethods {
			var accountID *uuid.UUID
			if method.AccountID != "" {
				parsedID, err := uuid.Parse(method.AccountID)
				if err != nil {
					return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid payment account", err)
				}
				var account gormdb.ChartOfAccount
				if err := s.repos.DB().WithContext(ctx).Where("store_id = ? AND id = ? AND account_type = ? AND is_active = TRUE AND is_cash_equiv = TRUE", storeID, parsedID, accounting.AccountTypeAsset).First(&account).Error; err != nil {
					return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Payment account must be an active cash or bank account in this store", err)
				}
				accountID = &parsedID
			}
			methodRows = append(methodRows, gormdb.StorePaymentMethod{
				StoreID: uuid.MustParse(storeID), Code: method.Code, Enabled: method.Enabled, AccountID: accountID,
			})
		}
	}

	now := gormdb.StoreSetting{
		StoreID:              uuid.MustParse(storeID),
		TaxRate:              params.TaxRate,
		ServiceChargeRate:    params.ServiceChargeRate,
		ServiceChargeTaxable: params.ServiceChargeTaxable,
		MaxDiscountRate:      params.MaxDiscountRate,
		ReceiptHeader:        params.ReceiptHeader,
		ReceiptFooter:        params.ReceiptFooter,
		ReceiptFooterAlign:   align,
		ShowStoreName:        params.ShowStoreName,
		ShowStoreContact:     params.ShowStoreContact,
		ShowCashier:          params.ShowCashier,
		ShowCustomer:         params.ShowCustomer,
		ShowItemSKU:          params.ShowItemSKU,
		ShowItemBarcode:      params.ShowItemBarcode,
		ShowDiscount:         params.ShowDiscount, ShowTax: params.ShowTax,
		ShowPayment:      params.ShowPayment,
		ShowChange:       params.ShowChange,
		ShowKitchenPrint: params.ShowKitchenPrint,
		SelfOrderEnabled: params.SelfOrderEnabled,
	}

	if uid, err := uuid.Parse(claims.UserID); err == nil {
		now.UpdatedBy = &uid
	}

	var saveErr error
	if params.PaymentMethods == nil {
		saveErr = s.repos.Settings.Upsert(ctx, &now)
	} else {
		saveErr = s.repos.Settings.UpsertWithPaymentMethods(ctx, &now, methodRows)
	}
	if saveErr != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to save store settings", saveErr)
	}

	saved, err := s.repos.Settings.GetByStoreID(ctx, claims.StoreID)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to save settings", err)
	}

	// Store info is auxiliary for the response; a failure here must not
	// invalidate the settings save that already succeeded.
	info, infoErr := s.StoreInfo(ctx)
	if infoErr != nil {
		info = nil
	}
	var methods []PaymentMethodStatus
	if s.repos.PaymentMethod != nil {
		methods, err = s.ListPaymentMethods(ctx)
		if err != nil {
			return nil, err
		}
	}
	return &SaveResult{Settings: saved, StoreInfo: info, PaymentMethods: methods}, nil
}

// StoreInfo returns the authenticated user's store identity block (name,
// address, phone) for the settings page and receipt printing.
func (s *Service) StoreInfo(ctx context.Context) (*gormdb.Store, error) {
	storeID, err := s.SettingsStoreID(ctx)
	if err != nil {
		return nil, err
	}
	store, err := s.repos.Store.GetByID(ctx, storeID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.Wrap(apperror.ErrNotFound, "Store not found", nil)
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to get store info", err)
	}
	return store, nil
}

// ListPaymentMethods returns the current store's payment methods and whether
// each is usable now. QRIS requires an active gateway account.
func (s *Service) ListPaymentMethods(ctx context.Context) ([]PaymentMethodStatus, error) {
	if s.repos.PaymentMethod == nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Payment method repository is unavailable", nil)
	}
	storeID, err := s.SettingsStoreID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.repos.PaymentMethod.ListByStoreID(ctx, storeID)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to list payment methods", err)
	}
	gatewayReady, err := s.repos.PaymentMethod.HasActiveGateway(ctx, storeID)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to check payment gateway", err)
	}
	enabled := make(map[string]bool, len(rows))
	accountIDs := make(map[string]string, len(rows))
	for _, row := range rows {
		enabled[row.Code] = row.Enabled
		if row.AccountID != nil {
			accountIDs[row.Code] = row.AccountID.String()
		}
	}
	result := make([]PaymentMethodStatus, 0, len(paymentMethodCodes))
	for _, code := range paymentMethodCodes {
		requiresGateway := code == "QRIS"
		available := !requiresGateway || gatewayReady
		accountID := accountIDs[code]
		if accountID == "" {
			defaultCode := accounting.CodeBank
			if code == "CASH" {
				defaultCode = accounting.CodeCash
			}
			var account gormdb.ChartOfAccount
			if err := s.repos.DB().WithContext(ctx).Select("id").Where("store_id = ? AND code = ?", storeID, defaultCode).First(&account).Error; err == nil {
				accountID = account.ID.String()
			}
		}
		result = append(result, PaymentMethodStatus{
			Code: code, Enabled: enabled[code], Available: available, RequiresGateway: requiresGateway, AccountID: accountID,
		})
	}
	return result, nil
}

func validatePaymentMethodUpdates(updates []PaymentMethodUpdate) error {
	if len(updates) != len(paymentMethodCodes) {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Submit all supported payment methods", nil)
	}
	known := make(map[string]bool, len(paymentMethodCodes))
	for _, code := range paymentMethodCodes {
		known[code] = true
	}
	seen := make(map[string]bool, len(updates))
	anyEnabled := false
	for _, update := range updates {
		if !known[update.Code] || seen[update.Code] {
			return apperror.Wrap(apperror.ErrInvalidRequest, "Payment method is invalid or duplicated", nil)
		}
		seen[update.Code] = true
		anyEnabled = anyEnabled || update.Enabled
	}
	if !anyEnabled {
		return apperror.Wrap(apperror.ErrInvalidRequest, "At least one payment method must be enabled", nil)
	}
	return nil
}

// UpdateStoreInfo saves the store's own address & phone. The store name is
// identity and stays read-only. Only admin & manager may change it (same
// guard as settings).
func (s *Service) UpdateStoreInfo(ctx context.Context, address, phone string) (*gormdb.Store, error) {
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return nil, apperror.Wrap(apperror.ErrUnauthorized, "Authentication required", nil)
	}
	if claims.RoleName != "admin" && claims.RoleName != "manager" {
		return nil, apperror.Wrap(apperror.ErrForbidden, "Only admin or manager can change store info", nil)
	}

	storeID, err := s.SettingsStoreID(ctx)
	if err != nil {
		return nil, err
	}

	store, err := s.repos.Store.GetByID(ctx, storeID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.Wrap(apperror.ErrNotFound, "Store not found", nil)
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load store info", err)
	}

	store.Address = strings.TrimSpace(address)
	store.Phone = strings.TrimSpace(phone)
	if err := s.repos.Store.Update(ctx, store); err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to save store info", err)
	}
	return store, nil
}

func (s *Service) UpdateStoreTimeZone(ctx context.Context, timeZone string) (*gormdb.Store, error) {
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return nil, apperror.ErrUnauthorized
	}
	if claims.RoleName != "admin" && claims.RoleName != "manager" {
		return nil, apperror.ErrForbidden
	}
	timeZone, err := normalizeStoreTimeZone(timeZone)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid IANA time zone", nil)
	}
	storeID, err := s.SettingsStoreID(ctx)
	if err != nil {
		return nil, err
	}
	store, err := s.repos.Store.GetByID(ctx, storeID)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load store info", err)
	}
	store.TimeZone = timeZone
	if err := s.repos.Store.Update(ctx, store); err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to save store time zone", err)
	}
	return store, nil
}

func normalizeStoreTimeZone(timeZone string) (string, error) {
	timeZone = strings.TrimSpace(timeZone)
	if timeZone == "" {
		timeZone = "Asia/Jakarta"
	}
	if _, err := time.LoadLocation(timeZone); err != nil {
		return "", err
	}
	return timeZone, nil
}

// SaveResult bundles settings and store info so callers get both in one trip.
type SaveResult struct {
	Settings       *gormdb.StoreSetting
	StoreInfo      *gormdb.Store
	PaymentMethods []PaymentMethodStatus
}

// defaultSetting returns a settings row carrying the documented defaults.
func defaultSetting(storeID string) *gormdb.StoreSetting {
	id, _ := uuid.Parse(storeID)
	return &gormdb.StoreSetting{
		StoreID:              id,
		TaxRate:              DefaultTaxRate,
		ServiceChargeTaxable: true,
		MaxDiscountRate:      100,
		ShowStoreName:        true,
		ShowStoreContact:     true,
		ShowCashier:          true,
		ShowCustomer:         true,
		ShowItemSKU:          false,
		ShowItemBarcode:      false,
		ShowDiscount:         true,
		ShowTax:              true,
		ShowPayment:          true,
		ShowChange:           true,
		ShowKitchenPrint:     true,
		SelfOrderEnabled:     false,
	}
}
