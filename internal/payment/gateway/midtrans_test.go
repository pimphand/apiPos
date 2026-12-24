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

func TestMidtransNotificationUsesSignatureSecretKey(t *testing.T) {
	credentials := Credentials{ServerKey: "server-key-is-not-the-signature-key", SignatureSecretKey: "signature-secret"}
	input := "order-123200110000.00" + credentials.SignatureSecretKey
	hash := sha512.Sum512([]byte(input))
	body, err := json.Marshal(map[string]string{
		"order_id": "order-123", "merchant_id": "G123456789", "status_code": "200", "gross_amount": "110000.00",
		"signature_key": hex.EncodeToString(hash[:]), "transaction_status": "settlement", "currency": "IDR",
	})
	require.NoError(t, err)

	status, err := NewMidtrans(nil).VerifyNotification(credentials, body)
	require.NoError(t, err)
	require.Equal(t, "order-123", status.OrderID)
	require.Equal(t, "G123456789", status.MerchantID)
	require.Equal(t, "settlement", status.Status)

	credentials.SignatureSecretKey = "wrong-secret"
	_, err = NewMidtrans(nil).VerifyNotification(credentials, body)
	require.Error(t, err)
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
	}
	for _, tt := range tests {
		t.Run(tt.providerStatus+"/"+tt.fraudStatus, func(t *testing.T) {
			got, err := normalizeStatus(&ProviderStatus{Status: tt.providerStatus, FraudStatus: tt.fraudStatus})
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
		})
	}
}
