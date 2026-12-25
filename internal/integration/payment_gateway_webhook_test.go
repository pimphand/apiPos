package integration

import (
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"apiPos/internal/accounting"
	"apiPos/internal/auth"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/handler"
	"apiPos/internal/payment/gateway"
	"apiPos/internal/repository"
)

func TestMidtransSettlementThroughHTTPHandlerIsIdempotent(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping database-backed webhook test")
	}
	db := newTestDB(t, dsn)
	store := gormdb.Store{ID: uuid.New(), Name: "Webhook HTTP " + uuid.NewString(), IsActive: true, IsVerified: true}
	require.NoError(t, db.Create(&store).Error)
	sale := gormdb.Sale{
		ID: uuid.New(), StoreID: store.ID, InvoiceNumber: "WEBHOOK-" + uuid.NewString(),
		Status: "PENDING", Subtotal: 23310, GrandTotal: 23310, OrderSource: "CASHIER",
	}
	require.NoError(t, db.Create(&sale).Error)
	attempt := gormdb.PaymentAttempt{
		ID: uuid.New(), StoreID: store.ID, SaleID: sale.ID, Provider: gateway.ProviderMidtrans,
		Environment: gateway.EnvironmentSandbox, InternalOrderID: "POS-" + uuid.NewString(),
		Status: "PENDING", ExpectedAmount: 23310, Currency: "IDR",
	}
	require.NoError(t, db.Create(&attempt).Error)
	require.NoError(t, db.Create(&[]gormdb.ChartOfAccount{
		{StoreID: store.ID, Code: accounting.CodeBank, Name: "Bank", AccountType: accounting.AccountTypeAsset, NormalBalance: accounting.NormalBalanceDebit, IsCashEquiv: true},
		{StoreID: store.ID, Code: accounting.CodeSalesRevenue, Name: "Sales Revenue", AccountType: accounting.AccountTypeRevenue, NormalBalance: accounting.NormalBalanceCredit},
	}).Error)

	serverKey := "test-server-key-for-webhook"
	service := gateway.NewService(repository.New(db), base64.StdEncoding.EncodeToString([]byte("01234567890123456789012345678901")), "")
	claims := &auth.Claims{UserID: uuid.NewString(), RoleName: "admin", StoreID: store.ID.String()}
	ctx := auth.ContextWithClaims(context.Background(), claims)
	require.NoError(t, service.SaveAccount(ctx, gateway.ProviderMidtrans, gateway.EnvironmentSandbox, gateway.Credentials{
		MerchantID: "G123456789", ServerKey: serverKey, ClientKey: "test-client-key",
	}))

	body := signedHTTPSettlement(attempt.InternalOrderID, serverKey, 23310)
	webhook := handler.NewPaymentGatewayWebhookHandler(service, nil)
	var invalidPayload map[string]any
	require.NoError(t, json.Unmarshal(body, &invalidPayload))
	invalidPayload["signature_key"] = strings.Repeat("0", 128)
	invalidBody, err := json.Marshal(invalidPayload)
	require.NoError(t, err)
	invalidResponse := httptest.NewRecorder()
	webhook.ServeHTTP(invalidResponse, httptest.NewRequest(http.MethodPost, "/api/v1/payment-gateways/midtrans/notifications", strings.NewReader(string(invalidBody))))
	require.Equal(t, http.StatusForbidden, invalidResponse.Code)
	var pendingSale gormdb.Sale
	require.NoError(t, db.First(&pendingSale, "id = ?", sale.ID).Error)
	require.Equal(t, "PENDING", pendingSale.Status)
	var paymentCount int64
	require.NoError(t, db.Model(&gormdb.Payment{}).Where("sale_id = ?", sale.ID).Count(&paymentCount).Error)
	require.Zero(t, paymentCount)

	for range 2 {
		response := httptest.NewRecorder()
		webhook.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/v1/payment-gateways/midtrans/notifications", strings.NewReader(string(body))))
		require.Equal(t, http.StatusOK, response.Code)
		require.JSONEq(t, `{"status":"ok"}`, response.Body.String())
	}

	var storedSale gormdb.Sale
	require.NoError(t, db.First(&storedSale, "id = ?", sale.ID).Error)
	require.Equal(t, "PAID", storedSale.Status)
	var payments []gormdb.Payment
	require.NoError(t, db.Where("sale_id = ?", sale.ID).Find(&payments).Error)
	require.Len(t, payments, 1)
	require.Equal(t, "QRIS", payments[0].PaymentMethod)
	require.Equal(t, sale.GrandTotal, payments[0].Amount)
}

func signedHTTPSettlement(orderID, serverKey string, amount float64) []byte {
	grossAmount := fmt.Sprintf("%.2f", amount)
	signature := sha512.Sum512([]byte(orderID + "200" + grossAmount + serverKey))
	body, _ := json.Marshal(map[string]string{
		"order_id": orderID, "merchant_id": "G123456789", "status_code": "200",
		"gross_amount": grossAmount, "signature_key": hex.EncodeToString(signature[:]),
		"transaction_status": "settlement", "fraud_status": "accept", "transaction_id": "midtrans-http-tx-1",
		"payment_type": "qris", "currency": "IDR", "transaction_time": time.Now().Format(time.RFC3339),
	})
	return body
}
