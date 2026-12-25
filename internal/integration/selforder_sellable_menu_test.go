package integration

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/repository"
	"apiPos/internal/selforder"
)

func TestSelfOrderMenuHidesIngredientsAndUnavailableRecipesAndRejectsDirectRequests(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping database-backed self-order menu test")
	}
	db := newTestDB(t, dsn)
	require.NoError(t, db.AutoMigrate(&gormdb.Table{}))
	store := gormdb.Store{ID: uuid.New(), Name: "Sellable menu", IsActive: true, IsVerified: true}
	require.NoError(t, db.Create(&store).Error)
	require.NoError(t, db.Create(&gormdb.StoreSetting{StoreID: store.ID, TaxRate: 11, ServiceChargeTaxable: true, SelfOrderEnabled: true}).Error)
	table := gormdb.Table{ID: uuid.New(), StoreID: store.ID, Code: "A1", QRToken: uuid.NewString(), IsActive: true}
	require.NoError(t, db.Create(&table).Error)
	category := gormdb.Category{ID: uuid.New(), StoreID: store.ID, Name: "Drinks", IsActive: true}
	require.NoError(t, db.Create(&category).Error)

	product := func(name string) gormdb.Product {
		row := gormdb.Product{ID: uuid.New(), StoreID: store.ID, CategoryID: category.ID, Name: name, IsActive: true, SellingPrice: 100}
		require.NoError(t, db.Create(&row).Error)
		return row
	}
	ingredientProduct := product("Coffee beans")
	// Older recipe rows can reference ingredients whose SKU flag was never set.
	ingredient := gormdb.ProductSKU{ID: uuid.New(), StoreID: store.ID, ProductID: ingredientProduct.ID, SKU: "BEANS-1", Unit: "g", Stock: 100, IsActive: true}
	outputProduct := product("Latte")
	output := gormdb.ProductSKU{ID: uuid.New(), StoreID: store.ID, ProductID: outputProduct.ID, SKU: "LATTE-1", Unit: "pcs", SellingPrice: 100, Stock: 1, StockTrackingMode: "RECIPE", IsActive: true}
	recipeProduct := product("Disabled recipe")
	recipe := gormdb.ProductSKU{ID: uuid.New(), StoreID: store.ID, ProductID: recipeProduct.ID, SKU: "RECIPE-1", Unit: "pcs", SellingPrice: 100, StockTrackingMode: "RECIPE", IsActive: true}
	soldOutProduct := product("Sold out drink")
	soldOut := gormdb.ProductSKU{ID: uuid.New(), StoreID: store.ID, ProductID: soldOutProduct.ID, SKU: "SOLD-OUT-1", Unit: "pcs", SellingPrice: 100, Stock: 0, IsActive: true}
	require.NoError(t, db.Create(&[]gormdb.ProductSKU{ingredient, output, recipe, soldOut}).Error)
	require.NoError(t, db.Create(&gormdb.ProductSKURecipeItem{
		ID: uuid.New(), StoreID: store.ID, OutputSKUID: output.ID, IngredientSKUID: ingredient.ID, Quantity: 10,
	}).Error)

	service := selforder.NewService(repository.New(db))
	_, _, menu, err := service.GetPublicMenu(context.Background(), table.QRToken)
	require.NoError(t, err)
	require.Len(t, menu, 2)
	menuProductIDs := map[uuid.UUID]bool{}
	for _, item := range menu {
		menuProductIDs[item.Product.ID] = true
	}
	require.True(t, menuProductIDs[outputProduct.ID])
	require.True(t, menuProductIDs[soldOutProduct.ID])
	require.False(t, menuProductIDs[ingredientProduct.ID], "recipe ingredients must not be listed as sellable products")
	var soldOutMenu gormdb.ProductSKU
	for _, item := range menu {
		if item.Product.ID == soldOutProduct.ID {
			require.Len(t, item.Variants, 1)
			soldOutMenu = item.Variants[0]
		}
	}
	require.Zero(t, soldOutMenu.Stock)

	_, err = service.CreatePublicOrder(context.Background(), table.QRToken,
		[]selforder.OrderItem{{ProductID: ingredientProduct.ID.String(), ProductSKUID: ingredient.ID.String(), Quantity: 1}}, "Budi", "081234567890", "")
	require.ErrorContains(t, err, "Bahan baku tidak dapat dipesan")

	for _, item := range []selforder.OrderItem{
		{ProductID: recipeProduct.ID.String(), ProductSKUID: recipe.ID.String(), Quantity: 1},
		{ProductID: soldOutProduct.ID.String(), ProductSKUID: soldOut.ID.String(), Quantity: 1},
	} {
		_, err := service.CreatePublicOrder(context.Background(), table.QRToken, []selforder.OrderItem{item}, "Budi", "081234567890", "")
		require.Error(t, err)
	}
}
