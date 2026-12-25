package integration

import (
	"context"
	"os"
	"strings"
	"testing"

	customerv1 "apiPos/gen/customer/v1"
	productv1 "apiPos/gen/product/v1"
	"apiPos/internal/auth"
	"apiPos/internal/customer"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/handler"
	"apiPos/internal/product"
	"apiPos/internal/repository"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestDashboardProductAndCustomerCountsMatchListAPIs(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping dashboard count integration test")
	}
	db := newTestDB(t, dsn)
	store := gormdb.Store{ID: uuid.New(), Name: "Dashboard " + uuid.NewString(), IsActive: true, IsVerified: true}
	require.NoError(t, db.Create(&store).Error)
	var searchableProduct gormdb.Product
	for i := 0; i < 2; i++ {
		row := gormdb.Product{ID: uuid.New(), StoreID: store.ID, Name: "Product " + uuid.NewString(), IsActive: true}
		require.NoError(t, db.Create(&row).Error)
		if i == 0 {
			searchableProduct = row
		}
	}
	require.NoError(t, db.Create(&gormdb.ProductSKU{ID: uuid.New(), StoreID: store.ID, ProductID: searchableProduct.ID, SKU: "KOP-001", Unit: "pcs", IsActive: true}).Error)
	for i := 0; i < 3; i++ {
		require.NoError(t, db.Create(&gormdb.Customer{ID: uuid.New(), StoreID: store.ID, Code: "C-" + uuid.NewString(), Name: "Customer " + uuid.NewString(), IsActive: true}).Error)
	}
	ctx := auth.ContextWithClaims(context.Background(), &auth.Claims{UserID: uuid.NewString(), RoleName: "admin", StoreID: store.ID.String()})
	repos := repository.New(db)

	products, err := handler.NewProductHandler(product.NewService(repos), repos, nil).ListProducts(ctx, &productv1.ListProductsRequest{Page: 1, PerPage: 1})
	require.NoError(t, err)
	customers, err := handler.NewCustomerHandler(customer.NewService(repos), nil).ListCustomers(ctx, &customerv1.ListCustomersRequest{Page: 1, PerPage: 1})
	require.NoError(t, err)
	require.EqualValues(t, 2, products.TotalCount)
	require.EqualValues(t, 3, customers.TotalCount)
	require.Len(t, products.Products, 1)
	require.Len(t, customers.Customers, 1)
	search, err := product.NewService(repos).SearchProducts(ctx, "KOP-001", "", 1, 20)
	require.NoError(t, err)
	require.EqualValues(t, 1, search.Pagination.TotalCount)
	require.Equal(t, searchableProduct.ID, search.Products[0].ID)
}
