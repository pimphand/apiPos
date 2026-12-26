package product

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/realtime"
	"apiPos/internal/repository"
	"apiPos/pkg/timeutil"
)

// PaginationResult holds pagination metadata
type PaginationResult struct {
	TotalCount int64
	Page       int32
	PerPage    int32
}

// ListProductsResult holds the result of listing products
type ListProductsResult struct {
	Products   []gormdb.Product
	Pagination PaginationResult
}

// Service handles product business logic
type Service struct {
	repos *repository.Repositories
}

// NewService creates a new product Service
func NewService(repos *repository.Repositories) *Service {
	return &Service{repos: repos}
}

// CreateProduct creates a new product
func (s *Service) CreateProduct(ctx context.Context, req CreateProductRequest) (*gormdb.Product, error) {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 200 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Product name is required and must be at most 200 characters", nil)
	}
	if !validProductAmounts(req.CostPrice, req.SellingPrice, req.Weight, req.Volume) || req.Stock < 0 || req.MinimumStock < 0 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Product prices, stock, weight, and volume cannot be negative or invalid", nil)
	}
	if len(req.SKUUpdates) == 0 && strings.TrimSpace(req.SKU) == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "At least one product SKU is required", nil)
	}
	kdsStation, err := normalizeKDSStation(req.KDSStation)
	if err != nil {
		return nil, err
	}
	// Parse category_id
	var categoryID uuid.UUID
	if req.CategoryID != "" {
		categoryID, err = uuid.Parse(req.CategoryID)
		if err != nil {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid category_id format", fmt.Errorf("category_id: %s", req.CategoryID))
		}
	}

	product := &gormdb.Product{
		SKU:          req.SKU,
		Barcode:      req.Barcode,
		Name:         req.Name,
		KDSStation:   kdsStation,
		Description:  req.Description,
		CategoryID:   categoryID,
		CostPrice:    req.CostPrice,
		SellingPrice: req.SellingPrice,
		Stock:        req.Stock,
		MinimumStock: req.MinimumStock,
	}
	configs := make([]repository.ProductSKUConfiguration, 0, len(req.SKUUpdates)+1)
	if len(req.SKUUpdates) > 0 {
		for _, item := range req.SKUUpdates {
			config, err := skuConfiguration(item, product.ID, true)
			if err != nil {
				return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid SKU or recipe configuration", err)
			}
			configs = append(configs, config)
		}
	} else if req.SKU != "" {
		configs = append(configs, repository.ProductSKUConfiguration{SKU: gormdb.ProductSKU{
			SKU: req.SKU, Barcode: req.Barcode, Variant: req.Variant, Color: req.Color,
			Size: req.Size, Unit: req.Unit, CostPrice: req.CostPrice,
			SellingPrice: req.SellingPrice, Stock: req.Stock, MinimumStock: req.MinimumStock,
			Weight: req.Weight, Volume: req.Volume, BatchNumber: req.BatchNumber,
			Location: req.Location, IsActive: true,
		}})
	}

	if len(configs) == 0 {
		if err := s.repos.Product.Create(ctx, product); err != nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "Failed to create product", err)
		}
	} else {
		db := s.repos.DB()
		if db == nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "Product configuration storage is unavailable", nil)
		}
		if err := repository.SaveProductConfiguration(ctx, db, product, configs, nil); err != nil {
			return nil, mapProductConfigurationError(err)
		}
	}

	realtime.PublishFromContext(ctx, realtime.Event{
		Event:      realtime.EventProductCreated,
		Resource:   "products",
		ResourceID: product.ID.String(),
	})

	return product, nil
}

// GetProduct gets a product by ID (without SKUs by default for performance)
func (s *Service) GetProduct(ctx context.Context, id string) (*gormdb.Product, error) {
	if !isValidUUID(id) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid product ID format", fmt.Errorf("id: %s", id))
	}

	product, err := s.repos.Product.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.ErrProductNotFound
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to get product", err)
	}

	return product, nil
}

// UpdateImageURL stores the public photo URL for a tenant-scoped product.
func (s *Service) UpdateImageURL(ctx context.Context, id, imageURL string) error {
	if !isValidUUID(id) || len(imageURL) > 500 {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Invalid product photo URL", nil)
	}
	if err := s.repos.Product.UpdateImageURL(ctx, id, imageURL); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperror.ErrProductNotFound
		}
		return apperror.Wrap(apperror.ErrInternal, "Failed to save product photo", err)
	}
	realtime.PublishFromContext(ctx, realtime.Event{Event: realtime.EventProductUpdated, Resource: "products", ResourceID: id})
	return nil
}

// GetProductByBarcode looks up a product by barcode (via product_skus)
func (s *Service) GetProductByBarcode(ctx context.Context, barcode string) (*gormdb.ProductSKU, error) {
	if barcode == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Barcode is required", nil)
	}

	productSKU, err := s.repos.ProductSKU.GetByBarcode(ctx, barcode)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.ErrProductNotFound
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to get product by barcode", err)
	}

	return productSKU, nil
}

// GetProductBySKU looks up a product by SKU (via product_skus)
func (s *Service) GetProductBySKU(ctx context.Context, sku string) (*gormdb.ProductSKU, error) {
	if sku == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "SKU is required", nil)
	}

	productSKU, err := s.repos.ProductSKU.GetBySKU(ctx, sku)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.ErrProductNotFound
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to get product by SKU", err)
	}

	return productSKU, nil
}

// ListProducts lists products with filters and pagination
func (s *Service) ListProducts(ctx context.Context, isActiveStr string, categoryIDStr string, page, perPage int32) (*ListProductsResult, error) {
	return s.ListProductsFiltered(ctx, isActiveStr, categoryIDStr, false, page, perPage)
}

func (s *Service) ListProductsFiltered(ctx context.Context, isActiveStr, categoryIDStr string, ingredientsOnly bool, page, perPage int32) (*ListProductsResult, error) {
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}

	products, totalCount, err := s.repos.Product.List(ctx, repository.ProductListParams{
		IsActive:        isActiveStr,
		CategoryID:      categoryIDStr,
		IngredientsOnly: ingredientsOnly,
		Page:            page,
		PerPage:         perPage,
	})
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to list products", err)
	}

	return &ListProductsResult{
		Products: products,
		Pagination: PaginationResult{
			TotalCount: totalCount,
			Page:       page,
			PerPage:    perPage,
		},
	}, nil
}

// LoadProductSKUs loads SKUs for multiple products in batch
func (s *Service) LoadProductSKUs(ctx context.Context, products []gormdb.Product) {
	if len(products) == 0 {
		return
	}

	productIDs := make([]uuid.UUID, len(products))
	for i, p := range products {
		productIDs[i] = p.ID
	}

	// Batch load all SKUs for these products
	for i := range products {
		skus, _, err := s.repos.ProductSKU.List(
			ctx,
			products[i].ID,
			"",  // search
			"",  // variant
			"",  // color
			"",  // size
			nil, // isActive
			1,   // page
			100, // perPage
		)
		if err == nil && len(skus) > 0 {
			products[i].ProductSKUs = skus
		}
	}
}

// SearchProducts searches products by name
func (s *Service) SearchProducts(ctx context.Context, name string, isActiveStr string, page, perPage int32) (*ListProductsResult, error) {
	return s.SearchProductsFiltered(ctx, name, isActiveStr, false, page, perPage)
}

func (s *Service) SearchProductsFiltered(ctx context.Context, name, isActiveStr string, ingredientsOnly bool, page, perPage int32) (*ListProductsResult, error) {
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}

	products, totalCount, err := s.repos.Product.SearchByName(ctx, repository.ProductSearchParams{
		Name:            name,
		IsActive:        isActiveStr,
		IngredientsOnly: ingredientsOnly,
		Page:            page,
		PerPage:         perPage,
	})
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to search products", err)
	}

	return &ListProductsResult{
		Products: products,
		Pagination: PaginationResult{
			TotalCount: totalCount,
			Page:       page,
			PerPage:    perPage,
		},
	}, nil
}

// UpdateProduct updates a product and its SKUs
func (s *Service) UpdateProduct(ctx context.Context, req UpdateProductRequest) (*gormdb.Product, error) {
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || len(req.Name) > 200 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Product name is required and must be at most 200 characters", nil)
	}
	if !validProductAmounts(req.CostPrice, req.SellingPrice, 0, 0) || req.MinimumStock < 0 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Product prices and minimum stock cannot be negative or invalid", nil)
	}
	if !isValidUUID(req.ID) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid product ID format", fmt.Errorf("id: %s", req.ID))
	}

	// Check if product exists
	product, err := s.repos.Product.GetByID(ctx, req.ID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.ErrProductNotFound
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to get product", err)
	}
	if req.KDSStation != "" {
		station, err := normalizeKDSStation(req.KDSStation)
		if err != nil {
			return nil, err
		}
		product.KDSStation = station
	}

	// Update product fields
	if req.Name != "" {
		product.Name = req.Name
	}
	if req.Description != "" {
		product.Description = req.Description
	}
	if req.CategoryID != "" {
		categoryID, err := uuid.Parse(req.CategoryID)
		if err != nil {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid category_id format", fmt.Errorf("category_id: %s", req.CategoryID))
		}
		product.CategoryID = categoryID
	}
	if req.CostPrice > 0 {
		product.CostPrice = req.CostPrice
	}
	if req.SellingPrice > 0 {
		product.SellingPrice = req.SellingPrice
	}
	if req.MinimumStock > 0 {
		product.MinimumStock = req.MinimumStock
	}
	product.IsActive = req.IsActive
	configs := make([]repository.ProductSKUConfiguration, 0, len(req.SKUUpdates))
	for _, item := range req.SKUUpdates {
		var sku gormdb.ProductSKU
		if item.ID != "" {
			skuID, parseErr := uuid.Parse(item.ID)
			if parseErr != nil {
				return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid SKU ID", parseErr)
			}
			current, getErr := s.repos.ProductSKU.GetByID(ctx, skuID)
			if getErr != nil {
				return nil, mapProductConfigurationError(getErr)
			}
			if current.ProductID != product.ID {
				return nil, apperror.Wrap(apperror.ErrInvalidRequest, "SKU does not belong to this product", nil)
			}
			sku = *current
		} else {
			sku = gormdb.ProductSKU{ProductID: product.ID, IsActive: true}
		}
		applySKUUpdate(&sku, item)
		config, err := skuConfiguration(item, product.ID, item.ID == "")
		if err != nil {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid SKU or recipe configuration", err)
		}
		config.SKU = sku
		configs = append(configs, config)
	}
	deleteIDs := make([]uuid.UUID, 0, len(req.SKUsToDelete))
	for _, id := range req.SKUsToDelete {
		parsed, parseErr := uuid.Parse(id)
		if parseErr != nil {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid SKU ID", parseErr)
		}
		deleteIDs = append(deleteIDs, parsed)
	}
	if len(configs) == 0 && len(deleteIDs) == 0 {
		if err := s.repos.Product.Update(ctx, product); err != nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "Failed to update product", err)
		}
	} else {
		db := s.repos.DB()
		if db == nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "Product configuration storage is unavailable", nil)
		}
		if err := repository.SaveProductConfiguration(ctx, db, product, configs, deleteIDs); err != nil {
			return nil, mapProductConfigurationError(err)
		}
	}

	realtime.PublishFromContext(ctx, realtime.Event{
		Event:      realtime.EventProductUpdated,
		Resource:   "products",
		ResourceID: product.ID.String(),
	})

	return product, nil
}

// DeleteProduct deletes a product
func (s *Service) DeleteProduct(ctx context.Context, idStr string) error {
	if !isValidUUID(idStr) {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Invalid product ID format", fmt.Errorf("id: %s", idStr))
	}

	// Check if product exists
	_, err := s.repos.Product.GetByID(ctx, idStr)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperror.ErrProductNotFound
		}
		return apperror.Wrap(apperror.ErrInternal, "Failed to get product", err)
	}

	if err := s.repos.Product.Delete(ctx, idStr); err != nil {
		return err
	}

	realtime.PublishFromContext(ctx, realtime.Event{
		Event:      realtime.EventProductDeleted,
		Resource:   "products",
		ResourceID: idStr,
	})
	return nil
}

// ActivateProduct activates a product
func (s *Service) ActivateProduct(ctx context.Context, idStr string) error {
	if !isValidUUID(idStr) {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Invalid product ID format", fmt.Errorf("id: %s", idStr))
	}

	// Check if product exists
	_, err := s.repos.Product.GetByID(ctx, idStr)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperror.ErrProductNotFound
		}
		return apperror.Wrap(apperror.ErrInternal, "Failed to get product", err)
	}

	if err := s.repos.Product.Activate(ctx, idStr); err != nil {
		return err
	}

	realtime.PublishFromContext(ctx, realtime.Event{
		Event:      realtime.EventProductUpdated,
		Resource:   "products",
		ResourceID: idStr,
	})
	return nil
}

// DeactivateProduct deactivates a product
func (s *Service) DeactivateProduct(ctx context.Context, idStr string) error {
	if !isValidUUID(idStr) {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Invalid product ID format", fmt.Errorf("id: %s", idStr))
	}

	// Check if product exists
	_, err := s.repos.Product.GetByID(ctx, idStr)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperror.ErrProductNotFound
		}
		return apperror.Wrap(apperror.ErrInternal, "Failed to get product", err)
	}

	if err := s.repos.Product.Deactivate(ctx, idStr); err != nil {
		return err
	}

	realtime.PublishFromContext(ctx, realtime.Event{
		Event:      realtime.EventProductUpdated,
		Resource:   "products",
		ResourceID: idStr,
	})
	return nil
}

// GetLowStockProducts lists products with low stock
func (s *Service) GetLowStockProducts(ctx context.Context, page, perPage int32) (*ListProductsResult, error) {
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}

	products, totalCount, err := s.repos.Product.GetLowStock(ctx, repository.PaginationParams{
		Page:    page,
		PerPage: perPage,
	})
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to get low stock products", err)
	}

	return &ListProductsResult{
		Products: products,
		Pagination: PaginationResult{
			TotalCount: totalCount,
			Page:       page,
			PerPage:    perPage,
		},
	}, nil
}

// CreateProductRequest represents the request to create a product
type CreateProductRequest struct {
	Name         string
	KDSStation   string
	Description  string
	CategoryID   string
	CostPrice    float64
	SellingPrice float64
	Stock        int32
	MinimumStock int32

	// Default SKU fields
	SKU         string
	Barcode     string
	Variant     string
	Color       string
	Size        string
	Unit        string
	Weight      float64
	Volume      float64
	BatchNumber string
	Location    string
	SKUUpdates  []SKUUpdateItem
}

// UpdateProductRequest represents the request to update a product
type UpdateProductRequest struct {
	ID           string
	Name         string
	KDSStation   string
	Description  string
	CategoryID   string
	CostPrice    float64
	SellingPrice float64
	MinimumStock int32
	IsActive     bool

	// SKU updates
	SKUUpdates   []SKUUpdateItem
	SKUsToDelete []string
}

func normalizeKDSStation(station string) (string, error) {
	station = strings.ToUpper(strings.TrimSpace(station))
	if station == "" {
		return "KITCHEN", nil
	}
	if station != "BAR" && station != "KITCHEN" {
		return "", apperror.Wrap(apperror.ErrInvalidRequest, "KDS station must be BAR or KITCHEN", nil)
	}
	return station, nil
}

// SKUUpdateItem represents an SKU to create or update
type SKUUpdateItem struct {
	ID                string
	SKU               string
	Barcode           string
	Variant           string
	Color             string
	Size              string
	Unit              string
	CostPrice         float64
	SellingPrice      float64
	Stock             *int32
	MinimumStock      int32
	Weight            float64
	Volume            float64
	ExpiryDate        string
	BatchNumber       string
	Location          string
	ImageURL          string
	IsActive          bool
	Metadata          map[string]string
	StockTrackingMode string
	IsIngredient      *bool
	RecipeIngredients []RecipeIngredientUpdate
}

func validProductAmounts(values ...float64) bool {
	for _, value := range values {
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			return false
		}
	}
	return true
}

type RecipeIngredientUpdate struct {
	IngredientSKUID string
	Quantity        int32
}

type RecipeImportIngredient struct {
	SKU      string
	Quantity int32
}

type CreateRecipeProductFromImportParams struct {
	StoreID      uuid.UUID
	Name         string
	CategoryID   string
	SKU          string
	SellingPrice float64
	Ingredients  []RecipeImportIngredient
}

const maxRecipeCostPrice = 9999999999999.99

func (s *Service) CreateRecipeProductFromImport(ctx context.Context, params CreateRecipeProductFromImportParams) (*gormdb.Product, error) {
	if params.StoreID == uuid.Nil || strings.TrimSpace(params.Name) == "" || strings.TrimSpace(params.SKU) == "" ||
		math.IsNaN(params.SellingPrice) || math.IsInf(params.SellingPrice, 0) || params.SellingPrice < 0 || params.SellingPrice > maxRecipeCostPrice || len(params.Ingredients) == 0 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid recipe product details", nil)
	}
	if existing, err := s.repos.ProductSKU.GetBySKUInStore(ctx, params.SKU, params.StoreID.String()); err == nil && existing != nil {
		return nil, apperror.Wrap(apperror.ErrAlreadyExists, "Product SKU already exists", nil)
	} else if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to check product SKU", err)
	}

	components := make([]RecipeIngredientUpdate, 0, len(params.Ingredients))
	seen := make(map[uuid.UUID]bool, len(params.Ingredients))
	var cost float64
	for _, input := range params.Ingredients {
		if strings.TrimSpace(input.SKU) == "" || input.Quantity <= 0 {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Recipe ingredient SKU and quantity are required", nil)
		}
		ingredient, err := s.repos.ProductSKU.GetBySKUInStore(ctx, input.SKU, params.StoreID.String())
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, apperror.Wrap(apperror.ErrInvalidRequest, fmt.Sprintf("Ingredient SKU '%s' was not found", input.SKU), nil)
			}
			return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load recipe ingredient", err)
		}
		if !ingredient.IsIngredient || ingredient.StockTrackingMode != "DIRECT" || (ingredient.Unit != "g" && ingredient.Unit != "ml" && ingredient.Unit != "pcs") || seen[ingredient.ID] {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, fmt.Sprintf("Ingredient SKU '%s' must be unique, direct-stock, and measured in g, ml, or pcs", input.SKU), nil)
		}
		seen[ingredient.ID] = true
		components = append(components, RecipeIngredientUpdate{IngredientSKUID: ingredient.ID.String(), Quantity: input.Quantity})
		cost += ingredient.CostPrice * float64(input.Quantity)
		if math.IsNaN(cost) || math.IsInf(cost, 0) || cost > maxRecipeCostPrice {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Calculated recipe cost is too large", nil)
		}
	}

	notIngredient := false
	return s.CreateProduct(ctx, CreateProductRequest{
		Name: params.Name, CategoryID: params.CategoryID, CostPrice: cost, SellingPrice: params.SellingPrice,
		SKUUpdates: []SKUUpdateItem{{
			SKU: params.SKU, Unit: "pcs", CostPrice: cost, SellingPrice: params.SellingPrice,
			StockTrackingMode: "RECIPE", IsIngredient: &notIngredient, RecipeIngredients: components,
		}},
	})
}

func skuConfiguration(item SKUUpdateItem, productID uuid.UUID, creating bool) (repository.ProductSKUConfiguration, error) {
	if creating && strings.TrimSpace(item.SKU) == "" {
		return repository.ProductSKUConfiguration{}, fmt.Errorf("SKU is required")
	}
	if !validProductAmounts(item.CostPrice, item.SellingPrice, item.Weight, item.Volume) || item.MinimumStock < 0 || (item.Stock != nil && *item.Stock < 0) {
		return repository.ProductSKUConfiguration{}, fmt.Errorf("SKU prices, stock, weight, and volume cannot be negative or invalid")
	}
	config := repository.ProductSKUConfiguration{StockTrackingMode: item.StockTrackingMode, IsIngredient: item.IsIngredient}
	if item.Stock != nil {
		config.StockProvided = true
		config.SKU.Stock = *item.Stock
	}
	if creating {
		config.SKU.ProductID = productID
		config.SKU.SKU = item.SKU
		config.SKU.Barcode = item.Barcode
		config.SKU.Variant = item.Variant
		config.SKU.Color = item.Color
		config.SKU.Size = item.Size
		config.SKU.Unit = item.Unit
		config.SKU.CostPrice = item.CostPrice
		config.SKU.SellingPrice = item.SellingPrice
		config.SKU.MinimumStock = item.MinimumStock
		config.SKU.Weight = item.Weight
		config.SKU.Volume = item.Volume
		config.SKU.BatchNumber = item.BatchNumber
		config.SKU.Location = item.Location
		config.SKU.ImageURL = item.ImageURL
		config.SKU.IsActive = true
		if item.Metadata != nil {
			config.SKU.Metadata = make(map[string]any, len(item.Metadata))
			for key, value := range item.Metadata {
				config.SKU.Metadata[key] = value
			}
		}
		if item.ExpiryDate != "" {
			if expiry, err := timeutil.ParseFlexible(item.ExpiryDate); err == nil {
				config.SKU.ExpiryDate = &expiry
			}
		}
	}
	for _, ingredient := range item.RecipeIngredients {
		id, err := uuid.Parse(ingredient.IngredientSKUID)
		if err != nil || ingredient.Quantity <= 0 {
			return config, fmt.Errorf("invalid ingredient SKU or quantity")
		}
		config.RecipeIngredients = append(config.RecipeIngredients, repository.RecipeComponent{
			IngredientSKUID: id,
			Quantity:        ingredient.Quantity,
		})
	}
	return config, nil
}

func applySKUUpdate(sku *gormdb.ProductSKU, item SKUUpdateItem) {
	if item.SKU != "" {
		sku.SKU = item.SKU
	}
	if item.Barcode != "" {
		sku.Barcode = item.Barcode
	}
	if item.Variant != "" {
		sku.Variant = item.Variant
	}
	if item.Color != "" {
		sku.Color = item.Color
	}
	if item.Size != "" {
		sku.Size = item.Size
	}
	if item.Unit != "" {
		sku.Unit = item.Unit
	}
	if item.CostPrice > 0 {
		sku.CostPrice = item.CostPrice
	}
	if item.SellingPrice > 0 {
		sku.SellingPrice = item.SellingPrice
	}
	if item.Stock != nil {
		sku.Stock = *item.Stock
	}
	if item.MinimumStock > 0 {
		sku.MinimumStock = item.MinimumStock
	}
	if item.Weight > 0 {
		sku.Weight = item.Weight
	}
	if item.Volume > 0 {
		sku.Volume = item.Volume
	}
	if item.BatchNumber != "" {
		sku.BatchNumber = item.BatchNumber
	}
	if item.Location != "" {
		sku.Location = item.Location
	}
	if item.ImageURL != "" {
		sku.ImageURL = item.ImageURL
	}
	if sku.ID != uuid.Nil {
		sku.IsActive = item.IsActive
	}
	if item.Metadata != nil {
		sku.Metadata = make(map[string]any, len(item.Metadata))
		for key, value := range item.Metadata {
			sku.Metadata[key] = value
		}
	}
	if item.ExpiryDate != "" {
		if expiry, err := timeutil.ParseFlexible(item.ExpiryDate); err == nil {
			sku.ExpiryDate = &expiry
		}
	}
}

func mapProductConfigurationError(err error) error {
	if errors.Is(err, repository.ErrDuplicateProductSKU) {
		return apperror.Wrap(apperror.ErrAlreadyExists, "Product SKU already exists", err)
	}
	if errors.Is(err, repository.ErrInvalidSKUConfiguration) || errors.Is(err, repository.ErrRecipeManagedStock) || errors.Is(err, repository.ErrSKUUsedAsIngredient) || errors.Is(err, gorm.ErrRecordNotFound) {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Invalid SKU or recipe configuration", err)
	}
	return apperror.MapError(err)
}

// CreateProductFromImportParams carries fields for a simplified CSV/Excel import.
type CreateProductFromImportParams struct {
	StoreID      uuid.UUID
	UserID       uuid.UUID
	Name         string
	CategoryID   string
	CostPrice    float64
	SellingPrice float64
	Stock        int
	MinimumStock int
	SKU          string
	Barcode      string
	Unit         string
	Variant      string
}

// CreateProductFromImport creates a product + default SKU from an import row.
func (s *Service) CreateProductSKUForImport(ctx context.Context, productID uuid.UUID, p CreateProductFromImportParams) (*gormdb.ProductSKU, error) {
	p.SKU, p.Name = strings.TrimSpace(p.SKU), strings.TrimSpace(p.Name)
	if p.SKU == "" || len(p.SKU) > 100 || p.Name == "" || p.Stock < 0 || p.MinimumStock < 0 || !validProductAmounts(p.CostPrice, p.SellingPrice) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Product SKU import requires a name, SKU, and valid non-negative amounts", nil)
	}
	unit := p.Unit
	if unit == "" {
		unit = "pcs"
	}
	sku := &gormdb.ProductSKU{
		ProductID:    productID,
		StoreID:      p.StoreID,
		SKU:          p.SKU,
		Barcode:      p.Barcode,
		Variant:      p.Variant,
		Unit:         unit,
		CostPrice:    p.CostPrice,
		SellingPrice: p.SellingPrice,
		Stock:        int32(p.Stock),
		MinimumStock: int32(p.MinimumStock),
		IsActive:     true,
	}
	if err := s.repos.ProductSKU.Create(ctx, sku); err != nil {
		return nil, mapProductConfigurationError(err)
	}
	return sku, nil
}

// CreateProductFromImport creates a product + SKU from an import row.
// If a product with the same name (case-insensitive) already exists in the
// store, the SKU is added to that existing product instead of creating a
// duplicate product.
func (s *Service) CreateProductFromImport(ctx context.Context, p CreateProductFromImportParams) (*gormdb.Product, error) {
	p.Name, p.SKU = strings.TrimSpace(p.Name), strings.TrimSpace(p.SKU)
	if p.Name == "" || len(p.Name) > 200 || p.SKU == "" || len(p.SKU) > 100 || p.Stock < 0 || p.MinimumStock < 0 || !validProductAmounts(p.CostPrice, p.SellingPrice) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Product import requires a name, SKU, and valid non-negative amounts", nil)
	}
	var catID uuid.UUID
	if p.CategoryID != "" {
		catID, _ = uuid.Parse(p.CategoryID)
	}

	// Find existing product by name in this store (case-insensitive).
	var existing *gormdb.Product
	if p.Name != "" {
		products, _, err := s.repos.Product.SearchByName(ctx, repository.ProductSearchParams{
			Name:     p.Name,
			IsActive: "",
			Page:     1,
			PerPage:  1,
		})
		if err == nil && len(products) > 0 && products[0].Name != "" {
			// Simple case-insensitive match on the first result.
			if strings.EqualFold(products[0].Name, p.Name) && products[0].StoreID == p.StoreID {
				existing = &products[0]
			}
		}
	}

	if existing != nil {
		// Reuse existing product, just add the SKU.
		if _, err := s.CreateProductSKUForImport(ctx, existing.ID, p); err != nil {
			return existing, err
		}
		return existing, nil
	}

	prod := &gormdb.Product{
		StoreID:      p.StoreID,
		Name:         p.Name,
		CategoryID:   catID,
		CostPrice:    p.CostPrice,
		SellingPrice: p.SellingPrice,
		Stock:        int32(p.Stock),
		MinimumStock: int32(p.MinimumStock),
		IsActive:     true,
	}
	if err := s.repos.Product.Create(ctx, prod); err != nil {
		return nil, err
	}

	if _, err := s.CreateProductSKUForImport(ctx, prod.ID, p); err != nil {
		return prod, err
	}
	return prod, nil
}

// isValidUUID validates UUID format
func isValidUUID(s string) bool {
	if s == "" {
		return false
	}
	_, err := uuid.Parse(s)
	return err == nil
}
