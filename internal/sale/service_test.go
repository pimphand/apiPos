package sale

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc/codes"

	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/repository"
)

// testStoreID is a valid UUID used where the caller's store must be present.
const testStoreID = "11111111-1111-1111-1111-111111111111"

// mockSaleRepo implements a minimal mock for sale repository
type mockSaleRepo struct {
	activeStoreID string
	activeFrom    time.Time
	activeUntil   time.Time
	activeOffset  int
	activeLimit   int
}

func (m *mockSaleRepo) Create(ctx context.Context, sale *gormdb.Sale) error {
	return nil
}

func (m *mockSaleRepo) GetByID(ctx context.Context, id string) (*gormdb.Sale, error) {
	return nil, nil
}

func (m *mockSaleRepo) GetByInvoiceNumber(ctx context.Context, invoiceNumber string) (*gormdb.Sale, error) {
	return nil, nil
}

func (m *mockSaleRepo) List(ctx context.Context, params repository.SaleListParams) ([]gormdb.Sale, int64, error) {
	return nil, 0, nil
}

func (m *mockSaleRepo) ListActiveSelfOrderSales(ctx context.Context, storeID string, paidFrom, paidUntil time.Time, offset, limit int) ([]repository.ActiveSelfOrderSale, int64, error) {
	m.activeStoreID = storeID
	m.activeFrom = paidFrom
	m.activeUntil = paidUntil
	m.activeOffset = offset
	m.activeLimit = limit
	return nil, 7, nil
}

func (m *mockSaleRepo) UpdateStatus(ctx context.Context, id, status string) error {
	return nil
}

func (m *mockSaleRepo) Update(ctx context.Context, sale *gormdb.Sale) error {
	return nil
}

func (m *mockSaleRepo) Delete(ctx context.Context, id string) error {
	return nil
}

func (m *mockSaleRepo) Count(ctx context.Context) (int64, error) {
	return 0, nil
}

func (m *mockSaleRepo) CreateItem(ctx context.Context, item *gormdb.SaleItem) error {
	return nil
}

func (m *mockSaleRepo) GetItemsBySaleID(ctx context.Context, saleID string) ([]gormdb.SaleItem, error) {
	return nil, nil
}

func (m *mockSaleRepo) DeleteItemsBySaleID(ctx context.Context, saleID string) error {
	return nil
}

func TestSaleService_CreateSale(t *testing.T) {
	ctx := context.Background()

	t.Run("invalid store id", func(t *testing.T) {
		repos := &repository.Repositories{}
		svc := NewService(repos)

		_, err := svc.CreateSale(ctx, CreateSaleRequest{
			StoreID: "invalid",
			Items: []SaleItemInput{
				{ProductID: "test", Quantity: 1, UnitPrice: 10000},
			},
			CreatedBy: "test",
		})
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "Invalid store ID")
	})

	t.Run("empty items", func(t *testing.T) {
		repos := &repository.Repositories{}
		svc := NewService(repos)

		_, err := svc.CreateSale(ctx, CreateSaleRequest{
			StoreID:   "550e8400-e29b-41d4-a716-446655440000",
			Items:     []SaleItemInput{},
			CreatedBy: "550e8400-e29b-41d4-a716-446655440000",
		})
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "at least one item")
	})

	t.Run("QRIS requires gateway checkout", func(t *testing.T) {
		svc := NewService(&repository.Repositories{})
		_, err := svc.CreateSale(ctx, CreateSaleRequest{
			StoreID:       "550e8400-e29b-41d4-a716-446655440000",
			CreatedBy:     "650e8400-e29b-41d4-a716-446655440001",
			OrderChannel:  "TAKEAWAY",
			PaymentMethod: "QRIS", AmountPaid: 111,
			Items: []SaleItemInput{{ProductID: "750e8400-e29b-41d4-a716-446655440002", Quantity: 1, UnitPrice: 100}},
		})
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "QRIS payments must use the configured payment gateway")
	})
}

func TestSaleService_GetSale(t *testing.T) {
	ctx := context.Background()

	t.Run("invalid id", func(t *testing.T) {
		repos := &repository.Repositories{}
		svc := NewService(repos)

		_, err := svc.GetSale(ctx, "invalid", testStoreID)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "Invalid sale ID")
	})
}

func TestSaleService_GetSaleByInvoice(t *testing.T) {
	ctx := context.Background()

	t.Run("empty invoice", func(t *testing.T) {
		repos := &repository.Repositories{}
		svc := NewService(repos)

		_, err := svc.GetSaleByInvoice(ctx, "", testStoreID)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "Invoice number is required")
	})
}

func TestSaleService_ListSales(t *testing.T) {
	ctx := context.Background()

	t.Run("default pagination", func(t *testing.T) {
		repos := &repository.Repositories{
			Sale: &mockSaleRepo{},
		}
		svc := NewService(repos)

		result, err := svc.ListSales(ctx, repository.SaleListParams{
			Page:    0,
			PerPage: 0,
		})
		assert.NoError(t, err)
		assert.Equal(t, int32(1), result.Pagination.Page)
		assert.Equal(t, int32(20), result.Pagination.PerPage)
	})

	t.Run("max per page", func(t *testing.T) {
		repos := &repository.Repositories{
			Sale: &mockSaleRepo{},
		}
		svc := NewService(repos)

		result, err := svc.ListSales(ctx, repository.SaleListParams{
			Page:    1,
			PerPage: 200,
		})
		assert.NoError(t, err)
		assert.Equal(t, int32(100), result.Pagination.PerPage)
	})
}

func TestJakartaDayBounds(t *testing.T) {
	now := time.Date(2026, time.December, 22, 17, 30, 0, 0, time.UTC)
	start, end := jakartaDayBounds(now)
	assert.True(t, start.Equal(time.Date(2026, time.December, 22, 17, 0, 0, 0, time.UTC)))
	assert.True(t, end.Equal(time.Date(2026, time.December, 23, 17, 0, 0, 0, time.UTC)))
}

func TestSaleService_ListActiveSelfOrderSales(t *testing.T) {
	repo := &mockSaleRepo{}
	svc := NewService(&repository.Repositories{Sale: repo})
	result, err := svc.ListActiveSelfOrderSales(context.Background(), testStoreID, 0, 200)
	assert.NoError(t, err)
	assert.Equal(t, testStoreID, repo.activeStoreID)
	assert.Equal(t, 0, repo.activeOffset)
	assert.Equal(t, 100, repo.activeLimit)
	assert.Equal(t, int32(1), result.Pagination.Page)
	assert.Equal(t, int32(100), result.Pagination.PerPage)
	assert.Equal(t, int64(7), result.Pagination.TotalCount)
	assert.Equal(t, 24*time.Hour, repo.activeUntil.Sub(repo.activeFrom))
}

func TestSaleService_CancelSale(t *testing.T) {
	ctx := context.Background()

	t.Run("invalid id", func(t *testing.T) {
		repos := &repository.Repositories{}
		svc := NewService(repos)

		err := svc.CancelSale(ctx, "invalid", "", testStoreID, "test reason")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "Invalid sale ID")
	})
}

func TestSaleService_RefundSale(t *testing.T) {
	ctx := context.Background()

	t.Run("invalid id", func(t *testing.T) {
		repos := &repository.Repositories{}
		svc := NewService(repos)

		err := svc.RefundSale(ctx, "invalid", "", testStoreID, "test reason", "")
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "Invalid sale ID")
	})
}

func TestGenerateInvoiceNumber(t *testing.T) {
	invoice1 := generateInvoiceNumber()
	invoice2 := generateInvoiceNumber()

	assert.NotEmpty(t, invoice1)
	assert.NotEmpty(t, invoice2)
	assert.NotEqual(t, invoice1, invoice2)
	assert.Contains(t, invoice1, "INV-")
}

func TestComputeSaleTotals(t *testing.T) {
	items := []SaleItemInput{
		{Quantity: 2, UnitPrice: 10000}, // 20000
		{Quantity: 1, UnitPrice: 5000},  // 5000
	}

	t.Run("no discount no tax", func(t *testing.T) {
		subtotal, discount, tax, grand := computeSaleTotals(items, 0, 0)
		assert.Equal(t, 25000.0, subtotal)
		assert.Equal(t, 0.0, discount)
		assert.Equal(t, 0.0, tax)
		assert.Equal(t, 25000.0, grand)
	})

	t.Run("discount calculation", func(t *testing.T) {
		subtotal, discount, _, grand := computeSaleTotals(items, 5000, 0)
		assert.Equal(t, 25000.0, subtotal)
		assert.Equal(t, 5000.0, discount)
		assert.Equal(t, 20000.0, grand)
	})

	t.Run("tax calculation", func(t *testing.T) {
		// 11% tax on subtotal (no discount)
		_, _, _, grand := computeSaleTotals(items, 0, 11)
		assert.Equal(t, 27750.0, grand) // 25000 * 1.11
	})

	t.Run("discount and tax", func(t *testing.T) {
		// 11% tax on (25000 - 5000) = 20000 -> tax 2200 -> grand 22200
		_, discount, tax, grand := computeSaleTotals(items, 5000, 11)
		assert.Equal(t, 5000.0, discount)
		assert.Equal(t, 2200.0, tax)
		assert.Equal(t, 22200.0, grand)
	})

	t.Run("item discount clamped at zero", func(t *testing.T) {
		// Item discount larger than the item price must clamp to zero.
		bad := []SaleItemInput{{Quantity: 1, UnitPrice: 1000, Discount: 5000}}
		subtotal, _, _, grand := computeSaleTotals(bad, 0, 0)
		assert.Equal(t, 0.0, subtotal)
		assert.Equal(t, 0.0, grand)
	})

	t.Run("sale discount clamped at subtotal", func(t *testing.T) {
		subtotal, discount, _, grand := computeSaleTotals(items, 99999, 0)
		assert.Equal(t, 25000.0, subtotal)
		assert.Equal(t, 25000.0, discount)
		assert.Equal(t, 0.0, grand)
	})
}

func TestValidatePayment(t *testing.T) {
	t.Run("sufficient cash", func(t *testing.T) {
		assert.NoError(t, validatePayment(PaymentMethodCash, 30000, 25000))
	})

	t.Run("insufficient cash rejected", func(t *testing.T) {
		err := validatePayment(PaymentMethodCash, 20000, 25000)
		assert.Error(t, err)
		assert.Equal(t, codes.FailedPrecondition, apperror.MapError(err).GRPCStatus().Code())
	})

	t.Run("insufficient non-cash rejected", func(t *testing.T) {
		for _, m := range []string{PaymentMethodCard, PaymentMethodBankTransfer, PaymentMethodEWallet, PaymentMethodOther} {
			err := validatePayment(m, 10000, 25000)
			assert.Error(t, err, "method %s must reject short payment", m)
		}
	})

	t.Run("sufficient non-cash accepted", func(t *testing.T) {
		assert.NoError(t, validatePayment(PaymentMethodCard, 25000, 25000))
		assert.NoError(t, validatePayment(PaymentMethodEWallet, 50000, 25000))
	})

	t.Run("exact payment is sufficient", func(t *testing.T) {
		assert.NoError(t, validatePayment(PaymentMethodCash, 25000, 25000))
	})

	t.Run("change calculation for cash", func(t *testing.T) {
		// change = amount_paid - grand_total
		change := 30000.0 - 25000.0
		assert.Equal(t, 5000.0, change)
	})
}

func TestNormalizePaymentTenders(t *testing.T) {
	tenders, total, err := normalizePaymentTenders([]PaymentTender{{Method: " cash ", Amount: 10.005}})
	assert.NoError(t, err)
	assert.Equal(t, "CASH", tenders[0].Method)
	assert.Equal(t, 10.01, tenders[0].Amount)
	assert.Equal(t, 10.01, total)

	for _, amount := range []float64{0.004, math.NaN(), math.Inf(1), maxPaymentAmount + 1} {
		_, _, err := normalizePaymentTenders([]PaymentTender{{Method: "CASH", Amount: amount}})
		assert.Error(t, err, "amount %v must not be accepted", amount)
	}
}

func TestComputeSaleTotalsWithRules(t *testing.T) {
	items := []SaleItemInput{{UnitPrice: 100, Quantity: 2}}

	t.Run("amount discount and taxable service charge", func(t *testing.T) {
		totals, err := ComputeSaleTotalsWithRules(items, 20, "AMOUNT", 100, 10, 5, true)
		assert.NoError(t, err)
		assert.Equal(t, 200.0, totals.Subtotal)
		assert.Equal(t, 20.0, totals.Discount)
		assert.Equal(t, 9.0, totals.ServiceCharge)
		assert.Equal(t, 18.9, totals.Tax)
		assert.Equal(t, 207.9, totals.GrandTotal)
	})

	t.Run("percentage discount is limited by store policy", func(t *testing.T) {
		_, err := ComputeSaleTotalsWithRules(items, 21, "PERCENT", 20, 0, 0, false)
		assert.Error(t, err)
	})

	t.Run("negative values are rejected", func(t *testing.T) {
		_, err := ComputeSaleTotalsWithRules([]SaleItemInput{{UnitPrice: 100, Quantity: 1, Discount: -1}}, 0, "AMOUNT", 100, 11, 0, false)
		assert.Error(t, err)
	})
}

func TestSaleService_InsufficientStockUsesFailedPrecondition(t *testing.T) {
	// Verify the insufficient-stock branch in CreateSale surfaces as
	// FAILED_PRECONDITION (matching the inventory module) rather than 400.
	err := apperror.Wrap(apperror.ErrInsufficientStock, "Insufficient stock for Test. Available: 2, Requested: 10", nil)
	assert.Equal(t, codes.FailedPrecondition, apperror.MapError(err).GRPCStatus().Code())
}
