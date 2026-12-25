package repository

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"apiPos/internal/auth"
	gormdb "apiPos/internal/database/gorm"
)

var ErrInvalidSKUConfiguration = errors.New("invalid SKU or recipe configuration")
var ErrDuplicateProductSKU = errors.New("product SKU already exists in this store")

func normalizeStockTrackingMode(mode string) string {
	return strings.ToUpper(strings.TrimSpace(mode))
}

type ProductSKUConfiguration struct {
	SKU               gormdb.ProductSKU
	StockProvided     bool
	StockTrackingMode string
	IsIngredient      *bool
	RecipeIngredients []RecipeComponent
}

// SaveProductConfiguration stores the product, SKUs, and recipes in one transaction.
func SaveProductConfiguration(ctx context.Context, db *gorm.DB, product *gormdb.Product, skus []ProductSKUConfiguration, deleteSKUIds []uuid.UUID) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		creating := product.ID == uuid.Nil
		if creating {
			if err := tx.Create(product).Error; err != nil {
				return err
			}
		} else if err := tx.Omit("Stock", "ProductSKUs").Save(product).Error; err != nil {
			return err
		}

		stored := make(map[uuid.UUID]gormdb.ProductSKU, len(skus))
		changedIDs := make([]uuid.UUID, 0, len(skus)+len(deleteSKUIds))
		for i := range skus {
			config := &skus[i]
			creatingSKU := config.SKU.ID == uuid.Nil
			mode := normalizeStockTrackingMode(config.StockTrackingMode)
			if mode != "" && mode != "DIRECT" && mode != "RECIPE" {
				return ErrInvalidSKUConfiguration
			}

			currentMode := "DIRECT"
			beforeStock := int32(0)
			wasRecipe := false
			if config.SKU.ID != uuid.Nil {
				var current gormdb.ProductSKU
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND product_id = ?", config.SKU.ID, product.ID).First(&current).Error; err != nil {
					return err
				}
				currentMode = current.StockTrackingMode
				beforeStock = current.Stock
				if mode == "" {
					mode = currentMode
				}
				if currentMode == "RECIPE" && mode == "DIRECT" {
					available, err := NewRecipeRepository(tx).DeleteRecipe(ctx, current.StoreID, current.ID)
					if err != nil {
						return err
					}
					config.SKU.Stock = available
					beforeStock = available
					wasRecipe = true
				} else if mode == "RECIPE" || !config.StockProvided {
					config.SKU.Stock = current.Stock
				}
				config.SKU.StoreID = current.StoreID
			} else if mode == "" {
				mode = "DIRECT"
			}

			if config.SKU.Unit == "" {
				config.SKU.Unit = "pcs"
			}
			config.SKU.ProductID = product.ID
			if config.SKU.StoreID == uuid.Nil {
				config.SKU.StoreID = product.StoreID
			}
			if err := ensureUniqueProductSKU(tx, config.SKU.StoreID, config.SKU.SKU, config.SKU.ID); err != nil {
				return err
			}
			config.SKU.StockTrackingMode = mode
			if config.SKU.Stock < 0 {
				return ErrInvalidSKUConfiguration
			}
			if config.SKU.ID == uuid.Nil {
				if err := tx.Create(&config.SKU).Error; err != nil {
					return err
				}
			} else if err := tx.Save(&config.SKU).Error; err != nil {
				return err
			}
			if mode == "DIRECT" && !wasRecipe && currentMode != "RECIPE" && config.SKU.Stock != beforeStock &&
				(config.StockProvided || creatingSKU) {
				if err := createProductStockAdjustment(tx, ctx, product.ID, config.SKU, beforeStock, config.SKU.Stock); err != nil {
					return err
				}
			}
			stored[config.SKU.ID] = config.SKU
			changedIDs = append(changedIDs, config.SKU.ID)
		}

		for i := range skus {
			config := &skus[i]
			if config.IsIngredient == nil || !*config.IsIngredient {
				continue
			}
			sku := stored[config.SKU.ID]
			if sku.StockTrackingMode != "DIRECT" || !validIngredientUnit(sku.Unit) {
				return ErrInvalidSKUConfiguration
			}
			if err := tx.Model(&gormdb.ProductSKU{}).Where("id = ?", sku.ID).Update("is_ingredient", true).Error; err != nil {
				return err
			}
			sku.IsIngredient = true
			stored[sku.ID] = sku
		}
		for i := range skus {
			config := &skus[i]
			if normalizeStockTrackingMode(config.StockTrackingMode) != "RECIPE" || config.IsIngredient == nil || *config.IsIngredient {
				continue
			}
			sku := stored[config.SKU.ID]
			var usageCount int64
			if err := tx.Model(&gormdb.ProductSKURecipeItem{}).
				Where("store_id = ? AND ingredient_sku_id = ?", sku.StoreID, sku.ID).Count(&usageCount).Error; err != nil {
				return err
			}
			if usageCount > 0 {
				return ErrSKUUsedAsIngredient
			}
			if err := tx.Model(&gormdb.ProductSKU{}).Where("id = ?", sku.ID).Update("is_ingredient", false).Error; err != nil {
				return err
			}
			sku.IsIngredient = false
			stored[sku.ID] = sku
		}

		for i := range skus {
			config := &skus[i]
			sku := stored[config.SKU.ID]
			if normalizeStockTrackingMode(config.StockTrackingMode) != "RECIPE" {
				continue
			}
			if sku.IsIngredient || len(config.RecipeIngredients) == 0 {
				return ErrInvalidSKUConfiguration
			}
			if err := NewRecipeRepository(tx).ReplaceRecipe(ctx, sku.StoreID, sku.ID, config.RecipeIngredients); err != nil {
				return err
			}
		}

		for i := range skus {
			config := &skus[i]
			if config.IsIngredient == nil || *config.IsIngredient {
				continue
			}
			var count int64
			if err := tx.Model(&gormdb.ProductSKURecipeItem{}).
				Where("store_id = ? AND ingredient_sku_id = ?", stored[config.SKU.ID].StoreID, config.SKU.ID).
				Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return ErrSKUUsedAsIngredient
			}
			if err := tx.Model(&gormdb.ProductSKU{}).Where("id = ?", config.SKU.ID).Update("is_ingredient", false).Error; err != nil {
				return err
			}
		}

		for _, id := range deleteSKUIds {
			var sku gormdb.ProductSKU
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND product_id = ?", id, product.ID).First(&sku).Error; err != nil {
				return err
			}
			var usageCount int64
			if err := tx.Model(&gormdb.ProductSKURecipeItem{}).
				Where("store_id = ? AND ingredient_sku_id = ?", sku.StoreID, id).Count(&usageCount).Error; err != nil {
				return err
			}
			if usageCount > 0 {
				return ErrSKUUsedAsIngredient
			}
			if err := tx.Delete(&sku).Error; err != nil {
				return err
			}
			changedIDs = append(changedIDs, id)
		}

		if len(changedIDs) > 0 {
			return RecomputeProductStocksForSKUs(tx, changedIDs, product.ID)
		}
		return nil
	})
}

func ensureUniqueProductSKU(tx *gorm.DB, storeID uuid.UUID, sku string, excludeID uuid.UUID) error {
	sku = strings.TrimSpace(sku)
	if sku == "" {
		return nil
	}
	if excludeID != uuid.Nil {
		var current gormdb.ProductSKU
		err := tx.Select("sku").Where("id = ? AND store_id = ?", excludeID, storeID).First(&current).Error
		if err == nil && strings.EqualFold(strings.TrimSpace(current.SKU), sku) {
			return nil
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
	}
	query := tx.Model(&gormdb.ProductSKU{}).
		Where("store_id = ? AND lower(btrim(sku)) = lower(?)", storeID, sku)
	if excludeID != uuid.Nil {
		query = query.Where("id <> ?", excludeID)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return err
	}
	if count > 0 {
		return ErrDuplicateProductSKU
	}
	return nil
}

func validIngredientUnit(unit string) bool {
	return unit == "g" || unit == "ml" || unit == "pcs"
}

func createProductStockAdjustment(tx *gorm.DB, ctx context.Context, productID uuid.UUID, sku gormdb.ProductSKU, before, after int32) error {
	quantity := after - before
	if quantity < 0 {
		quantity = -quantity
	}
	transaction := gormdb.InventoryTransaction{
		ProductID: productID, ProductSKUID: &sku.ID, StoreID: sku.StoreID,
		Type: "ADJUSTMENT", Quantity: quantity, ReferenceType: "MANUAL",
		BeforeStock: before, AfterStock: after,
	}
	if claims, ok := auth.ClaimsFromContext(ctx); ok && claims != nil {
		if userID, err := uuid.Parse(claims.UserID); err == nil {
			transaction.CreatedBy = userID
			return tx.Create(&transaction).Error
		}
	}
	return tx.Omit("CreatedBy", "ReferenceID").Create(&transaction).Error
}
