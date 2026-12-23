package apperror

import (
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
)

func TestMapErrorForIngredientUsedByRecipe(t *testing.T) {
	err := MapError(&pgconn.PgError{
		Code:           "23503",
		ConstraintName: "product_sku_recipe_items_ingredient_sku_id_fkey",
	})
	if err.Code != codes.FailedPrecondition {
		t.Fatalf("code = %v, want %v", err.Code, codes.FailedPrecondition)
	}
	if err.Message != "Ingredient is used in a recipe. Remove it from recipes first." {
		t.Fatalf("message = %q", err.Message)
	}
}
