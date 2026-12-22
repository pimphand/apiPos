package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"google.golang.org/grpc/codes"

	"apiPos/internal/apperror"
	"apiPos/internal/payment/gateway"
)

type PaymentGatewayWebhookHandler struct {
	service *gateway.Service
	logs    *ActivityLogger
}

func NewPaymentGatewayWebhookHandler(service *gateway.Service, logs *ActivityLogger) *PaymentGatewayWebhookHandler {
	return &PaymentGatewayWebhookHandler{service: service, logs: logs}
}

func (h *PaymentGatewayWebhookHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "invalid notification", http.StatusBadRequest)
		return
	}
	if isMidtransConnectivityProbe(body) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
		return
	}
	result, err := h.service.HandleNotification(r.Context(), body)
	if err != nil {
		http.Error(w, "notification rejected", notificationHTTPStatus(err))
		return
	}
	if result.Transitioned {
		h.logs.LogWithUser(r.Context(), "", result.Attempt.StoreID.String(), "", "UPDATE", "payment_attempts", result.Attempt.ID.String(),
			`{"provider":"MIDTRANS","status":"`+result.Attempt.Status+`"}`)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

// Midtrans' dashboard probe uses a synthetic order ID. Acknowledge it without
// treating it as a payment because no local payment attempt can match it.
func isMidtransConnectivityProbe(body []byte) bool {
	var notification struct {
		OrderID string `json:"order_id"`
	}
	return json.Unmarshal(body, &notification) == nil && strings.HasPrefix(notification.OrderID, "payment_notif_test_")
}

func notificationHTTPStatus(err error) int {
	var appErr *apperror.AppError
	if errors.As(err, &appErr) {
		switch appErr.Code {
		case codes.NotFound:
			return http.StatusNotFound
		case codes.Unauthenticated:
			return http.StatusUnauthorized
		case codes.Internal:
			return http.StatusInternalServerError
		default:
			return http.StatusBadRequest
		}
	}
	return http.StatusInternalServerError
}
