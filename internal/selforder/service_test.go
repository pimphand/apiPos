package selforder

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"google.golang.org/grpc/codes"

	"apiPos/internal/apperror"
)

func TestValidatePaymentMethod(t *testing.T) {
	t.Run("empty rejected", func(t *testing.T) {
		err := ValidatePaymentMethod("")
		assert.Error(t, err)
	})

	t.Run("unknown rejected", func(t *testing.T) {
		for _, method := range []string{"OTHER", "EWALLET"} {
			err := ValidatePaymentMethod(method)
			assert.Error(t, err)
			assert.Equal(t, codes.InvalidArgument, apperror.MapError(err).GRPCStatus().Code())
		}
	})

	t.Run("supported methods accepted", func(t *testing.T) {
		for _, m := range []string{"CASH", "CARD", "BANK_TRANSFER", "QRIS"} {
			assert.NoError(t, ValidatePaymentMethod(m), "method %s must be accepted", m)
		}
	})
}

func TestComputeOrderTotals(t *testing.T) {
	t.Run("11 percent tax", func(t *testing.T) {
		tax, grand := computeOrderTotals(65000, 11)
		assert.Equal(t, 7150.0, tax)
		assert.Equal(t, 72150.0, grand)
	})

	t.Run("zero tax", func(t *testing.T) {
		tax, grand := computeOrderTotals(10000, 0)
		assert.Equal(t, 0.0, tax)
		assert.Equal(t, 10000.0, grand)
	})

	t.Run("negative tax clamped", func(t *testing.T) {
		tax, grand := computeOrderTotals(10000, -5)
		assert.Equal(t, 0.0, tax)
		assert.Equal(t, 10000.0, grand)
	})
}

func TestGenerateInvoiceNumber(t *testing.T) {
	a := generateInvoiceNumber()
	b := generateInvoiceNumber()
	assert.NotEmpty(t, a)
	assert.NotEqual(t, a, b)
	assert.Contains(t, a, "INV-")
}

func TestPaymentTimeoutConstant(t *testing.T) {
	assert.Equal(t, 5*time.Minute, SelfOrderCashierPaymentTimeout)
}

func TestPaymentExpiredAt(t *testing.T) {
	createdAt := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	deadline := createdAt.Add(SelfOrderCashierPaymentTimeout)

	assert.False(t, PaymentExpiredAt(createdAt, deadline.Add(-time.Nanosecond)))
	assert.True(t, PaymentExpiredAt(createdAt, deadline))
	assert.True(t, PaymentExpiredAt(createdAt, deadline.Add(time.Nanosecond)))
}
