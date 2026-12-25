package integration

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/repository"
	"apiPos/internal/selforder"
)

func TestSelfOrderAllowsEmptyCustomerName(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping database-backed self-order test")
	}
	db := newTestDB(t, dsn)
	require.NoError(t, db.AutoMigrate(&gormdb.Table{}))

	store := gormdb.Store{ID: uuid.New(), Name: "Optional guest " + uuid.NewString(), IsActive: true, IsVerified: true}
	require.NoError(t, db.Create(&store).Error)
	require.NoError(t, db.Create(&gormdb.StoreSetting{
		StoreID: store.ID, TaxRate: 11, ServiceChargeTaxable: true, SelfOrderEnabled: true,
	}).Error)
	table := gormdb.Table{ID: uuid.New(), StoreID: store.ID, Code: "BB3", QRToken: uuid.NewString(), IsActive: true}
	require.NoError(t, db.Create(&table).Error)
	product := gormdb.Product{
		ID: uuid.New(), StoreID: store.ID, Name: "Guest order coffee",
		SellingPrice: 30000, Stock: 5, IsActive: true,
	}
	require.NoError(t, db.Create(&product).Error)

	sale, err := selforder.NewService(repository.New(db)).CreatePublicOrder(
		context.Background(), table.QRToken,
		[]selforder.OrderItem{{ProductID: product.ID.String(), Quantity: 1}}, "", "",
	)
	require.NoError(t, err)
	require.Equal(t, uuid.Nil, sale.CustomerID, "an empty guest name must not create a customer")

	var customerCount int64
	require.NoError(t, db.Model(&gormdb.Customer{}).Where("store_id = ?", store.ID).Count(&customerCount).Error)
	require.Zero(t, customerCount)
	var storedProduct gormdb.Product
	require.NoError(t, db.First(&storedProduct, "id = ?", product.ID).Error)
	require.EqualValues(t, 4, storedProduct.Stock)
	var transactionCount int64
	require.NoError(t, db.Model(&gormdb.InventoryTransaction{}).
		Where("reference_id = ? AND reference_type = ? AND type = ?", sale.ID, "SELF_ORDER", "SALE").Count(&transactionCount).Error)
	require.EqualValues(t, 1, transactionCount)
}
