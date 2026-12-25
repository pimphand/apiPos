package integration

import (
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"

	"apiPos/internal/accounting"
	"apiPos/internal/apperror"
	"apiPos/internal/auth"
	"apiPos/internal/cashier"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/payment"
	"apiPos/internal/permission"
	"apiPos/internal/repository"
	"apiPos/internal/role"
	"apiPos/internal/selforder"
	"apiPos/internal/user"
)

func TestStorePrivilegesAndSelfOrderConfirmation(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set")
	}
	db := newTestDB(t, dsn)
	repos := repository.New(db)
	tenantRole := gormdb.Role{Name: "admin"}
	systemRole := gormdb.Role{Name: "superadmin"}
	require.NoError(t, db.Create(&tenantRole).Error)
	require.NoError(t, db.Create(&systemRole).Error)
	tenant := seedTenant(t, db, tenantRole, "Security", 125)
	ctx := auth.ContextWithClaims(t.Context(), &auth.Claims{
		UserID: tenant.user.ID.String(), RoleName: tenantRole.Name,
		RoleID: tenantRole.ID.String(), StoreID: tenant.store.ID.String(),
	})

	t.Run("store admin cannot grant system privileges", func(t *testing.T) {
		svc := user.NewService(repos, nil)
		_, err := svc.UpdateUserRole(ctx, tenant.user.ID.String(), systemRole.ID.String(), tenant.store.ID.String())
		require.ErrorIs(t, err, apperror.ErrForbidden)
		_, err = svc.UpdateUser(ctx, tenant.user.ID.String(), "", "", systemRole.ID.String(), tenant.store.ID.String(), true)
		require.ErrorIs(t, err, apperror.ErrForbidden)
		_, err = role.NewService(repos).UpdateRole(ctx, tenantRole.ID.String(), "", "role description")
		require.ErrorIs(t, err, apperror.ErrForbidden)
		_, err = permission.NewService(repos).CreatePermission(ctx, "reports.read", "reports", "read", "")
		require.ErrorIs(t, err, apperror.ErrForbidden)
	})

	t.Run("staff payment errors keep their existing contract", func(t *testing.T) {
		payments := payment.NewService(repos)
		for _, tc := range []struct {
			status  string
			message string
		}{
			{"PAID", "Sale is already paid"},
			{"CANCELLED", "Cannot add payment to cancelled/refunded sale"},
			{"REFUNDED", "Cannot add payment to cancelled/refunded sale"},
			{"PENDING", "Payment amount (130.00) exceeds remaining (125.00)"},
		} {
			t.Run(tc.status, func(t *testing.T) {
				order := gormdb.Sale{StoreID: tenant.store.ID, InvoiceNumber: "INV-CONTRACT-" + tc.status,
					Subtotal: 125, GrandTotal: 125, Status: tc.status}
				require.NoError(t, db.Omit("CashierID", "CustomerID").Create(&order).Error)
				_, err := payments.CreatePayment(ctx, payment.CreatePaymentRequest{
					SaleID: order.ID.String(), PaymentMethod: payment.PaymentMethodCard, Amount: 130,
				})
				require.Error(t, err)
				status := apperror.MapError(err).GRPCStatus()
				require.Equal(t, codes.InvalidArgument, status.Code())
				require.Equal(t, tc.message, status.Message())
			})
		}
	})

	t.Run("customer cannot confirm payment", func(t *testing.T) {
		require.NoError(t, db.AutoMigrate(&gormdb.ChartOfAccount{}, &gormdb.AccountingPeriod{}, &gormdb.JournalEntry{}, &gormdb.JournalLine{}))
		require.NoError(t, accounting.EnsureCOAForStore(t.Context(), db, tenant.store.ID))
		orderToken := uuid.New()
		order := gormdb.Sale{StoreID: tenant.store.ID, InvoiceNumber: "INV-SECURITY-ORDER",
			Subtotal: 125, GrandTotal: 125, Status: "PENDING", OrderSource: "SELF_ORDER", OrderToken: &orderToken}
		require.NoError(t, db.Omit("CashierID", "CustomerID").Create(&order).Error)
		require.NoError(t, db.Create(&gormdb.SaleItem{
			SaleID: order.ID, StoreID: tenant.store.ID, ProductID: tenant.product.ID,
			Quantity: 1, UnitPrice: 125, Subtotal: 125,
		}).Error)
		productSKU := gormdb.ProductSKU{ID: uuid.New(), StoreID: tenant.store.ID, ProductID: tenant.product.ID, SKU: "SKU-SECURITY-ORDER", Stock: 1, IsActive: true}
		require.NoError(t, db.Create(&productSKU).Error)
		require.NoError(t, db.Create(&gormdb.InventoryTransaction{
			ID: uuid.New(), ProductID: tenant.product.ID, ProductSKUID: &productSKU.ID, StoreID: tenant.store.ID,
			Type: "SALE", Quantity: 1, ReferenceType: "SALE", ReferenceID: order.ID,
			BeforeStock: 2, AfterStock: 1, CreatedBy: tenant.user.ID,
		}).Error)
		orders := selforder.NewService(repos)
		_, err := orders.PayPublicOrder(t.Context(), orderToken.String(), payment.PaymentMethodBankTransfer)
		require.Equal(t, codes.FailedPrecondition, apperror.MapError(err).GRPCStatus().Code())
		state, err := orders.GetOrderStatus(t.Context(), orderToken.String())
		require.NoError(t, err)
		require.Equal(t, "PENDING", state.Status)
		require.NoError(t, db.Model(&gormdb.StorePaymentMethod{}).
			Where("store_id = ? AND code = ?", tenant.store.ID, "CASH").Update("enabled", true).Error)
		_, err = orders.RequestCashierPayment(ctx, orderToken.String())
		require.NoError(t, err)
		shift := gormdb.CashierShift{
			UserID: tenant.user.ID, StoreID: tenant.store.ID, Status: cashier.ShiftStatusOpen, OpenedAt: time.Now(),
		}
		require.NoError(t, db.Create(&shift).Error)

		payments := payment.NewService(repos)
		req := payment.CreatePaymentRequest{SaleID: order.ID.String(), PaymentMethod: payment.PaymentMethodCash, Amount: 125}
		_, err = payments.CreatePayment(t.Context(), req)
		require.ErrorIs(t, err, apperror.ErrUnauthorized)
		outsideStoreID := uuid.New()
		require.NoError(t, db.Create(&gormdb.StorePaymentMethod{ID: uuid.New(), StoreID: outsideStoreID, Code: "CASH", Enabled: true}).Error)
		outsideStore := auth.ContextWithClaims(t.Context(), &auth.Claims{RoleName: "cashier", StoreID: outsideStoreID.String()})
		_, err = payments.CreatePayment(outsideStore, req)
		requireDenied(t, err)

		p, err := payments.CreatePayment(ctx, req)
		require.NoError(t, err)
		require.Equal(t, tenant.store.ID, p.StoreID)
		var paidOrder gormdb.Sale
		require.NoError(t, db.First(&paidOrder, "id = ?", order.ID).Error)
		require.Equal(t, tenant.user.ID, paidOrder.CashierID)
		require.NotNil(t, paidOrder.ShiftID)
		require.Equal(t, shift.ID, *paidOrder.ShiftID)
		shiftSummary, err := cashier.NewService(repos).GetShiftSummary(ctx, shift.ID.String())
		require.NoError(t, err)
		require.Equal(t, 125.0, shiftSummary.CashSales)
		closedShift, err := cashier.NewService(repos).CloseShift(ctx, cashier.CloseShiftRequest{
			ShiftID: shift.ID.String(), UserID: tenant.user.ID.String(), StoreID: tenant.store.ID.String(), ActualCash: 125, ClosingCash: 125,
		})
		require.NoError(t, err)
		require.Equal(t, cashier.ShiftStatusClosed, closedShift.Status)
		var tickets []gormdb.KDSTicket
		require.NoError(t, db.Where("sale_id = ? AND store_id = ?", order.ID, tenant.store.ID).Find(&tickets).Error)
		require.Len(t, tickets, 1, "a successful self-order payment creates its KDS ticket")
		_, err = payments.CreatePayment(ctx, req)
		require.Error(t, err)
		status := apperror.MapError(err).GRPCStatus()
		require.Equal(t, codes.InvalidArgument, status.Code())
		require.Equal(t, "Sale is already paid", status.Message())
		confirmed, err := orders.PayPublicOrder(t.Context(), orderToken.String(), payment.PaymentMethodCash)
		require.NoError(t, err)
		require.Equal(t, order.ID, confirmed.ID)
		require.Equal(t, "PAID", confirmed.Status)
		state, err = orders.GetOrderStatus(t.Context(), orderToken.String())
		require.NoError(t, err)
		require.Equal(t, "PAID", state.Status)
		records, err := payments.GetPaymentsBySale(ctx, order.ID.String())
		require.NoError(t, err)
		require.Len(t, records, 1)
	})
}
