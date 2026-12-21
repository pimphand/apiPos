package integration

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/repository"
	"apiPos/internal/sale"
)

func TestRecipeSaleConsumesIngredientsAtomically(t *testing.T) {
	db := recipeTestDB(t)
	store, cashier, menu, output, coffee, sugar := seedRecipeSale(t, db, 500, 500)
	repos := repository.New(db)
	svc := sale.NewService(repos)

	detail, err := svc.CreateSale(context.Background(), recipeSaleRequest(store, cashier, menu, output, 1))
	require.NoError(t, err)

	assert.EqualValues(t, 400, loadSKUStock(t, db, coffee))
	assert.EqualValues(t, 450, loadSKUStock(t, db, sugar))
	available, err := repos.ProductSKU.GetByID(context.Background(), output.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 4, available.Stock)
	var menuProduct gormdb.Product
	require.NoError(t, db.First(&menuProduct, "id = ?", menu.ID).Error)
	assert.EqualValues(t, 4, menuProduct.Stock)
	var ingredientProduct gormdb.Product
	require.NoError(t, db.First(&ingredientProduct, "id = ?", coffee.ProductID).Error)
	assert.EqualValues(t, 400, ingredientProduct.Stock)

	var movements []gormdb.InventoryTransaction
	require.NoError(t, db.Where("reference_type = ?", "SALE").Find(&movements).Error)
	require.Len(t, movements, 2)
	for _, movement := range movements {
		require.NotNil(t, movement.ProductSKUID)
	}

	require.NoError(t, svc.CancelSale(context.Background(), detail.Sale.ID.String(), cashier.ID.String(), store.ID.String()))
	assert.EqualValues(t, 500, loadSKUStock(t, db, coffee))
	assert.EqualValues(t, 500, loadSKUStock(t, db, sugar))
}

func TestRecipeSaleShortageRollsBackSaleAndStock(t *testing.T) {
	db := recipeTestDB(t)
	store, cashier, menu, output, coffee, sugar := seedRecipeSale(t, db, 99, 500)
	svc := sale.NewService(repository.New(db))

	_, err := svc.CreateSale(context.Background(), recipeSaleRequest(store, cashier, menu, output, 1))
	require.Error(t, err)

	assert.EqualValues(t, 99, loadSKUStock(t, db, coffee))
	assert.EqualValues(t, 500, loadSKUStock(t, db, sugar))
	var count int64
	require.NoError(t, db.Model(&gormdb.Sale{}).Where("store_id = ?", store.ID).Count(&count).Error)
	assert.Zero(t, count)
	require.NoError(t, db.Model(&gormdb.InventoryTransaction{}).Where("store_id = ?", store.ID).Count(&count).Error)
	assert.Zero(t, count)
}

func TestConcurrentRecipeSalesCannotOversellIngredients(t *testing.T) {
	db := recipeTestDB(t)
	store, cashier, menu, output, coffee, sugar := seedRecipeSale(t, db, 100, 50)
	svc := sale.NewService(repository.New(db))

	var wg sync.WaitGroup
	results := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.CreateSale(context.Background(), recipeSaleRequest(store, cashier, menu, output, 1))
			results <- err
		}()
	}
	wg.Wait()
	close(results)

	successes := 0
	for err := range results {
		if err == nil {
			successes++
		}
	}
	assert.Equal(t, 1, successes)
	assert.Zero(t, loadSKUStock(t, db, coffee))
	assert.Zero(t, loadSKUStock(t, db, sugar))
	var count int64
	require.NoError(t, db.Model(&gormdb.Sale{}).Where("store_id = ?", store.ID).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

func TestRecipeCannotReferenceAnotherStoresIngredient(t *testing.T) {
	db := recipeTestDB(t)
	store, _, _, output, _, _ := seedRecipeSale(t, db, 500, 500)
	otherStore := gormdb.Store{ID: uuid.New(), Name: "Other recipe store", IsActive: true, IsVerified: true}
	require.NoError(t, db.Create(&otherStore).Error)
	product := gormdb.Product{ID: uuid.New(), StoreID: otherStore.ID, Name: "Other coffee", IsActive: true}
	require.NoError(t, db.Create(&product).Error)
	ingredient := gormdb.ProductSKU{ID: uuid.New(), StoreID: otherStore.ID, ProductID: product.ID, SKU: "OTHER-COFFEE", Unit: "g", Stock: 1000, IsActive: true}
	require.NoError(t, db.Create(&ingredient).Error)

	err := repository.NewRecipeRepository(db).ReplaceRecipe(context.Background(), store.ID, output.ID, []repository.RecipeComponent{{IngredientSKUID: ingredient.ID, Quantity: 100}})
	require.Error(t, err)
	var count int64
	require.NoError(t, db.Model(&gormdb.ProductSKURecipeItem{}).Where("store_id = ? AND output_sku_id = ?", store.ID, output.ID).Count(&count).Error)
	assert.EqualValues(t, 2, count, "invalid replacement must leave the current recipe unchanged")
}

func TestDeleteRecipeCopiesAvailableQuantityToDirectStock(t *testing.T) {
	db := recipeTestDB(t)
	store, _, menu, output, _, _ := seedRecipeSale(t, db, 500, 500)

	available, err := repository.NewRecipeRepository(db).DeleteRecipe(context.Background(), store.ID, output.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 5, available)
	var stored gormdb.ProductSKU
	require.NoError(t, db.First(&stored, "id = ?", output.ID).Error)
	assert.Equal(t, "DIRECT", stored.StockTrackingMode)
	assert.EqualValues(t, 5, stored.Stock)
	var product gormdb.Product
	require.NoError(t, db.First(&product, "id = ?", menu.ID).Error)
	assert.EqualValues(t, 5, product.Stock)
}

func recipeTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping recipe inventory integration test")
	}
	return newTestDB(t, dsn)
}

func seedRecipeSale(t *testing.T, db *gorm.DB, coffeeStock, sugarStock int32) (gormdb.Store, gormdb.User, gormdb.Product, gormdb.ProductSKU, gormdb.ProductSKU, gormdb.ProductSKU) {
	t.Helper()
	store := gormdb.Store{ID: uuid.New(), Name: "Recipe store", IsActive: true, IsVerified: true}
	require.NoError(t, db.Create(&store).Error)
	role := gormdb.Role{ID: uuid.New(), Name: "manager"}
	require.NoError(t, db.Create(&role).Error)
	cashier := gormdb.User{
		ID: uuid.New(), StoreID: store.ID, RoleID: role.ID,
		Username: "manager-" + uuid.NewString()[:8], Email: uuid.NewString() + "@example.com",
		PasswordHash: "x", FullName: "Recipe Manager", IsActive: true,
	}
	require.NoError(t, db.Create(&cashier).Error)
	category := gormdb.Category{ID: uuid.New(), StoreID: store.ID, Name: "Beverages", IsActive: true}
	require.NoError(t, db.Create(&category).Error)
	menu := gormdb.Product{ID: uuid.New(), StoreID: store.ID, CategoryID: category.ID, Name: "Kopi Gula Aren", SellingPrice: 25000, IsActive: true}
	coffeeProduct := gormdb.Product{ID: uuid.New(), StoreID: store.ID, CategoryID: category.ID, Name: "Coffee", IsActive: true}
	sugarProduct := gormdb.Product{ID: uuid.New(), StoreID: store.ID, CategoryID: category.ID, Name: "Palm Sugar", IsActive: true}
	require.NoError(t, db.Create(&[]gormdb.Product{menu, coffeeProduct, sugarProduct}).Error)
	output := gormdb.ProductSKU{ID: uuid.New(), StoreID: store.ID, ProductID: menu.ID, SKU: "MENU-1", Unit: "pcs", StockTrackingMode: "RECIPE", IsActive: true}
	coffee := gormdb.ProductSKU{ID: uuid.New(), StoreID: store.ID, ProductID: coffeeProduct.ID, SKU: "COFFEE-1", Unit: "g", Stock: coffeeStock, IsActive: true}
	sugar := gormdb.ProductSKU{ID: uuid.New(), StoreID: store.ID, ProductID: sugarProduct.ID, SKU: "SUGAR-1", Unit: "g", Stock: sugarStock, IsActive: true}
	require.NoError(t, db.Create(&[]gormdb.ProductSKU{output, coffee, sugar}).Error)
	require.NoError(t, db.Create(&[]gormdb.ProductSKURecipeItem{
		{ID: uuid.New(), StoreID: store.ID, OutputSKUID: output.ID, IngredientSKUID: coffee.ID, Quantity: 100},
		{ID: uuid.New(), StoreID: store.ID, OutputSKUID: output.ID, IngredientSKUID: sugar.ID, Quantity: 50},
	}).Error)
	return store, cashier, menu, output, coffee, sugar
}

func recipeSaleRequest(store gormdb.Store, cashier gormdb.User, product gormdb.Product, output gormdb.ProductSKU, quantity int32) sale.CreateSaleRequest {
	return sale.CreateSaleRequest{
		StoreID: store.ID.String(), CreatedBy: cashier.ID.String(),
		Items: []sale.SaleItemInput{{ProductID: product.ID.String(), SKUID: output.ID.String(), Quantity: quantity, UnitPrice: 25000}},
	}
}

func loadSKUStock(t *testing.T, db *gorm.DB, sku gormdb.ProductSKU) int32 {
	t.Helper()
	var stored gormdb.ProductSKU
	require.NoError(t, db.First(&stored, "id = ?", sku.ID).Error)
	return stored.Stock
}
