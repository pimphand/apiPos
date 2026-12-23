package repository

import (
	"context"
	"strings"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestProductListExcludesIngredientOnlyProducts(t *testing.T) {
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=127.0.0.1 user=test"}), &gorm.Config{
		DryRun:               true,
		DisableAutomaticPing: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	var queries []string
	if err := db.Callback().Query().After("gorm:query").Register("test:capture-product-query", func(tx *gorm.DB) {
		queries = append(queries, tx.Statement.SQL.String())
	}); err != nil {
		t.Fatal(err)
	}

	repo := NewProductRepository(db)
	if _, _, err := repo.List(context.Background(), ProductListParams{Page: 1, PerPage: 20}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.SearchByName(context.Background(), ProductSearchParams{Name: "coffee", Page: 1, PerPage: 20}); err != nil {
		t.Fatal(err)
	}

	if len(queries) < 4 {
		t.Fatalf("captured %d list/search queries, want count and page queries for both", len(queries))
	}
	for _, query := range queries {
		query = strings.ToLower(query)
		if !strings.Contains(query, "product_skus.is_ingredient = true") || !strings.Contains(query, "not exists") {
			t.Fatalf("product list query does not exclude ingredient-only products: %s", query)
		}
	}
}
