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

	"apiPos/internal/auth"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/productsku"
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
	var soldItem gormdb.SaleItem
	require.NoError(t, db.Where("sale_id = ?", detail.Sale.ID).First(&soldItem).Error)
	require.NotNil(t, soldItem.UnitCost)
	assert.InDelta(t, 15900, *soldItem.UnitCost, 0.000001, "recipe HPP must be snapshotted from ingredient unit costs")

	var movements []gormdb.InventoryTransaction
	require.NoError(t, db.Where("reference_type = ?", "SALE").Find(&movements).Error)
	require.Len(t, movements, 2)
	for _, movement := range movements {
		require.NotNil(t, movement.ProductSKUID)
	}

	require.NoError(t, svc.CancelSale(context.Background(), detail.Sale.ID.String(), cashier.ID.String(), store.ID.String(), "recipe stock regression"))
	assert.EqualValues(t, 500, loadSKUStock(t, db, coffee))
	assert.EqualValues(t, 500, loadSKUStock(t, db, sugar))
}

func TestProductSKUIsUniqueAcrossProductAndIngredientRecords(t *testing.T) {
	db := recipeTestDB(t)
	role := gormdb.Role{ID: uuid.New(), Name: "admin"}
	require.NoError(t, db.Create(&role).Error)
	tenant := seedTenant(t, db, role, "sku-namespace", 100)
	existing := gormdb.ProductSKU{
		ID: uuid.New(), StoreID: tenant.store.ID, ProductID: tenant.product.ID,
		SKU: tenant.product.SKU, Unit: "pcs", IsActive: true,
	}
	require.NoError(t, db.Create(&existing).Error)
	ingredientProduct := gormdb.Product{ID: uuid.New(), StoreID: tenant.store.ID, Name: "Coffee bean", IsActive: true}
	require.NoError(t, db.Create(&ingredientProduct).Error)
	legacyDuplicate := gormdb.ProductSKU{
		ID: uuid.New(), StoreID: tenant.store.ID, ProductID: ingredientProduct.ID,
		SKU: existing.SKU, Unit: "g", IsIngredient: true, IsActive: true,
	}
	require.NoError(t, db.Create(&legacyDuplicate).Error, "existing duplicate data stays untouched until a manual cleanup decision")
	existing.Stock = 3
	require.NoError(t, repository.NewProductSKURepository(db).Update(context.Background(), &existing), "editing an existing duplicate without changing its SKU remains possible")

	duplicate := gormdb.ProductSKU{
		ID: uuid.New(), StoreID: tenant.store.ID, ProductID: ingredientProduct.ID,
		SKU: existing.SKU, Unit: "g", IsIngredient: true, IsActive: true,
	}
	err := repository.NewProductSKURepository(db).Create(context.Background(), &duplicate)

	require.ErrorIs(t, err, repository.ErrDuplicateProductSKU)
	var count int64
	require.NoError(t, db.Model(&gormdb.ProductSKU{}).Where("store_id = ? AND lower(btrim(sku)) = lower(?)", tenant.store.ID, existing.SKU).Count(&count).Error)
	assert.EqualValues(t, 2, count)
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

func TestPendingOrdersCanMoveMergeAndSplit(t *testing.T) {
	db := recipeTestDB(t)
	store, cashier, menu, output, _, _ := seedRecipeSale(t, db, 1000, 1000)
	repos := repository.New(db)
	svc := sale.NewService(repos)
	tableA := gormdb.Table{ID: uuid.New(), StoreID: store.ID, Code: "A1", QRToken: uuid.NewString(), IsActive: true}
	tableB := gormdb.Table{ID: uuid.New(), StoreID: store.ID, Code: "B1", QRToken: uuid.NewString(), IsActive: true}
	require.NoError(t, db.Create(&[]gormdb.Table{tableA, tableB}).Error)
	request := func(quantity int32, tableID uuid.UUID) sale.CreateSaleRequest {
		return sale.CreateSaleRequest{
			StoreID: store.ID.String(), CreatedBy: cashier.ID.String(), OrderChannel: "DINE_IN", TableID: tableID.String(),
			Items: []sale.SaleItemInput{{ProductID: menu.ID.String(), SKUID: output.ID.String(), Quantity: quantity, UnitPrice: 25000}},
		}
	}
	target, err := svc.CreateSale(context.Background(), request(3, tableA.ID))
	require.NoError(t, err)
	source, err := svc.CreateSale(context.Background(), request(1, tableA.ID))
	require.NoError(t, err)

	moved, err := svc.MoveSaleTable(context.Background(), target.Sale.ID.String(), tableB.ID.String(), store.ID.String())
	require.NoError(t, err)
	assert.Equal(t, tableB.Code, moved.TableNo)

	merged, err := svc.MergePendingSales(context.Background(), target.Sale.ID.String(), source.Sale.ID.String(), store.ID.String(), "same table group")
	require.NoError(t, err)
	assert.Equal(t, target.Sale.ID, merged.ID)
	var archived gormdb.Sale
	require.NoError(t, db.First(&archived, "id = ?", source.Sale.ID).Error)
	assert.Equal(t, sale.StatusCancelled, archived.Status)
	assert.Equal(t, target.Sale.ID, *archived.ParentSaleID)

	mergedDetail, err := svc.GetSale(context.Background(), merged.ID.String(), store.ID.String())
	require.NoError(t, err)
	var splitItem gormdb.SaleItem
	for _, item := range mergedDetail.Items {
		if item.Quantity == 3 {
			splitItem = item
			break
		}
	}
	require.NotEqual(t, uuid.Nil, splitItem.ID)
	child, err := svc.SplitPendingSale(context.Background(), merged.ID.String(), store.ID.String(), cashier.ID.String(), []sale.SplitItemInput{{SaleItemID: splitItem.ID.String(), Quantity: 1}})
	require.NoError(t, err)
	childDetail, err := svc.GetSale(context.Background(), child.ID.String(), store.ID.String())
	require.NoError(t, err)
	require.Len(t, childDetail.Items, 1)
	assert.EqualValues(t, 1, childDetail.Items[0].Quantity)
	assert.Equal(t, merged.ID, *child.ParentSaleID)
	assert.Equal(t, merged.ShiftID, child.ShiftID)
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

func TestDeletingLastSellableRecipeSKUDeactivatesParentProduct(t *testing.T) {
	db := recipeTestDB(t)
	store, _, menu, output, _, _ := seedRecipeSale(t, db, 500, 500)
	service := productsku.NewService(repository.NewProductSKURepository(db), repository.NewRecipeRepository(db))
	require.NoError(t, service.DeleteProductSKU(context.Background(), output.ID.String()))

	var product gormdb.Product
	require.NoError(t, db.Where("id = ? AND store_id = ?", menu.ID, store.ID).First(&product).Error)
	assert.False(t, product.IsActive)
	var sku gormdb.ProductSKU
	require.NoError(t, db.Where("id = ? AND store_id = ?", output.ID, store.ID).First(&sku).Error)
	assert.False(t, sku.IsActive)
}

func TestProductConfigurationSavesRecipeAndDirectStockTransitionAtomically(t *testing.T) {
	db := recipeTestDB(t)
	store := gormdb.Store{ID: uuid.New(), Name: "Product config store", IsActive: true, IsVerified: true}
	category := gormdb.Category{ID: uuid.New(), StoreID: store.ID, Name: "Drinks", IsActive: true}
	ingredientProduct := gormdb.Product{ID: uuid.New(), StoreID: store.ID, CategoryID: category.ID, Name: "Coffee", IsActive: true}
	ingredient := gormdb.ProductSKU{ID: uuid.New(), StoreID: store.ID, ProductID: ingredientProduct.ID, SKU: "COFFEE-G", Unit: "g", Stock: 300, IsActive: true, IsIngredient: true}
	require.NoError(t, db.Create(&store).Error)
	require.NoError(t, db.Create(&category).Error)
	require.NoError(t, db.Create(&ingredientProduct).Error)
	require.NoError(t, db.Create(&ingredient).Error)

	menu := gormdb.Product{StoreID: store.ID, CategoryID: category.ID, Name: "Latte", SellingPrice: 25000, IsActive: true}
	menuSKU := gormdb.ProductSKU{StoreID: store.ID, SKU: "LATTE-1", Unit: "pcs", SellingPrice: 25000, IsActive: true}
	require.NoError(t, repository.SaveProductConfiguration(context.Background(), db, &menu, []repository.ProductSKUConfiguration{{
		SKU: menuSKU, StockTrackingMode: "RECIPE",
		RecipeIngredients: []repository.RecipeComponent{{IngredientSKUID: ingredient.ID, Quantity: 100}},
	}}, nil))

	output, err := repository.New(db).ProductSKU.GetBySKUInStore(context.Background(), "LATTE-1", store.ID.String())
	require.NoError(t, err)
	assert.Equal(t, "RECIPE", output.StockTrackingMode)
	assert.EqualValues(t, 3, output.Stock)

	menu.Stock = 3
	toDirect := *output
	toDirect.Stock = output.Stock
	manual := false
	require.NoError(t, repository.SaveProductConfiguration(context.Background(), db, &menu, []repository.ProductSKUConfiguration{{
		SKU: toDirect, StockProvided: true, StockTrackingMode: "DIRECT", IsIngredient: &manual,
	}}, nil))
	require.NoError(t, db.First(&output, "id = ?", output.ID).Error)
	assert.Equal(t, "DIRECT", output.StockTrackingMode)
	assert.EqualValues(t, 3, output.Stock, "available recipe stock transfers to manual stock")
	assert.False(t, output.IsIngredient)
	var recipeCount int64
	require.NoError(t, db.Model(&gormdb.ProductSKURecipeItem{}).Where("output_sku_id = ?", output.ID).Count(&recipeCount).Error)
	assert.Zero(t, recipeCount)
}

func TestProductConfigurationRejectsUnmarkedRecipeIngredientAndRollsBack(t *testing.T) {
	db := recipeTestDB(t)
	store := gormdb.Store{ID: uuid.New(), Name: "Unmarked ingredient store", IsActive: true, IsVerified: true}
	category := gormdb.Category{ID: uuid.New(), StoreID: store.ID, Name: "Drinks", IsActive: true}
	ingredientProduct := gormdb.Product{ID: uuid.New(), StoreID: store.ID, CategoryID: category.ID, Name: "Coffee", IsActive: true}
	ingredient := gormdb.ProductSKU{ID: uuid.New(), StoreID: store.ID, ProductID: ingredientProduct.ID, SKU: "COFFEE-G", Unit: "g", Stock: 300, IsActive: true}
	require.NoError(t, db.Create(&store).Error)
	require.NoError(t, db.Create(&category).Error)
	require.NoError(t, db.Create(&ingredientProduct).Error)
	require.NoError(t, db.Create(&ingredient).Error)

	menu := gormdb.Product{StoreID: store.ID, CategoryID: category.ID, Name: "Latte", IsActive: true}
	err := repository.SaveProductConfiguration(context.Background(), db, &menu, []repository.ProductSKUConfiguration{{
		SKU: gormdb.ProductSKU{StoreID: store.ID, SKU: "LATTE-1", Unit: "pcs", IsActive: true}, StockTrackingMode: "RECIPE",
		RecipeIngredients: []repository.RecipeComponent{{IngredientSKUID: ingredient.ID, Quantity: 100}},
	}}, nil)
	require.ErrorIs(t, err, repository.ErrRecipeManagedStock)
	var count int64
	require.NoError(t, db.Model(&gormdb.Product{}).Where("name = ?", "Latte").Count(&count).Error)
	assert.Zero(t, count, "product and SKU creation roll back with the invalid recipe")
}

func TestProductConfigurationRecordsDirectStockAdjustments(t *testing.T) {
	db := recipeTestDB(t)
	store := gormdb.Store{ID: uuid.New(), Name: "Manual stock store", IsActive: true, IsVerified: true}
	require.NoError(t, db.Create(&store).Error)
	product := gormdb.Product{StoreID: store.ID, Name: "Bottled water", IsActive: true}
	sku := gormdb.ProductSKU{StoreID: store.ID, SKU: "WATER-1", Unit: "pcs", Stock: 8, IsActive: true}
	require.NoError(t, repository.SaveProductConfiguration(context.Background(), db, &product, []repository.ProductSKUConfiguration{{SKU: sku}}, nil))

	require.NoError(t, db.Where("product_id = ?", product.ID).First(&sku).Error)
	sku.Stock = 10
	require.NoError(t, repository.SaveProductConfiguration(context.Background(), db, &product, []repository.ProductSKUConfiguration{{
		SKU: sku, StockProvided: true, StockTrackingMode: "DIRECT",
	}}, nil))
	var movements []gormdb.InventoryTransaction
	require.NoError(t, db.Where("product_sku_id = ?", sku.ID).Order("created_at ASC").Find(&movements).Error)
	require.Len(t, movements, 2)
	changes := map[[2]int32]bool{}
	for _, movement := range movements {
		changes[[2]int32{movement.BeforeStock, movement.AfterStock}] = true
	}
	assert.True(t, changes[[2]int32{0, 8}])
	assert.True(t, changes[[2]int32{8, 10}])
}

func TestProductListCanFilterToMarkedIngredients(t *testing.T) {
	db := recipeTestDB(t)
	store := gormdb.Store{ID: uuid.New(), Name: "Ingredients filter store", IsActive: true, IsVerified: true}
	foreignStore := gormdb.Store{ID: uuid.New(), Name: "Foreign ingredients filter store", IsActive: true, IsVerified: true}
	require.NoError(t, db.Create(&store).Error)
	require.NoError(t, db.Create(&foreignStore).Error)
	marked := gormdb.Product{ID: uuid.New(), StoreID: store.ID, Name: "Marked material", IsActive: true}
	unmarked := gormdb.Product{ID: uuid.New(), StoreID: store.ID, Name: "Finished product", IsActive: true}
	require.NoError(t, db.Create(&[]gormdb.Product{marked, unmarked}).Error)
	require.NoError(t, db.Create(&[]gormdb.ProductSKU{
		{ID: uuid.New(), StoreID: store.ID, ProductID: marked.ID, SKU: "BEANS", Unit: "g", IsIngredient: true, IsActive: true},
		{ID: uuid.New(), StoreID: store.ID, ProductID: unmarked.ID, SKU: "CUP", Unit: "pcs", IsActive: true},
		{ID: uuid.New(), StoreID: foreignStore.ID, ProductID: unmarked.ID, SKU: "FOREIGN-BEANS", Unit: "g", IsIngredient: true, IsActive: true},
	}).Error)

	ctx := auth.ContextWithClaims(context.Background(), &auth.Claims{RoleName: "manager", StoreID: store.ID.String()})
	products, total, err := repository.New(db).Product.List(ctx, repository.ProductListParams{IngredientsOnly: true, Page: 1, PerPage: 20})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, products, 1)
	assert.Equal(t, marked.ID, products[0].ID)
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
	output := gormdb.ProductSKU{ID: uuid.New(), StoreID: store.ID, ProductID: menu.ID, SKU: "MENU-1", Unit: "pcs", SellingPrice: 25000, StockTrackingMode: "RECIPE", IsActive: true}
	coffee := gormdb.ProductSKU{ID: uuid.New(), StoreID: store.ID, ProductID: coffeeProduct.ID, SKU: "COFFEE-1", Unit: "g", Stock: coffeeStock, CostPrice: 150, IsActive: true, IsIngredient: true}
	sugar := gormdb.ProductSKU{ID: uuid.New(), StoreID: store.ID, ProductID: sugarProduct.ID, SKU: "SUGAR-1", Unit: "g", Stock: sugarStock, CostPrice: 18, IsActive: true, IsIngredient: true}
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
