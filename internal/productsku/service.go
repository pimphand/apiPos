package productsku

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/realtime"
	"apiPos/internal/repository"
)

// Service handles product SKU business logic
type Service struct {
	productSKURepo repository.ProductSKURepository
	recipeRepo     repository.RecipeRepository
}

// NewService creates a new product SKU service
func NewService(productSKURepo repository.ProductSKURepository, recipeRepos ...repository.RecipeRepository) *Service {
	s := &Service{productSKURepo: productSKURepo}
	if len(recipeRepos) > 0 {
		s.recipeRepo = recipeRepos[0]
	}
	return s
}

type RecipeIngredientInput struct {
	IngredientSKUID string
	Quantity        int32
}

type RecipeIngredient struct {
	IngredientSKUID string
	ProductName     string
	SKU             string
	Variant         string
	Unit            string
	Quantity        int32
	Stock           int32
}

type Recipe struct {
	SKUID          string
	Ingredients    []RecipeIngredient
	AvailableStock int32
}

// CreateProductSKU creates a new product SKU
func (s *Service) CreateProductSKU(ctx context.Context, productID, sku, barcode, variant, color, size, unit string, costPrice, sellingPrice float64, stock, minimumStock int32, weight, volume float64, expiryDate *time.Time, batchNumber, location, imageURL string, isActive bool, metadata map[string]string) (*gormdb.ProductSKU, error) {
	productUUID, err := uuid.Parse(productID)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid product ID", nil)
	}
	sku = strings.TrimSpace(sku)
	if len(sku) > 100 || !validSKUValues(costPrice, sellingPrice, weight, volume) || stock < 0 || minimumStock < 0 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "SKU code must be at most 100 characters; prices, stock, weight, and volume must be valid and non-negative", nil)
	}
	productSKU := &gormdb.ProductSKU{
		ProductID:         productUUID,
		SKU:               sku,
		Barcode:           barcode,
		Variant:           variant,
		Color:             color,
		Size:              size,
		Unit:              unit,
		CostPrice:         costPrice,
		SellingPrice:      sellingPrice,
		Stock:             stock,
		MinimumStock:      minimumStock,
		Weight:            weight,
		Volume:            volume,
		ExpiryDate:        expiryDate,
		BatchNumber:       batchNumber,
		Location:          location,
		ImageURL:          imageURL,
		IsActive:          isActive,
		StockTrackingMode: "DIRECT",
	}

	if metadata != nil {
		productSKU.Metadata = make(map[string]any)
		for k, v := range metadata {
			productSKU.Metadata[k] = v
		}
	}

	if err := s.productSKURepo.Create(ctx, productSKU); err != nil {
		return nil, mapProductSKUError(err)
	}

	realtime.PublishFromContext(ctx, realtime.Event{
		Event:      realtime.EventProductSKUCreated,
		Resource:   "product_skus",
		ResourceID: productSKU.ID.String(),
	})

	return productSKU, nil
}

// GetProductSKU gets a product SKU by ID
func (s *Service) GetProductSKU(ctx context.Context, id string) (*gormdb.ProductSKU, error) {
	productSKUID, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}

	return s.productSKURepo.GetByID(ctx, productSKUID)
}

// GetProductSKUByBarcode gets a product SKU by barcode
func (s *Service) GetProductSKUByBarcode(ctx context.Context, barcode string) (*gormdb.ProductSKU, error) {
	if barcode == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Barcode is required", nil)
	}
	return s.productSKURepo.GetByBarcode(ctx, barcode)
}

// GetProductSKUBySKUCode gets a product SKU by SKU code
func (s *Service) GetProductSKUBySKUCode(ctx context.Context, sku string) (*gormdb.ProductSKU, error) {
	if sku == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "SKU is required", nil)
	}
	return s.productSKURepo.GetBySKU(ctx, sku)
}

// ListProductSKUs lists product SKUs by product ID
func (s *Service) ListProductSKUs(ctx context.Context, productID string, search, variant, color, size string, isActive *bool, page, perPage int) ([]gormdb.ProductSKU, int64, error) {
	productUUID, err := uuid.Parse(productID)
	if err != nil {
		return nil, 0, err
	}

	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}

	return s.productSKURepo.List(ctx, productUUID, search, variant, color, size, isActive, page, perPage)
}

// ListAllProductSKUs lists all product SKUs
func (s *Service) ListAllProductSKUs(ctx context.Context, search, variant, color, size string, isActive *bool, productID string, page, perPage int) ([]gormdb.ProductSKU, int64, error) {
	var productUUID uuid.UUID
	if productID != "" {
		productUUID, _ = uuid.Parse(productID)
	}

	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}

	return s.productSKURepo.ListAll(ctx, search, variant, color, size, isActive, productUUID, page, perPage)
}

func calculateRecipeAvailableStock(items []gormdb.ProductSKURecipeItem) int32 {
	if len(items) == 0 {
		return 0
	}
	available := int32(-1)
	for _, item := range items {
		if item.Quantity <= 0 || item.IngredientSKU.Stock < 0 {
			return 0
		}
		limit := item.IngredientSKU.Stock / item.Quantity
		if available < 0 || limit < available {
			available = limit
		}
	}
	return available
}

func (s *Service) GetRecipe(ctx context.Context, storeID, outputSKUID string) (*Recipe, error) {
	if s.recipeRepo == nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Recipe service is not configured", nil)
	}
	store, err := uuid.Parse(storeID)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid store ID", err)
	}
	output, err := uuid.Parse(outputSKUID)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid SKU ID", err)
	}
	items, err := s.recipeRepo.GetRecipeItems(ctx, store, output)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.Wrap(apperror.ErrNotFound, "SKU not found in this store", err)
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load recipe", err)
	}
	recipe := &Recipe{SKUID: outputSKUID, Ingredients: make([]RecipeIngredient, 0, len(items))}
	for _, item := range items {
		recipe.Ingredients = append(recipe.Ingredients, RecipeIngredient{
			IngredientSKUID: item.IngredientSKUID.String(),
			ProductName:     item.IngredientSKU.Product.Name,
			SKU:             item.IngredientSKU.SKU,
			Variant:         item.IngredientSKU.Variant,
			Unit:            item.IngredientSKU.Unit,
			Quantity:        item.Quantity,
			Stock:           item.IngredientSKU.Stock,
		})
	}
	recipe.AvailableStock = calculateRecipeAvailableStock(items)
	return recipe, nil
}

func (s *Service) ReplaceRecipe(ctx context.Context, storeID, outputSKUID string, inputs []RecipeIngredientInput) (*Recipe, error) {
	if s.recipeRepo == nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Recipe service is not configured", nil)
	}
	store, err := uuid.Parse(storeID)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid store ID", err)
	}
	output, err := uuid.Parse(outputSKUID)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid SKU ID", err)
	}
	if len(inputs) == 0 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Recipe must contain at least one ingredient", nil)
	}
	components := make([]repository.RecipeComponent, 0, len(inputs))
	seen := make(map[uuid.UUID]bool, len(inputs))
	for _, input := range inputs {
		id, err := uuid.Parse(input.IngredientSKUID)
		if err != nil || id == output || seen[id] || input.Quantity <= 0 {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Recipe ingredients must be unique, different from the output SKU, and have a positive quantity", err)
		}
		seen[id] = true
		components = append(components, repository.RecipeComponent{IngredientSKUID: id, Quantity: input.Quantity})
	}
	if err := s.recipeRepo.ReplaceRecipe(ctx, store, output, components); err != nil {
		if errors.Is(err, repository.ErrSKUUsedAsIngredient) {
			return nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Remove this SKU from other recipes before enabling recipe stock", err)
		}
		if errors.Is(err, repository.ErrRecipeManagedStock) {
			return nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Ingredients must use direct stock in g, ml, or pcs", err)
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.Wrap(apperror.ErrNotFound, "Output or ingredient SKU not found in this store", err)
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to save recipe", err)
	}
	return s.GetRecipe(ctx, storeID, outputSKUID)
}

func (s *Service) DeleteRecipe(ctx context.Context, storeID, outputSKUID string) (*Recipe, error) {
	if s.recipeRepo == nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Recipe service is not configured", nil)
	}
	store, err := uuid.Parse(storeID)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid store ID", err)
	}
	output, err := uuid.Parse(outputSKUID)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid SKU ID", err)
	}
	available, err := s.recipeRepo.DeleteRecipe(ctx, store, output)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.Wrap(apperror.ErrNotFound, "Recipe not found", err)
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to delete recipe", err)
	}
	return &Recipe{SKUID: outputSKUID, Ingredients: []RecipeIngredient{}, AvailableStock: available}, nil
}

// UpdateProductSKU updates a product SKU
func (s *Service) UpdateProductSKU(ctx context.Context, id, sku, barcode, variant, color, size, unit string, costPrice, sellingPrice float64, stock, minimumStock int32, weight, volume float64, expiryDate *time.Time, batchNumber, location, imageURL string, isActive bool, metadata map[string]string) (*gormdb.ProductSKU, error) {
	sku = strings.TrimSpace(sku)
	if len(sku) > 100 || !validSKUValues(costPrice, sellingPrice, weight, volume) || stock < 0 || minimumStock < 0 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "SKU code must be at most 100 characters; prices, stock, weight, and volume must be valid and non-negative", nil)
	}
	productSKUID, err := uuid.Parse(id)
	if err != nil {
		return nil, err
	}

	productSKU, err := s.productSKURepo.GetByID(ctx, productSKUID)
	if err != nil {
		return nil, err
	}

	// Update fields
	if sku != "" {
		productSKU.SKU = sku
	}
	if barcode != "" {
		productSKU.Barcode = barcode
	}
	if variant != "" {
		productSKU.Variant = variant
	}
	if color != "" {
		productSKU.Color = color
	}
	if size != "" {
		productSKU.Size = size
	}
	if unit != "" {
		productSKU.Unit = unit
	}
	if costPrice > 0 {
		productSKU.CostPrice = costPrice
	}
	if sellingPrice > 0 {
		productSKU.SellingPrice = sellingPrice
	}
	if stock >= 0 && productSKU.StockTrackingMode != "RECIPE" {
		productSKU.Stock = stock
	}
	if minimumStock >= 0 {
		productSKU.MinimumStock = minimumStock
	}
	if weight > 0 {
		productSKU.Weight = weight
	}
	if volume > 0 {
		productSKU.Volume = volume
	}
	if expiryDate != nil {
		productSKU.ExpiryDate = expiryDate
	}
	if batchNumber != "" {
		productSKU.BatchNumber = batchNumber
	}
	if location != "" {
		productSKU.Location = location
	}
	if imageURL != "" {
		productSKU.ImageURL = imageURL
	}
	productSKU.IsActive = isActive
	if metadata != nil {
		productSKU.Metadata = make(map[string]any)
		for k, v := range metadata {
			productSKU.Metadata[k] = v
		}
	}

	if err := s.productSKURepo.Update(ctx, productSKU); err != nil {
		return nil, mapProductSKUError(err)
	}

	realtime.PublishFromContext(ctx, realtime.Event{
		Event:      realtime.EventProductSKUUpdated,
		Resource:   "product_skus",
		ResourceID: productSKU.ID.String(),
	})

	return productSKU, nil
}

func mapProductSKUError(err error) error {
	if errors.Is(err, repository.ErrDuplicateProductSKU) {
		return apperror.Wrap(apperror.ErrAlreadyExists, "Product SKU already exists", err)
	}
	return err
}

func validSKUValues(values ...float64) bool {
	for _, value := range values {
		if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
			return false
		}
	}
	return true
}

// DeleteProductSKU deletes a product SKU
func (s *Service) DeleteProductSKU(ctx context.Context, id string) error {
	productSKUID, err := uuid.Parse(id)
	if err != nil {
		return err
	}
	productSKU, err := s.productSKURepo.GetByID(ctx, productSKUID)
	if err != nil {
		return err
	}
	if productSKU.StockTrackingMode == "RECIPE" {
		productSKU.IsActive = false
		if err := s.productSKURepo.Update(ctx, productSKU); err != nil {
			return err
		}
		realtime.PublishFromContext(ctx, realtime.Event{
			Event:      realtime.EventProductSKUUpdated,
			Resource:   "product_skus",
			ResourceID: id,
		})
		return nil
	}

	if err := s.productSKURepo.Delete(ctx, productSKUID); err != nil {
		if errors.Is(err, repository.ErrSKUUsedAsIngredient) {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Ingredient is used in a recipe. Remove it from recipes first.", err)
		}
		return err
	}

	realtime.PublishFromContext(ctx, realtime.Event{
		Event:      realtime.EventProductSKUDeleted,
		Resource:   "product_skus",
		ResourceID: id,
	})
	return nil
}
