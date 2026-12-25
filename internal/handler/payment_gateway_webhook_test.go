package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"apiPos/internal/apperror"
	"apiPos/internal/payment/gateway"
	"github.com/stretchr/testify/require"
)

type notificationServiceStub struct {
	result *gateway.NotificationResult
	err    error
	body   []byte
}

func (s *notificationServiceStub) HandleNotification(_ context.Context, body []byte) (*gateway.NotificationResult, error) {
	s.body = append([]byte(nil), body...)
	return s.result, s.err
}

func TestAcceptedNotificationReturnsHTTP200(t *testing.T) {
	body := []byte(`{"order_id":"POS-test","transaction_status":"settlement"}`)
	service := &notificationServiceStub{result: &gateway.NotificationResult{}}
	handler := NewPaymentGatewayWebhookHandler(service, nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/payment-gateways/midtrans/notifications", strings.NewReader(string(body))))

	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"status":"ok"}`, response.Body.String())
	require.Equal(t, body, service.body)
}

func TestMidtransConnectivityProbeIsAcknowledged(t *testing.T) {
	handler := NewPaymentGatewayWebhookHandler(nil, nil)
	request := httptest.NewRequest(http.MethodPost, "/api/v1/payment-gateways/midtrans/notifications",
		strings.NewReader(`{"order_id":"payment_notif_test_G421715606_test"}`))
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	require.Equal(t, http.StatusOK, response.Code)
}

func TestNotificationHTTPStatusKeepsProviderFailuresRetryable(t *testing.T) {
	require.Equal(t, http.StatusInternalServerError, notificationHTTPStatus(apperror.Wrap(apperror.ErrInternal, "provider lookup failed", errors.New("connection reset"))))
	require.Equal(t, http.StatusForbidden, notificationHTTPStatus(apperror.Wrap(apperror.ErrForbidden, "invalid signature", nil)))
	require.Equal(t, http.StatusNotFound, notificationHTTPStatus(apperror.Wrap(apperror.ErrNotFound, "attempt missing", nil)))
	require.Equal(t, http.StatusBadRequest, notificationHTTPStatus(apperror.Wrap(apperror.ErrInvalidRequest, "malformed payload", nil)))
	require.Equal(t, http.StatusInternalServerError, notificationHTTPStatus(errors.New("unexpected failure")))
}

func TestNotificationOrderIDIsBoundedAndDoesNotReturnPayload(t *testing.T) {
	require.Equal(t, "POS-123", notificationOrderID([]byte(`{"order_id":"POS-123","signature_key":"must-not-be-logged"}`)))
	require.Empty(t, notificationOrderID([]byte(`{"order_id":"`+strings.Repeat("x", 101)+`"}`)))
	require.Empty(t, notificationOrderID([]byte(`not-json`)))
}
