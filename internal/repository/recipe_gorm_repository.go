package repository

import (
	"context"
	"errors"
	"sort"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	gormdb "apiPos/internal/database/gorm"
)

var ErrRecipeManagedStock = errors.New("recipe-managed stock cannot be adjusted directly")
var ErrSKUUsedAsIngredient = errors.New("SKU is already used as a recipe ingredient")

type RecipeComponent struct {
	IngredientSKUID uuid.UUID
	Quantity        int32
}

type RecipeRepository interface {
	GetRecipeItems(ctx context.Context, storeID, outputSKUID uuid.UUID) ([]gormdb.ProductSKURecipeItem, error)
	ReplaceRecipe(ctx context.Context, storeID, outputSKUID uuid.UUID, ingredients []RecipeComponent) error
	DeleteRecipe(ctx context.Context, storeID, outputSKUID uuid.UUID) (int32, error)
}

type recipeRepository struct{ db *gorm.DB }

func NewRecipeRepository(db *gorm.DB) RecipeRepository { return &recipeRepository{db: db} }

func (r *recipeRepository) GetRecipeItems(ctx context.Context, storeID, outputSKUID uuid.UUID) ([]gormdb.ProductSKURecipeItem, error) {
	var output gormdb.ProductSKU
	if err := r.db.WithContext(ctx).Where("id = ? AND store_id = ?", outputSKUID, storeID).First(&output).Error; err != nil {
		return nil, err
	}
	var items []gormdb.ProductSKURecipeItem
	err := r.db.WithContext(ctx).
		Preload("IngredientSKU.Product").
		Where("store_id = ? AND output_sku_id = ?", storeID, outputSKUID).
		Order("ingredient_sku_id").Find(&items).Error
	return items, err
}

func (r *recipeRepository) ReplaceRecipe(ctx context.Context, storeID, outputSKUID uuid.UUID, ingredients []RecipeComponent) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var output gormdb.ProductSKU
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND store_id = ?", outputSKUID, storeID).First(&output).Error; err != nil {
			return err
		}
		if output.IsIngredient {
			return ErrRecipeManagedStock
		}
		var usageCount int64
		if err := tx.Model(&gormdb.ProductSKURecipeItem{}).
			Where("store_id = ? AND ingredient_sku_id = ?", storeID, outputSKUID).Count(&usageCount).Error; err != nil {
			return err
		}
		if usageCount > 0 {
			return ErrSKUUsedAsIngredient
		}

		ids := make([]uuid.UUID, 0, len(ingredients))
		for _, ingredient := range ingredients {
			ids = append(ids, ingredient.IngredientSKUID)
		}
		var stockItems []gormdb.ProductSKU
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ? AND store_id = ?", ids, storeID).Order("id").Find(&stockItems).Error; err != nil {
			return err
		}
		if len(stockItems) != len(ingredients) {
			return gorm.ErrRecordNotFound
		}
		for _, item := range stockItems {
			if item.ID == outputSKUID || item.StockTrackingMode != "DIRECT" || !item.IsIngredient || !validIngredientUnit(item.Unit) {
				return ErrRecipeManagedStock
			}
		}

		if err := tx.Where("store_id = ? AND output_sku_id = ?", storeID, outputSKUID).Delete(&gormdb.ProductSKURecipeItem{}).Error; err != nil {
			return err
		}
		rows := make([]gormdb.ProductSKURecipeItem, 0, len(ingredients))
		for _, ingredient := range ingredients {
			rows = append(rows, gormdb.ProductSKURecipeItem{
				StoreID: storeID, OutputSKUID: outputSKUID,
				IngredientSKUID: ingredient.IngredientSKUID,
				Quantity:        ingredient.Quantity,
			})
		}
		if err := tx.Create(&rows).Error; err != nil {
			return err
		}
		if err := tx.Model(&output).Update("stock_tracking_mode", "RECIPE").Error; err != nil {
			return err
		}
		return RecomputeProductStocksForSKUs(tx, []uuid.UUID{outputSKUID}, output.ProductID)
	})
}

func (r *recipeRepository) DeleteRecipe(ctx context.Context, storeID, outputSKUID uuid.UUID) (int32, error) {
	var available int32
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var output gormdb.ProductSKU
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND store_id = ?", outputSKUID, storeID).First(&output).Error; err != nil {
			return err
		}
		var items []gormdb.ProductSKURecipeItem
		if err := tx.Preload("IngredientSKU").Where("store_id = ? AND output_sku_id = ?", storeID, outputSKUID).Find(&items).Error; err != nil {
			return err
		}
		if len(items) == 0 {
			return gorm.ErrRecordNotFound
		}
		ingredientIDs := make([]uuid.UUID, 0, len(items))
		for _, item := range items {
			ingredientIDs = append(ingredientIDs, item.IngredientSKUID)
		}
		sort.Slice(ingredientIDs, func(i, j int) bool { return ingredientIDs[i].String() < ingredientIDs[j].String() })
		var ingredients []gormdb.ProductSKU
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id IN ? AND store_id = ?", ingredientIDs, storeID).Order("id").Find(&ingredients).Error; err != nil {
			return err
		}
		if len(ingredients) != len(ingredientIDs) {
			return gorm.ErrRecordNotFound
		}
		byID := make(map[uuid.UUID]gormdb.ProductSKU, len(ingredients))
		for _, ingredient := range ingredients {
			byID[ingredient.ID] = ingredient
		}
		for i := range items {
			items[i].IngredientSKU = byID[items[i].IngredientSKUID]
		}
		available = calculateRecipeAvailableStock(items)
		if err := tx.Where("store_id = ? AND output_sku_id = ?", storeID, outputSKUID).Delete(&gormdb.ProductSKURecipeItem{}).Error; err != nil {
			return err
		}
		if err := tx.Model(&output).Updates(map[string]any{"stock_tracking_mode": "DIRECT", "stock": available}).Error; err != nil {
			return err
		}
		return RecomputeProductStocksForSKUs(tx, []uuid.UUID{outputSKUID}, output.ProductID)
	})
	return available, err
}

func calculateRecipeAvailableStock(items []gormdb.ProductSKURecipeItem) int32 {
	var available int32 = -1
	for _, item := range items {
		if item.Quantity <= 0 || item.IngredientSKU.Stock < 0 {
			return 0
		}
		limit := item.IngredientSKU.Stock / item.Quantity
		if available < 0 || limit < available {
			available = limit
		}
	}
	if available < 0 {
		return 0
	}
	return available
}
