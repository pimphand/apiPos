package repository

import (
	"context"
	"sort"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	gormdb "apiPos/internal/database/gorm"
)

// ProductSKURepository defines the interface for product SKU data operations
type ProductSKURepository interface {
	Create(ctx context.Context, productSKU *gormdb.ProductSKU) error
	GetByID(ctx context.Context, id uuid.UUID) (*gormdb.ProductSKU, error)
	GetByBarcode(ctx context.Context, barcode string) (*gormdb.ProductSKU, error)
	GetBySKU(ctx context.Context, sku string) (*gormdb.ProductSKU, error)
	GetBySKUInStore(ctx context.Context, sku string, storeID string) (*gormdb.ProductSKU, error)
	List(ctx context.Context, productID uuid.UUID, search, variant, color, size string, isActive *bool, page, perPage int) ([]gormdb.ProductSKU, int64, error)
	ListAll(ctx context.Context, search, variant, color, size string, isActive *bool, productID uuid.UUID, page, perPage int) ([]gormdb.ProductSKU, int64, error)
	Update(ctx context.Context, productSKU *gormdb.ProductSKU) error
	Delete(ctx context.Context, id uuid.UUID) error
	CountByProductIDs(ctx context.Context, productIDs []uuid.UUID) (map[string]int32, error)
}

type productSKURepository struct {
	*GormBase
}

// NewProductSKURepository creates a new ProductSKU repository
func NewProductSKURepository(db *gorm.DB) ProductSKURepository {
	return &productSKURepository{GormBase: NewGormBase(db)}
}

func (r *productSKURepository) Create(ctx context.Context, productSKU *gormdb.ProductSKU) error {
	productSKU.ID = uuid.New()
	productSKU.CreatedAt = time.Now()
	productSKU.UpdatedAt = time.Now()
	return r.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if productSKU.StoreID == uuid.Nil {
			var parent gormdb.Product
			if err := tx.Select("store_id").Where("id = ?", productSKU.ProductID).First(&parent).Error; err != nil {
				return err
			}
			productSKU.StoreID = parent.StoreID
		}
		if err := ensureUniqueProductSKU(tx, productSKU.StoreID, productSKU.SKU, uuid.Nil); err != nil {
			return err
		}
		if err := tx.Create(productSKU).Error; err != nil {
			return err
		}
		return RecomputeProductStocksForSKUs(tx, []uuid.UUID{productSKU.ID}, productSKU.ProductID)
	})
}

func (r *productSKURepository) GetByID(ctx context.Context, id uuid.UUID) (*gormdb.ProductSKU, error) {
	var productSKU gormdb.ProductSKU
	err := r.WithContext(ctx).Where("id = ?", id).First(&productSKU).Error
	if err != nil {
		return nil, err
	}
	skus := []gormdb.ProductSKU{productSKU}
	if err := r.applyRecipeStocks(ctx, skus); err != nil {
		return nil, err
	}
	return &skus[0], nil
}

func (r *productSKURepository) GetByBarcode(ctx context.Context, barcode string) (*gormdb.ProductSKU, error) {
	var productSKU gormdb.ProductSKU
	err := r.WithContext(ctx).Where("barcode = ? AND is_active = ?", barcode, true).First(&productSKU).Error
	if err != nil {
		return nil, err
	}
	skus := []gormdb.ProductSKU{productSKU}
	if err := r.applyRecipeStocks(ctx, skus); err != nil {
		return nil, err
	}
	return &skus[0], nil
}

func (r *productSKURepository) GetBySKU(ctx context.Context, sku string) (*gormdb.ProductSKU, error) {
	var productSKU gormdb.ProductSKU
	err := r.WithContext(ctx).Where("sku = ? AND is_active = ?", sku, true).First(&productSKU).Error
	if err != nil {
		return nil, err
	}
	skus := []gormdb.ProductSKU{productSKU}
	if err := r.applyRecipeStocks(ctx, skus); err != nil {
		return nil, err
	}
	return &skus[0], nil
}

func (r *productSKURepository) GetBySKUInStore(ctx context.Context, sku string, storeID string) (*gormdb.ProductSKU, error) {
	var productSKU gormdb.ProductSKU
	err := r.WithContext(ctx).Where("sku = ? AND store_id = ?", sku, storeID).First(&productSKU).Error
	if err != nil {
		return nil, err
	}
	skus := []gormdb.ProductSKU{productSKU}
	if err := r.applyRecipeStocks(ctx, skus); err != nil {
		return nil, err
	}
	return &skus[0], nil
}

func (r *productSKURepository) List(ctx context.Context, productID uuid.UUID, search, variant, color, size string, isActive *bool, page, perPage int) ([]gormdb.ProductSKU, int64, error) {
	var productSKUs []gormdb.ProductSKU
	var totalCount int64

	query := r.WithContext(ctx).Model(&gormdb.ProductSKU{})

	if productID != uuid.Nil {
		query = query.Where("product_id = ?", productID)
	}

	if search != "" {
		query = query.Where("(sku ILIKE ? OR variant ILIKE ? OR barcode ILIKE ?)", "%"+search+"%", "%"+search+"%", "%"+search+"%")
	}

	if variant != "" {
		query = query.Where("variant = ?", variant)
	}

	if color != "" {
		query = query.Where("color = ?", color)
	}

	if size != "" {
		query = query.Where("size = ?", size)
	}

	if isActive != nil {
		query = query.Where("is_active = ?", *isActive)
	}

	err := query.Count(&totalCount).Error
	if err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * perPage
	err = query.Offset(offset).Limit(perPage).Order("created_at DESC").Find(&productSKUs).Error
	if err != nil {
		return nil, 0, err
	}
	if err := r.applyRecipeStocks(ctx, productSKUs); err != nil {
		return nil, 0, err
	}

	return productSKUs, totalCount, nil
}

func (r *productSKURepository) ListAll(ctx context.Context, search, variant, color, size string, isActive *bool, productID uuid.UUID, page, perPage int) ([]gormdb.ProductSKU, int64, error) {
	var productSKUs []gormdb.ProductSKU
	var totalCount int64

	query := r.WithContext(ctx).Model(&gormdb.ProductSKU{})

	if productID != uuid.Nil {
		query = query.Where("product_id = ?", productID)
	}

	if search != "" {
		query = query.Where("(sku ILIKE ? OR variant ILIKE ? OR barcode ILIKE ?)", "%"+search+"%", "%"+search+"%", "%"+search+"%")
	}

	if variant != "" {
		query = query.Where("variant = ?", variant)
	}

	if color != "" {
		query = query.Where("color = ?", color)
	}

	if size != "" {
		query = query.Where("size = ?", size)
	}

	if isActive != nil {
		query = query.Where("is_active = ?", *isActive)
	}

	err := query.Count(&totalCount).Error
	if err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * perPage
	err = query.Offset(offset).Limit(perPage).Order("created_at DESC").Find(&productSKUs).Error
	if err != nil {
		return nil, 0, err
	}
	if err := r.applyRecipeStocks(ctx, productSKUs); err != nil {
		return nil, 0, err
	}

	return productSKUs, totalCount, nil
}

func (r *productSKURepository) applyRecipeStocks(ctx context.Context, skus []gormdb.ProductSKU) error {
	byStore := make(map[uuid.UUID][]uuid.UUID)
	for _, sku := range skus {
		if sku.StockTrackingMode == "RECIPE" {
			byStore[sku.StoreID] = append(byStore[sku.StoreID], sku.ID)
		}
	}
	for storeID, skuIDs := range byStore {
		var rows []struct {
			OutputSKUID uuid.UUID `gorm:"column:output_sku_id"`
			Stock       int32     `gorm:"column:stock"`
		}
		if err := r.WithContext(ctx).Raw(`
			SELECT recipe.output_sku_id, COALESCE(MIN(ingredient.stock / recipe.quantity), 0)::integer AS stock
			FROM product_sku_recipe_items recipe
			JOIN product_skus ingredient ON ingredient.id = recipe.ingredient_sku_id AND ingredient.store_id = recipe.store_id
			WHERE recipe.store_id = ? AND recipe.output_sku_id IN ?
			GROUP BY recipe.output_sku_id`, storeID, skuIDs).Scan(&rows).Error; err != nil {
			return err
		}
		for i := range skus {
			if skus[i].StoreID == storeID && skus[i].StockTrackingMode == "RECIPE" {
				skus[i].Stock = 0
			}
		}
		for _, row := range rows {
			for i := range skus {
				if skus[i].ID == row.OutputSKUID {
					skus[i].Stock = row.Stock
					break
				}
			}
		}
	}
	return nil
}

func (r *productSKURepository) Update(ctx context.Context, productSKU *gormdb.ProductSKU) error {
	productSKU.UpdatedAt = time.Now()
	return r.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := ensureUniqueProductSKU(tx, productSKU.StoreID, productSKU.SKU, productSKU.ID); err != nil {
			return err
		}
		var err error
		if productSKU.StockTrackingMode == "RECIPE" {
			err = tx.Omit("stock").Save(productSKU).Error
		} else {
			err = tx.Save(productSKU).Error
		}
		if err != nil {
			return err
		}
		if err := RecomputeProductStocksForSKUs(tx, []uuid.UUID{productSKU.ID}, productSKU.ProductID); err != nil {
			return err
		}
		if !productSKU.IsActive {
			return deactivateProductWithoutSellableSKUs(tx, productSKU.StoreID, productSKU.ProductID)
		}
		return nil
	})
}

func (r *productSKURepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var sku gormdb.ProductSKU
		if err := tx.Where("id = ?", id).First(&sku).Error; err != nil {
			return err
		}
		var recipeUsage int64
		if err := tx.Model(&gormdb.ProductSKURecipeItem{}).
			Where("store_id = ? AND ingredient_sku_id = ?", sku.StoreID, id).
			Count(&recipeUsage).Error; err != nil {
			return err
		}
		if recipeUsage > 0 {
			return ErrSKUUsedAsIngredient
		}
		if err := tx.Delete(&sku).Error; err != nil {
			return err
		}
		if err := RecomputeProductStocksForSKUs(tx, []uuid.UUID{id}, sku.ProductID); err != nil {
			return err
		}
		return deactivateProductWithoutSellableSKUs(tx, sku.StoreID, sku.ProductID)
	})
}

func deactivateProductWithoutSellableSKUs(tx *gorm.DB, storeID, productID uuid.UUID) error {
	var count int64
	if err := tx.Model(&gormdb.ProductSKU{}).
		Where("store_id = ? AND product_id = ? AND is_active = ? AND is_ingredient = ?", storeID, productID, true, false).
		Count(&count).Error; err != nil {
		return err
	}
	if count == 0 {
		return tx.Model(&gormdb.Product{}).Where("store_id = ? AND id = ?", storeID, productID).Update("is_active", false).Error
	}
	return nil
}

func RecomputeProductStocksForSKUs(tx *gorm.DB, skuIDs []uuid.UUID, productIDs ...uuid.UUID) error {
	targets := make(map[uuid.UUID]bool, len(productIDs))
	for _, id := range productIDs {
		if id != uuid.Nil {
			targets[id] = true
		}
	}
	if len(skuIDs) > 0 {
		var dependent []uuid.UUID
		if err := tx.Raw(`
			SELECT DISTINCT output.product_id
			FROM product_sku_recipe_items recipe
			JOIN product_skus output ON output.id = recipe.output_sku_id AND output.store_id = recipe.store_id
			WHERE recipe.ingredient_sku_id IN ?`, skuIDs).Scan(&dependent).Error; err != nil {
			return err
		}
		for _, id := range dependent {
			targets[id] = true
		}
	}
	ordered := make([]uuid.UUID, 0, len(targets))
	for id := range targets {
		ordered = append(ordered, id)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].String() < ordered[j].String() })
	for _, id := range ordered {
		if err := RecomputeProductStock(tx, id); err != nil {
			return err
		}
	}
	return nil
}

// RecomputeProductStock keeps a product aggregate aligned with its direct and
// recipe-tracked SKU quantities inside the caller's transaction.
func RecomputeProductStock(tx *gorm.DB, productID uuid.UUID) error {
	var product gormdb.Product
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", productID).First(&product).Error; err != nil {
		return err
	}
	var total int64
	err := tx.Raw(`
		SELECT COALESCE(SUM(CASE WHEN output.stock_tracking_mode = 'RECIPE' THEN
			COALESCE((
				SELECT MIN(ingredient.stock / recipe.quantity)
				FROM product_sku_recipe_items recipe
				JOIN product_skus ingredient
				  ON ingredient.id = recipe.ingredient_sku_id AND ingredient.store_id = recipe.store_id
				WHERE recipe.output_sku_id = output.id AND recipe.store_id = output.store_id
			), 0)
			ELSE output.stock END), 0)
		FROM product_skus output
		WHERE output.product_id = ?`, productID).Scan(&total).Error
	if err != nil {
		return err
	}
	return tx.Model(&gormdb.Product{}).Where("id = ?", productID).Update("stock", total).Error
}

// CountByProductIDs counts SKUs for multiple product IDs in a single query
func (r *productSKURepository) CountByProductIDs(ctx context.Context, productIDs []uuid.UUID) (map[string]int32, error) {
	if len(productIDs) == 0 {
		return make(map[string]int32), nil
	}

	type countResult struct {
		ProductID uuid.UUID
		Count     int32
	}

	var results []countResult
	err := r.WithContext(ctx).Model(&gormdb.ProductSKU{}).
		Select("product_id, COUNT(*) as count").
		Where("product_id IN ?", productIDs).
		Group("product_id").
		Find(&results).Error
	if err != nil {
		return nil, err
	}

	countMap := make(map[string]int32, len(productIDs))
	for _, r := range results {
		countMap[r.ProductID.String()] = r.Count
	}
	return countMap, nil
}
