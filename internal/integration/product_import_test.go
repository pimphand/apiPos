package integration

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/product"
	"apiPos/internal/repository"
)

func TestProductImportPreviewModesAndAtomicRollback(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping database-backed import test")
	}
	db := newTestDB(t, dsn)
	store := gormdb.Store{ID: uuid.New(), Name: "Import " + uuid.NewString(), IsActive: true, IsVerified: true}
	require.NoError(t, db.Create(&store).Error)
	svc := product.NewService(repository.New(db))
	ctx := context.Background()

	require.NoError(t, db.Create(&gormdb.Product{ID: uuid.New(), StoreID: store.ID, Name: "Existing", IsActive: true}).Error)
	var existingProduct gormdb.Product
	require.NoError(t, db.Where("store_id = ? AND name = ?", store.ID, "Existing").First(&existingProduct).Error)
	existingSKU := gormdb.ProductSKU{ID: uuid.New(), StoreID: store.ID, ProductID: existingProduct.ID, SKU: "EXIST-1", Unit: "pcs", Stock: 4, IsActive: true}
	require.NoError(t, db.Create(&existingSKU).Error)

	preview, err := svc.PreviewImport(ctx, store.ID, []product.ImportItem{{Row: 2, Name: "Existing", SKU: "EXIST-1", Stock: 9}}, nil)
	require.NoError(t, err)
	require.Equal(t, 1, preview.StockOverwriteCount)
	require.Equal(t, []string{"EXIST-1"}, preview.ExistingSKUs)
	require.True(t, preview.Rows[0].StockWillBeOverwritten)

	skipped, err := svc.CommitImport(ctx, store.ID, []product.ImportItem{{Name: "Existing", SKU: "EXIST-1", Stock: 9}}, "skip")
	require.NoError(t, err)
	require.Equal(t, 1, skipped.Skipped)
	require.NoError(t, db.First(&existingSKU, "id = ?", existingSKU.ID).Error)
	require.EqualValues(t, 4, existingSKU.Stock)

	updated, err := svc.CommitImport(ctx, store.ID, []product.ImportItem{{Name: "Existing", SKU: "EXIST-1", Stock: 9}}, "update")
	require.NoError(t, err)
	require.Equal(t, 1, updated.Imported)
	require.NoError(t, db.First(&existingSKU, "id = ?", existingSKU.ID).Error)
	require.EqualValues(t, 9, existingSKU.Stock)

	_, err = svc.CommitImport(ctx, store.ID, []product.ImportItem{
		{Name: "Atomic first", SKU: "ATOMIC-1", Stock: 1},
		{Name: strings.Repeat("x", 201), SKU: "ATOMIC-2", Stock: 1},
	}, "skip")
	require.Error(t, err)
	var count int64
	require.NoError(t, db.Model(&gormdb.ProductSKU{}).Where("store_id = ? AND sku = ?", store.ID, "ATOMIC-1").Count(&count).Error)
	require.Zero(t, count, "a failure on a later row must roll back the whole import")
}
