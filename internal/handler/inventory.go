package handler

import (
	"context"
	"log"

	"github.com/google/uuid"

	inventoryv1 "apiPos/gen/inventory/v1"
	"apiPos/internal/apperror"
	"apiPos/internal/auth"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/inventory"
)

// InventoryHandler implements the InventoryService gRPC server
type InventoryHandler struct {
	inventoryv1.UnimplementedInventoryServiceServer
	service *inventory.Service
	logs    *ActivityLogger
}

// NewInventoryHandler creates a new inventory Handler
func NewInventoryHandler(service *inventory.Service, logs *ActivityLogger) *InventoryHandler {
	return &InventoryHandler{service: service, logs: logs}
}

// CreateTransaction creates a new inventory transaction
func (h *InventoryHandler) CreateTransaction(ctx context.Context, req *inventoryv1.CreateTransactionRequest) (*inventoryv1.TransactionResponse, error) {
	// Get user from context (set by auth middleware)
	userID := getUserIDFromContext(ctx)

	storeID, err := scopeStore(ctx, req.StoreId)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	txn, err := h.service.CreateTransaction(ctx, inventory.CreateTransactionRequest{
		ProductID:     req.ProductId,
		ProductSKUID:  req.ProductSkuId,
		StoreID:       storeID,
		Type:          req.Type,
		Quantity:      req.Quantity,
		ReferenceType: req.ReferenceType,
		ReferenceID:   req.ReferenceId,
		Description:   req.Description,
		CreatedBy:     userID,
	})
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	h.logs.Log(ctx, "CREATE", "inventory", txn.ID.String(),
		`{"type":"`+txn.Type+`","quantity":`+itoa(int(txn.Quantity))+`,"product_id":"`+txn.ProductID.String()+`"}`)

	return &inventoryv1.TransactionResponse{
		Transaction: toProtoTransaction(txn, h.service),
	}, nil
}

// GetTransaction gets an inventory transaction by ID
func (h *InventoryHandler) GetTransaction(ctx context.Context, req *inventoryv1.GetTransactionRequest) (*inventoryv1.TransactionResponse, error) {
	storeID, err := scopeStore(ctx, "")
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	txn, err := h.service.GetTransaction(ctx, req.Id, storeID)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	return &inventoryv1.TransactionResponse{
		Transaction: toProtoTransaction(txn, h.service),
	}, nil
}

// ListTransactions lists inventory transactions with filters
func (h *InventoryHandler) ListTransactions(ctx context.Context, req *inventoryv1.ListTransactionsRequest) (*inventoryv1.ListTransactionsResponse, error) {
	storeID, err := scopeStore(ctx, req.StoreId)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	result, err := h.service.ListTransactions(ctx, req.ProductId, storeID, req.Type, req.Page, req.PerPage)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	protoTxns := make([]*inventoryv1.InventoryTransaction, 0, len(result.Transactions))
	for _, txn := range result.Transactions {
		protoTxns = append(protoTxns, toProtoTransaction(&txn, h.service))
	}

	return &inventoryv1.ListTransactionsResponse{
		Transactions: protoTxns,
		TotalCount:   result.Pagination.TotalCount,
		Page:         result.Pagination.Page,
		PerPage:      result.Pagination.PerPage,
	}, nil
}

// AdjustStock adjusts stock for a product
func (h *InventoryHandler) AdjustStock(ctx context.Context, req *inventoryv1.AdjustStockRequest) (*inventoryv1.TransactionResponse, error) {
	userID := getUserIDFromContext(ctx)

	storeID, err := scopeStore(ctx, req.StoreId)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	txn, err := h.service.AdjustStock(ctx, inventory.AdjustStockRequest{
		ProductID:    req.ProductId,
		ProductSKUID: req.ProductSkuId,
		StoreID:      storeID,
		Direction:    req.Direction,
		Quantity:     req.Quantity,
		Reason:       req.Reason,
		Description:  req.Description,
		CreatedBy:    userID,
	})
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	h.logs.Log(ctx, "ADJUST", "inventory", txn.ID.String(),
		`{"direction":"`+req.Direction+`","quantity":`+itoa(int(req.Quantity))+`,"product_id":"`+req.ProductId+`"}`)

	return &inventoryv1.TransactionResponse{
		Transaction: toProtoTransaction(txn, h.service),
	}, nil
}

// GetStockSummary gets stock summary for a product
func (h *InventoryHandler) GetStockSummary(ctx context.Context, req *inventoryv1.GetStockSummaryRequest) (*inventoryv1.StockSummaryResponse, error) {
	storeID, err := scopeStore(ctx, "")
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	summary, err := h.service.GetStockSummary(ctx, req.ProductId, storeID)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	skus := make([]*inventoryv1.SKUStock, 0, len(summary.SKUs))
	for _, sku := range summary.SKUs {
		skus = append(skus, &inventoryv1.SKUStock{
			SkuId:        sku.SKUID.String(),
			SkuCode:      sku.SKUCode,
			Variant:      sku.Variant,
			Barcode:      sku.Barcode,
			Stock:        sku.Stock,
			MinimumStock: sku.MinimumStock,
			IsLowStock:   sku.IsLowStock,
		})
	}

	return &inventoryv1.StockSummaryResponse{
		ProductId:   summary.ProductID.String(),
		ProductName: summary.ProductName,
		TotalStock:  summary.TotalStock,
		Skus:        skus,
	}, nil
}

// GetLowStockAlert gets products with stock below minimum
func (h *InventoryHandler) GetLowStockAlert(ctx context.Context, req *inventoryv1.LowStockAlertRequest) (*inventoryv1.LowStockAlertResponse, error) {
	storeID, err := scopeStore(ctx, req.StoreId)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	result, err := h.service.GetLowStockAlert(ctx, storeID, req.Page, req.PerPage)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}

	products := make([]*inventoryv1.LowStockProduct, 0, len(result.Products))
	for _, p := range result.Products {
		products = append(products, &inventoryv1.LowStockProduct{
			ProductId:    p.ProductID.String(),
			ProductName:  p.ProductName,
			CategoryName: p.CategoryName,
			TotalStock:   p.TotalStock,
			MinimumStock: p.MinimumStock,
			Deficit:      p.Deficit,
		})
	}

	return &inventoryv1.LowStockAlertResponse{
		Products:   products,
		TotalCount: result.Pagination.TotalCount,
		Page:       result.Pagination.Page,
		PerPage:    result.Pagination.PerPage,
	}, nil
}

func (h *InventoryHandler) RecordStocktake(ctx context.Context, req *inventoryv1.RecordStocktakeRequest) (*inventoryv1.StocktakeResponse, error) {
	storeID, err := scopeStore(ctx, req.StoreId)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	item, err := h.service.RecordStocktake(ctx, inventory.RecordStocktakeRequest{
		StoreID: storeID, ProductID: req.ProductId, ProductSKUID: req.ProductSkuId,
		CountedStock: req.CountedStock, Note: req.Note, CountedBy: getUserIDFromContext(ctx),
	})
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	h.logs.Log(ctx, "CREATE", "inventory_stocktakes", item.StocktakeID.String(), `{"product_sku_id":"`+item.ProductSKUID.String()+`","variance":`+itoa(int(item.Variance))+`}`)
	return &inventoryv1.StocktakeResponse{Item: toProtoStocktakeItem(item)}, nil
}

func (h *InventoryHandler) ListStocktakeItems(ctx context.Context, req *inventoryv1.ListStocktakeItemsRequest) (*inventoryv1.ListStocktakeItemsResponse, error) {
	storeID, err := scopeStore(ctx, req.StoreId)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	result, err := h.service.ListStocktakeItems(ctx, storeID, req.Page, req.PerPage)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	items := make([]*inventoryv1.StocktakeItem, 0, len(result.Items))
	for i := range result.Items {
		items = append(items, toProtoStocktakeItem(&result.Items[i]))
	}
	return &inventoryv1.ListStocktakeItemsResponse{
		Items: items, TotalCount: result.Pagination.TotalCount, Page: result.Pagination.Page, PerPage: result.Pagination.PerPage,
	}, nil
}

func toProtoStocktakeItem(item *gormdb.InventoryStocktakeItem) *inventoryv1.StocktakeItem {
	return &inventoryv1.StocktakeItem{
		Id: item.ID.String(), StocktakeId: item.StocktakeID.String(), ProductId: item.ProductID.String(),
		ProductName: item.Product.Name, ProductSkuId: item.ProductSKUID.String(), SkuCode: item.ProductSKU.SKU,
		Unit: item.ProductSKU.Unit, ExpectedStock: item.ExpectedStock, CountedStock: item.CountedStock,
		Variance: item.Variance, Note: item.Stocktake.Note, CountedBy: item.Stocktake.CountedBy.String(),
		CountedAt: item.Stocktake.CountedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
}

// toProtoTransaction converts a GORM InventoryTransaction to proto
func toProtoTransaction(txn *gormdb.InventoryTransaction, svc *inventory.Service) *inventoryv1.InventoryTransaction {
	protoTxn := &inventoryv1.InventoryTransaction{
		Id:            txn.ID.String(),
		ProductId:     txn.ProductID.String(),
		ProductName:   txn.ProductName,
		StoreId:       txn.StoreID.String(),
		Type:          txn.Type,
		Quantity:      txn.Quantity,
		ReferenceType: txn.ReferenceType,
		BeforeStock:   txn.BeforeStock,
		AfterStock:    txn.AfterStock,
		CreatedBy:     txn.CreatedBy.String(),
		CreatorName:   txn.CreatorName,
		CreatedAt:     txn.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
	}
	if txn.ProductSKUID != nil {
		protoTxn.ProductSkuId = txn.ProductSKUID.String()
	}

	if txn.ReferenceID != uuid.Nil {
		protoTxn.ReferenceId = txn.ReferenceID.String()
	}

	return protoTxn
}

// getUserIDFromContext extracts user ID from the authenticated claims stored in
// context by the auth interceptor (see internal/auth.AuthService).
func getUserIDFromContext(ctx context.Context) string {
	if claims, ok := auth.ClaimsFromContext(ctx); ok && claims.UserID != "" {
		return claims.UserID
	}
	// Fallback - return empty string (will be validated in service)
	log.Printf("Warning: user_id not found in context")
	return ""
}
