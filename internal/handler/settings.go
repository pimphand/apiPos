package handler

import (
	"context"

	settingsv1 "apiPos/gen/settings/v1"
	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/payment/gateway"
	"apiPos/internal/settings"
)

// SettingsHandler implements the SettingsService gRPC server
type SettingsHandler struct {
	settingsv1.UnimplementedSettingsServiceServer
	service *settings.Service
	gateway *gateway.Service
	logs    *ActivityLogger
}

// NewSettingsHandler creates a new settings Handler
func NewSettingsHandler(service *settings.Service, gatewayService *gateway.Service, logs *ActivityLogger) *SettingsHandler {
	return &SettingsHandler{service: service, gateway: gatewayService, logs: logs}
}

func (h *SettingsHandler) ListPaymentGatewayAccounts(ctx context.Context, _ *settingsv1.GetSettingsRequest) (*settingsv1.PaymentGatewayAccountsResponse, error) {
	accounts, err := h.gateway.ListAccounts(ctx)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	return toProtoGatewayAccounts(accounts), nil
}

func (h *SettingsHandler) SavePaymentGatewayAccount(ctx context.Context, req *settingsv1.SavePaymentGatewayAccountRequest) (*settingsv1.PaymentGatewayAccountsResponse, error) {
	err := h.gateway.SaveAccount(ctx, req.Provider, req.Environment, gateway.Credentials{
		MerchantID: req.MerchantId, ServerKey: req.ServerKey, ClientKey: req.ClientKey, SignatureSecretKey: req.SignatureSecretKey,
	})
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	h.logs.LogJSON(ctx, "UPDATE", "payment_gateway_accounts", req.Provider+"/"+req.Environment, map[string]any{
		"provider": req.Provider, "environment": req.Environment, "credentials_updated": true,
	})
	accounts, err := h.gateway.ListAccounts(ctx)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	return toProtoGatewayAccounts(accounts), nil
}

func (h *SettingsHandler) ActivatePaymentGateway(ctx context.Context, req *settingsv1.ActivatePaymentGatewayRequest) (*settingsv1.PaymentGatewayAccountsResponse, error) {
	if err := h.gateway.ActivateAccount(ctx, req.Provider, req.Environment); err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	h.logs.LogJSON(ctx, "UPDATE", "payment_gateway_accounts", req.Provider+"/"+req.Environment, map[string]any{
		"provider": req.Provider, "environment": req.Environment, "active": true,
	})
	accounts, err := h.gateway.ListAccounts(ctx)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	return toProtoGatewayAccounts(accounts), nil
}

func toProtoGatewayAccounts(accounts []gateway.AccountStatus) *settingsv1.PaymentGatewayAccountsResponse {
	resp := &settingsv1.PaymentGatewayAccountsResponse{Accounts: make([]*settingsv1.PaymentGatewayAccountStatus, 0, len(accounts))}
	for _, account := range accounts {
		resp.Accounts = append(resp.Accounts, &settingsv1.PaymentGatewayAccountStatus{
			Provider: account.Provider, Environment: account.Environment, Available: account.Available,
			Configured: account.Configured, Enabled: account.Enabled, Active: account.Active,
			ServerKeyHint: account.ServerKeyHint, ClientKeyHint: account.ClientKeyHint,
			SignatureKeyHint: account.SignatureKeyHint,
		})
	}
	return resp
}

// GetSettings gets the current store's settings
func (h *SettingsHandler) GetSettings(ctx context.Context, _ *settingsv1.GetSettingsRequest) (*settingsv1.SettingsResponse, error) {
	s, err := h.service.GetSettings(ctx)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	methods, err := h.service.ListPaymentMethods(ctx)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	// Store info (name/address/phone) is auxiliary for the page and receipt;
	// include it best-effort so the store name shows up on first load without
	// requiring a save first.
	info, infoErr := h.service.StoreInfo(ctx)
	resp := &settingsv1.SettingsResponse{Settings: toProtoStoreSettings(s, methods)}
	if infoErr == nil && info != nil {
		resp.StoreInfo = toProtoStoreInfo(info)
	}
	return resp, nil
}

// UpdateSettings saves the current store's settings
func (h *SettingsHandler) UpdateSettings(ctx context.Context, req *settingsv1.UpdateSettingsRequest) (*settingsv1.SettingsResponse, error) {
	var paymentMethods []settings.PaymentMethodUpdate
	if len(req.PaymentMethods) > 0 {
		paymentMethods = make([]settings.PaymentMethodUpdate, 0, len(req.PaymentMethods))
		for _, method := range req.PaymentMethods {
			if method != nil {
				paymentMethods = append(paymentMethods, settings.PaymentMethodUpdate{Code: method.Code, Enabled: method.Enabled, AccountID: method.AccountId})
			}
		}
	}
	res, err := h.service.UpdateSettings(ctx, settings.UpdateParams{
		TaxRate:              req.TaxRate,
		ServiceChargeRate:    req.ServiceChargeRate,
		ServiceChargeTaxable: req.ServiceChargeTaxable,
		MaxDiscountRate:      req.MaxDiscountRate,
		ReceiptHeader:        req.ReceiptHeader,
		ReceiptFooter:        req.ReceiptFooter,
		ReceiptFooterAlign:   req.ReceiptFooterAlign,
		ShowStoreName:        req.ShowStoreName,
		ShowStoreContact:     req.ShowStoreContact,
		ShowCashier:          req.ShowCashier,
		ShowCustomer:         req.ShowCustomer,
		ShowItemSKU:          req.ShowItemSku,
		ShowItemBarcode:      req.ShowItemBarcode,
		ShowDiscount:         req.ShowDiscount,
		ShowTax:              req.ShowTax,
		ShowPayment:          req.ShowPayment,
		ShowChange:           req.ShowChange,
		ShowKitchenPrint:     req.ShowKitchenPrint,
		SelfOrderEnabled:     req.SelfOrderEnabled,
		PaymentMethods:       paymentMethods,
	})
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	h.logs.LogJSON(ctx, "UPDATE", "settings", res.Settings.StoreID.String(), map[string]any{
		"tax_rate":               res.Settings.TaxRate,
		"service_charge_rate":    res.Settings.ServiceChargeRate,
		"service_charge_taxable": res.Settings.ServiceChargeTaxable,
		"max_discount_rate":      res.Settings.MaxDiscountRate,
		"receipt_header":         res.Settings.ReceiptHeader,
		"receipt_footer":         res.Settings.ReceiptFooter,
	})

	resp := &settingsv1.SettingsResponse{Settings: toProtoStoreSettings(res.Settings, res.PaymentMethods)}
	if res.StoreInfo != nil {
		resp.StoreInfo = toProtoStoreInfo(res.StoreInfo)
	}
	return resp, nil
}

// UpdateStoreInfo saves the store's address & phone
func (h *SettingsHandler) UpdateStoreInfo(ctx context.Context, req *settingsv1.UpdateStoreInfoRequest) (*settingsv1.SettingsResponse, error) {
	store, err := h.service.UpdateStoreInfo(ctx, req.Address, req.Phone)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	h.logs.LogJSON(ctx, "UPDATE", "settings", store.ID.String(), map[string]any{
		"store_address": store.Address,
		"store_phone":   store.Phone,
	})

	return &settingsv1.SettingsResponse{StoreInfo: toProtoStoreInfo(store)}, nil
}

func (h *SettingsHandler) UpdateStoreTimeZone(ctx context.Context, req *settingsv1.UpdateStoreTimeZoneRequest) (*settingsv1.SettingsResponse, error) {
	store, err := h.service.UpdateStoreTimeZone(ctx, req.TimeZone)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	h.logs.Log(ctx, "UPDATE", "settings", store.ID.String(), `{"time_zone":"`+store.TimeZone+`"}`)
	return &settingsv1.SettingsResponse{StoreInfo: toProtoStoreInfo(store)}, nil
}

// toProtoStoreInfo converts a GORM Store model to proto StoreInfo
func toProtoStoreInfo(s *gormdb.Store) *settingsv1.StoreInfo {
	return &settingsv1.StoreInfo{
		Name:     s.Name,
		Address:  s.Address,
		Phone:    s.Phone,
		TimeZone: s.TimeZone,
	}
}

// toProtoStoreSettings converts a GORM StoreSetting model to proto StoreSettings
func toProtoStoreSettings(s *gormdb.StoreSetting, methods []settings.PaymentMethodStatus) *settingsv1.StoreSettings {
	footerAlign := s.ReceiptFooterAlign
	if footerAlign == "" {
		footerAlign = "center"
	}
	updatedBy := ""
	if s.UpdatedBy != nil {
		updatedBy = s.UpdatedBy.String()
	}
	updatedAt := ""
	if !s.UpdatedAt.IsZero() {
		updatedAt = s.UpdatedAt.Format("2006-01-02T15:04:05Z07:00")
	}
	result := &settingsv1.StoreSettings{
		StoreId:              s.StoreID.String(),
		TaxRate:              s.TaxRate,
		ServiceChargeRate:    s.ServiceChargeRate,
		ServiceChargeTaxable: s.ServiceChargeTaxable,
		MaxDiscountRate:      s.MaxDiscountRate,
		ReceiptHeader:        s.ReceiptHeader,
		ReceiptFooter:        s.ReceiptFooter,
		ReceiptFooterAlign:   footerAlign,
		ShowStoreName:        s.ShowStoreName,
		ShowStoreContact:     s.ShowStoreContact,
		ShowCashier:          s.ShowCashier,
		ShowCustomer:         s.ShowCustomer,
		ShowItemSku:          s.ShowItemSKU,
		ShowItemBarcode:      s.ShowItemBarcode,
		ShowDiscount:         s.ShowDiscount,
		ShowTax:              s.ShowTax,
		ShowPayment:          s.ShowPayment,
		ShowChange:           s.ShowChange,
		ShowKitchenPrint:     s.ShowKitchenPrint,
		SelfOrderEnabled:     s.SelfOrderEnabled,
		UpdatedBy:            updatedBy,
		UpdatedAt:            updatedAt,
	}
	for _, method := range methods {
		result.PaymentMethods = append(result.PaymentMethods, &settingsv1.StorePaymentMethodStatus{
			Code: method.Code, Enabled: method.Enabled, Available: method.Available, RequiresGateway: method.RequiresGateway, AccountId: method.AccountID,
		})
	}
	return result
}
