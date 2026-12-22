package gateway

import (
	"context"
	"reflect"
	"sync"
	"testing"

	gormdb "apiPos/internal/database/gorm"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm/schema"
)

func TestNewPaymentAttemptLeavesProviderTransactionIDNull(t *testing.T) {
	model, err := schema.Parse(&gormdb.PaymentAttempt{}, &sync.Map{}, schema.NamingStrategy{})
	require.NoError(t, err)

	field := model.LookUpField("ProviderTransactionID")
	require.NotNil(t, field)
	value, zero := field.ValueOf(context.Background(), reflect.ValueOf(&gormdb.PaymentAttempt{}))

	require.True(t, zero)
	require.Nil(t, value, "unset provider_transaction_id must be SQL NULL for the partial unique index")
}

func TestNullableTransactionIDUsesNullForEmptyProviderValue(t *testing.T) {
	require.Nil(t, nullableTransactionID(""))
	require.Equal(t, "midtrans-transaction-1", nullableTransactionID("midtrans-transaction-1"))
}
