package integration

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"apiPos/internal/accounting"
	"apiPos/internal/auth"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/payment"
	"apiPos/internal/repository"
	"apiPos/internal/sale"
)

func TestCashPaymentStoresSaleAmountReceivedAndChangeSeparately(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping database-backed cash payment test")
	}
	db := newTestDB(t, dsn)
	role := gormdb.Role{ID: uuid.New(), Name: "admin"}
	require.NoError(t, db.Create(&role).Error)
	tenant := seedTenant(t, db, role, "cash-breakdown", 11100)
	require.NoError(t, accounting.EnsureCOAForStore(context.Background(), db, tenant.store.ID))
	require.NoError(t, db.Model(&gormdb.StorePaymentMethod{}).Where("store_id = ? AND code = ?", tenant.store.ID, "CASH").Update("enabled", true).Error)

	ctx := auth.ContextWithClaims(context.Background(), &auth.Claims{
		UserID: tenant.user.ID.String(), StoreID: tenant.store.ID.String(), RoleName: "admin",
	})
	repos := repository.New(db)

	t.Run("POS checkout", func(t *testing.T) {
		result, err := sale.NewService(repos).CreateSale(ctx, sale.CreateSaleRequest{
			StoreID: tenant.store.ID.String(), CreatedBy: tenant.user.ID.String(),
			Items:         []sale.SaleItemInput{{ProductID: tenant.product.ID.String(), Quantity: 1, UnitPrice: 11100}},
			PaymentMethod: payment.PaymentMethodCash, AmountPaid: 20000,
		})
		require.NoError(t, err)
		require.Len(t, result.Payments, 1)
		require.Equal(t, result.Sale.GrandTotal, result.Payments[0].Amount)
		require.Equal(t, 20000.0, result.Payments[0].CashReceived)
		require.Equal(t, 20000-result.Sale.GrandTotal, result.Payments[0].ChangeAmount)
	})

	t.Run("manual payment", func(t *testing.T) {
		order := gormdb.Sale{ID: uuid.New(), StoreID: tenant.store.ID, InvoiceNumber: "INV-CASH-RECEIVED", Status: "PENDING", GrandTotal: 11100}
		require.NoError(t, db.Omit("CashierID", "CustomerID").Create(&order).Error)
		created, err := payment.NewService(repos).CreatePayment(ctx, payment.CreatePaymentRequest{
			SaleID: order.ID.String(), PaymentMethod: payment.PaymentMethodCash, Amount: 20000,
		})
		require.NoError(t, err)
		require.Equal(t, 11100.0, created.Amount)
		require.Equal(t, 20000.0, created.CashReceived)
		require.Equal(t, 8900.0, created.ChangeAmount)
		summary, err := payment.NewService(repos).GetPaymentSummary(ctx, order.ID.String())
		require.NoError(t, err)
		require.Equal(t, 11100.0, summary.TotalPaid)
		require.Equal(t, 8900.0, summary.Change)
	})
}
