package purchasing

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"apiPos/internal/accounting"
	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/pkg/validation"
)

const (
	RequestDraft     = "DRAFT"
	RequestSubmitted = "SUBMITTED"
	RequestApproved  = "APPROVED"
	RequestRejected  = "REJECTED"
	RequestOrdered   = "ORDERED"
	ReceiptDraft     = "DRAFT"
	ReceiptPosted    = "POSTED"
	InvoiceDraft     = "DRAFT"
	InvoicePosted    = "POSTED"
	PaymentCash      = "CASH"
	PaymentBank      = "BANK_TRANSFER"
	PaymentCard      = "CARD"
	PaymentEWallet   = "EWALLET"
	PaymentOther     = "OTHER"
)

type Service struct {
	db      *gorm.DB
	posting *accounting.PostingService
}

func NewService(db *gorm.DB, posting *accounting.PostingService) *Service {
	return &Service{db: db, posting: posting}
}

type SupplierInput struct {
	Code, Name, Email, Phone, Address, TaxNumber string
	IsActive                                     bool
}
type RequestItemInput struct {
	ProductSKUID      string
	RequestedStockQty int32
	Note              string
}
type ReceiptItemInput struct {
	PurchaseOrderItemID                  string
	ReceivedQty, AcceptedQty, DamagedQty int32
	BatchNumber, ExpiryDate              string
}
type InvoiceItemInput struct {
	GoodsReceiptItemID string
	InvoiceQty         int32
	UnitPrice          float64
}
type AllocationInput struct {
	SupplierInvoiceID string
	Amount            float64
}

func parseID(value, field string) (uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(value))
	if err != nil {
		return uuid.Nil, apperror.Wrap(apperror.ErrInvalidRequest, "invalid "+field, nil)
	}
	return id, nil
}
func dbFailure(message string, err error) error {
	return apperror.Wrap(apperror.ErrInternal, message, err)
}
func notFound(message string, err error) error {
	return apperror.Wrap(apperror.ErrNotFound, message, err)
}
func lookupFailure(message string, err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return notFound(message, nil)
	}
	return dbFailure("failed to load purchasing record", err)
}
func invalid(message string) error { return apperror.Wrap(apperror.ErrInvalidRequest, message, nil) }
func failed(message string) error  { return apperror.Wrap(apperror.ErrFailedPrecondition, message, nil) }
func page(page, perPage int32) (int32, int32, int) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}
	return page, perPage, int((page - 1) * perPage)
}
func money(value float64) (decimal.Decimal, error) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return decimal.Zero, invalid("amount must be finite")
	}
	return decimal.NewFromFloat(value).Round(2), nil
}
func purchaseOrderQty(stockQty, factor int32) (int32, error) {
	if stockQty <= 0 || factor <= 0 {
		return 0, invalid("requested stock quantity and unit conversion must be positive")
	}
	qty := (int64(stockQty) + int64(factor) - 1) / int64(factor)
	return int32(qty), nil
}
func generatedNumber(prefix string) string {
	return prefix + "-" + time.Now().Format("20060102") + "-" + strings.ToUpper(uuid.NewString()[:8])
}
func date(value string, optional bool) (*time.Time, error) {
	if strings.TrimSpace(value) == "" {
		if optional {
			return nil, nil
		}
		return nil, invalid("date is required")
	}
	d, err := time.Parse("2006-01-02", value)
	if err != nil {
		return nil, invalid("date must use YYYY-MM-DD")
	}
	return &d, nil
}

func (s *Service) CreateSupplier(ctx context.Context, storeID uuid.UUID, in SupplierInput) (*gormdb.Supplier, error) {
	in.Code, in.Name = strings.TrimSpace(in.Code), strings.TrimSpace(in.Name)
	if in.Code == "" || in.Name == "" {
		return nil, invalid("supplier code and name are required")
	}
	in.Email = strings.TrimSpace(in.Email)
	if in.Email != "" && (len(in.Email) > 150 || !validation.Email(in.Email)) {
		return nil, invalid("supplier email must be a valid email address")
	}
	row := &gormdb.Supplier{StoreID: storeID, Code: in.Code, Name: in.Name, Email: strings.TrimSpace(in.Email), Phone: strings.TrimSpace(in.Phone), Address: strings.TrimSpace(in.Address), TaxNumber: strings.TrimSpace(in.TaxNumber), IsActive: in.IsActive}
	if err := s.db.WithContext(ctx).Create(row).Error; err != nil {
		return nil, dbFailure("failed to create supplier", err)
	}
	return row, nil
}

func (s *Service) UpdateSupplier(ctx context.Context, storeID, id uuid.UUID, in SupplierInput) (*gormdb.Supplier, error) {
	var row gormdb.Supplier
	if err := s.db.WithContext(ctx).Where("store_id = ? AND id = ?", storeID, id).First(&row).Error; err != nil {
		return nil, lookupFailure("supplier not found", err)
	}
	if strings.TrimSpace(in.Code) == "" || strings.TrimSpace(in.Name) == "" {
		return nil, invalid("supplier code and name are required")
	}
	in.Email = strings.TrimSpace(in.Email)
	if in.Email != "" && (len(in.Email) > 150 || !validation.Email(in.Email)) {
		return nil, invalid("supplier email must be a valid email address")
	}
	row.Code, row.Name = strings.TrimSpace(in.Code), strings.TrimSpace(in.Name)
	row.Email, row.Phone, row.Address, row.TaxNumber, row.IsActive = strings.TrimSpace(in.Email), strings.TrimSpace(in.Phone), strings.TrimSpace(in.Address), strings.TrimSpace(in.TaxNumber), in.IsActive
	if err := s.db.WithContext(ctx).Save(&row).Error; err != nil {
		return nil, dbFailure("failed to update supplier", err)
	}
	return &row, nil
}

func (s *Service) GetSupplier(ctx context.Context, storeID, id uuid.UUID) (*gormdb.Supplier, error) {
	var row gormdb.Supplier
	if err := s.db.WithContext(ctx).Where("store_id = ? AND id = ?", storeID, id).First(&row).Error; err != nil {
		return nil, lookupFailure("supplier not found", err)
	}
	return &row, nil
}

func (s *Service) ListSuppliers(ctx context.Context, storeID uuid.UUID, search, active string, pageNum, perPage int32) ([]gormdb.Supplier, int64, int32, int32, error) {
	pageNum, perPage, offset := page(pageNum, perPage)
	q := s.db.WithContext(ctx).Model(&gormdb.Supplier{}).Where("store_id = ?", storeID)
	if search = strings.TrimSpace(search); search != "" {
		q = q.Where("name ILIKE ? OR code ILIKE ?", "%"+search+"%", "%"+search+"%")
	}
	if active != "" {
		b, err := parseBool(active)
		if err != nil {
			return nil, 0, pageNum, perPage, invalid("is_active must be true or false")
		}
		q = q.Where("is_active = ?", b)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to list suppliers", err)
	}
	var rows []gormdb.Supplier
	if err := q.Order("name, id").Offset(offset).Limit(int(perPage)).Find(&rows).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to list suppliers", err)
	}
	return rows, total, pageNum, perPage, nil
}
func parseBool(v string) (bool, error) {
	if strings.EqualFold(v, "true") {
		return true, nil
	}
	if strings.EqualFold(v, "false") {
		return false, nil
	}
	return false, fmt.Errorf("invalid boolean")
}

func (s *Service) UpsertSupplierPrice(ctx context.Context, storeID, supplierID, skuID uuid.UUID, itemCode, unit string, factor int32, price float64) (*gormdb.SupplierPrice, error) {
	if strings.TrimSpace(unit) == "" || factor < 1 {
		return nil, invalid("purchase unit and positive conversion factor are required")
	}
	amount, err := money(price)
	if err != nil || amount.IsNegative() {
		return nil, invalid("unit price must be non-negative")
	}
	var supplier gormdb.Supplier
	if err := s.db.WithContext(ctx).Where("store_id = ? AND id = ? AND is_active = true", storeID, supplierID).First(&supplier).Error; err != nil {
		return nil, lookupFailure("active supplier not found", err)
	}
	var sku gormdb.ProductSKU
	if err := s.db.WithContext(ctx).Where("store_id = ? AND id = ? AND is_active = true", storeID, skuID).First(&sku).Error; err != nil {
		return nil, lookupFailure("active product SKU not found", err)
	}
	if sku.StockTrackingMode == "RECIPE" {
		return nil, failed("recipe-managed SKUs cannot be purchased as direct stock")
	}
	if !validPurchaseConversion(unit, sku.Unit, factor) {
		return nil, invalid("purchase unit conversion must match the SKU base unit and its valid factor")
	}
	var row gormdb.SupplierPrice
	err = s.db.WithContext(ctx).Where("store_id = ? AND supplier_id = ? AND product_sku_id = ?", storeID, supplierID, skuID).First(&row).Error
	if err == gorm.ErrRecordNotFound {
		row = gormdb.SupplierPrice{StoreID: storeID, SupplierID: supplierID, ProductSKUID: skuID}
	} else if err != nil {
		return nil, dbFailure("failed to get supplier price", err)
	}
	row.SupplierItemCode, row.PurchaseUnit, row.StockUnitsPerPurchaseUnit, row.UnitPrice = strings.TrimSpace(itemCode), strings.TrimSpace(unit), factor, amount
	if row.ID == uuid.Nil {
		err = s.db.WithContext(ctx).Create(&row).Error
	} else {
		err = s.db.WithContext(ctx).Save(&row).Error
	}
	if err != nil {
		return nil, dbFailure("failed to save supplier price", err)
	}
	return &row, nil
}

func (s *Service) ListSupplierPrices(ctx context.Context, storeID, supplierID uuid.UUID, pageNum, perPage int32) ([]gormdb.SupplierPrice, int64, int32, int32, error) {
	pageNum, perPage, offset := page(pageNum, perPage)
	q := s.db.WithContext(ctx).Model(&gormdb.SupplierPrice{}).Where("store_id = ? AND supplier_id = ?", storeID, supplierID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to list supplier prices", err)
	}
	var rows []gormdb.SupplierPrice
	if err := q.Order("updated_at DESC, id").Offset(offset).Limit(int(perPage)).Find(&rows).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to list supplier prices", err)
	}
	return rows, total, pageNum, perPage, nil
}

func (s *Service) CreatePurchaseRequest(ctx context.Context, storeID, userID uuid.UUID, supplierID string, note string, inputs []RequestItemInput) (*gormdb.PurchaseRequest, error) {
	if len(inputs) == 0 {
		return nil, invalid("purchase request requires at least one item")
	}
	var supplier *uuid.UUID
	if strings.TrimSpace(supplierID) != "" {
		id, err := parseID(supplierID, "supplier_id")
		if err != nil {
			return nil, err
		}
		if _, err := s.GetSupplier(ctx, storeID, id); err != nil {
			return nil, err
		}
		supplier = &id
	}
	row := &gormdb.PurchaseRequest{StoreID: storeID, RequestNumber: generatedNumber("PR"), SupplierID: supplier, RequestedBy: userID, Status: RequestDraft, Note: strings.TrimSpace(note)}
	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := validateRequestItems(ctx, tx, storeID, inputs); err != nil {
			return err
		}
		if err := tx.Create(row).Error; err != nil {
			return dbFailure("failed to create purchase request", err)
		}
		for _, item := range inputs {
			skuID, _ := uuid.Parse(item.ProductSKUID)
			model := gormdb.PurchaseRequestItem{StoreID: storeID, PurchaseRequestID: row.ID, ProductSKUID: skuID, RequestedStockQty: item.RequestedStockQty, Note: strings.TrimSpace(item.Note)}
			if err := tx.Create(&model).Error; err != nil {
				return dbFailure("failed to create purchase request item", err)
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return s.GetPurchaseRequest(ctx, storeID, row.ID)
}

func validateRequestItems(ctx context.Context, tx *gorm.DB, storeID uuid.UUID, inputs []RequestItemInput) error {
	seen := make(map[uuid.UUID]bool, len(inputs))
	for _, item := range inputs {
		id, err := parseID(item.ProductSKUID, "product_sku_id")
		if err != nil {
			return err
		}
		if item.RequestedStockQty <= 0 {
			return invalid("requested_stock_qty must be positive")
		}
		if seen[id] {
			return invalid("purchase request contains a duplicate product SKU")
		}
		seen[id] = true
		var sku gormdb.ProductSKU
		if err := tx.WithContext(ctx).Where("store_id = ? AND id = ? AND is_active = true", storeID, id).First(&sku).Error; err != nil {
			return lookupFailure("active product SKU not found", err)
		}
		if sku.StockTrackingMode == "RECIPE" {
			return failed("recipe-managed SKUs cannot be purchased as direct stock")
		}
	}
	return nil
}

func (s *Service) GetPurchaseRequest(ctx context.Context, storeID, id uuid.UUID) (*gormdb.PurchaseRequest, error) {
	var row gormdb.PurchaseRequest
	if err := s.db.WithContext(ctx).Preload("Items").Where("store_id = ? AND id = ?", storeID, id).First(&row).Error; err != nil {
		return nil, lookupFailure("purchase request not found", err)
	}
	return &row, nil
}

func (s *Service) UpdatePurchaseRequest(ctx context.Context, storeID, userID, id uuid.UUID, supplierID, note string, items []RequestItemInput) (*gormdb.PurchaseRequest, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row gormdb.PurchaseRequest
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", storeID, id).First(&row).Error; err != nil {
			return lookupFailure("purchase request not found", err)
		}
		if row.Status != RequestDraft || row.RequestedBy != userID {
			return failed("only the requester can edit a draft purchase request")
		}
		if len(items) == 0 {
			return invalid("purchase request requires at least one item")
		}
		if err := validateRequestItems(ctx, tx, storeID, items); err != nil {
			return err
		}
		var supplier *uuid.UUID
		if strings.TrimSpace(supplierID) != "" {
			sid, err := parseID(supplierID, "supplier_id")
			if err != nil {
				return err
			}
			var count int64
			if err := tx.Model(&gormdb.Supplier{}).Where("store_id = ? AND id = ? AND is_active = true", storeID, sid).Count(&count).Error; err != nil {
				return dbFailure("failed to validate supplier", err)
			}
			if count == 0 {
				return notFound("active supplier not found", gorm.ErrRecordNotFound)
			}
			supplier = &sid
		}
		if err := tx.Where("store_id = ? AND purchase_request_id = ?", storeID, id).Delete(&gormdb.PurchaseRequestItem{}).Error; err != nil {
			return dbFailure("failed to replace purchase request items", err)
		}
		for _, input := range items {
			skuID, _ := uuid.Parse(input.ProductSKUID)
			item := gormdb.PurchaseRequestItem{StoreID: storeID, PurchaseRequestID: id, ProductSKUID: skuID, RequestedStockQty: input.RequestedStockQty, Note: strings.TrimSpace(input.Note)}
			if err := tx.Create(&item).Error; err != nil {
				return dbFailure("failed to update purchase request items", err)
			}
		}
		row.SupplierID, row.Note = supplier, strings.TrimSpace(note)
		if err := tx.Save(&row).Error; err != nil {
			return dbFailure("failed to update purchase request", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetPurchaseRequest(ctx, storeID, id)
}

func (s *Service) TransitionPurchaseRequest(ctx context.Context, storeID, userID, id uuid.UUID, action, reason string) (*gormdb.PurchaseRequest, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row gormdb.PurchaseRequest
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", storeID, id).First(&row).Error; err != nil {
			return lookupFailure("purchase request not found", err)
		}
		switch action {
		case "submit":
			if row.Status != RequestDraft {
				return failed("only a draft purchase request can be submitted")
			}
			var count int64
			if err := tx.Model(&gormdb.PurchaseRequestItem{}).Where("store_id = ? AND purchase_request_id = ?", storeID, id).Count(&count).Error; err != nil {
				return dbFailure("failed to validate purchase request", err)
			}
			if count == 0 {
				return failed("purchase request has no items")
			}
			now := time.Now()
			row.Status, row.SubmittedAt = RequestSubmitted, &now
		case "approve":
			if row.Status != RequestSubmitted {
				return failed("only a submitted purchase request can be approved")
			}
			if row.RequestedBy == userID {
				return failed("purchase request cannot be approved by its requester")
			}
			now := time.Now()
			row.Status, row.ApprovedBy, row.ApprovedAt, row.RejectionReason = RequestApproved, &userID, &now, ""
		case "reject":
			if row.Status != RequestSubmitted {
				return failed("only a submitted purchase request can be rejected")
			}
			if row.RequestedBy == userID {
				return failed("purchase request cannot be rejected by its requester")
			}
			if strings.TrimSpace(reason) == "" {
				return invalid("rejection reason is required")
			}
			now := time.Now()
			row.Status, row.ApprovedBy, row.ApprovedAt, row.RejectionReason = RequestRejected, &userID, &now, strings.TrimSpace(reason)
		default:
			return invalid("invalid purchase request action")
		}
		if err := tx.Save(&row).Error; err != nil {
			return dbFailure("failed to update purchase request status", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetPurchaseRequest(ctx, storeID, id)
}

func (s *Service) ListPurchaseRequests(ctx context.Context, storeID uuid.UUID, status, supplierID string, pageNum, perPage int32) ([]gormdb.PurchaseRequest, int64, int32, int32, error) {
	pageNum, perPage, offset := page(pageNum, perPage)
	q := s.db.WithContext(ctx).Model(&gormdb.PurchaseRequest{}).Where("store_id = ?", storeID)
	if status != "" {
		q = q.Where("status = ?", strings.ToUpper(status))
	}
	if supplierID != "" {
		id, err := parseID(supplierID, "supplier_id")
		if err != nil {
			return nil, 0, pageNum, perPage, err
		}
		q = q.Where("supplier_id = ?", id)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to list purchase requests", err)
	}
	var rows []gormdb.PurchaseRequest
	if err := q.Preload("Items").Order("created_at DESC, id").Offset(offset).Limit(int(perPage)).Find(&rows).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to list purchase requests", err)
	}
	return rows, total, pageNum, perPage, nil
}

func (s *Service) CreatePurchaseOrder(ctx context.Context, storeID, userID, requestID uuid.UUID, supplierID, poNumber, note string) (*gormdb.PurchaseOrder, error) {
	if strings.TrimSpace(poNumber) == "" {
		poNumber = generatedNumber("PO")
	}
	var order gormdb.PurchaseOrder
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var req gormdb.PurchaseRequest
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("Items").Where("store_id = ? AND id = ?", storeID, requestID).First(&req).Error; err != nil {
			return lookupFailure("purchase request not found", err)
		}
		if req.Status != RequestApproved {
			return failed("purchase request must be approved before creating a purchase order")
		}
		var supplier uuid.UUID
		if strings.TrimSpace(supplierID) != "" {
			id, err := parseID(supplierID, "supplier_id")
			if err != nil {
				return err
			}
			supplier = id
		} else if req.SupplierID != nil {
			supplier = *req.SupplierID
		} else {
			return invalid("supplier_id is required")
		}
		if req.SupplierID != nil && *req.SupplierID != supplier {
			return failed("purchase order supplier does not match the approved request")
		}
		var vendor gormdb.Supplier
		if err := tx.Where("store_id = ? AND id = ? AND is_active = true", storeID, supplier).First(&vendor).Error; err != nil {
			return lookupFailure("active supplier not found", err)
		}
		if len(req.Items) == 0 {
			return failed("purchase request has no items")
		}
		order = gormdb.PurchaseOrder{StoreID: storeID, PurchaseRequestID: req.ID, SupplierID: supplier, PONumber: strings.TrimSpace(poNumber), Status: "ORDERED", OrderedAt: time.Now(), Note: strings.TrimSpace(note), CreatedBy: userID}
		if err := tx.Create(&order).Error; err != nil {
			return dbFailure("failed to create purchase order", err)
		}
		for _, requested := range req.Items {
			var price gormdb.SupplierPrice
			if err := tx.Where("store_id = ? AND supplier_id = ? AND product_sku_id = ?", storeID, supplier, requested.ProductSKUID).First(&price).Error; err != nil {
				return failed("supplier price is missing for a requested SKU")
			}
			qty, err := purchaseOrderQty(requested.RequestedStockQty, price.StockUnitsPerPurchaseUnit)
			if err != nil {
				return err
			}
			item := gormdb.PurchaseOrderItem{StoreID: storeID, PurchaseOrderID: order.ID, ProductSKUID: requested.ProductSKUID, OrderQty: qty, PurchaseUnit: price.PurchaseUnit, StockUnitsPerPurchaseUnit: price.StockUnitsPerPurchaseUnit, UnitPrice: price.UnitPrice}
			if err := tx.Create(&item).Error; err != nil {
				return dbFailure("failed to create purchase order item", err)
			}
		}
		req.Status = RequestOrdered
		if err := tx.Save(&req).Error; err != nil {
			return dbFailure("failed to update purchase request", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetPurchaseOrder(ctx, storeID, order.ID)
}

func (s *Service) GetPurchaseOrder(ctx context.Context, storeID, id uuid.UUID) (*gormdb.PurchaseOrder, error) {
	var row gormdb.PurchaseOrder
	if err := s.db.WithContext(ctx).Preload("Items").Where("store_id = ? AND id = ?", storeID, id).First(&row).Error; err != nil {
		return nil, lookupFailure("purchase order not found", err)
	}
	return &row, nil
}

func (s *Service) ListPurchaseOrders(ctx context.Context, storeID uuid.UUID, status, supplierID string, pageNum, perPage int32) ([]gormdb.PurchaseOrder, int64, int32, int32, error) {
	pageNum, perPage, offset := page(pageNum, perPage)
	q := s.db.WithContext(ctx).Model(&gormdb.PurchaseOrder{}).Where("store_id = ?", storeID)
	if status != "" {
		q = q.Where("status = ?", strings.ToUpper(status))
	}
	if supplierID != "" {
		id, err := parseID(supplierID, "supplier_id")
		if err != nil {
			return nil, 0, pageNum, perPage, err
		}
		q = q.Where("supplier_id = ?", id)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to list purchase orders", err)
	}
	var rows []gormdb.PurchaseOrder
	if err := q.Preload("Items").Order("ordered_at DESC, id").Offset(offset).Limit(int(perPage)).Find(&rows).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to list purchase orders", err)
	}
	return rows, total, pageNum, perPage, nil
}

func (s *Service) CancelPurchaseOrder(ctx context.Context, storeID, id uuid.UUID) (*gormdb.PurchaseOrder, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row gormdb.PurchaseOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", storeID, id).First(&row).Error; err != nil {
			return lookupFailure("purchase order not found", err)
		}
		if row.Status != "ORDERED" {
			return failed("purchase order can only be cancelled before receipt")
		}
		var count int64
		if err := tx.Model(&gormdb.GoodsReceipt{}).Where("store_id = ? AND purchase_order_id = ? AND status = ?", storeID, id, ReceiptPosted).Count(&count).Error; err != nil {
			return dbFailure("failed to check purchase receipts", err)
		}
		if count > 0 {
			return failed("purchase order with a posted receipt cannot be cancelled")
		}
		row.Status = "CANCELLED"
		if err := tx.Save(&row).Error; err != nil {
			return dbFailure("failed to cancel purchase order", err)
		}
		if err := tx.Model(&gormdb.PurchaseRequest{}).Where("store_id = ? AND id = ?", storeID, row.PurchaseRequestID).Update("status", RequestApproved).Error; err != nil {
			return dbFailure("failed to restore purchase request", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetPurchaseOrder(ctx, storeID, id)
}

func (s *Service) CreateGoodsReceipt(ctx context.Context, storeID, userID uuid.UUID, orderID uuid.UUID, receiptNo, note string, inputs []ReceiptItemInput) (*gormdb.GoodsReceipt, error) {
	if strings.TrimSpace(receiptNo) == "" {
		receiptNo = generatedNumber("GR")
	}
	if len(inputs) == 0 {
		return nil, invalid("goods receipt requires at least one item")
	}
	var row gormdb.GoodsReceipt
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var order gormdb.PurchaseOrder
		if err := tx.Where("store_id = ? AND id = ?", storeID, orderID).First(&order).Error; err != nil {
			return lookupFailure("purchase order not found", err)
		}
		if order.Status == "CANCELLED" || order.Status == "RECEIVED" {
			return failed("purchase order is not open for receipt")
		}
		if err := validateReceiptItems(ctx, tx, storeID, orderID, inputs); err != nil {
			return err
		}
		row = gormdb.GoodsReceipt{StoreID: storeID, PurchaseOrderID: orderID, ReceiptNumber: strings.TrimSpace(receiptNo), Status: ReceiptDraft, ReceivedBy: userID, ReceivedAt: time.Now(), Note: strings.TrimSpace(note)}
		if err := tx.Create(&row).Error; err != nil {
			return dbFailure("failed to create goods receipt", err)
		}
		if err := insertReceiptItems(ctx, tx, storeID, row.ID, inputs); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetGoodsReceipt(ctx, storeID, row.ID)
}

func validateReceiptItems(ctx context.Context, tx *gorm.DB, storeID, orderID uuid.UUID, inputs []ReceiptItemInput) error {
	seen := map[uuid.UUID]bool{}
	for _, input := range inputs {
		id, err := parseID(input.PurchaseOrderItemID, "purchase_order_item_id")
		if err != nil {
			return err
		}
		if input.ReceivedQty <= 0 || input.AcceptedQty < 0 || input.DamagedQty < 0 || int64(input.AcceptedQty)+int64(input.DamagedQty) > int64(input.ReceivedQty) {
			return invalid("receipt quantities are invalid")
		}
		if seen[id] {
			return invalid("goods receipt contains a duplicate purchase order item")
		}
		seen[id] = true
		var item gormdb.PurchaseOrderItem
		if err := tx.Where("store_id = ? AND purchase_order_id = ? AND id = ?", storeID, orderID, id).First(&item).Error; err != nil {
			return lookupFailure("purchase order item not found", err)
		}
		if input.ExpiryDate != "" {
			if _, err := date(input.ExpiryDate, false); err != nil {
				return err
			}
		}
	}
	return nil
}
func insertReceiptItems(ctx context.Context, tx *gorm.DB, storeID, receiptID uuid.UUID, inputs []ReceiptItemInput) error {
	for _, input := range inputs {
		orderItemID, _ := uuid.Parse(input.PurchaseOrderItemID)
		expiry, _ := date(input.ExpiryDate, true)
		row := gormdb.GoodsReceiptItem{StoreID: storeID, GoodsReceiptID: receiptID, PurchaseOrderItemID: orderItemID, ReceivedQty: input.ReceivedQty, AcceptedQty: input.AcceptedQty, DamagedQty: input.DamagedQty, BatchNumber: strings.TrimSpace(input.BatchNumber), ExpiryDate: expiry}
		if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
			return dbFailure("failed to create goods receipt item", err)
		}
	}
	return nil
}

func (s *Service) UpdateGoodsReceipt(ctx context.Context, storeID, id, orderID uuid.UUID, receiptNo, note string, inputs []ReceiptItemInput) (*gormdb.GoodsReceipt, error) {
	if len(inputs) == 0 {
		return nil, invalid("goods receipt requires at least one item")
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row gormdb.GoodsReceipt
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", storeID, id).First(&row).Error; err != nil {
			return lookupFailure("goods receipt not found", err)
		}
		if row.Status != ReceiptDraft || row.PurchaseOrderID != orderID {
			return failed("only a draft receipt for the same purchase order can be edited")
		}
		if err := validateReceiptItems(ctx, tx, storeID, orderID, inputs); err != nil {
			return err
		}
		if strings.TrimSpace(receiptNo) != "" {
			row.ReceiptNumber = strings.TrimSpace(receiptNo)
		}
		row.Note = strings.TrimSpace(note)
		if err := tx.Save(&row).Error; err != nil {
			return dbFailure("failed to update goods receipt", err)
		}
		if err := tx.Where("store_id = ? AND goods_receipt_id = ?", storeID, id).Delete(&gormdb.GoodsReceiptItem{}).Error; err != nil {
			return dbFailure("failed to replace goods receipt items", err)
		}
		return insertReceiptItems(ctx, tx, storeID, id, inputs)
	})
	if err != nil {
		return nil, err
	}
	return s.GetGoodsReceipt(ctx, storeID, id)
}

func (s *Service) GetGoodsReceipt(ctx context.Context, storeID, id uuid.UUID) (*gormdb.GoodsReceipt, error) {
	var row gormdb.GoodsReceipt
	if err := s.db.WithContext(ctx).Preload("Items").Where("store_id = ? AND id = ?", storeID, id).First(&row).Error; err != nil {
		return nil, lookupFailure("goods receipt not found", err)
	}
	return &row, nil
}
func (s *Service) ListGoodsReceipts(ctx context.Context, storeID uuid.UUID, orderID, status string, pageNum, perPage int32) ([]gormdb.GoodsReceipt, int64, int32, int32, error) {
	pageNum, perPage, offset := page(pageNum, perPage)
	q := s.db.WithContext(ctx).Model(&gormdb.GoodsReceipt{}).Where("store_id = ?", storeID)
	if orderID != "" {
		id, err := parseID(orderID, "purchase_order_id")
		if err != nil {
			return nil, 0, pageNum, perPage, err
		}
		q = q.Where("purchase_order_id = ?", id)
	}
	if status != "" {
		q = q.Where("status = ?", strings.ToUpper(status))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to list goods receipts", err)
	}
	var rows []gormdb.GoodsReceipt
	if err := q.Preload("Items").Order("received_at DESC, id").Offset(offset).Limit(int(perPage)).Find(&rows).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to list goods receipts", err)
	}
	return rows, total, pageNum, perPage, nil
}

func (s *Service) PostGoodsReceipt(ctx context.Context, storeID, id uuid.UUID) (*gormdb.GoodsReceipt, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var receipt gormdb.GoodsReceipt
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("Items").Where("store_id = ? AND id = ?", storeID, id).First(&receipt).Error; err != nil {
			return lookupFailure("goods receipt not found", err)
		}
		if receipt.Status == ReceiptPosted {
			return nil
		}
		if receipt.Status != ReceiptDraft || len(receipt.Items) == 0 {
			return failed("only a non-empty draft receipt can be posted")
		}
		var order gormdb.PurchaseOrder
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", storeID, receipt.PurchaseOrderID).First(&order).Error; err != nil {
			return lookupFailure("purchase order not found", err)
		}
		if order.Status == "CANCELLED" {
			return failed("cancelled purchase order cannot be received")
		}
		total := decimal.Zero
		for _, receiptItem := range receipt.Items {
			var poItem gormdb.PurchaseOrderItem
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND purchase_order_id = ? AND id = ?", storeID, order.ID, receiptItem.PurchaseOrderItemID).First(&poItem).Error; err != nil {
				return lookupFailure("purchase order item not found", err)
			}
			var received int64
			if err := tx.Table("goods_receipt_items gri").Select("COALESCE(SUM(gri.received_qty),0)").Joins("JOIN goods_receipts gr ON gr.id = gri.goods_receipt_id AND gr.store_id = gri.store_id").Where("gri.store_id = ? AND gri.purchase_order_item_id = ? AND gr.status = ?", storeID, poItem.ID, ReceiptPosted).Scan(&received).Error; err != nil {
				return dbFailure("failed to check previous receipts", err)
			}
			if int64(receiptItem.ReceivedQty) > int64(poItem.OrderQty)-received {
				return failed("receipt quantity exceeds the remaining purchase order quantity")
			}
			var sku gormdb.ProductSKU
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", storeID, poItem.ProductSKUID).First(&sku).Error; err != nil {
				return lookupFailure("product SKU not found", err)
			}
			if sku.StockTrackingMode == "RECIPE" {
				return failed("recipe-managed SKUs cannot receive direct stock")
			}
			if !validPurchaseConversion(poItem.PurchaseUnit, sku.Unit, poItem.StockUnitsPerPurchaseUnit) {
				return failed("purchase unit conversion does not match the SKU base unit")
			}
			delta64 := int64(receiptItem.AcceptedQty) * int64(poItem.StockUnitsPerPurchaseUnit)
			if delta64 > math.MaxInt32 || int64(sku.Stock)+delta64 > math.MaxInt32 {
				return invalid("received stock exceeds supported quantity")
			}
			before, after := sku.Stock, sku.Stock+int32(delta64)
			updates := map[string]any{"stock": after}
			if delta64 > 0 {
				oldValue := decimal.NewFromInt(int64(sku.Stock)).Mul(decimal.NewFromFloat(sku.CostPrice))
				purchaseValue := poItem.UnitPrice.Mul(decimal.NewFromInt(int64(receiptItem.AcceptedQty)))
				updates["cost_price"] = oldValue.Add(purchaseValue).Div(decimal.NewFromInt(int64(after))).Round(6).InexactFloat64()
			}
			if receiptItem.BatchNumber != "" {
				updates["batch_number"] = receiptItem.BatchNumber
			}
			if receiptItem.ExpiryDate != nil {
				updates["expiry_date"] = receiptItem.ExpiryDate
			}
			if err := tx.Model(&gormdb.ProductSKU{}).Where("store_id = ? AND id = ?", storeID, sku.ID).Updates(updates).Error; err != nil {
				return dbFailure("failed to update SKU stock", err)
			}
			if delta64 > 0 {
				if err := tx.Model(&gormdb.Product{}).Where("store_id = ? AND id = ?", storeID, sku.ProductID).Update("stock", gorm.Expr("stock + ?", delta64)).Error; err != nil {
					return dbFailure("failed to update product stock", err)
				}
			}
			inv := gormdb.InventoryTransaction{ProductID: sku.ProductID, ProductSKUID: &sku.ID, StoreID: storeID, Type: "PURCHASE", Quantity: int32(delta64), ReferenceType: "GOODS_RECEIPT_ITEM", ReferenceID: receiptItem.ID, BeforeStock: before, AfterStock: after, CreatedBy: receipt.ReceivedBy}
			if err := tx.Create(&inv).Error; err != nil {
				return dbFailure("failed to record inventory transaction", err)
			}
			total = total.Add(poItem.UnitPrice.Mul(decimal.NewFromInt(int64(receiptItem.AcceptedQty))))
		}
		receipt.Status = ReceiptPosted
		if err := tx.Save(&receipt).Error; err != nil {
			return dbFailure("failed to post goods receipt", err)
		}
		var items []gormdb.PurchaseOrderItem
		if err := tx.Where("store_id = ? AND purchase_order_id = ?", storeID, order.ID).Find(&items).Error; err != nil {
			return dbFailure("failed to load purchase order items", err)
		}
		allReceived, anyReceived := true, false
		for _, poItem := range items {
			var qty int64
			if err := tx.Table("goods_receipt_items gri").Select("COALESCE(SUM(gri.received_qty),0)").Joins("JOIN goods_receipts gr ON gr.id = gri.goods_receipt_id AND gr.store_id = gri.store_id").Where("gri.store_id = ? AND gri.purchase_order_item_id = ? AND gr.status = ?", storeID, poItem.ID, ReceiptPosted).Scan(&qty).Error; err != nil {
				return dbFailure("failed to total received quantity", err)
			}
			if qty > 0 {
				anyReceived = true
			}
			if qty < int64(poItem.OrderQty) {
				allReceived = false
			}
		}
		if allReceived {
			order.Status = "RECEIVED"
		} else if anyReceived {
			order.Status = "PARTIALLY_RECEIVED"
		}
		if err := tx.Save(&order).Error; err != nil {
			return dbFailure("failed to update purchase order status", err)
		}
		if !total.IsZero() {
			receiptID := receipt.ID
			createdBy := receipt.ReceivedBy
			if _, err := s.posting.PostJournal(ctx, tx, accounting.PostParams{StoreID: storeID, Date: receipt.ReceivedAt, EntryType: accounting.EntryTypePurchase, SourceType: "PURCHASE_RECEIPT", SourceID: &receiptID, IdempotencyKey: "PURCHASE_RECEIPT:" + receipt.ID.String(), Description: "Goods receipt " + receipt.ReceiptNumber, CreatedBy: &createdBy, Lines: []accounting.LineInput{{AccountCode: accounting.CodeInventory, Debit: total.Round(2), Memo: "accepted goods received"}, {AccountCode: accounting.CodeGRNI, Credit: total.Round(2), Memo: "goods received not invoiced"}}}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetGoodsReceipt(ctx, storeID, id)
}
