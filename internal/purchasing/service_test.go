package purchasing

import (
	"context"
	"math"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCreateSupplierRejectsInvalidEmailBeforePersistence(t *testing.T) {
	svc := NewService(nil, nil)
	_, err := svc.CreateSupplier(context.Background(), uuid.New(), SupplierInput{Code: "S-1", Name: "Supplier", Email: "bukan-email"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "valid email address")
}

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

func TestValidPurchaseConversion(t *testing.T) {
	tests := []struct {
		name   string
		unit   string
		base   string
		factor int32
		valid  bool
	}{
		{name: "same base unit", unit: "gram", base: "g", factor: 1, valid: true},
		{name: "kilograms to grams", unit: "kg", base: "g", factor: 1000, valid: true},
		{name: "liters to milliliters", unit: "liter", base: "ml", factor: 1000, valid: true},
		{name: "dozen to pieces", unit: "dozen", base: "pcs", factor: 12, valid: true},
		{name: "explicit quantity unit", unit: "12 pcs", base: "pcs", factor: 12, valid: true},
		{name: "wrong explicit quantity unit", unit: "12 pcs", base: "pcs", factor: 10, valid: false},
		{name: "custom package factor", unit: "bag", base: "g", factor: 500, valid: true},
		{name: "custom package with explicit count", unit: "box of 12 pcs", base: "pcs", factor: 12, valid: true},
		{name: "custom package with mismatched explicit count", unit: "box of 12 pcs", base: "pcs", factor: 100, valid: false},
		{name: "wrong standard factor", unit: "kg", base: "g", factor: 100, valid: false},
		{name: "mass to volume", unit: "g", base: "ml", factor: 1, valid: false},
		{name: "unsupported fractional factor", unit: "mg", base: "g", factor: 1, valid: false},
		{name: "zero custom factor", unit: "bag", base: "g", factor: 0, valid: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.valid, validPurchaseConversion(tt.unit, tt.base, tt.factor))
		})
	}
}
