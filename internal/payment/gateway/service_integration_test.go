package gateway

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/repository"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type lateRefundProvider struct {
	refunds []RefundInput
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
