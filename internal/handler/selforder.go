package handler

import (
	"context"
	"time"

	selforderv1 "apiPos/gen/selforder/v1"
	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/payment/gateway"
	"apiPos/internal/selforder"
)

// SelfOrderHandler implements the public SelfOrderService gRPC server.
// All methods are unauthenticated — the service resolves the tenant from the
// table token / order token.
type SelfOrderHandler struct {
	selforderv1.UnimplementedSelfOrderServiceServer
	service *selforder.Service
	gateway *gateway.Service
	logs    *ActivityLogger
}

// NewSelfOrderHandler creates a new self-order Handler
func NewSelfOrderHandler(service *selforder.Service, gatewayService *gateway.Service, logs *ActivityLogger) *SelfOrderHandler {
	return &SelfOrderHandler{service: service, gateway: gatewayService, logs: logs}
}

func (h *SelfOrderHandler) InitiateGatewayCheckout(ctx context.Context, req *selforderv1.PublicGatewayCheckoutRequest) (*selforderv1.PublicGatewayCheckoutResponse, error) {
	result, err := h.gateway.InitiatePublic(ctx, req.OrderToken)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	h.logs.LogWithUser(ctx, "", result.StoreID, "", "CREATE", "payment_attempts", result.AttemptID,
		`{"sale_id":"`+result.SaleID+`","provider":"`+result.Provider+`","environment":"`+result.Environment+`"}`)
	return toProtoPublicGatewayCheckout(result), nil
}

func (h *SelfOrderHandler) GetGatewayCheckoutStatus(ctx context.Context, req *selforderv1.PublicGatewayCheckoutRequest) (*selforderv1.PublicGatewayCheckoutResponse, error) {
	result, err := h.gateway.RefreshPublic(ctx, req.OrderToken)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	if result.Transitioned {
		h.logs.LogWithUser(ctx, "", result.StoreID, "", "UPDATE", "payment_attempts", result.AttemptID,
			`{"provider":"`+result.Provider+`","status":"`+result.Status+`"}`)
	}
	return toProtoPublicGatewayCheckout(result), nil
}

func (h *SelfOrderHandler) GetPublicOrderReceipt(ctx context.Context, req *selforderv1.GetPublicOrderReceiptRequest) (*selforderv1.PublicOrderReceiptResponse, error) {
	receipt, err := h.service.GetPublicOrderReceipt(ctx, req.OrderToken)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	var receiptHeader, receiptFooter, receiptFooterAlign string
	if receipt.Settings != nil {
		receiptHeader = receipt.Settings.ReceiptHeader
		receiptFooter = receipt.Settings.ReceiptFooter
		receiptFooterAlign = receipt.Settings.ReceiptFooterAlign
	}
	resp := &selforderv1.PublicOrderReceiptResponse{
		InvoiceNumber: receipt.Sale.InvoiceNumber, StoreName: receipt.Store.Name,
		StoreAddress: receipt.Store.Address, StorePhone: receipt.Store.Phone,
		CreatedAt: receipt.Sale.CreatedAt.Format(time.RFC3339), Subtotal: receipt.Sale.Subtotal,
		Discount: receipt.Sale.Discount, Tax: receipt.Sale.Tax, GrandTotal: receipt.Sale.GrandTotal,
		ServiceCharge: receipt.Sale.ServiceCharge, ServiceChargeRate: receipt.Sale.ServiceChargeRate,
		TaxRate:       receipt.Sale.TaxRate,
		PaymentMethod: receipt.Payment.PaymentMethod, PaidAmount: receipt.Payment.Amount,
		ReceiptHeader: receiptHeader, ReceiptFooter: receiptFooter, ReceiptFooterAlign: receiptFooterAlign,
	}
	for _, item := range receipt.Items {
		sku := ""
		if item.ProductSKUID != nil {
			sku = item.ProductSKU.SKU
		}
		resp.Items = append(resp.Items, &selforderv1.PublicReceiptItem{
			ProductName: item.Product.Name, SkuCode: sku, Quantity: item.Quantity,
			UnitPrice: item.UnitPrice, Discount: item.Discount, Subtotal: item.Subtotal,
		})
	}
	return resp, nil
}

func toProtoPublicGatewayCheckout(result *gateway.CheckoutResponse) *selforderv1.PublicGatewayCheckoutResponse {
	return &selforderv1.PublicGatewayCheckoutResponse{
		AttemptId: result.AttemptID, Provider: result.Provider,
		Environment: result.Environment, Status: result.Status, Amount: result.Amount,
		Currency: result.Currency, ClientKey: result.ClientKey,
		SnapJsUrl: result.SnapJSURL, SnapToken: result.SnapToken,
		RedirectUrl: result.RedirectURL, ExpiresAt: result.ExpiresAt,
	}
}

// ResolveTable resolves a table token into table + store info.
func (h *SelfOrderHandler) ResolveTable(ctx context.Context, req *selforderv1.ResolveTableRequest) (*selforderv1.TableInfoResponse, error) {
	info, err := h.service.ResolveTable(ctx, req.TableToken)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	return &selforderv1.TableInfoResponse{
		Table: &selforderv1.TableInfo{
			Id:                      info.Table.ID.String(),
			StoreId:                 info.Table.StoreID.String(),
			StoreName:               info.Store.Name,
			Code:                    info.Table.Code,
			Name:                    info.Table.Name,
			SelfOrderEnabled:        info.Setting != nil && info.Setting.SelfOrderEnabled,
			QrisAvailable:           info.QRISAvailable,
			CashierPaymentAvailable: info.CashierPaymentAvailable,
			StoreAddress:            info.Store.Address,
		},
	}, nil
}

// GetPublicMenu returns the safe dine-in menu for the table's store.
func (h *SelfOrderHandler) GetPublicMenu(ctx context.Context, req *selforderv1.GetPublicMenuRequest) (*selforderv1.GetPublicMenuResponse, error) {
	info, categories, products, err := h.service.GetPublicMenu(ctx, req.TableToken)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	resp := &selforderv1.GetPublicMenuResponse{
		StoreName:            info.Store.Name,
		TableCode:            info.Table.Code,
		TableName:            info.Table.Name,
		TaxRate:              11,
		ServiceChargeTaxable: true,
	}
	if info.Setting != nil {
		resp.TaxRate = info.Setting.TaxRate
		resp.ServiceChargeRate = info.Setting.ServiceChargeRate
		resp.ServiceChargeTaxable = info.Setting.ServiceChargeTaxable
	}
	for _, c := range categories {
		resp.Categories = append(resp.Categories, &selforderv1.PublicCategory{
			Id:   c.ID.String(),
			Name: c.Name,
		})
	}
	for _, p := range products {
		proto := &selforderv1.PublicProduct{
			Id:           p.Product.ID.String(),
			Name:         p.Product.Name,
			Description:  p.Product.Description,
			CategoryId:   p.Product.CategoryID.String(),
			CategoryName: p.CategoryName,
			ImageUrl:     p.Product.ImageURL,
			Available:    p.Product.Stock > 0,
			SellingPrice: p.Product.SellingPrice,
		}
		for _, sku := range p.Variants {
			if proto.ImageUrl == "" {
				proto.ImageUrl = sku.ImageURL
			}
			proto.Variants = append(proto.Variants, &selforderv1.PublicVariant{
				SkuId:        sku.ID.String(),
				SkuCode:      sku.SKU,
				Variant:      sku.Variant,
				Color:        sku.Color,
				Size:         sku.Size,
				SellingPrice: sku.SellingPrice,
				Available:    sku.IsActive && sku.Stock > 0,
				ImageUrl:     sku.ImageURL,
			})
		}
		resp.Products = append(resp.Products, proto)
	}
	return resp, nil
}

// CreatePublicOrder submits a self order (PENDING, stock locked).
func (h *SelfOrderHandler) CreatePublicOrder(ctx context.Context, req *selforderv1.CreatePublicOrderRequest) (*selforderv1.OrderResponse, error) {
	items := make([]selforder.OrderItem, 0, len(req.Items))
	for _, it := range req.Items {
		items = append(items, selforder.OrderItem{
			ProductID:    it.ProductId,
			ProductSKUID: it.ProductSkuId,
			Quantity:     it.Quantity,
		})
	}
	sale, err := h.service.CreatePublicOrder(ctx, req.TableToken, items, req.CustomerName, req.CustomerPhone, req.Notes)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	// Audit trail with no user (customer action, docs §6.2).
	h.logs.LogWithUser(ctx, "", sale.StoreID.String(), "", "CREATE", "sales", sale.ID.String(),
		`{"invoice_number":"`+sale.InvoiceNumber+`","order_source":"SELF_ORDER"}`)

	return &selforderv1.OrderResponse{Order: toProtoOrder(sale)}, nil
}

func (h *SelfOrderHandler) RequestCashierPayment(ctx context.Context, req *selforderv1.RequestCashierPaymentRequest) (*selforderv1.OrderResponse, error) {
	if err := h.gateway.CancelPublicCheckoutForCashier(ctx, req.OrderToken); err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	sale, err := h.service.RequestCashierPayment(ctx, req.OrderToken)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	if sale.Status == "PENDING" && sale.CashierPaymentRequested {
		h.logs.LogWithUser(ctx, "", sale.StoreID.String(), "", "UPDATE", "sales", sale.ID.String(), `{"cashier_payment_requested":true}`)
	}
	return &selforderv1.OrderResponse{Order: toProtoOrder(sale)}, nil
}

// PayPublicOrder returns order status for older self-order clients.
func (h *SelfOrderHandler) PayPublicOrder(ctx context.Context, req *selforderv1.PayPublicOrderRequest) (*selforderv1.OrderResponse, error) {
	sale, err := h.service.PayPublicOrder(ctx, req.OrderToken, req.PaymentMethod)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	return &selforderv1.OrderResponse{Order: toProtoOrder(sale)}, nil
}

// GetOrderStatus returns the customer's order status.
func (h *SelfOrderHandler) GetOrderStatus(ctx context.Context, req *selforderv1.GetOrderStatusRequest) (*selforderv1.OrderResponse, error) {
	sale, err := h.service.GetOrderStatus(ctx, req.OrderToken)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	return &selforderv1.OrderResponse{Order: toProtoOrder(sale)}, nil
}

// toProtoOrder converts a GORM Sale to the public Order proto.
func toProtoOrder(s *gormdb.Sale) *selforderv1.Order {
	order := &selforderv1.Order{
		Id:                      s.ID.String(),
		InvoiceNumber:           s.InvoiceNumber,
		StoreId:                 s.StoreID.String(),
		TableId:                 "",
		TableNo:                 s.TableNo,
		Status:                  s.Status,
		OrderStatus:             s.OrderStatus,
		OrderSource:             s.OrderSource,
		CashierPaymentRequested: s.CashierPaymentRequested,
		CustomerName:            s.Customer.Name,
		Subtotal:                s.Subtotal,
		Discount:                s.Discount,
		Tax:                     s.Tax,
		GrandTotal:              s.GrandTotal,
		OrderToken:              "",
		CreatedAt:               s.CreatedAt.Format(time.RFC3339Nano),
		UpdatedAt:               s.UpdatedAt.Format(time.RFC3339Nano),
	}
	if s.TableID != nil {
		order.TableId = s.TableID.String()
	}
	if s.OrderToken != nil {
		order.OrderToken = s.OrderToken.String()
	}
	return order
}
