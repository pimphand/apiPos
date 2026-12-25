package integration

import (
	"context"
	"os"
	"strings"
	"testing"

	categoryv1 "apiPos/gen/category/v1"
	productv1 "apiPos/gen/product/v1"
	userv1 "apiPos/gen/user/v1"
	"apiPos/internal/auth"
	"apiPos/internal/category"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/handler"
	"apiPos/internal/product"
	"apiPos/internal/repository"
	"apiPos/internal/user"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestCreateHandlersRejectEmptyRequestsWithoutCreatingRows(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping database-backed create validation test")
	}
	db := newTestDB(t, dsn)
	store := gormdb.Store{ID: uuid.New(), Name: "Validation API " + uuid.NewString(), IsActive: true, IsVerified: true}
	require.NoError(t, db.Create(&store).Error)
	repos := repository.New(db)
	ctx := auth.ContextWithClaims(context.Background(), &auth.Claims{UserID: uuid.NewString(), RoleName: "admin", StoreID: store.ID.String()})

	productHandler := handler.NewProductHandler(product.NewService(repos), repos, nil)
	_, err := productHandler.CreateProduct(ctx, &productv1.CreateProductRequest{})
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	categoryHandler := handler.NewCategoryHandler(category.NewService(repos), nil)
	_, err = categoryHandler.CreateCategory(ctx, &categoryv1.CreateCategoryRequest{})
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	userHandler := handler.NewUserHandler(user.NewService(repos, nil), nil)
	_, err = userHandler.CreateUser(ctx, &userv1.CreateUserRequest{})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = userHandler.CreateUser(ctx, &userv1.CreateUserRequest{
		Username: "invalid-email", Email: "bukan-email", Password: "SecurePass123", FullName: "Test User", RoleId: uuid.NewString(),
	})
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	for _, model := range []any{&gormdb.Product{}, &gormdb.Category{}, &gormdb.User{}} {
		var count int64
		require.NoError(t, db.Model(model).Where("store_id = ?", store.ID).Count(&count).Error)
		require.Zero(t, count)
	}
}
