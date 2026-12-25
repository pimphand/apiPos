package integration

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/inventory"
	"apiPos/internal/repository"
	"apiPos/internal/sale"
)

func TestInventoryTransactionListIncludesProductAndCreatorNames(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping database-backed inventory labels test")
	}
	db := newTestDB(t, dsn)
	role := gormdb.Role{ID: uuid.New(), Name: "admin"}
	require.NoError(t, db.Create(&role).Error)
	tenant := seedTenant(t, db, role, "inventory-labels", 100)
	transaction := gormdb.InventoryTransaction{
		ID: uuid.New(), ProductID: tenant.product.ID, StoreID: tenant.store.ID, Type: "ADJUSTMENT",
		Quantity: 1, BeforeStock: 1, AfterStock: 2, CreatedBy: tenant.user.ID,
	}
	require.NoError(t, db.Create(&transaction).Error)

	result, err := inventory.NewService(repository.New(db)).ListTransactions(context.Background(), "", tenant.store.ID.String(), "ADJUSTMENT", 1, 20)
	require.NoError(t, err)
	require.Len(t, result.Transactions, 1)
	assert.Equal(t, tenant.product.Name, result.Transactions[0].ProductName)
	assert.Equal(t, tenant.user.FullName, result.Transactions[0].CreatorName)
}

func TestCancelLegacySaleRecordsReturnStockBeforeAndAfter(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping database-backed sale cancellation test")
	}
	db := newTestDB(t, dsn)
	role := gormdb.Role{ID: uuid.New(), Name: "admin"}
	require.NoError(t, db.Create(&role).Error)
	tenant := seedTenant(t, db, role, "cancel-stock", 100)

	product := tenant.product
	product.Stock = 1
	require.NoError(t, db.Save(&product).Error)
	openSale := gormdb.Sale{ID: uuid.New(), InvoiceNumber: "INV-CANCEL-STOCK", StoreID: tenant.store.ID, CashierID: tenant.user.ID, Status: "PENDING"}
	require.NoError(t, db.Create(&openSale).Error)
	require.NoError(t, db.Create(&gormdb.SaleItem{ID: uuid.New(), SaleID: openSale.ID, StoreID: tenant.store.ID, ProductID: product.ID, Quantity: 1, UnitPrice: product.SellingPrice}).Error)

	service := sale.NewService(repository.New(db))
	require.NoError(t, service.CancelSale(context.Background(), openSale.ID.String(), tenant.user.ID.String(), tenant.store.ID.String(), "test cancel"))
	var movement gormdb.InventoryTransaction
	require.NoError(t, db.Where("store_id = ? AND reference_id = ? AND type = ?", tenant.store.ID, openSale.ID, "RETURN").First(&movement).Error)
	assert.EqualValues(t, 1, movement.BeforeStock)
	assert.EqualValues(t, 2, movement.AfterStock)
}
