package handler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"google.golang.org/grpc/codes"

	"apiPos/internal/apperror"
	"apiPos/internal/payment/gateway"
)

type PaymentGatewayWebhookHandler struct {
	service paymentGatewayNotificationService
	logs    *ActivityLogger
}

type paymentGatewayNotificationService interface {
	HandleNotification(context.Context, []byte) (*gateway.NotificationResult, error)
}

func NewPaymentGatewayWebhookHandler(service paymentGatewayNotificationService, logs *ActivityLogger) *PaymentGatewayWebhookHandler {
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
		slog.Info("midtrans connectivity probe accepted")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
		return
	}
	result, err := h.service.HandleNotification(r.Context(), body)
	if err != nil {
		status := notificationHTTPStatus(err)
		slog.Warn("midtrans notification rejected", "http_status", status, "request_id", r.Header.Get("X-Request-ID"), "order_id", notificationOrderID(body), "error", err)
		http.Error(w, "notification rejected", status)
		return
	}
	if result.Transitioned {
		if h.logs != nil {
			h.logs.LogWithUser(r.Context(), "", result.Attempt.StoreID.String(), "", "UPDATE", "payment_attempts", result.Attempt.ID.String(),
				`{"provider":"MIDTRANS","status":"`+result.Attempt.Status+`"}`)
		}
	}
	if result.Attempt != nil {
		slog.Info("midtrans notification accepted", "order_id", notificationOrderID(body), "transitioned", result.Transitioned, "attempt_status", result.Attempt.Status, "provider_status", result.Attempt.ProviderStatus)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func notificationOrderID(body []byte) string {
	var notification struct {
		OrderID string `json:"order_id"`
	}
	if json.Unmarshal(body, &notification) != nil || len(notification.OrderID) > 100 {
		return ""
	}
	return notification.OrderID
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
		case codes.PermissionDenied:
			return http.StatusForbidden
		case codes.Internal:
			return http.StatusInternalServerError
		default:
			return http.StatusBadRequest
		}
	}
	return http.StatusInternalServerError
}
