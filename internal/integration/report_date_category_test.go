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
	"apiPos/internal/report"
	"apiPos/internal/repository"
)

func TestReportsUseInclusiveStoreLocalDateAndMergeDuplicateCategoryLabels(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping database-backed report test")
	}
	db := newTestDB(t, dsn)
	role := gormdb.Role{ID: uuid.New(), Name: "admin"}
	require.NoError(t, db.Create(&role).Error)
	tenant := seedTenant(t, db, role, "report-date", 100)
	require.NoError(t, db.Model(&tenant.sale).Update("status", "CANCELLED").Error)
	location, err := time.LoadLocation("Asia/Jakarta")
	require.NoError(t, err)

	duplicateCategory := gormdb.Category{ID: uuid.New(), StoreID: tenant.store.ID, Name: strings.ToUpper(tenant.category.Name), IsActive: true}
	require.NoError(t, db.Create(&duplicateCategory).Error)
	secondProduct := gormdb.Product{
		ID: uuid.New(), StoreID: tenant.store.ID, CategoryID: duplicateCategory.ID, SKU: "SKU-REPORT-2",
		Name: "Report Product 2", SellingPrice: 50, Stock: 1, IsActive: true,
	}
	require.NoError(t, db.Create(&secondProduct).Error)

	daySale := func(invoice string, createdAt time.Time, productID uuid.UUID, quantity int32, amount float64) gormdb.Sale {
		row := gormdb.Sale{
			ID: uuid.New(), InvoiceNumber: invoice, StoreID: tenant.store.ID, CashierID: tenant.user.ID,
			Status: "PAID", OrderSource: "CASHIER", CreatedAt: createdAt, GrandTotal: amount,
		}
		require.NoError(t, db.Create(&row).Error)
		require.NoError(t, db.Create(&gormdb.SaleItem{
			ID: uuid.New(), SaleID: row.ID, StoreID: tenant.store.ID, ProductID: productID,
			Quantity: quantity, UnitPrice: amount, Subtotal: amount,
		}).Error)
		return row
	}
	daySale("INV-REPORT-START", time.Date(2026, 12, 25, 0, 5, 0, 0, location), tenant.product.ID, 1, 100)
	daySale("INV-REPORT-END", time.Date(2026, 12, 25, 23, 55, 0, 0, location), secondProduct.ID, 2, 100)
	daySale("INV-REPORT-NEXT", time.Date(2026, 12, 26, 0, 5, 0, 0, location), tenant.product.ID, 3, 100)

	service := report.NewService(repository.New(db))
	daily, err := service.GetDailySalesReport(context.Background(), "2026-12-25", "2026-12-25", tenant.store.ID.String())
	require.NoError(t, err)
	assert.EqualValues(t, 2, daily.TotalSales)
	assert.Equal(t, 200.0, daily.TotalAmount)

	sales, err := service.GetSalesByDateRange(context.Background(), "2026-12-25", "2026-12-25", tenant.store.ID.String(), "")
	require.NoError(t, err)
	assert.Len(t, sales.Sales, 2)

	categories, err := service.GetSalesByCategory(context.Background(), "2026-12-25", "2026-12-25", tenant.store.ID.String())
	require.NoError(t, err)
	require.Len(t, categories, 1)
	assert.EqualValues(t, 3, categories[0].QuantitySold)
	assert.Equal(t, 200.0, categories[0].TotalAmount)
}
