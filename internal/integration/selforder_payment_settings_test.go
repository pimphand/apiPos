package integration

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/repository"
	"apiPos/internal/selforder"
)

func TestCashierPaymentRequestFollowsStorePaymentSettings(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping database-backed self-order settings test")
	}
	db := newTestDB(t, dsn)
	store := gormdb.Store{ID: uuid.New(), Name: "Self order settings", IsActive: true, IsVerified: true}
	require.NoError(t, db.Create(&store).Error)
	orderToken := uuid.New()
	sale := gormdb.Sale{
		ID: uuid.New(), InvoiceNumber: "INV-SELF-SETTING", StoreID: store.ID,
		Status: "PENDING", OrderSource: "SELF_ORDER", OrderToken: &orderToken,
		GrandTotal: 100, CreatedAt: time.Now(),
	}
	require.NoError(t, db.Create(&sale).Error)
	require.NoError(t, db.Create(&gormdb.StorePaymentMethod{ID: uuid.New(), StoreID: store.ID, Code: "CASH", Enabled: false}).Error)
	require.NoError(t, db.Create(&gormdb.StorePaymentMethod{ID: uuid.New(), StoreID: store.ID, Code: "QRIS", Enabled: true}).Error)
	require.NoError(t, db.Model(&gormdb.StorePaymentMethod{}).Where("store_id = ? AND code = ?", store.ID, "CASH").Update("enabled", false).Error)

	service := selforder.NewService(repository.New(db))
	_, err := service.RequestCashierPayment(context.Background(), orderToken.String())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Cashier payment is disabled")

	require.NoError(t, db.Model(&gormdb.StorePaymentMethod{}).Where("store_id = ? AND code = ?", store.ID, "CASH").Update("enabled", true).Error)
	requested, err := service.RequestCashierPayment(context.Background(), orderToken.String())
	require.NoError(t, err)
	assert.True(t, requested.CashierPaymentRequested)
}
