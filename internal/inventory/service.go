package inventory

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"apiPos/internal/accounting"
	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/realtime"
	"apiPos/internal/repository"
)

// TransactionType constants
const (
	TypePurchase   = "PURCHASE"
	TypeSale       = "SALE"
	TypeReturn     = "RETURN"
	TypeAdjustment = "ADJUSTMENT"
	TypeDamage     = "DAMAGE"
	TypeTransfer   = "TRANSFER"
)

// Service handles inventory business logic
type Service struct {
	repos   *repository.Repositories
	posting *accounting.PostingService
}

// NewService creates a new inventory Service
func NewService(repos *repository.Repositories) *Service {
	return &Service{repos: repos, posting: accounting.NewPostingService(repos.DB())}
}

// CreateTransactionRequest represents the request to create an inventory transaction
type CreateTransactionRequest struct {
	ProductID     string
	ProductSKUID  string
	StoreID       string
	Type          string
	Quantity      int32
	ReferenceType string
	ReferenceID   string
	Description   string
	CreatedBy     string
}

// AdjustStockRequest represents the request to adjust stock
type AdjustStockRequest struct {
	ProductID    string
	ProductSKUID string
	StoreID      string
	Direction    string // INCREASE or DECREASE
	Quantity     int32
	Reason       string
	Description  string
	CreatedBy    string
}

// PaginationResult holds pagination metadata
type PaginationResult struct {
	TotalCount int64
	Page       int32
	PerPage    int32
}

// ListResult holds the result of listing transactions
type ListResult struct {
	Transactions []gormdb.InventoryTransaction
	Pagination   PaginationResult
}

// SKUStock holds stock info for a single SKU
type SKUStock struct {
	SKUID        uuid.UUID
	SKUCode      string
	Variant      string
	Barcode      string
	Stock        int32
	MinimumStock int32
	IsLowStock   bool
}

// StockSummary holds stock summary for a product
type StockSummary struct {
	ProductID   uuid.UUID
	ProductName string
	TotalStock  int32
	SKUs        []SKUStock
}

// LowStockProduct holds low stock product info
type LowStockProduct struct {
	ProductID    uuid.UUID
	ProductName  string
	CategoryName string
	TotalStock   int32
	MinimumStock int32
	Deficit      int32
}

// LowStockResult holds low stock results
type LowStockResult struct {
	Products   []LowStockProduct
	Pagination PaginationResult
}

type RecordStocktakeRequest struct {
	ProductID    string
	ProductSKUID string
	StoreID      string
	CountedStock int32
	Note         string
	CountedBy    string
}

type StocktakeListResult struct {
	Items      []gormdb.InventoryStocktakeItem
	Pagination PaginationResult
}

// CreateTransaction creates a new inventory transaction and updates stock atomically
func (s *Service) CreateTransaction(ctx context.Context, req CreateTransactionRequest) (*gormdb.InventoryTransaction, error) {
	// Validate inputs
	if !isValidUUID(req.ProductID) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid product ID", nil)
	}
	if !isValidUUID(req.StoreID) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid store ID", nil)
	}
	if !isValidUUID(req.CreatedBy) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid user ID", nil)
	}

	// Validate transaction type
	validTypes := map[string]bool{
		TypePurchase:   true,
		TypeSale:       true,
		TypeReturn:     true,
		TypeAdjustment: true,
		TypeDamage:     true,
		TypeTransfer:   true,
	}
	if !validTypes[req.Type] {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, fmt.Sprintf("Invalid transaction type: %s. Valid types: PURCHASE, SALE, RETURN, ADJUSTMENT, DAMAGE, TRANSFER", req.Type), nil)
	}

	if req.Quantity <= 0 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Quantity must be greater than 0", nil)
	}

	productID, _ := uuid.Parse(req.ProductID)
	storeID, _ := uuid.Parse(req.StoreID)
	createdBy, _ := uuid.Parse(req.CreatedBy)

	// Determine stock delta for the transaction type.
	var delta int32
	switch req.Type {
	case TypePurchase, TypeReturn, TypeAdjustment:
		delta = req.Quantity
	case TypeSale, TypeDamage, TypeTransfer:
		delta = -req.Quantity
	}

	transaction := &gormdb.InventoryTransaction{
		ProductID:     productID,
		StoreID:       storeID,
		Type:          req.Type,
		Quantity:      req.Quantity,
		ReferenceType: req.ReferenceType,
		CreatedBy:     createdBy,
	}

	// Set ReferenceID if provided
	if req.ReferenceID != "" {
		refID, err := uuid.Parse(req.ReferenceID)
		if err == nil {
			transaction.ReferenceID = refID
		}
	}

	if req.ProductSKUID != "" {
		skuID, err := uuid.Parse(req.ProductSKUID)
		if err != nil {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid product SKU ID", err)
		}
		if err := s.repos.Inventory.AdjustProductSKUStock(ctx, productID, skuID, storeID, delta, transaction); err != nil {
			if errors.Is(err, repository.ErrInsufficientStockAtRepo) {
				return nil, apperror.Wrap(apperror.ErrInsufficientStock, "Insufficient SKU stock", nil)
			}
			if errors.Is(err, repository.ErrRecipeManagedStock) {
				return nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Recipe-managed stock is calculated from ingredients", err)
			}
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, apperror.Wrap(apperror.ErrNotFound, "Product SKU not found in this store", err)
			}
			return nil, apperror.Wrap(apperror.ErrInternal, "Failed to adjust SKU stock", err)
		}
	} else {
		// Atomically lock + adjust product stock and capture before/after.
		beforeStock, afterStock, err := s.repos.Inventory.AdjustProductStock(ctx, productID, delta)
		if err != nil {
			if errors.Is(err, repository.ErrInsufficientStockAtRepo) {
				return nil, apperror.Wrap(apperror.ErrInsufficientStock,
					fmt.Sprintf("Insufficient stock. Available: %d, Requested: %d", beforeStock, req.Quantity), nil)
			}
			return nil, apperror.Wrap(apperror.ErrInternal, "Failed to adjust stock", err)
		}
		transaction.BeforeStock = beforeStock
		transaction.AfterStock = afterStock
		if err := s.repos.Inventory.CreateTransaction(ctx, transaction); err != nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "Failed to create inventory transaction", err)
		}
	}

	// Accounting: post PURCHASE / ADJUSTMENT / DAMAGE journals.
	// SALE and RETURN are already covered by the SALE/REVERSAL journals.
	// Posting is best-effort and may be unavailable in DB-free service tests.
	if db := s.repos.DB(); db != nil {
		if req.Type == TypePurchase {
			if _, err := s.posting.PostPurchase(ctx, db.WithContext(ctx), transaction); err != nil {
				_ = err // best-effort: stock movement already succeeded
			}
		} else if req.Type == TypeAdjustment || req.Type == TypeDamage {
			if _, err := s.posting.PostAdjustment(ctx, db.WithContext(ctx), transaction); err != nil {
				_ = err
			}
		}
	}

	realtime.PublishFromContext(ctx, realtime.Event{
		Event:      realtime.EventInventoryAdjusted,
		Resource:   "inventory_transactions",
		ResourceID: transaction.ID.String(),
		Data: map[string]any{
			"product_id":     req.ProductID,
			"product_sku_id": req.ProductSKUID,
			"type":           req.Type,
			"quantity":       req.Quantity,
			"before_stock":   transaction.BeforeStock,
			"after_stock":    transaction.AfterStock,
		},
	})

	return transaction, nil
}

// AdjustStock adjusts stock for a product (atomic)
func (s *Service) AdjustStock(ctx context.Context, req AdjustStockRequest) (*gormdb.InventoryTransaction, error) {
	// Validate inputs
	if !isValidUUID(req.ProductID) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid product ID", nil)
	}
	if !isValidUUID(req.StoreID) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid store ID", nil)
	}
	if !isValidUUID(req.CreatedBy) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid user ID", nil)
	}

	if req.Quantity <= 0 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Quantity must be greater than 0", nil)
	}

	// Validate direction
	if req.Direction != "INCREASE" && req.Direction != "DECREASE" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Direction must be INCREASE or DECREASE", nil)
	}

	productID, _ := uuid.Parse(req.ProductID)
	storeID, _ := uuid.Parse(req.StoreID)
	createdBy, _ := uuid.Parse(req.CreatedBy)

	// Atomically lock + adjust stock and capture before/after for the ledger.
	var delta int32
	if req.Direction == "INCREASE" {
		delta = req.Quantity
	} else {
		delta = -req.Quantity
	}
	if req.ProductSKUID != "" {
		skuID, err := uuid.Parse(req.ProductSKUID)
		if err != nil {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid product SKU ID", err)
		}
		transaction := &gormdb.InventoryTransaction{
			Type: TypeAdjustment, Quantity: req.Quantity, ReferenceType: "MANUAL", CreatedBy: createdBy,
		}
		if err := s.repos.Inventory.AdjustProductSKUStock(ctx, productID, skuID, storeID, delta, transaction); err != nil {
			if errors.Is(err, repository.ErrInsufficientStockAtRepo) {
				return nil, apperror.Wrap(apperror.ErrInsufficientStock, "Insufficient SKU stock", nil)
			}
			if errors.Is(err, repository.ErrRecipeManagedStock) {
				return nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Recipe-managed stock is calculated from ingredients", err)
			}
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, apperror.Wrap(apperror.ErrNotFound, "Product SKU not found in this store", err)
			}
			return nil, apperror.Wrap(apperror.ErrInternal, "Failed to adjust SKU stock", err)
		}
		realtime.PublishFromContext(ctx, realtime.Event{Event: realtime.EventInventoryAdjusted, Resource: "inventory_transactions", ResourceID: transaction.ID.String(), Data: map[string]any{"product_id": req.ProductID, "product_sku_id": req.ProductSKUID, "quantity": req.Quantity, "before_stock": transaction.BeforeStock, "after_stock": transaction.AfterStock}})
		return transaction, nil
	}

	beforeStock, afterStock, err := s.repos.Inventory.AdjustProductStock(ctx, productID, delta)
	if err != nil {
		if errors.Is(err, repository.ErrInsufficientStockAtRepo) {
			return nil, apperror.Wrap(apperror.ErrInsufficientStock,
				fmt.Sprintf("Insufficient stock. Available: %d, Requested: %d", beforeStock, req.Quantity), nil)
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to adjust stock", err)
	}

	// Create inventory transaction
	transaction := &gormdb.InventoryTransaction{
		ProductID:     productID,
		StoreID:       storeID,
		Type:          TypeAdjustment,
		Quantity:      req.Quantity,
		ReferenceType: "MANUAL",
		BeforeStock:   beforeStock,
		AfterStock:    afterStock,
		CreatedBy:     createdBy,
	}

	if err := s.repos.Inventory.CreateTransaction(ctx, transaction); err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to create inventory transaction", err)
	}

	realtime.PublishFromContext(ctx, realtime.Event{
		Event:      realtime.EventInventoryAdjusted,
		Resource:   "inventory_transactions",
		ResourceID: transaction.ID.String(),
		Data: map[string]any{
			"product_id":   req.ProductID,
			"direction":    req.Direction,
			"quantity":     req.Quantity,
			"before_stock": beforeStock,
			"after_stock":  afterStock,
		},
	})

	return transaction, nil
}

// GetTransaction gets an inventory transaction by ID
func (s *Service) GetTransaction(ctx context.Context, id, storeID string) (*gormdb.InventoryTransaction, error) {
	if !isValidUUID(id) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid transaction ID", nil)
	}

	txn, err := s.repos.Inventory.GetTransactionByID(ctx, id)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrNotFound, "Transaction not found", err)
	}
	if storeID == "" || txn.StoreID.String() != storeID {
		return nil, apperror.Wrap(apperror.ErrNotFound, "Transaction not found", nil)
	}

	return txn, nil
}

// ListTransactions lists inventory transactions with filters
func (s *Service) ListTransactions(ctx context.Context, productID, storeID, txnType string, page, perPage int32) (*ListResult, error) {
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}

	txns, totalCount, err := s.repos.Inventory.ListTransactions(ctx, repository.InventoryListParams{
		ProductID: productID,
		StoreID:   storeID,
		Type:      txnType,
		Page:      page,
		PerPage:   perPage,
	})
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to list transactions", err)
	}
	creatorIDs := make([]uuid.UUID, 0, len(txns))
	for i := range txns {
		txns[i].ProductName = txns[i].Product.Name
		if txns[i].CreatedBy != uuid.Nil {
			creatorIDs = append(creatorIDs, txns[i].CreatedBy)
		}
	}
	if len(creatorIDs) > 0 {
		var users []gormdb.User
		if err := s.repos.DB().WithContext(ctx).Select("id, full_name, username").Where("store_id = ? AND id IN ?", storeID, creatorIDs).Find(&users).Error; err != nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load inventory transaction actors", err)
		}
		userNames := make(map[uuid.UUID]string, len(users))
		for _, user := range users {
			name := strings.TrimSpace(user.FullName)
			if name == "" {
				name = user.Username
			}
			userNames[user.ID] = name
		}
		for i := range txns {
			txns[i].CreatorName = userNames[txns[i].CreatedBy]
		}
	}

	return &ListResult{
		Transactions: txns,
		Pagination: PaginationResult{
			TotalCount: totalCount,
			Page:       page,
			PerPage:    perPage,
		},
	}, nil
}

// db returns the shared GORM connection, or an internal error when the service
// was built without one (e.g. a DB-free unit test). Callers that need the
// database must use this instead of touching repos.DB() directly so a missing
// connection surfaces as an error instead of a nil-pointer panic.
func (s *Service) db() (*gorm.DB, error) {
	if s.repos == nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Database not configured", nil)
	}
	db := s.repos.DB()
	if db == nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Database not configured", nil)
	}
	return db, nil
}

// GetStockSummary gets stock summary for a product across all SKUs
func (s *Service) GetStockSummary(ctx context.Context, productID, storeID string) (*StockSummary, error) {
	if !isValidUUID(productID) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid product ID", nil)
	}
	db, err := s.db()
	if err != nil {
		return nil, err
	}

	// Get product
	var product gormdb.Product
	if err := db.WithContext(ctx).Where("id = ?", productID).First(&product).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrNotFound, "Product not found", err)
	}
	if storeID == "" || product.StoreID.String() != storeID {
		return nil, apperror.Wrap(apperror.ErrNotFound, "Product not found", nil)
	}

	// Get SKUs
	productSKUID, _ := uuid.Parse(productID)
	skus, _, err := s.repos.ProductSKU.List(ctx, productSKUID, "", "", "", "", nil, 1, 100)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to get SKUs", err)
	}

	summary := &StockSummary{
		ProductID:   product.ID,
		ProductName: product.Name,
		TotalStock:  product.Stock,
		SKUs:        make([]SKUStock, 0, len(skus)),
	}

	for _, sku := range skus {
		summary.SKUs = append(summary.SKUs, SKUStock{
			SKUID:        sku.ID,
			SKUCode:      sku.SKU,
			Variant:      sku.Variant,
			Barcode:      sku.Barcode,
			Stock:        sku.Stock,
			MinimumStock: sku.MinimumStock,
			IsLowStock:   sku.Stock <= sku.MinimumStock,
		})
	}

	return summary, nil
}

// GetLowStockAlert gets products with stock below minimum
func (s *Service) GetLowStockAlert(ctx context.Context, storeID string, page, perPage int32) (*LowStockResult, error) {
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}

	db, err := s.db()
	if err != nil {
		return nil, err
	}

	var products []gormdb.Product
	var totalCount int64

	query := db.WithContext(ctx).Model(&gormdb.Product{}).
		Where("stock <= minimum_stock AND is_active = ?", true)
	if storeID != "" {
		query = query.Where("store_id = ?", storeID)
	}

	if err := query.Count(&totalCount).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to count low stock products", err)
	}

	offset := (page - 1) * perPage
	if err := query.Offset(int(offset)).Limit(int(perPage)).Order("stock ASC").Find(&products).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to get low stock products", err)
	}

	result := &LowStockResult{
		Products: make([]LowStockProduct, 0, len(products)),
		Pagination: PaginationResult{
			TotalCount: totalCount,
			Page:       page,
			PerPage:    perPage,
		},
	}

	for _, p := range products {
		categoryName := ""
		if p.CategoryID != uuid.Nil {
			var cat gormdb.Category
			if err := db.WithContext(ctx).Where("id = ?", p.CategoryID).First(&cat).Error; err == nil {
				categoryName = cat.Name
			}
		}

		result.Products = append(result.Products, LowStockProduct{
			ProductID:    p.ID,
			ProductName:  p.Name,
			CategoryName: categoryName,
			TotalStock:   p.Stock,
			MinimumStock: p.MinimumStock,
			Deficit:      p.MinimumStock - p.Stock,
		})
	}

	return result, nil
}

// RecordStocktake posts a physical count, applies its variance, and records
// the adjustment atomically against the SKU's locked current balance.
func (s *Service) RecordStocktake(ctx context.Context, req RecordStocktakeRequest) (*gormdb.InventoryStocktakeItem, error) {
	if !isValidUUID(req.ProductID) || !isValidUUID(req.ProductSKUID) || !isValidUUID(req.StoreID) || !isValidUUID(req.CountedBy) || req.CountedStock < 0 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Valid product, SKU, store, user, and non-negative count are required", nil)
	}
	productID, _ := uuid.Parse(req.ProductID)
	skuID, _ := uuid.Parse(req.ProductSKUID)
	storeID, _ := uuid.Parse(req.StoreID)
	countedBy, _ := uuid.Parse(req.CountedBy)
	db, err := s.db()
	if err != nil {
		return nil, err
	}
	var item gormdb.InventoryStocktakeItem
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var sku gormdb.ProductSKU
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ? AND product_id = ?", storeID, skuID, productID).First(&sku).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperror.Wrap(apperror.ErrNotFound, "Product SKU not found in this store", err)
			}
			return apperror.Wrap(apperror.ErrInternal, "Failed to load SKU for stocktake", err)
		}
		if sku.StockTrackingMode == "RECIPE" {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Recipe stock is calculated from its ingredients", nil)
		}
		var product gormdb.Product
		if err := tx.Where("store_id = ? AND id = ?", storeID, productID).First(&product).Error; err != nil {
			return apperror.Wrap(apperror.ErrNotFound, "Product not found in this store", err)
		}
		now := time.Now()
		session := gormdb.InventoryStocktake{StoreID: storeID, CountedBy: countedBy, Note: strings.TrimSpace(req.Note), CountedAt: now}
		if err := tx.Create(&session).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to create stocktake", err)
		}
		item = gormdb.InventoryStocktakeItem{
			StoreID: storeID, StocktakeID: session.ID, ProductID: productID, ProductSKUID: skuID,
			ExpectedStock: sku.Stock, CountedStock: req.CountedStock, Variance: req.CountedStock - sku.Stock,
		}
		if err := tx.Create(&item).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to record stocktake count", err)
		}
		item.Stocktake = session
		item.Product = product
		item.ProductSKU = sku
		if item.Variance == 0 {
			return nil
		}
		if err := tx.Model(&gormdb.ProductSKU{}).Where("store_id = ? AND id = ?", storeID, skuID).Update("stock", req.CountedStock).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to apply stocktake count", err)
		}
		if err := repository.RecomputeProductStocksForSKUs(tx, []uuid.UUID{skuID}, productID); err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to update product stock", err)
		}
		quantity := item.Variance
		if quantity < 0 {
			quantity = -quantity
		}
		movement := gormdb.InventoryTransaction{
			ProductID: productID, ProductSKUID: &skuID, StoreID: storeID, Type: TypeAdjustment,
			Quantity: quantity, ReferenceType: "STOCKTAKE", ReferenceID: session.ID,
			BeforeStock: sku.Stock, AfterStock: req.CountedStock, CreatedBy: countedBy,
		}
		if err := tx.Create(&movement).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to record stocktake adjustment", err)
		}
		if _, err := s.posting.PostAdjustment(ctx, tx, &movement); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	realtime.PublishFromContext(ctx, realtime.Event{Event: realtime.EventInventoryAdjusted, Resource: "inventory_stocktakes", ResourceID: item.StocktakeID.String()})
	return &item, nil
}

func (s *Service) ListStocktakeItems(ctx context.Context, storeID string, page, perPage int32) (*StocktakeListResult, error) {
	if !isValidUUID(storeID) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid store ID", nil)
	}
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}
	db, err := s.db()
	if err != nil {
		return nil, err
	}
	query := db.WithContext(ctx).Model(&gormdb.InventoryStocktakeItem{}).Where("store_id = ?", storeID)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to count stocktakes", err)
	}
	var items []gormdb.InventoryStocktakeItem
	err = query.
		Preload("Stocktake", "store_id = ?", storeID).
		Preload("Product", "store_id = ?", storeID).
		Preload("ProductSKU", "store_id = ?", storeID).
		Order("created_at DESC, id DESC").Offset(int((page - 1) * perPage)).Limit(int(perPage)).Find(&items).Error
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to list stocktakes", err)
	}
	return &StocktakeListResult{Items: items, Pagination: PaginationResult{TotalCount: total, Page: page, PerPage: perPage}}, nil
}

// isValidUUID validates UUID format
func isValidUUID(s string) bool {
	if s == "" {
		return false
	}
	_, err := uuid.Parse(s)
	return err == nil
}
