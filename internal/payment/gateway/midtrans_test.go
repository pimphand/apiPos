package gateway

import (
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	gormdb "apiPos/internal/database/gorm"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestMidtransCheckoutSendsPerTransactionRedirectURLs(t *testing.T) {
	var received map[string]any
	provider := NewMidtrans(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(body, &received))
		return &http.Response{
			StatusCode: http.StatusCreated,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"token":"snap-token","redirect_url":"https://midtrans.example/checkout"}`)),
			Request:    req,
		}, nil
	})})
	_, err := provider.CreateCheckout(t.Context(), Credentials{ServerKey: "server-key"}, EnvironmentSandbox, CheckoutInput{
		OrderID: "POS-123", Amount: 12500, Currency: "IDR",
		FinishURL:       "https://pos.example.com/payment/return/success?attempt_id=123",
		ErrorURL:        "https://pos.example.com/payment/return/failure?attempt_id=123",
		EnabledPayments: []string{"other_qris"},
	})
	require.NoError(t, err)
	require.Equal(t, map[string]any{
		"finish": "https://pos.example.com/payment/return/success?attempt_id=123",
		"error":  "https://pos.example.com/payment/return/failure?attempt_id=123",
	}, received["callbacks"])
	require.Equal(t, []any{"other_qris"}, received["enabled_payments"])
}

func TestMidtransRefundUsesStableKeyAndAmount(t *testing.T) {
	var received map[string]any
	var endpoint string
	provider := NewMidtrans(&http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		endpoint = req.URL.String()
		body, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(body, &received))
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"status_code":"200","refund_key":"refund-123"}`)), Request: req}, nil
	})})
	refundID, err := provider.Refund(t.Context(), Credentials{ServerKey: "secret"}, EnvironmentSandbox, RefundInput{
		OrderID: "order-123", RefundKey: "refund-123", Amount: 25000, Reason: "customer request",
	})
	require.NoError(t, err)
	require.Equal(t, "refund-123", refundID)
	require.Contains(t, endpoint, "/v2/order-123/refund")
	require.Equal(t, map[string]any{"refund_key": "refund-123", "amount": float64(25000), "reason": "customer request"}, received)
}

func TestMidtransStatusCarriesBankConfirmedRefundKeys(t *testing.T) {
	status := (midtransStatus{Refunds: []midtransRefund{{
		RefundKey: "refund-123", BankConfirmedAt: "2026-12-24 10:30:00",
	}}}).providerStatus()
	require.Equal(t, []ProviderRefund{{RefundKey: "refund-123", BankConfirmedAt: "2026-12-24 10:30:00"}}, status.Refunds)
}

func TestMidtransNotificationUsesSignatureSecretKey(t *testing.T) {
	credentials := Credentials{ServerKey: "current-server-key", SignatureSecretKey: "current-signature-secret"}
	input := "POS-sample2009990.00" + credentials.SignatureSecretKey
	hash := sha512.Sum512([]byte(input))
	body, err := json.Marshal(map[string]any{
		"transaction_type": "on-us", "transaction_status": "settlement", "transaction_id": "sample-tx",
		"status_code": "200", "signature_key": hex.EncodeToString(hash[:]), "payment_type": "qris",
		"order_id": "POS-sample", "merchant_id": "G123456789", "gross_amount": "9990.00",
		"fraud_status": "accept", "currency": "IDR", "customer_details": map[string]any{},
	})
	require.NoError(t, err)

	status, err := NewMidtrans(nil).VerifyNotification(credentials, body)
	require.NoError(t, err)
	require.Equal(t, "POS-sample", status.OrderID)
	require.Equal(t, "G123456789", status.MerchantID)
	require.Equal(t, "settlement", status.Status)
	require.Equal(t, "qris", status.PaymentType)

	credentials.SignatureSecretKey = "rotated-signature-secret"
	_, err = NewMidtrans(nil).VerifyNotification(credentials, body)
	require.Error(t, err)
}

func TestMidtransNotificationFallsBackToServerKeyForLegacyCredentials(t *testing.T) {
	credentials := Credentials{ServerKey: "legacy-server-key"}
	hash := sha512.Sum512([]byte("POS-sample2009990.00" + credentials.ServerKey))
	body, err := json.Marshal(map[string]any{
		"transaction_type": "on-us", "transaction_status": "settlement", "transaction_id": "sample-tx",
		"status_code": "200", "signature_key": hex.EncodeToString(hash[:]), "payment_type": "qris",
		"order_id": "POS-sample", "merchant_id": "G123456789", "gross_amount": "9990.00",
		"fraud_status": "accept", "currency": "IDR", "customer_details": map[string]any{},
	})
	require.NoError(t, err)

	status, err := NewMidtrans(nil).VerifyNotification(credentials, body)
	require.NoError(t, err)
	require.Equal(t, "POS-sample", status.OrderID)
}

func TestMidtransOffUsQrisPendingNotificationStaysPending(t *testing.T) {
	credentials := Credentials{ServerKey: "current-server-key", SignatureSecretKey: "current-signature-secret"}
	hash := sha512.Sum512([]byte("POS-pending20121090.00" + credentials.SignatureSecretKey))
	body, err := json.Marshal(map[string]any{
		"transaction_type": "off-us", "transaction_status": "pending", "transaction_id": "sample-pending-tx",
		"status_code": "201", "signature_key": hex.EncodeToString(hash[:]), "payment_type": "qris",
		"order_id": "POS-pending", "merchant_id": "G123456789", "gross_amount": "21090.00",
		"fraud_status": "accept", "currency": "IDR", "customer_details": map[string]any{},
	})
	require.NoError(t, err)

	status, err := NewMidtrans(nil).VerifyNotification(credentials, body)
	require.NoError(t, err)
	next, err := normalizeStatus(status)
	require.NoError(t, err)
	require.Equal(t, "PENDING", next)
}

func TestExpectedAmountAndMerchantMustMatch(t *testing.T) {
	attempt := &gormdb.PaymentAttempt{ExpectedAmount: 110000, Currency: "IDR"}
	credentials := Credentials{MerchantID: "G123456789"}
	status := &ProviderStatus{MerchantID: "G123456789", Amount: "110000.00", Currency: "IDR"}
	require.True(t, matchesExpected(attempt, status))
	require.True(t, matchesMerchant(credentials, status))
	status.Amount = "110001.00"
	require.False(t, matchesExpected(attempt, status))
	status.Amount = "110000.00"
	status.MerchantID = "G999999999"
	require.False(t, matchesMerchant(credentials, status))
}

func TestMidtransExpiryRoundsUpToProviderMinimum(t *testing.T) {
	start := time.Date(2026, 12, 22, 3, 0, 0, 0, time.UTC)
	expiry, err := midtransExpiry(start, start.Add(9*time.Minute+59*time.Second))
	require.NoError(t, err)
	require.Equal(t, 10, expiry["duration"])
	require.Equal(t, "minutes", expiry["unit"])
	require.Equal(t, "2026-12-22 10:00:00 +0700", expiry["start_time"])

	expiry, err = midtransExpiry(start, start.Add(4*time.Minute+59*time.Second))
	require.NoError(t, err)
	require.Equal(t, 5, expiry["duration"])

	_, err = midtransExpiry(start, start.Add(3*time.Minute+59*time.Second))
	require.Error(t, err)
}

func TestNormalizeMidtransStatuses(t *testing.T) {
	tests := []struct{ providerStatus, fraudStatus, want string }{
		{"settlement", "", "PAID"},
		{"capture", "accept", "PAID"},
		{"capture", "challenge", "PENDING"},
		{"pending", "", "PENDING"},
		{"deny", "", "FAILED"},
		{"expire", "", "EXPIRED"},
		{"cancel", "", "CANCELLED"},
		{"refund", "", "REFUNDED"},
		{"partial_refund", "", "REFUNDED"},
	}
	for _, tt := range tests {
		t.Run(tt.providerStatus+"/"+tt.fraudStatus, func(t *testing.T) {
			got, err := normalizeStatus(&ProviderStatus{Status: tt.providerStatus, FraudStatus: tt.fraudStatus})
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}
