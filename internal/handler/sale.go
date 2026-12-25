package handler

import (
	"context"
	"encoding/json"

	salev1 "apiPos/gen/sale/v1"
	"github.com/google/uuid"
	"google.golang.org/grpc/metadata"

	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
	paymentgateway "apiPos/internal/payment/gateway"
	"apiPos/internal/repository"
	"apiPos/internal/sale"
)

// SaleHandler implements the SaleService gRPC server
type SaleHandler struct {
	salev1.UnimplementedSaleServiceServer
	service *sale.Service
	repos   *repository.Repositories
	logs    *ActivityLogger
	gateway *paymentgateway.Service
}

// NewSaleHandler creates a new sale Handler
func NewSaleHandler(service *sale.Service, repos *repository.Repositories, logs *ActivityLogger, gateways ...*paymentgateway.Service) *SaleHandler {
	handler := &SaleHandler{service: service, repos: repos, logs: logs}
	if len(gateways) > 0 {
		handler.gateway = gateways[0]
	}
	return handler
}

// CreateSale creates a new sale (checkout)
func (h *SaleHandler) CreateSale(ctx context.Context, req *salev1.CreateSaleRequest) (*salev1.SaleResponse, error) {
	// Get user from context
	userID := getUserIDFromContext(ctx)

	storeID, err := scopeStore(ctx, req.StoreId)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	// Convert items
	var items []sale.SaleItemInput
	for _, item := range req.Items {
		items = append(items, sale.SaleItemInput{
			ProductID: item.ProductId,
			SKUID:     item.SkuId,
			Quantity:  item.Quantity,
			UnitPrice: item.UnitPrice,
			Discount:  item.Discount,
		})
	}
	var tenders []sale.PaymentTender
	for _, payment := range req.Payments {
		if payment == nil {
			continue
		}
		tenders = append(tenders, sale.PaymentTender{Method: payment.PaymentMethod, Amount: payment.Amount, Reference: payment.Reference})
	}
	detail, err := h.service.CreateSale(ctx, sale.CreateSaleRequest{
		StoreID:          storeID,
		CustomerID:       req.CustomerId,
		CustomerName:     req.CustomerName,
		Notes:            req.Notes,
		OrderChannel:     req.OrderChannel,
		TableID:          req.TableId,
		CheckoutID:       incomingSaleHeader(ctx, "idempotency-key"),
		ExpectedShiftID:  incomingSaleHeader(ctx, "x-cashier-shift-id"),
		Items:            items,
		Discount:         req.Discount,
		DiscountType:     req.DiscountType,
		TaxRate:          req.TaxRate,
		PaymentMethod:    req.PaymentMethod,
		AmountPaid:       req.AmountPaid,
		PaymentReference: req.PaymentReference,
		Payments:         tenders,
		CreatedBy:        userID,
	})
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	if !detail.Replayed {
		h.logs.Log(ctx, "CREATE", "sales", detail.Sale.ID.String(),
			`{"invoice_number":"`+detail.Sale.InvoiceNumber+`","grand_total":`+float64Str(detail.Sale.GrandTotal)+`}`)
	}

	return &salev1.SaleResponse{
		Sale: toProtoSale(&detail.Sale, h.repos),
	}, nil
}

func incomingSaleHeader(ctx context.Context, key string) string {
	values := metadata.ValueFromIncomingContext(ctx, key)
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// GetSale gets a sale by ID with items
func (h *SaleHandler) GetSale(ctx context.Context, req *salev1.GetSaleRequest) (*salev1.SaleDetailResponse, error) {
	storeID, err := scopeStore(ctx, "")
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	detail, err := h.service.GetSale(ctx, req.Id, storeID)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	return toProtoSaleDetail(detail, h.repos), nil
}

// GetSaleByInvoice gets a sale by invoice number
func (h *SaleHandler) GetSaleByInvoice(ctx context.Context, req *salev1.GetSaleByInvoiceRequest) (*salev1.SaleDetailResponse, error) {
	storeID, err := scopeStore(ctx, "")
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	detail, err := h.service.GetSaleByInvoice(ctx, req.InvoiceNumber, storeID)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	return toProtoSaleDetail(detail, h.repos), nil
}

// ListSales lists sales with filters
func (h *SaleHandler) ListSales(ctx context.Context, req *salev1.ListSalesRequest) (*salev1.ListSalesResponse, error) {
	storeID, err := scopeStore(ctx, req.StoreId)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	result, err := h.service.ListSales(ctx, repository.SaleListParams{
		StoreID:    storeID,
		CashierID:  req.CashierId,
		CustomerID: req.CustomerId,
		Status:     req.Status,
		StartDate:  req.StartDate,
		EndDate:    req.EndDate,
		Page:       req.Page,
		PerPage:    req.PerPage,
	})
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	sales := make([]*salev1.Sale, 0, len(result.Sales))
	for _, s := range result.Sales {
		sales = append(sales, toProtoSale(&s, h.repos))
	}

	return &salev1.ListSalesResponse{
		Sales:      sales,
		TotalCount: result.Pagination.TotalCount,
		Page:       result.Pagination.Page,
		PerPage:    result.Pagination.PerPage,
	}, nil
}

// ListActiveSelfOrderSales lists pending self-orders and today's paid orders.
func (h *SaleHandler) ListActiveSelfOrderSales(ctx context.Context, req *salev1.ListActiveSelfOrderSalesRequest) (*salev1.ListActiveSelfOrderSalesResponse, error) {
	storeID, err := scopeStore(ctx, "")
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	result, err := h.service.ListActiveSelfOrderSales(ctx, storeID, req.Page, req.PerPage)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	sales := make([]*salev1.ActiveSelfOrderSale, 0, len(result.Sales))
	for _, item := range result.Sales {
		sales = append(sales, &salev1.ActiveSelfOrderSale{
			Id:                      item.ID,
			InvoiceNumber:           item.InvoiceNumber,
			TableNo:                 item.TableNo,
			CustomerName:            item.CustomerName,
			TotalQuantity:           item.TotalQuantity,
			Status:                  item.Status,
			CashierPaymentRequested: item.CashierPaymentRequested,
			CreatedAt:               item.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		})
	}
	return &salev1.ListActiveSelfOrderSalesResponse{
		Sales:      sales,
		TotalCount: result.Pagination.TotalCount,
		Page:       result.Pagination.Page,
		PerPage:    result.Pagination.PerPage,
	}, nil
}

// CancelSale cancels a sale
func (h *SaleHandler) CancelSale(ctx context.Context, req *salev1.CancelSaleRequest) (*salev1.SaleResponse, error) {
	userID := getUserIDFromContext(ctx)

	storeID, err := scopeStore(ctx, "")
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	err = h.service.CancelSale(ctx, req.Id, userID, storeID, req.Reason)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	detail, err := h.service.GetSale(ctx, req.Id, storeID)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	metadata, _ := json.Marshal(map[string]string{"invoice_number": detail.Sale.InvoiceNumber, "reason": req.Reason})
	h.logs.Log(ctx, "CANCEL", "sales", req.Id, string(metadata))

	return &salev1.SaleResponse{
		Sale: toProtoSale(&detail.Sale, h.repos),
	}, nil
}

// RefundSale refunds a sale
func (h *SaleHandler) RefundSale(ctx context.Context, req *salev1.RefundSaleRequest) (*salev1.SaleResponse, error) {
	userID := getUserIDFromContext(ctx)

	storeID, err := scopeStore(ctx, "")
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	before, err := h.service.GetSale(ctx, req.Id, storeID)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	qrisRefund := appliedPaymentAmount(before.Payments, before.Sale.GrandTotal, "QRIS")
	providerRefundID := ""
	if qrisRefund > 0 {
		if h.gateway == nil {
			return nil, apperror.MapError(apperror.Wrap(apperror.ErrFailedPrecondition, "Payment provider refund is unavailable", nil)).GRPCStatus().Err()
		}
		providerRefundID, err = h.gateway.RefundPaidSale(ctx, req.Id, storeID, qrisRefund, req.Reason)
		if err != nil {
			return nil, apperror.MapError(err).GRPCStatus().Err()
		}
	}
	err = h.service.RefundSale(ctx, req.Id, userID, storeID, req.Reason, providerRefundID)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	detail, err := h.service.GetSale(ctx, req.Id, storeID)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	metadata, _ := json.Marshal(map[string]string{"invoice_number": detail.Sale.InvoiceNumber, "reason": req.Reason})
	h.logs.Log(ctx, "REFUND", "sales", req.Id, string(metadata))

	return &salev1.SaleResponse{
		Sale: toProtoSale(&detail.Sale, h.repos),
	}, nil
}

func appliedPaymentAmount(payments []gormdb.Payment, total float64, method string) float64 {
	remaining, applied := total, 0.0
	for _, payment := range payments {
		if remaining <= 0 {
			break
		}
		amount := payment.Amount
		if amount > remaining {
			amount = remaining
		}
		if payment.PaymentMethod == method {
			applied += amount
		}
		remaining -= amount
	}
	return applied
}

func (h *SaleHandler) MoveSaleTable(ctx context.Context, req *salev1.MoveSaleTableRequest) (*salev1.MoveSaleTableResponse, error) {
	storeID, err := scopeStore(ctx, "")
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	before, err := h.service.GetSale(ctx, req.Id, storeID)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	updated, err := h.service.MoveSaleTable(ctx, req.Id, req.TableId, storeID)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	metadata, _ := json.Marshal(map[string]string{"from_table_id": uuidPtrString(before.Sale.TableID), "to_table_id": req.TableId, "table_no": updated.TableNo})
	h.logs.Log(ctx, "UPDATE", "sales", req.Id, string(metadata))
	return &salev1.MoveSaleTableResponse{Sale: toProtoSale(updated, h.repos)}, nil
}

func (h *SaleHandler) MergePendingSales(ctx context.Context, req *salev1.MergePendingSalesRequest) (*salev1.MergePendingSalesResponse, error) {
	storeID, err := scopeStore(ctx, "")
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	merged, err := h.service.MergePendingSales(ctx, req.TargetId, req.SourceId, storeID, req.Reason)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	metadata, _ := json.Marshal(map[string]string{"source_sale_id": req.SourceId, "reason": req.Reason})
	h.logs.Log(ctx, "UPDATE", "sales", req.TargetId, string(metadata))
	h.logs.Log(ctx, "CANCEL", "sales", req.SourceId, string(metadata))
	return &salev1.MergePendingSalesResponse{Sale: toProtoSale(merged, h.repos)}, nil
}

func (h *SaleHandler) SplitPendingSale(ctx context.Context, req *salev1.SplitPendingSaleRequest) (*salev1.SplitPendingSaleResponse, error) {
	storeID, err := scopeStore(ctx, "")
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	selections := make([]sale.SplitItemInput, 0, len(req.Items))
	for _, item := range req.Items {
		if item != nil {
			selections = append(selections, sale.SplitItemInput{SaleItemID: item.SaleItemId, Quantity: item.Quantity})
		}
	}
	created, err := h.service.SplitPendingSale(ctx, req.Id, storeID, getUserIDFromContext(ctx), selections)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	metadata, _ := json.Marshal(map[string]string{"parent_sale_id": req.Id, "child_sale_id": created.ID.String()})
	h.logs.Log(ctx, "CREATE", "sales", created.ID.String(), string(metadata))
	h.logs.Log(ctx, "UPDATE", "sales", req.Id, string(metadata))
	return &salev1.SplitPendingSaleResponse{Sale: toProtoSale(created, h.repos)}, nil
}

// toProtoSale converts a GORM Sale to proto Sale
func toProtoSale(s *gormdb.Sale, repos *repository.Repositories) *salev1.Sale {
	proto := &salev1.Sale{
		Id:                   s.ID.String(),
		InvoiceNumber:        s.InvoiceNumber,
		StoreId:              s.StoreID.String(),
		CashierId:            s.CashierID.String(),
		CustomerId:           customerIDStr(s.CustomerID),
		Notes:                strPtrVal(s.Notes),
		TableNo:              s.TableNo,
		OrderChannel:         s.OrderChannel,
		TableId:              uuidPtrString(s.TableID),
		ServiceCharge:        s.ServiceCharge,
		ServiceChargeRate:    s.ServiceChargeRate,
		TaxRate:              s.TaxRate,
		DiscountType:         s.DiscountType,
		ParentSaleId:         uuidPtrString(s.ParentSaleID),
		CancelReason:         strPtrVal(s.CancelReason),
		RefundReason:         strPtrVal(s.RefundReason),
		ServiceChargeTaxable: s.ServiceChargeTaxable,
		Subtotal:             s.Subtotal,
		Discount:             s.Discount,
		Tax:                  s.Tax,
		GrandTotal:           s.GrandTotal,
		Status:               s.Status,
		OrderSource:          s.OrderSource,
		CreatedAt:            s.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		UpdatedAt:            s.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}

	// Load store name
	if repos != nil {
		var store gormdb.Store
		if err := repos.DB().Where("id = ?", s.StoreID).First(&store).Error; err == nil {
			proto.StoreName = store.Name
		}

		// Load cashier name
		var cashier gormdb.User
		if err := repos.DB().Where("id = ?", s.CashierID).First(&cashier).Error; err == nil {
			proto.CashierName = cashier.FullName
		}

		// Load customer name
		if s.CustomerID != uuid.Nil {
			var customer gormdb.Customer
			if err := repos.DB().Where("id = ?", s.CustomerID).First(&customer).Error; err == nil {
				proto.CustomerName = customer.Name
			}
		}

		// Count items
		var itemCount int64
		repos.DB().Model(&gormdb.SaleItem{}).Where("sale_id = ?", s.ID).Select("COALESCE(SUM(quantity), 0)").Scan(&itemCount)
		proto.ItemCount = int32(itemCount)
	}

	return proto
}

// customerIDStr returns the customer ID string, or empty when the sale has no
// customer (NULL in the database maps to the zero UUID).
func customerIDStr(id uuid.UUID) string {
	if id == uuid.Nil {
		return ""
	}
	return id.String()
}

// toProtoSaleDetail converts a SaleDetail to proto SaleDetailResponse
func toProtoSaleDetail(detail *sale.SaleDetail, repos *repository.Repositories) *salev1.SaleDetailResponse {
	protoSale := toProtoSale(&detail.Sale, repos)

	// Convert items
	items := make([]*salev1.SaleItem, 0, len(detail.Items))
	for _, item := range detail.Items {
		protoItem := &salev1.SaleItem{
			Id:        item.ID.String(),
			SaleId:    item.SaleID.String(),
			ProductId: item.ProductID.String(),
			SkuId:     uuidPtrString(item.ProductSKUID),
			Quantity:  item.Quantity,
			UnitPrice: item.UnitPrice,
			Discount:  item.Discount,
			Subtotal:  item.Subtotal,
			CreatedAt: item.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		}

		// Load product name
		if repos != nil {
			var product gormdb.Product
			if err := repos.DB().Where("id = ? AND store_id = ?", item.ProductID, item.StoreID).First(&product).Error; err == nil {
				protoItem.ProductName = product.Name
			}
			if item.ProductSKUID != nil {
				var sku gormdb.ProductSKU
				if err := repos.DB().Where("id = ? AND store_id = ?", *item.ProductSKUID, item.StoreID).First(&sku).Error; err == nil {
					protoItem.SkuCode = sku.SKU
					protoItem.Variant = sku.Variant
				}
			}
		}

		items = append(items, protoItem)
	}

	// Convert payments
	payments := make([]*salev1.Payment, 0, len(detail.Payments))
	for _, p := range detail.Payments {
		payments = append(payments, &salev1.Payment{
			Id:            p.ID.String(),
			SaleId:        p.SaleID.String(),
			PaymentMethod: p.PaymentMethod,
			Amount:        p.Amount,
			CashReceived:  p.CashReceived,
			ChangeAmount:  p.ChangeAmount,
			Reference:     p.Reference,
			PaidAt:        p.PaidAt.Format("2006-01-02T15:04:05Z07:00"),
		})
	}
	return &salev1.SaleDetailResponse{
		Sale:       protoSale,
		Items:      items,
		Payments:   payments,
		AmountPaid: detail.AmountPaid,
		Change:     detail.Change,
	}
}

func uuidPtrString(id *uuid.UUID) string {
	if id == nil || *id == uuid.Nil {
		return ""
	}
	return id.String()
}

// strPtrVal dereferences a *string, returning "" for nil.
func strPtrVal(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
