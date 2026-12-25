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
	CustomerName    string
	CustomerPhone   string
	Items           []CheckoutItem
	ExpiresAt       *time.Time
	FinishURL       string
	ErrorURL        string
}

type CheckoutItem struct {
	ID       string
	Name     string
	Price    int64
	Quantity int32
}

type Checkout struct {
	Token       string `json:"token"`
	RedirectURL string `json:"redirect_url"`
}

type RefundInput struct {
	OrderID   string
	RefundKey string
	Amount    int64
	Reason    string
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
	Refunds       []ProviderRefund
}

type ProviderRefund struct {
	RefundKey       string
	BankConfirmedAt string
}

type Provider interface {
	CreateCheckout(context.Context, Credentials, string, CheckoutInput) (*Checkout, error)
	VerifyNotification(Credentials, []byte) (*ProviderStatus, error)
	GetStatus(context.Context, Credentials, string, string) (*ProviderStatus, error)
	Cancel(context.Context, Credentials, string, string) error
	Refund(context.Context, Credentials, string, RefundInput) (string, error)
}
