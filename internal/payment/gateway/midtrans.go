package gateway

import (
	"bytes"
	"context"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Midtrans struct{ client *http.Client }

func NewMidtrans(client *http.Client) *Midtrans {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	return &Midtrans{client: client}
}

func (m *Midtrans) CreateCheckout(ctx context.Context, credentials Credentials, environment string, input CheckoutInput) (*Checkout, error) {
	endpoint := midtransAPIBase(environment, true) + "/snap/v1/transactions"
	params := map[string]any{
		"transaction_details": map[string]any{
			"order_id": input.OrderID, "gross_amount": input.Amount,
		},
		"credit_card": map[string]bool{"secure": true},
	}
	if len(input.EnabledPayments) > 0 {
		params["enabled_payments"] = input.EnabledPayments
	}
	if input.CustomerName != "" || input.CustomerPhone != "" {
		params["customer_details"] = map[string]string{
			"first_name": input.CustomerName,
			"phone":      input.CustomerPhone,
		}
	}
	if len(input.Items) > 0 {
		items := make([]map[string]any, 0, len(input.Items))
		for _, item := range input.Items {
			items = append(items, map[string]any{
				"id": item.ID, "name": item.Name, "price": item.Price, "quantity": item.Quantity,
			})
		}
		params["item_details"] = items
	}
	if input.ExpiresAt != nil {
		expiry, err := midtransExpiry(time.Now(), *input.ExpiresAt)
		if err != nil {
			return nil, err
		}
		params["expiry"] = expiry
	}
	if input.FinishURL != "" || input.ErrorURL != "" {
		params["callbacks"] = map[string]string{"finish": input.FinishURL, "error": input.ErrorURL}
	}
	body, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(credentials.ServerKey, "")

	resp, err := m.client.Do(req)
	if err != nil {
		// A transport error is ambiguous: Midtrans may have created the token.
		return nil, &AmbiguousError{Err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Midtrans rejected checkout request (HTTP %d)", resp.StatusCode)
	}
	var result Checkout
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return nil, &AmbiguousError{Err: err}
	}
	if result.Token == "" || result.RedirectURL == "" {
		return nil, errors.New("Midtrans returned an incomplete checkout response")
	}
	return &result, nil
}

func midtransExpiry(start, expiresAt time.Time) (map[string]any, error) {
	minutes := int(math.Ceil(expiresAt.Sub(start).Minutes()))
	if minutes < 5 {
		return nil, errors.New("Midtrans requires at least five minutes of checkout validity")
	}
	location, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		location = time.FixedZone("Asia/Jakarta", 7*60*60)
	}
	return map[string]any{
		"start_time": start.In(location).Format("2006-01-02 15:04:05 -0700"),
		"unit":       "minutes", "duration": minutes,
	}, nil
}

func (m *Midtrans) VerifyNotification(credentials Credentials, body []byte) (*ProviderStatus, error) {
	var n midtransStatus
	if err := json.Unmarshal(body, &n); err != nil {
		return nil, errors.New("invalid Midtrans notification")
	}
	if n.OrderID == "" || n.StatusCode == "" || n.GrossAmount == "" || n.SignatureKey == "" {
		return nil, errors.New("incomplete Midtrans notification")
	}
	serverKey := strings.TrimSpace(credentials.ServerKey)
	if serverKey == "" {
		return nil, errors.New("Midtrans server key is not configured")
	}
	signatureSecretKey := strings.TrimSpace(credentials.SignatureSecretKey)
	if signatureSecretKey == "" {
		signatureSecretKey = serverKey
	}
	hash := sha512.Sum512([]byte(n.OrderID + n.StatusCode + n.GrossAmount + signatureSecretKey))
	got, err := hex.DecodeString(strings.TrimSpace(n.SignatureKey))
	if err != nil || len(got) != len(hash) || subtle.ConstantTimeCompare(got, hash[:]) != 1 {
		return nil, errors.New("invalid Midtrans signature")
	}
	return n.providerStatus(), nil
}

func (m *Midtrans) GetStatus(ctx context.Context, credentials Credentials, environment, orderID string) (*ProviderStatus, error) {
	endpoint := midtransAPIBase(environment, false) + "/v2/" + url.PathEscape(orderID) + "/status"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(credentials.ServerKey, "")
	resp, err := m.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrTransactionNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Midtrans status request failed (HTTP %d)", resp.StatusCode)
	}
	var result midtransStatus
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return nil, err
	}
	if result.OrderID == "" {
		return nil, ErrTransactionNotFound
	}
	return result.providerStatus(), nil
}

func (m *Midtrans) Cancel(ctx context.Context, credentials Credentials, environment, orderID string) error {
	if strings.TrimSpace(orderID) == "" {
		return errors.New("Midtrans order ID is required")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		midtransAPIBase(environment, false)+"/v2/"+url.PathEscape(orderID)+"/cancel", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(credentials.ServerKey, "")
	resp, err := m.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Midtrans cancel request failed (HTTP %d)", resp.StatusCode)
	}
	var result struct {
		StatusCode string `json:"status_code"`
		OrderID    string `json:"order_id"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return err
	}
	if result.StatusCode != "200" || result.OrderID != orderID {
		return errors.New("Midtrans did not confirm transaction cancellation")
	}
	return nil
}

func (m *Midtrans) Refund(ctx context.Context, credentials Credentials, environment string, input RefundInput) (string, error) {
	if input.OrderID == "" || input.RefundKey == "" || input.Amount <= 0 || strings.TrimSpace(input.Reason) == "" {
		return "", errors.New("invalid Midtrans refund request")
	}
	endpoint := midtransAPIBase(environment, false) + "/v2/" + url.PathEscape(input.OrderID) + "/refund"
	body, err := json.Marshal(map[string]any{"refund_key": input.RefundKey, "amount": input.Amount, "reason": input.Reason})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(credentials.ServerKey, "")
	resp, err := m.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("Midtrans refund request failed (HTTP %d)", resp.StatusCode)
	}
	var result struct {
		StatusCode string `json:"status_code"`
		RefundKey  string `json:"refund_key"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return "", err
	}
	if result.StatusCode != "200" || result.RefundKey == "" {
		return "", errors.New("Midtrans did not accept refund request")
	}
	return result.RefundKey, nil
}

type midtransStatus struct {
	OrderID           string           `json:"order_id"`
	MerchantID        string           `json:"merchant_id"`
	TransactionID     string           `json:"transaction_id"`
	GrossAmount       string           `json:"gross_amount"`
	Currency          string           `json:"currency"`
	PaymentType       string           `json:"payment_type"`
	TransactionStatus string           `json:"transaction_status"`
	FraudStatus       string           `json:"fraud_status"`
	StatusCode        string           `json:"status_code"`
	SignatureKey      string           `json:"signature_key"`
	Refunds           []midtransRefund `json:"refunds"`
}

type midtransRefund struct {
	RefundKey       string `json:"refund_key"`
	BankConfirmedAt string `json:"bank_confirmed_at"`
}

func (n midtransStatus) providerStatus() *ProviderStatus {
	status := &ProviderStatus{
		OrderID: n.OrderID, MerchantID: n.MerchantID, TransactionID: n.TransactionID, Amount: n.GrossAmount,
		Currency: n.Currency, PaymentType: n.PaymentType, Status: strings.ToLower(n.TransactionStatus),
		FraudStatus: strings.ToLower(n.FraudStatus), StatusCode: n.StatusCode,
	}
	for _, refund := range n.Refunds {
		status.Refunds = append(status.Refunds, ProviderRefund{RefundKey: refund.RefundKey, BankConfirmedAt: refund.BankConfirmedAt})
	}
	return status
}

func midtransAPIBase(environment string, snap bool) string {
	if snap {
		if environment == EnvironmentProduction {
			return "https://app.midtrans.com"
		}
		return "https://app.sandbox.midtrans.com"
	}
	if environment == EnvironmentProduction {
		return "https://api.midtrans.com"
	}
	return "https://api.sandbox.midtrans.com"
}

type AmbiguousError struct{ Err error }

func (e *AmbiguousError) Error() string { return "Midtrans checkout result is unknown" }
func (e *AmbiguousError) Unwrap() error { return e.Err }
