package handler

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/repository"
)

func TestToProtoSaleItemCountSumsQuantity(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping database-backed sale item count test")
	}
	schema := "sale_item_count_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	require.NoError(t, admin.Exec("CREATE SCHEMA "+schema).Error)
	scoped, err := gorm.Open(postgres.Open(fmt.Sprintf("%s search_path=%s", dsn, schema)), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent), DisableForeignKeyConstraintWhenMigrating: true,
	})
	require.NoError(t, err)
	require.NoError(t, scoped.AutoMigrate(&gormdb.Sale{}, &gormdb.SaleItem{}))
	t.Cleanup(func() {
		if db, err := scoped.DB(); err == nil {
			_ = db.Close()
		}
		_ = admin.Exec("DROP SCHEMA IF EXISTS " + schema + " CASCADE").Error
		if db, err := admin.DB(); err == nil {
			_ = db.Close()
		}
	})

	row := gormdb.Sale{ID: uuid.New(), StoreID: uuid.New(), InvoiceNumber: "INV-ITEM-COUNT", Status: "PENDING"}
	require.NoError(t, scoped.Omit("CashierID", "CustomerID").Create(&row).Error)
	require.NoError(t, scoped.Create(&[]gormdb.SaleItem{
		{ID: uuid.New(), SaleID: row.ID, StoreID: row.StoreID, ProductID: uuid.New(), Quantity: 2},
		{ID: uuid.New(), SaleID: row.ID, StoreID: row.StoreID, ProductID: uuid.New(), Quantity: 3},
	}).Error)

	got := toProtoSale(&row, repository.New(scoped))
	require.EqualValues(t, 5, got.ItemCount)
}
