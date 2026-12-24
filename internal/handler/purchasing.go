package handler

import (
	"context"
	"strings"
	"time"

	purchasingv1 "apiPos/gen/purchasing/v1"
	"apiPos/internal/apperror"
	"apiPos/internal/auth"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/purchasing"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type PurchasingHandler struct {
	purchasingv1.UnimplementedPurchasingServiceServer
	service *purchasing.Service
	logs    *ActivityLogger
}

func NewPurchasingHandler(service *purchasing.Service, logs *ActivityLogger) *PurchasingHandler {
	return &PurchasingHandler{service: service, logs: logs}
}

func (h *PurchasingHandler) scope(ctx context.Context) (uuid.UUID, uuid.UUID, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return uuid.Nil, uuid.Nil, apperror.MapError(err).GRPCStatus().Err()
	}
	storeID, err := uuid.Parse(store)
	if err != nil {
		return uuid.Nil, uuid.Nil, apperror.MapError(apperror.ErrUnauthorized).GRPCStatus().Err()
	}
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return uuid.Nil, uuid.Nil, apperror.MapError(apperror.ErrUnauthorized).GRPCStatus().Err()
	}
	userID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return uuid.Nil, uuid.Nil, apperror.MapError(apperror.ErrUnauthorized).GRPCStatus().Err()
	}
	return storeID, userID, nil
}
func (h *PurchasingHandler) store(ctx context.Context) (uuid.UUID, error) {
	storeID, _, err := h.scope(ctx)
	return storeID, err
}
func mapped(err error) error                       { return apperror.MapError(err).GRPCStatus().Err() }
func timeProto(t time.Time) *timestamppb.Timestamp { return timestamppb.New(t) }
func timeProtoPtr(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}
func emptyString(v *uuid.UUID) string {
	if v == nil {
		return ""
	}
	return v.String()
}

func supplierToProto(row *gormdb.Supplier) *purchasingv1.Supplier {
	return &purchasingv1.Supplier{Id: row.ID.String(), Code: row.Code, Name: row.Name, Email: row.Email, Phone: row.Phone, Address: row.Address, TaxNumber: row.TaxNumber, IsActive: row.IsActive, CreatedAt: timeProto(row.CreatedAt), UpdatedAt: timeProto(row.UpdatedAt)}
}
func priceToProto(row *gormdb.SupplierPrice) *purchasingv1.SupplierPrice {
	return &purchasingv1.SupplierPrice{Id: row.ID.String(), SupplierId: row.SupplierID.String(), ProductSkuId: row.ProductSKUID.String(), SupplierItemCode: row.SupplierItemCode, PurchaseUnit: row.PurchaseUnit, StockUnitsPerPurchaseUnit: row.StockUnitsPerPurchaseUnit, UnitPrice: row.UnitPrice.InexactFloat64(), UpdatedAt: timeProto(row.UpdatedAt)}
}
func requestToProto(row *gormdb.PurchaseRequest) *purchasingv1.PurchaseRequest {
	items := make([]*purchasingv1.PurchaseRequestItem, 0, len(row.Items))
	for _, item := range row.Items {
		items = append(items, &purchasingv1.PurchaseRequestItem{Id: item.ID.String(), ProductSkuId: item.ProductSKUID.String(), RequestedStockQty: item.RequestedStockQty, Note: item.Note})
	}
	return &purchasingv1.PurchaseRequest{Id: row.ID.String(), RequestNumber: row.RequestNumber, SupplierId: emptyString(row.SupplierID), RequestedBy: row.RequestedBy.String(), Status: row.Status, Note: row.Note, SubmittedAt: timeProtoPtr(row.SubmittedAt), ApprovedBy: emptyString(row.ApprovedBy), ApprovedAt: timeProtoPtr(row.ApprovedAt), RejectionReason: row.RejectionReason, Items: items, CreatedAt: timeProto(row.CreatedAt), UpdatedAt: timeProto(row.UpdatedAt)}
}
func orderToProto(row *gormdb.PurchaseOrder) *purchasingv1.PurchaseOrder {
	items := make([]*purchasingv1.PurchaseOrderItem, 0, len(row.Items))
	for _, item := range row.Items {
		items = append(items, &purchasingv1.PurchaseOrderItem{Id: item.ID.String(), ProductSkuId: item.ProductSKUID.String(), OrderQty: item.OrderQty, PurchaseUnit: item.PurchaseUnit, StockUnitsPerPurchaseUnit: item.StockUnitsPerPurchaseUnit, UnitPrice: item.UnitPrice.InexactFloat64()})
	}
	return &purchasingv1.PurchaseOrder{Id: row.ID.String(), PurchaseRequestId: row.PurchaseRequestID.String(), SupplierId: row.SupplierID.String(), PoNumber: row.PONumber, Status: row.Status, OrderedAt: timeProto(row.OrderedAt), Note: row.Note, Items: items, CreatedAt: timeProto(row.CreatedAt)}
}
func receiptToProto(row *gormdb.GoodsReceipt) *purchasingv1.GoodsReceipt {
	items := make([]*purchasingv1.GoodsReceiptItem, 0, len(row.Items))
	for _, item := range row.Items {
		expiry := ""
		if item.ExpiryDate != nil {
			expiry = item.ExpiryDate.Format("2006-01-02")
		}
		items = append(items, &purchasingv1.GoodsReceiptItem{Id: item.ID.String(), PurchaseOrderItemId: item.PurchaseOrderItemID.String(), ReceivedQty: item.ReceivedQty, AcceptedQty: item.AcceptedQty, DamagedQty: item.DamagedQty, BatchNumber: item.BatchNumber, ExpiryDate: expiry})
	}
	return &purchasingv1.GoodsReceipt{Id: row.ID.String(), PurchaseOrderId: row.PurchaseOrderID.String(), ReceiptNumber: row.ReceiptNumber, Status: row.Status, ReceivedBy: row.ReceivedBy.String(), ReceivedAt: timeProto(row.ReceivedAt), Note: row.Note, Items: items, CreatedAt: timeProto(row.CreatedAt)}
}
func invoiceToProto(row *gormdb.SupplierInvoice, paid decimal.Decimal) *purchasingv1.SupplierInvoice {
	items := make([]*purchasingv1.SupplierInvoiceItem, 0, len(row.Items))
	for _, item := range row.Items {
		items = append(items, &purchasingv1.SupplierInvoiceItem{Id: item.ID.String(), GoodsReceiptItemId: item.GoodsReceiptItemID.String(), InvoiceQty: item.InvoiceQty, UnitPrice: item.UnitPrice.InexactFloat64()})
	}
	due := ""
	if row.DueDate != nil {
		due = row.DueDate.Format("2006-01-02")
	}
	return &purchasingv1.SupplierInvoice{Id: row.ID.String(), SupplierId: row.SupplierID.String(), InvoiceNumber: row.InvoiceNumber, InvoiceDate: row.InvoiceDate.Format("2006-01-02"), DueDate: due, Subtotal: row.Subtotal.InexactFloat64(), TaxAmount: row.TaxAmount.InexactFloat64(), TotalAmount: row.TotalAmount.InexactFloat64(), Status: row.Status, PaymentStatus: purchasingInvoiceStatus(row, paid), Items: items, PostedAt: timeProtoPtr(row.PostedAt), CreatedAt: timeProto(row.CreatedAt)}
}
func purchasingInvoiceStatus(row *gormdb.SupplierInvoice, paid decimal.Decimal) string {
	if row.Status != purchasing.InvoicePosted {
		return row.Status
	}
	if paid.IsZero() {
		return "UNPAID"
	}
	if paid.GreaterThanOrEqual(row.TotalAmount) {
		return "PAID"
	}
	return "PARTIAL"
}
func paymentToProto(row *gormdb.SupplierPayment) *purchasingv1.SupplierPayment {
	allocations := make([]*purchasingv1.SupplierPaymentAllocation, 0, len(row.Allocations))
	allocated := decimal.Zero
	for _, item := range row.Allocations {
		allocations = append(allocations, &purchasingv1.SupplierPaymentAllocation{Id: item.ID.String(), SupplierInvoiceId: item.SupplierInvoiceID.String(), Amount: item.Amount.InexactFloat64(), CreatedAt: timeProto(item.CreatedAt)})
		allocated = allocated.Add(item.Amount)
	}
	return &purchasingv1.SupplierPayment{Id: row.ID.String(), SupplierId: row.SupplierID.String(), PaymentMethod: row.PaymentMethod, Amount: row.Amount.InexactFloat64(), Reference: row.Reference, PaidAt: timeProto(row.PaidAt), CreatedBy: row.CreatedBy.String(), Note: row.Note, Allocations: allocations, UnallocatedAmount: row.Amount.Sub(allocated).InexactFloat64()}
}
func requestItems(rows []*purchasingv1.PurchaseRequestItem) []purchasing.RequestItemInput {
	items := make([]purchasing.RequestItemInput, 0, len(rows))
	for _, row := range rows {
		if row != nil {
			items = append(items, purchasing.RequestItemInput{ProductSKUID: row.ProductSkuId, RequestedStockQty: row.RequestedStockQty, Note: row.Note})
		}
	}
	return items
}
func receiptItems(rows []*purchasingv1.GoodsReceiptItem) []purchasing.ReceiptItemInput {
	items := make([]purchasing.ReceiptItemInput, 0, len(rows))
	for _, row := range rows {
		if row != nil {
			items = append(items, purchasing.ReceiptItemInput{PurchaseOrderItemID: row.PurchaseOrderItemId, ReceivedQty: row.ReceivedQty, AcceptedQty: row.AcceptedQty, DamagedQty: row.DamagedQty, BatchNumber: row.BatchNumber, ExpiryDate: row.ExpiryDate})
		}
	}
	return items
}
func invoiceItems(rows []*purchasingv1.SupplierInvoiceItem) []purchasing.InvoiceItemInput {
	items := make([]purchasing.InvoiceItemInput, 0, len(rows))
	for _, row := range rows {
		if row != nil {
			items = append(items, purchasing.InvoiceItemInput{GoodsReceiptItemID: row.GoodsReceiptItemId, InvoiceQty: row.InvoiceQty, UnitPrice: row.UnitPrice})
		}
	}
	return items
}

func (h *PurchasingHandler) CreateSupplier(ctx context.Context, req *purchasingv1.CreateSupplierRequest) (*purchasingv1.SupplierResponse, error) {
	storeID, _, err := h.scope(ctx)
	if err != nil {
		return nil, err
	}
	if req.Supplier == nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	in := req.Supplier
	row, err := h.service.CreateSupplier(ctx, storeID, purchasing.SupplierInput{Code: in.Code, Name: in.Name, Email: in.Email, Phone: in.Phone, Address: in.Address, TaxNumber: in.TaxNumber, IsActive: true})
	if err != nil {
		return nil, mapped(err)
	}
	h.logs.LogJSON(ctx, "CREATE", "suppliers", row.ID.String(), row)
	return &purchasingv1.SupplierResponse{Supplier: supplierToProto(row)}, nil
}
func (h *PurchasingHandler) UpdateSupplier(ctx context.Context, req *purchasingv1.UpdateSupplierRequest) (*purchasingv1.SupplierResponse, error) {
	storeID, _, err := h.scope(ctx)
	if err != nil {
		return nil, err
	}
	if req.Supplier == nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	in := req.Supplier
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row, err := h.service.UpdateSupplier(ctx, storeID, id, purchasing.SupplierInput{Code: in.Code, Name: in.Name, Email: in.Email, Phone: in.Phone, Address: in.Address, TaxNumber: in.TaxNumber, IsActive: in.IsActive})
	if err != nil {
		return nil, mapped(err)
	}
	h.logs.LogJSON(ctx, "UPDATE", "suppliers", row.ID.String(), row)
	return &purchasingv1.SupplierResponse{Supplier: supplierToProto(row)}, nil
}
func (h *PurchasingHandler) GetSupplier(ctx context.Context, req *purchasingv1.GetSupplierRequest) (*purchasingv1.SupplierResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row, err := h.service.GetSupplier(ctx, storeID, id)
	if err != nil {
		return nil, mapped(err)
	}
	return &purchasingv1.SupplierResponse{Supplier: supplierToProto(row)}, nil
}
func (h *PurchasingHandler) ListSuppliers(ctx context.Context, req *purchasingv1.ListSuppliersRequest) (*purchasingv1.ListSuppliersResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	rows, total, page, perPage, err := h.service.ListSuppliers(ctx, storeID, req.Search, req.IsActive, req.Page, req.PerPage)
	if err != nil {
		return nil, mapped(err)
	}
	result := &purchasingv1.ListSuppliersResponse{TotalCount: total, Page: page, PerPage: perPage}
	for i := range rows {
		result.Suppliers = append(result.Suppliers, supplierToProto(&rows[i]))
	}
	return result, nil
}
func (h *PurchasingHandler) UpsertSupplierPrice(ctx context.Context, req *purchasingv1.SupplierPriceRequest) (*purchasingv1.SupplierPriceResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	supplierID, e1 := uuid.Parse(req.SupplierId)
	skuID, e2 := uuid.Parse(req.ProductSkuId)
	if e1 != nil || e2 != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row, err := h.service.UpsertSupplierPrice(ctx, storeID, supplierID, skuID, req.SupplierItemCode, req.PurchaseUnit, req.StockUnitsPerPurchaseUnit, req.UnitPrice)
	if err != nil {
		return nil, mapped(err)
	}
	h.logs.LogJSON(ctx, "UPDATE", "supplier_prices", row.ID.String(), row)
	return &purchasingv1.SupplierPriceResponse{Price: priceToProto(row)}, nil
}
func (h *PurchasingHandler) ListSupplierPrices(ctx context.Context, req *purchasingv1.ListSupplierPricesRequest) (*purchasingv1.ListSupplierPricesResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	supplierID, err := uuid.Parse(req.SupplierId)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	rows, total, page, perPage, err := h.service.ListSupplierPrices(ctx, storeID, supplierID, req.Page, req.PerPage)
	if err != nil {
		return nil, mapped(err)
	}
	result := &purchasingv1.ListSupplierPricesResponse{TotalCount: total, Page: page, PerPage: perPage}
	for i := range rows {
		result.Prices = append(result.Prices, priceToProto(&rows[i]))
	}
	return result, nil
}

func (h *PurchasingHandler) CreatePurchaseRequest(ctx context.Context, req *purchasingv1.CreatePurchaseRequestRequest) (*purchasingv1.PurchaseRequestResponse, error) {
	storeID, userID, err := h.scope(ctx)
	if err != nil {
		return nil, err
	}
	if req.Request == nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row := req.Request
	result, err := h.service.CreatePurchaseRequest(ctx, storeID, userID, row.SupplierId, row.Note, requestItems(row.Items))
	if err != nil {
		return nil, mapped(err)
	}
	h.logs.LogJSON(ctx, "CREATE", "purchase_requests", result.ID.String(), result)
	return &purchasingv1.PurchaseRequestResponse{Request: requestToProto(result)}, nil
}
func (h *PurchasingHandler) UpdatePurchaseRequest(ctx context.Context, req *purchasingv1.UpdatePurchaseRequestRequest) (*purchasingv1.PurchaseRequestResponse, error) {
	storeID, userID, err := h.scope(ctx)
	if err != nil {
		return nil, err
	}
	if req.Request == nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row := req.Request
	result, err := h.service.UpdatePurchaseRequest(ctx, storeID, userID, id, row.SupplierId, row.Note, requestItems(row.Items))
	if err != nil {
		return nil, mapped(err)
	}
	h.logs.LogJSON(ctx, "UPDATE", "purchase_requests", result.ID.String(), result)
	return &purchasingv1.PurchaseRequestResponse{Request: requestToProto(result)}, nil
}
func (h *PurchasingHandler) requestAction(ctx context.Context, idString, action, reason string) (*purchasingv1.PurchaseRequestResponse, error) {
	storeID, userID, err := h.scope(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(idString)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row, err := h.service.TransitionPurchaseRequest(ctx, storeID, userID, id, action, reason)
	if err != nil {
		return nil, mapped(err)
	}
	h.logs.LogJSON(ctx, strings.ToUpper(action), "purchase_requests", row.ID.String(), row)
	return &purchasingv1.PurchaseRequestResponse{Request: requestToProto(row)}, nil
}
func (h *PurchasingHandler) SubmitPurchaseRequest(ctx context.Context, req *purchasingv1.PurchaseRequestIDRequest) (*purchasingv1.PurchaseRequestResponse, error) {
	return h.requestAction(ctx, req.Id, "submit", "")
}
func (h *PurchasingHandler) ApprovePurchaseRequest(ctx context.Context, req *purchasingv1.PurchaseRequestIDRequest) (*purchasingv1.PurchaseRequestResponse, error) {
	return h.requestAction(ctx, req.Id, "approve", "")
}
func (h *PurchasingHandler) RejectPurchaseRequest(ctx context.Context, req *purchasingv1.RejectPurchaseRequestRequest) (*purchasingv1.PurchaseRequestResponse, error) {
	return h.requestAction(ctx, req.Id, "reject", req.Reason)
}
func (h *PurchasingHandler) GetPurchaseRequest(ctx context.Context, req *purchasingv1.PurchaseRequestIDRequest) (*purchasingv1.PurchaseRequestResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row, err := h.service.GetPurchaseRequest(ctx, storeID, id)
	if err != nil {
		return nil, mapped(err)
	}
	return &purchasingv1.PurchaseRequestResponse{Request: requestToProto(row)}, nil
}
func (h *PurchasingHandler) ListPurchaseRequests(ctx context.Context, req *purchasingv1.ListPurchaseRequestsRequest) (*purchasingv1.ListPurchaseRequestsResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	rows, total, page, perPage, err := h.service.ListPurchaseRequests(ctx, storeID, req.Status, req.SupplierId, req.Page, req.PerPage)
	if err != nil {
		return nil, mapped(err)
	}
	result := &purchasingv1.ListPurchaseRequestsResponse{TotalCount: total, Page: page, PerPage: perPage}
	for i := range rows {
		result.Requests = append(result.Requests, requestToProto(&rows[i]))
	}
	return result, nil
}

func (h *PurchasingHandler) CreatePurchaseOrder(ctx context.Context, req *purchasingv1.CreatePurchaseOrderRequest) (*purchasingv1.PurchaseOrderResponse, error) {
	storeID, userID, err := h.scope(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.PurchaseRequestId)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row, err := h.service.CreatePurchaseOrder(ctx, storeID, userID, id, req.SupplierId, req.PoNumber, req.Note)
	if err != nil {
		return nil, mapped(err)
	}
	h.logs.LogJSON(ctx, "CREATE", "purchase_orders", row.ID.String(), row)
	return &purchasingv1.PurchaseOrderResponse{Order: orderToProto(row)}, nil
}
func (h *PurchasingHandler) GetPurchaseOrder(ctx context.Context, req *purchasingv1.PurchaseOrderIDRequest) (*purchasingv1.PurchaseOrderResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row, err := h.service.GetPurchaseOrder(ctx, storeID, id)
	if err != nil {
		return nil, mapped(err)
	}
	return &purchasingv1.PurchaseOrderResponse{Order: orderToProto(row)}, nil
}
func (h *PurchasingHandler) ListPurchaseOrders(ctx context.Context, req *purchasingv1.ListPurchaseOrdersRequest) (*purchasingv1.ListPurchaseOrdersResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	rows, total, page, perPage, err := h.service.ListPurchaseOrders(ctx, storeID, req.Status, req.SupplierId, req.Page, req.PerPage)
	if err != nil {
		return nil, mapped(err)
	}
	result := &purchasingv1.ListPurchaseOrdersResponse{TotalCount: total, Page: page, PerPage: perPage}
	for i := range rows {
		result.Orders = append(result.Orders, orderToProto(&rows[i]))
	}
	return result, nil
}
func (h *PurchasingHandler) CancelPurchaseOrder(ctx context.Context, req *purchasingv1.PurchaseOrderIDRequest) (*purchasingv1.PurchaseOrderResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row, err := h.service.CancelPurchaseOrder(ctx, storeID, id)
	if err != nil {
		return nil, mapped(err)
	}
	h.logs.LogJSON(ctx, "UPDATE", "purchase_orders", row.ID.String(), row)
	return &purchasingv1.PurchaseOrderResponse{Order: orderToProto(row)}, nil
}

func (h *PurchasingHandler) CreateGoodsReceipt(ctx context.Context, req *purchasingv1.CreateGoodsReceiptRequest) (*purchasingv1.GoodsReceiptResponse, error) {
	storeID, userID, err := h.scope(ctx)
	if err != nil {
		return nil, err
	}
	if req.Receipt == nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	input := req.Receipt
	orderID, err := uuid.Parse(input.PurchaseOrderId)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row, err := h.service.CreateGoodsReceipt(ctx, storeID, userID, orderID, input.ReceiptNumber, input.Note, receiptItems(input.Items))
	if err != nil {
		return nil, mapped(err)
	}
	h.logs.LogJSON(ctx, "CREATE", "goods_receipts", row.ID.String(), row)
	return &purchasingv1.GoodsReceiptResponse{Receipt: receiptToProto(row)}, nil
}
func (h *PurchasingHandler) UpdateGoodsReceipt(ctx context.Context, req *purchasingv1.UpdateGoodsReceiptRequest) (*purchasingv1.GoodsReceiptResponse, error) {
	storeID, _, err := h.scope(ctx)
	if err != nil {
		return nil, err
	}
	if req.Receipt == nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	id, e1 := uuid.Parse(req.Id)
	orderID, e2 := uuid.Parse(req.Receipt.PurchaseOrderId)
	if e1 != nil || e2 != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	in := req.Receipt
	row, err := h.service.UpdateGoodsReceipt(ctx, storeID, id, orderID, in.ReceiptNumber, in.Note, receiptItems(in.Items))
	if err != nil {
		return nil, mapped(err)
	}
	h.logs.LogJSON(ctx, "UPDATE", "goods_receipts", row.ID.String(), row)
	return &purchasingv1.GoodsReceiptResponse{Receipt: receiptToProto(row)}, nil
}
func (h *PurchasingHandler) PostGoodsReceipt(ctx context.Context, req *purchasingv1.GoodsReceiptIDRequest) (*purchasingv1.GoodsReceiptResponse, error) {
	storeID, _, err := h.scope(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row, err := h.service.PostGoodsReceipt(ctx, storeID, id)
	if err != nil {
		return nil, mapped(err)
	}
	h.logs.LogJSON(ctx, "POST", "goods_receipts", row.ID.String(), row)
	return &purchasingv1.GoodsReceiptResponse{Receipt: receiptToProto(row)}, nil
}
func (h *PurchasingHandler) GetGoodsReceipt(ctx context.Context, req *purchasingv1.GoodsReceiptIDRequest) (*purchasingv1.GoodsReceiptResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row, err := h.service.GetGoodsReceipt(ctx, storeID, id)
	if err != nil {
		return nil, mapped(err)
	}
	return &purchasingv1.GoodsReceiptResponse{Receipt: receiptToProto(row)}, nil
}
func (h *PurchasingHandler) ListGoodsReceipts(ctx context.Context, req *purchasingv1.ListGoodsReceiptsRequest) (*purchasingv1.ListGoodsReceiptsResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	rows, total, page, perPage, err := h.service.ListGoodsReceipts(ctx, storeID, req.PurchaseOrderId, req.Status, req.Page, req.PerPage)
	if err != nil {
		return nil, mapped(err)
	}
	result := &purchasingv1.ListGoodsReceiptsResponse{TotalCount: total, Page: page, PerPage: perPage}
	for i := range rows {
		result.Receipts = append(result.Receipts, receiptToProto(&rows[i]))
	}
	return result, nil
}

func (h *PurchasingHandler) CreateSupplierInvoice(ctx context.Context, req *purchasingv1.CreateSupplierInvoiceRequest) (*purchasingv1.SupplierInvoiceResponse, error) {
	storeID, userID, err := h.scope(ctx)
	if err != nil {
		return nil, err
	}
	if req.Invoice == nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	in := req.Invoice
	row, err := h.service.CreateSupplierInvoice(ctx, storeID, userID, in.SupplierId, in.InvoiceNumber, in.InvoiceDate, in.DueDate, in.TaxAmount, invoiceItems(in.Items))
	if err != nil {
		return nil, mapped(err)
	}
	h.logs.LogJSON(ctx, "CREATE", "supplier_invoices", row.ID.String(), row)
	return h.invoiceResponse(ctx, storeID, row), nil
}
func (h *PurchasingHandler) UpdateSupplierInvoice(ctx context.Context, req *purchasingv1.UpdateSupplierInvoiceRequest) (*purchasingv1.SupplierInvoiceResponse, error) {
	storeID, userID, err := h.scope(ctx)
	if err != nil {
		return nil, err
	}
	if req.Invoice == nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	in := req.Invoice
	row, err := h.service.UpdateSupplierInvoice(ctx, storeID, id, userID, in.SupplierId, in.InvoiceNumber, in.InvoiceDate, in.DueDate, in.TaxAmount, invoiceItems(in.Items))
	if err != nil {
		return nil, mapped(err)
	}
	h.logs.LogJSON(ctx, "UPDATE", "supplier_invoices", row.ID.String(), row)
	return h.invoiceResponse(ctx, storeID, row), nil
}
func (h *PurchasingHandler) PostSupplierInvoice(ctx context.Context, req *purchasingv1.SupplierInvoiceIDRequest) (*purchasingv1.SupplierInvoiceResponse, error) {
	storeID, userID, err := h.scope(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row, err := h.service.PostSupplierInvoice(ctx, storeID, userID, id)
	if err != nil {
		return nil, mapped(err)
	}
	h.logs.LogJSON(ctx, "POST", "supplier_invoices", row.ID.String(), row)
	return h.invoiceResponse(ctx, storeID, row), nil
}
func (h *PurchasingHandler) GetSupplierInvoice(ctx context.Context, req *purchasingv1.SupplierInvoiceIDRequest) (*purchasingv1.SupplierInvoiceResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row, err := h.service.GetSupplierInvoice(ctx, storeID, id)
	if err != nil {
		return nil, mapped(err)
	}
	return h.invoiceResponse(ctx, storeID, row), nil
}
func (h *PurchasingHandler) invoiceResponse(ctx context.Context, storeID uuid.UUID, row *gormdb.SupplierInvoice) *purchasingv1.SupplierInvoiceResponse {
	paid, err := h.service.InvoicePaidAmount(ctx, storeID, row.ID)
	if err != nil {
		paid = decimal.Zero
	}
	return &purchasingv1.SupplierInvoiceResponse{Invoice: invoiceToProto(row, paid)}
}
func (h *PurchasingHandler) ListSupplierInvoices(ctx context.Context, req *purchasingv1.ListSupplierInvoicesRequest) (*purchasingv1.ListSupplierInvoicesResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	rows, total, page, perPage, err := h.service.ListSupplierInvoices(ctx, storeID, req.SupplierId, req.Status, req.StartDate, req.EndDate, req.Page, req.PerPage)
	if err != nil {
		return nil, mapped(err)
	}
	result := &purchasingv1.ListSupplierInvoicesResponse{TotalCount: total, Page: page, PerPage: perPage}
	for i := range rows {
		paid, err := h.service.InvoicePaidAmount(ctx, storeID, rows[i].ID)
		if err != nil {
			return nil, mapped(err)
		}
		result.Invoices = append(result.Invoices, invoiceToProto(&rows[i], paid))
	}
	return result, nil
}

func (h *PurchasingHandler) CreateSupplierPayment(ctx context.Context, req *purchasingv1.CreateSupplierPaymentRequest) (*purchasingv1.SupplierPaymentResponse, error) {
	storeID, userID, err := h.scope(ctx)
	if err != nil {
		return nil, err
	}
	supplierID, err := uuid.Parse(req.SupplierId)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row, err := h.service.CreateSupplierPayment(ctx, storeID, userID, supplierID, req.PaymentMethod, req.Amount, req.Reference, req.PaidAt, req.Note)
	if err != nil {
		return nil, mapped(err)
	}
	h.logs.LogJSON(ctx, "CREATE", "supplier_payments", row.ID.String(), row)
	return &purchasingv1.SupplierPaymentResponse{Payment: paymentToProto(row)}, nil
}
func (h *PurchasingHandler) AllocateSupplierPayment(ctx context.Context, req *purchasingv1.AllocateSupplierPaymentRequest) (*purchasingv1.SupplierPaymentResponse, error) {
	storeID, _, err := h.scope(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	inputs := make([]purchasing.AllocationInput, 0, len(req.Allocations))
	for _, item := range req.Allocations {
		if item != nil {
			inputs = append(inputs, purchasing.AllocationInput{SupplierInvoiceID: item.SupplierInvoiceId, Amount: item.Amount})
		}
	}
	row, err := h.service.AllocateSupplierPayment(ctx, storeID, id, inputs)
	if err != nil {
		return nil, mapped(err)
	}
	h.logs.LogJSON(ctx, "UPDATE", "supplier_payments", row.ID.String(), row)
	return &purchasingv1.SupplierPaymentResponse{Payment: paymentToProto(row)}, nil
}
func (h *PurchasingHandler) GetSupplierPayment(ctx context.Context, req *purchasingv1.SupplierPaymentIDRequest) (*purchasingv1.SupplierPaymentResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	id, err := uuid.Parse(req.Id)
	if err != nil {
		return nil, mapped(apperror.ErrInvalidRequest)
	}
	row, err := h.service.GetSupplierPayment(ctx, storeID, id)
	if err != nil {
		return nil, mapped(err)
	}
	return &purchasingv1.SupplierPaymentResponse{Payment: paymentToProto(row)}, nil
}
func (h *PurchasingHandler) ListSupplierPayments(ctx context.Context, req *purchasingv1.ListSupplierPaymentsRequest) (*purchasingv1.ListSupplierPaymentsResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	rows, total, page, perPage, err := h.service.ListSupplierPayments(ctx, storeID, req.SupplierId, req.StartDate, req.EndDate, req.Page, req.PerPage)
	if err != nil {
		return nil, mapped(err)
	}
	result := &purchasingv1.ListSupplierPaymentsResponse{TotalCount: total, Page: page, PerPage: perPage}
	for i := range rows {
		result.Payments = append(result.Payments, paymentToProto(&rows[i]))
	}
	return result, nil
}

func (h *PurchasingHandler) GetSupplierBalances(ctx context.Context, req *purchasingv1.PurchasingReportRequest) (*purchasingv1.SupplierBalancesResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	rows, total, page, perPage, err := h.service.SupplierBalances(ctx, storeID, req.SupplierId, req.StartDate, req.EndDate, req.Page, req.PerPage)
	if err != nil {
		return nil, mapped(err)
	}
	subledger, ledger, difference, err := h.service.ReconcilePayables(ctx, storeID)
	if err != nil {
		return nil, mapped(err)
	}
	result := &purchasingv1.SupplierBalancesResponse{TotalCount: total, Page: page, PerPage: perPage, StoreSubledgerTotal: subledger, StoreGlPayablesBalance: ledger, ReconciliationDifference: difference}
	for _, row := range rows {
		result.Balances = append(result.Balances, &purchasingv1.SupplierBalance{SupplierId: row.SupplierID.String(), SupplierName: row.SupplierName, Invoiced: row.Invoiced, Paid: row.Paid, Outstanding: row.Outstanding, UnallocatedCredit: row.UnallocatedCredit})
	}
	return result, nil
}
func (h *PurchasingHandler) GetPurchasingSummary(ctx context.Context, req *purchasingv1.PurchasingReportRequest) (*purchasingv1.PurchasingSummaryResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	row, err := h.service.PurchasingSummary(ctx, storeID, req.SupplierId, req.StartDate, req.EndDate)
	if err != nil {
		return nil, mapped(err)
	}
	return &purchasingv1.PurchasingSummaryResponse{Summary: &purchasingv1.PurchasingSummary{OrderedAmount: row.OrderedAmount, OrderedUnits: row.OrderedUnits, ReceivedUnits: row.ReceivedUnits, DamagedUnits: row.DamagedUnits, OutstandingUnits: row.OutstandingUnits, InvoicedAmount: row.InvoicedAmount, PaidAmount: row.PaidAmount}}, nil
}
func (h *PurchasingHandler) GetDueInvoices(ctx context.Context, req *purchasingv1.PurchasingReportRequest) (*purchasingv1.DueInvoicesResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	rows, total, page, perPage, err := h.service.DueInvoices(ctx, storeID, req.StartDate, req.EndDate, req.Page, req.PerPage)
	if err != nil {
		return nil, mapped(err)
	}
	result := &purchasingv1.DueInvoicesResponse{TotalCount: total, Page: page, PerPage: perPage}
	for _, row := range rows {
		result.Invoices = append(result.Invoices, &purchasingv1.DueInvoice{InvoiceId: row.Invoice.ID.String(), SupplierId: row.Invoice.SupplierID.String(), SupplierName: row.SupplierName, InvoiceNumber: row.Invoice.InvoiceNumber, DueDate: row.Invoice.DueDate.Format("2006-01-02"), TotalAmount: row.Invoice.TotalAmount.InexactFloat64(), PaidAmount: row.Paid.InexactFloat64(), Balance: row.Invoice.TotalAmount.Sub(row.Paid).InexactFloat64()})
	}
	return result, nil
}
func (h *PurchasingHandler) GetSupplierPurchaseReport(ctx context.Context, req *purchasingv1.PurchasingReportRequest) (*purchasingv1.SupplierPurchaseReportResponse, error) {
	storeID, err := h.store(ctx)
	if err != nil {
		return nil, err
	}
	rows, total, page, perPage, err := h.service.SupplierPurchaseReport(ctx, storeID, req.SupplierId, req.StartDate, req.EndDate, req.Page, req.PerPage)
	if err != nil {
		return nil, mapped(err)
	}
	result := &purchasingv1.SupplierPurchaseReportResponse{TotalCount: total, Page: page, PerPage: perPage}
	for _, row := range rows {
		result.Suppliers = append(result.Suppliers, &purchasingv1.SupplierPurchaseReport{SupplierId: row.SupplierID.String(), SupplierName: row.SupplierName, OrderedUnits: row.OrderedUnits, ReceivedUnits: row.ReceivedUnits, DamagedUnits: row.DamagedUnits, OutstandingUnits: row.OutstandingUnits, OrderedAmount: row.OrderedAmount})
	}
	return result, nil
}
