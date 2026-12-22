package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMidtransConnectivityProbeIsAcknowledged(t *testing.T) {
	handler := NewPaymentGatewayWebhookHandler(nil, nil)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/payment-gateways/midtrans/notifications",
		strings.NewReader(`{"order_id":"payment_notif_test_G421715606_test"}`))
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	require.Equal(t, http.StatusOK, response.Code)
}
