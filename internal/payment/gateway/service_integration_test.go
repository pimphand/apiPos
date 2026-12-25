package gateway

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"apiPos/internal/accounting"
	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/repository"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type lateRefundProvider struct {
	refunds []RefundInput
}

type webhookTestProvider struct {
	Provider
	statusCalls int
}

func (p *webhookTestProvider) VerifyNotification(credentials Credentials, body []byte) (*ProviderStatus, error) {
	return NewMidtrans(nil).VerifyNotification(credentials, body)
}

func (p *webhookTestProvider) GetStatus(context.Context, Credentials, string, string) (*ProviderStatus, error) {
	p.statusCalls++
	return nil, errors.New("webhook must not re-query provider status")
}

func TestHandleNotificationSettlesIdempotentlyFromSignedPayload(t *testing.T) {
	db := gatewayTestDB(t)
	store, _, sale, attempt := seedGatewayAttempt(t, db, "PENDING", "PENDING")
	sale.Subtotal = sale.GrandTotal
	require.NoError(t, db.Save(&sale).Error)

	credentials := Credentials{MerchantID: "G123456789", ServerKey: "rotated-server-key", SignatureSecretKey: "old-signature-key"}
	key := make([]byte, 32)
	encrypted, err := encryptCredentials(key, credentials)
	require.NoError(t, err)
	require.NoError(t, db.Create(&gormdb.PaymentGatewayAccount{
		ID: uuid.New(), StoreID: store.ID, Provider: ProviderMidtrans, Environment: EnvironmentSandbox,
		Enabled: true, EncryptedCredentials: encrypted,
	}).Error)
	require.NoError(t, db.Create(&[]gormdb.ChartOfAccount{
		{StoreID: store.ID, Code: accounting.CodeBank, Name: "Bank", AccountType: accounting.AccountTypeAsset, NormalBalance: accounting.NormalBalanceDebit, IsCashEquiv: true},
		{StoreID: store.ID, Code: accounting.CodeSalesRevenue, Name: "Sales Revenue", AccountType: accounting.AccountTypeRevenue, NormalBalance: accounting.NormalBalanceCredit},
	}).Error)

	provider := &webhookTestProvider{Provider: NewMidtrans(nil)}
	svc := &Service{
		repos: repository.New(db), key: key, providers: map[string]Provider{ProviderMidtrans: provider},
		posting: accounting.NewPostingService(db),
	}
	body := signedSettlementNotification(attempt.InternalOrderID, sale.GrandTotal, credentials)

	result, err := svc.HandleNotification(context.Background(), body)
	require.NoError(t, err)
	require.True(t, result.Transitioned)
	require.Equal(t, "PAID", result.Attempt.Status)
	require.Zero(t, provider.statusCalls, "a verified notification must not depend on a second provider API request")

	result, err = svc.HandleNotification(context.Background(), body)
	require.NoError(t, err)
	require.False(t, result.Transitioned)
	require.Equal(t, "PAID", result.Attempt.Status)
	require.Zero(t, provider.statusCalls)

	var storedSale gormdb.Sale
	require.NoError(t, db.First(&storedSale, "id = ?", sale.ID).Error)
	require.Equal(t, "PAID", storedSale.Status)
	var payments []gormdb.Payment
	require.NoError(t, db.Where("sale_id = ?", sale.ID).Find(&payments).Error)
	require.Len(t, payments, 1)
	require.Equal(t, "QRIS", payments[0].PaymentMethod)
	require.Equal(t, sale.GrandTotal, payments[0].Amount)
}

func TestHandleNotificationRejectsInvalidSignatureAndUnknownOrder(t *testing.T) {
	db := gatewayTestDB(t)
	store, _, sale, attempt := seedGatewayAttempt(t, db, "PENDING", "PENDING")
	credentials := Credentials{MerchantID: "G123456789", ServerKey: "server-key", SignatureSecretKey: "signature-key"}
	key := make([]byte, 32)
	encrypted, err := encryptCredentials(key, credentials)
	require.NoError(t, err)
	require.NoError(t, db.Create(&gormdb.PaymentGatewayAccount{
		ID: uuid.New(), StoreID: store.ID, Provider: ProviderMidtrans, Environment: EnvironmentSandbox,
		Enabled: true, EncryptedCredentials: encrypted,
	}).Error)
	svc := &Service{repos: repository.New(db), key: key, providers: map[string]Provider{ProviderMidtrans: NewMidtrans(nil)}}

	badSignature := signedSettlementNotification(attempt.InternalOrderID, sale.GrandTotal, credentials)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(badSignature, &payload))
	payload["signature_key"] = strings.Repeat("0", 128)
	badSignature, err = json.Marshal(payload)
	require.NoError(t, err)
	_, err = svc.HandleNotification(context.Background(), badSignature)
	require.Error(t, err)
	require.Equal(t, codes.PermissionDenied, apperror.MapError(err).Code)

	_, err = svc.HandleNotification(context.Background(), []byte(`{"order_id":"POS-not-found"}`))
	require.Error(t, err)
	require.Equal(t, codes.NotFound, apperror.MapError(err).Code)
	_, err = svc.HandleNotification(context.Background(), []byte(`not-json`))
	require.Error(t, err)
	require.Equal(t, codes.InvalidArgument, apperror.MapError(err).Code)

	var storedSale gormdb.Sale
	require.NoError(t, db.First(&storedSale, "id = ?", sale.ID).Error)
	require.Equal(t, "PENDING", storedSale.Status)
	var paymentCount int64
	require.NoError(t, db.Model(&gormdb.Payment{}).Where("sale_id = ?", sale.ID).Count(&paymentCount).Error)
	require.Zero(t, paymentCount)
}

func signedSettlementNotification(orderID string, amount float64, credentials Credentials) []byte {
	grossAmount := fmt.Sprintf("%.2f", amount)
	signature := sha512.Sum512([]byte(orderID + "200" + grossAmount + credentials.ServerKey))
	body, _ := json.Marshal(map[string]string{
		"order_id": orderID, "merchant_id": credentials.MerchantID, "status_code": "200",
		"gross_amount": grossAmount, "signature_key": hex.EncodeToString(signature[:]),
		"transaction_status": "settlement", "fraud_status": "accept", "transaction_id": "midtrans-tx-1",
		"payment_type": "qris", "currency": "IDR",
	})
	return body
}

func (p *lateRefundProvider) CreateCheckout(context.Context, Credentials, string, CheckoutInput) (*Checkout, error) {
	return nil, nil
}

func (p *lateRefundProvider) VerifyNotification(Credentials, []byte) (*ProviderStatus, error) {
	return nil, nil
}

func (p *lateRefundProvider) GetStatus(context.Context, Credentials, string, string) (*ProviderStatus, error) {
	return nil, nil
}

func (p *lateRefundProvider) Cancel(context.Context, Credentials, string, string) error {
	return nil
}

func (p *lateRefundProvider) Refund(_ context.Context, _ Credentials, _ string, input RefundInput) (string, error) {
	p.refunds = append(p.refunds, input)
	return input.RefundKey, nil
}

func TestLateSettlementQueuesAndRetriesOneProviderRefund(t *testing.T) {
	db := gatewayTestDB(t)
	store, cashier, sale, attempt := seedGatewayAttempt(t, db, "CANCELLED", "PENDING")
	key := make([]byte, 32)
	credentials := Credentials{MerchantID: "G123456789", ServerKey: "server", SignatureSecretKey: "signature"}
	encrypted, err := encryptCredentials(key, credentials)
	require.NoError(t, err)
	require.NoError(t, db.Create(&gormdb.PaymentGatewayAccount{
		ID: uuid.New(), StoreID: store.ID, Provider: ProviderMidtrans, Environment: EnvironmentSandbox,
		Enabled: true, EncryptedCredentials: encrypted,
	}).Error)

	provider := &lateRefundProvider{}
	svc := &Service{
		repos: repository.New(db), key: key,
		providers: map[string]Provider{ProviderMidtrans: provider},
	}
	status := &ProviderStatus{
		OrderID: attempt.InternalOrderID, MerchantID: credentials.MerchantID,
		TransactionID: "midtrans-transaction-1", Amount: "23310.00", Currency: "IDR",
		PaymentType: "qris", Status: "settlement", StatusCode: "200",
	}

	changed, err := svc.applyProviderStatus(context.Background(), &attempt, status)
	require.NoError(t, err)
	require.True(t, changed)
	require.Len(t, provider.refunds, 1)
	require.Equal(t, int64(23310), provider.refunds[0].Amount)
	require.Equal(t, status.TransactionID, provider.refunds[0].OrderID)

	var storedAttempt gormdb.PaymentAttempt
	require.NoError(t, db.First(&storedAttempt, "id = ?", attempt.ID).Error)
	require.Equal(t, "PAID", storedAttempt.Status)
	require.Equal(t, "settlement", storedAttempt.ProviderStatus)
	require.Equal(t, "midtrans-transaction-1", *storedAttempt.ProviderTransactionID)
	var refunds []gormdb.SaleRefund
	require.NoError(t, db.Where("sale_id = ?", sale.ID).Find(&refunds).Error)
	require.Len(t, refunds, 1)
	require.Equal(t, cashier.ID, refunds[0].CreatedBy)
	require.Equal(t, "PENDING", refunds[0].Status)
	require.Equal(t, latePaymentRefundReason, refunds[0].Reason)

	changed, err = svc.applyProviderStatus(context.Background(), &storedAttempt, status)
	require.NoError(t, err)
	require.False(t, changed)
	require.Len(t, provider.refunds, 2)
	require.Equal(t, provider.refunds[0].RefundKey, provider.refunds[1].RefundKey, "retries must reuse the persisted Midtrans refund key")
	var refundCount int64
	require.NoError(t, db.Model(&gormdb.SaleRefund{}).Where("sale_id = ?", sale.ID).Count(&refundCount).Error)
	require.EqualValues(t, 1, refundCount)
}

func TestRefundStatusNeverFinalizesPendingSale(t *testing.T) {
	db := gatewayTestDB(t)
	_, _, sale, attempt := seedGatewayAttempt(t, db, "PENDING", "PENDING")
	svc := &Service{repos: repository.New(db), providers: map[string]Provider{}}

	changed, err := svc.applyProviderStatus(context.Background(), &attempt, &ProviderStatus{
		OrderID: attempt.InternalOrderID, Amount: "23310.00", Currency: "IDR",
		Status: "refund", StatusCode: "200", TransactionID: "midtrans-transaction-2", PaymentType: "qris",
	})
	require.NoError(t, err)
	require.True(t, changed)

	var storedSale gormdb.Sale
	require.NoError(t, db.First(&storedSale, "id = ?", sale.ID).Error)
	require.Equal(t, "PENDING", storedSale.Status)
	var storedAttempt gormdb.PaymentAttempt
	require.NoError(t, db.First(&storedAttempt, "id = ?", attempt.ID).Error)
	require.Equal(t, "REFUNDED", storedAttempt.Status)
	var paymentCount int64
	require.NoError(t, db.Model(&gormdb.Payment{}).Where("sale_id = ?", sale.ID).Count(&paymentCount).Error)
	require.Zero(t, paymentCount)
}

func seedGatewayAttempt(t *testing.T, db *gorm.DB, saleStatus, attemptStatus string) (gormdb.Store, gormdb.User, gormdb.Sale, gormdb.PaymentAttempt) {
	t.Helper()
	store := gormdb.Store{ID: uuid.New(), Name: "Gateway test " + uuid.NewString(), IsActive: true, IsVerified: true}
	require.NoError(t, db.Create(&store).Error)
	role := gormdb.Role{ID: uuid.New(), Name: "admin-" + uuid.NewString()}
	require.NoError(t, db.Create(&role).Error)
	cashier := gormdb.User{
		ID: uuid.New(), Username: "gateway-" + uuid.NewString()[:8], Email: uuid.NewString() + "@example.com",
		PasswordHash: "x", FullName: "Gateway Admin", RoleID: role.ID, StoreID: store.ID, IsActive: true,
	}
	require.NoError(t, db.Create(&cashier).Error)
	sale := gormdb.Sale{
		ID: uuid.New(), StoreID: store.ID, CashierID: cashier.ID, InvoiceNumber: "GW-" + uuid.NewString(),
		Status: saleStatus, GrandTotal: 23310, OrderSource: "CASHIER",
	}
	require.NoError(t, db.Create(&sale).Error)
	attempt := gormdb.PaymentAttempt{
		ID: uuid.New(), StoreID: store.ID, SaleID: sale.ID, Provider: ProviderMidtrans,
		Environment: EnvironmentSandbox, InternalOrderID: "POS-" + uuid.NewString(), Status: attemptStatus,
		ExpectedAmount: 23310, Currency: "IDR",
	}
	require.NoError(t, db.Create(&attempt).Error)
	return store, cashier, sale, attempt
}

func gatewayTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping payment gateway integration test")
	}
	schema := fmt.Sprintf("gateway_test_%d", time.Now().UnixNano())
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, admin.Exec(`CREATE SCHEMA "`+schema+`"`).Error)
	db, err := gorm.Open(postgres.Open(gatewayTestDSN(dsn, schema)), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent), DisableForeignKeyConstraintWhenMigrating: true,
	})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&gormdb.Store{}, &gormdb.Role{}, &gormdb.User{}, &gormdb.Sale{},
		&gormdb.PaymentGatewayAccount{}, &gormdb.PaymentAttempt{}, &gormdb.SaleRefund{}, &gormdb.Payment{},
		&gormdb.SaleItem{}, &gormdb.ShiftItem{}, &gormdb.KDSTicket{}, &gormdb.StorePaymentMethod{},
		&gormdb.ChartOfAccount{}, &gormdb.AccountingPeriod{}, &gormdb.JournalEntry{}, &gormdb.JournalLine{},
	))
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			_ = sqlDB.Close()
		}
		_ = admin.Exec(`DROP SCHEMA "` + schema + `" CASCADE`).Error
		if sqlDB, err := admin.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	return db
}

func gatewayTestDSN(dsn, schema string) string {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		parsed, err := url.Parse(dsn)
		if err == nil {
			query := parsed.Query()
			query.Set("search_path", schema)
			parsed.RawQuery = query.Encode()
			return parsed.String()
		}
	}
	return dsn + " search_path=" + schema
}
