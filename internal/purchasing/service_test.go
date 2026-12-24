package purchasing

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPurchaseOrderQtyRoundsUpToWholePurchaseUnits(t *testing.T) {
	tests := []struct {
		stockQty int32
		factor   int32
		want     int32
	}{
		{stockQty: 48, factor: 12, want: 4},
		{stockQty: 13, factor: 12, want: 2},
		{stockQty: 12, factor: 12, want: 1},
	}
	for _, tt := range tests {
		got, err := purchaseOrderQty(tt.stockQty, tt.factor)
		require.NoError(t, err)
		assert.Equal(t, tt.want, got)
	}
}

func TestPurchaseOrderQtyRejectsInvalidAndAcceptsMaximumQuantity(t *testing.T) {
	for _, input := range [][2]int32{{0, 1}, {1, 0}, {-1, 1}} {
		_, err := purchaseOrderQty(input[0], input[1])
		require.Error(t, err)
	}
	_, err := purchaseOrderQty(math.MaxInt32, 1)
	require.NoError(t, err)
}

func TestMoneyRejectsNonFiniteValuesAndRoundsToCents(t *testing.T) {
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		_, err := money(value)
		require.Error(t, err)
	}
	value, err := money(12.345)
	require.NoError(t, err)
	assert.Equal(t, "12.35", value.StringFixed(2))
}
