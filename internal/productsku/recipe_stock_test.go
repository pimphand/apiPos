package productsku

import (
	"testing"

	"github.com/stretchr/testify/assert"

	gormdb "apiPos/internal/database/gorm"
)

func TestCalculateRecipeAvailableStock(t *testing.T) {
	items := []gormdb.ProductSKURecipeItem{
		{Quantity: 100, IngredientSKU: gormdb.ProductSKU{Stock: 500}},
		{Quantity: 50, IngredientSKU: gormdb.ProductSKU{Stock: 500}},
	}

	assert.Equal(t, int32(5), calculateRecipeAvailableStock(items))
	items[0].IngredientSKU.Stock = 400
	items[1].IngredientSKU.Stock = 450
	assert.Equal(t, int32(4), calculateRecipeAvailableStock(items))
}

func TestCalculateRecipeAvailableStockReturnsZeroForEmptyOrInvalidRecipe(t *testing.T) {
	assert.Zero(t, calculateRecipeAvailableStock(nil))
	assert.Zero(t, calculateRecipeAvailableStock([]gormdb.ProductSKURecipeItem{{Quantity: 0}}))
}
