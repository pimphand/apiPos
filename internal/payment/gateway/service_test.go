package gateway

import (
	"testing"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"

	"github.com/stretchr/testify/require"

	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
)

func TestCheckoutAmountRequiresPendingWholeRupiah(t *testing.T) {
	tests := []struct {
		name   string
		sale   gormdb.Sale
		amount float64
		code   codes.Code
	}{
		{name: "pending sale", sale: gormdb.Sale{Status: "PENDING", GrandTotal: 1000}, amount: 1000},
		{name: "completed sale", sale: gormdb.Sale{Status: "PAID", GrandTotal: 1000}, code: codes.FailedPrecondition},
		{name: "fractional rupiah", sale: gormdb.Sale{Status: "PENDING", GrandTotal: 1000.5}, code: codes.InvalidArgument},
		{name: "zero total", sale: gormdb.Sale{Status: "PENDING", GrandTotal: 0}, code: codes.InvalidArgument},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			amount, err := checkoutAmount(&tt.sale)
			if tt.code == 0 {
				require.NoError(t, err)
				require.Equal(t, tt.amount, amount.InexactFloat64())
				return
			}
			require.Error(t, err)
			var appErr *apperror.AppError
			require.ErrorAs(t, err, &appErr)
			require.Equal(t, tt.code, appErr.Code)
		})
	}
}

func TestTerminalPaymentAttemptsDoNotAcceptDelayedProviderUpdates(t *testing.T) {
	for _, status := range []string{"PAID", "FAILED", "EXPIRED", "CANCELLED", "REFUNDED"} {
		t.Run(status, func(t *testing.T) {
			require.False(t, canReconcileAttempt(status))
		})
	}
	require.True(t, canReconcileAttempt("CREATING"))
	require.True(t, canReconcileAttempt("PENDING"))
}

func TestGatewayPaymentMethodGroupsQRISWithEWallet(t *testing.T) {
	require.Equal(t, "QRIS", paymentMethod("qris"))
	require.Equal(t, "EWALLET", paymentMethod("gopay"))
}

func TestCallbackURLUsesPublicReferenceOnly(t *testing.T) {
	service := &Service{publicAppURL: "https://pos.example.com"}
	attemptID := uuid.New()
	orderToken := uuid.New()
	attempt := &gormdb.PaymentAttempt{ID: attemptID}
	sale := &gormdb.Sale{OrderToken: &orderToken}

	require.Equal(t, "https://pos.example.com/pos/?attempt_id="+attemptID.String(), service.callbackURL("success", attempt, sale, false))
	require.Equal(t, "https://pos.example.com/payment/return/failure?order_token="+orderToken.String(), service.callbackURL("failure", attempt, sale, true))
	require.Equal(t, "https://pos.example.com/payment/return/failure?attempt_id="+attemptID.String(), service.callbackURL("failure", attempt, sale, false))
	service.publicAppURL = ""
	require.Empty(t, service.callbackURL("success", attempt, sale, false))
}
