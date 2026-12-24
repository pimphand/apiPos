package expense

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func TestRecordRejectsNonPositiveAmountBeforeDatabase(t *testing.T) {
	service := &Service{}
	_, err := service.Record(context.Background(), RecordParams{StoreID: uuid.New(), Amount: decimal.Zero, Description: "electricity"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "greater than zero")
}

func TestRecordRequiresDescriptionBeforeDatabase(t *testing.T) {
	service := &Service{}
	_, err := service.Record(context.Background(), RecordParams{StoreID: uuid.New(), Amount: decimal.NewFromInt(10)})
	require.Error(t, err)
	require.Contains(t, err.Error(), "description is required")
}

func TestRecordRejectsUnsafeProofURLBeforeDatabase(t *testing.T) {
	service := &Service{}
	_, err := service.Record(context.Background(), RecordParams{
		StoreID: uuid.New(),
		Amount:  decimal.NewFromInt(10), Description: "electricity", ProofURL: "javascript:alert(1)",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "HTTP or HTTPS")
}
