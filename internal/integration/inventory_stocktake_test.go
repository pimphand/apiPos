package integration

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"apiPos/internal/accounting"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/inventory"
	"apiPos/internal/repository"
)

func TestRecordStocktakeAdjustsStockAndRecordsHistory(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping database-backed stocktake test")
	}
	db := newTestDB(t, dsn)
	role := gormdb.Role{ID: uuid.New(), Name: "admin"}
	require.NoError(t, db.Create(&role).Error)
	tenant := seedTenant(t, db, role, "stocktake", 100)
	sku := gormdb.ProductSKU{
		ID: uuid.New(), StoreID: tenant.store.ID, ProductID: tenant.product.ID,
		SKU: "STOCKTAKE-1", Unit: "g", Stock: 20, CostPrice: 150, IsActive: true,
	}
	require.NoError(t, db.Create(&sku).Error)
	require.NoError(t, db.Model(&gormdb.Product{}).Where("store_id = ? AND id = ?", tenant.store.ID, tenant.product.ID).Update("stock", sku.Stock).Error)
	require.NoError(t, accounting.EnsureCOAForStore(context.Background(), db, tenant.store.ID))

	svc := inventory.NewService(repository.New(db))
	item, err := svc.RecordStocktake(context.Background(), inventory.RecordStocktakeRequest{
		StoreID: tenant.store.ID.String(), ProductID: tenant.product.ID.String(), ProductSKUID: sku.ID.String(),
		CountedStock: 15, Note: "closing count", CountedBy: tenant.user.ID.String(),
	})
	require.NoError(t, err)
	assert.EqualValues(t, 20, item.ExpectedStock)
	assert.EqualValues(t, 15, item.CountedStock)
	assert.EqualValues(t, -5, item.Variance)

	var stored gormdb.ProductSKU
	require.NoError(t, db.Where("store_id = ? AND id = ?", tenant.store.ID, sku.ID).First(&stored).Error)
	assert.EqualValues(t, 15, stored.Stock)
	var product gormdb.Product
	require.NoError(t, db.Where("store_id = ? AND id = ?", tenant.store.ID, tenant.product.ID).First(&product).Error)
	assert.EqualValues(t, 15, product.Stock)

	var movement gormdb.InventoryTransaction
	require.NoError(t, db.Where("store_id = ? AND reference_type = ? AND reference_id = ?", tenant.store.ID, "STOCKTAKE", item.StocktakeID).First(&movement).Error)
	assert.Equal(t, inventory.TypeAdjustment, movement.Type)
	assert.EqualValues(t, 5, movement.Quantity)
	assert.EqualValues(t, 20, movement.BeforeStock)
	assert.EqualValues(t, 15, movement.AfterStock)

	result, err := svc.ListStocktakeItems(context.Background(), tenant.store.ID.String(), 1, 10)
	require.NoError(t, err)
	require.Len(t, result.Items, 1)
	assert.Equal(t, tenant.product.Name, result.Items[0].Product.Name)
	assert.Equal(t, sku.SKU, result.Items[0].ProductSKU.SKU)
}
