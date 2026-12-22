package gateway

import (
	"context"
	"errors"
	"time"
)

const (
	ProviderMidtrans      = "MIDTRANS"
	ProviderXendit        = "XENDIT"
	ProviderDOKU          = "DOKU"
	EnvironmentSandbox    = "SANDBOX"
	EnvironmentProduction = "PRODUCTION"
)

var ErrTransactionNotFound = errors.New("provider transaction not found")

type Credentials struct {
	MerchantID         string `json:"merchant_id"`
	ServerKey          string `json:"server_key"`
	ClientKey          string `json:"client_key"`
	SignatureSecretKey string `json:"signature_secret_key"`
}

type CheckoutInput struct {
	OrderID         string
	Amount          int64
	Currency        string
	EnabledPayments []string
	ExpiresAt       *time.Time
	FinishURL       string
	ErrorURL        string
}

type Checkout struct {
	Token       string `json:"token"`
	RedirectURL string `json:"redirect_url"`
}

type ProviderStatus struct {
	OrderID       string
	MerchantID    string
	TransactionID string
	Amount        string
	Currency      string
	PaymentType   string
	Status        string
	FraudStatus   string
	StatusCode    string
}

type Provider interface {
	CreateCheckout(context.Context, Credentials, string, CheckoutInput) (*Checkout, error)
	VerifyNotification(Credentials, []byte) (*ProviderStatus, error)
	GetStatus(context.Context, Credentials, string, string) (*ProviderStatus, error)
}
