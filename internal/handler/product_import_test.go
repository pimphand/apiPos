package handler

import (
	"bytes"
	"testing"

	"github.com/xuri/excelize/v2"
)

func TestParseExcelReadsFirstSheet(t *testing.T) {
	workbook := excelize.NewFile()
	defer workbook.Close()
	if err := workbook.SetCellValue("Sheet1", "A1", "name"); err != nil {
		t.Fatal(err)
	}
	if err := workbook.SetCellValue("Sheet1", "B1", "sku"); err != nil {
		t.Fatal(err)
	}
	if err := workbook.SetCellValue("Sheet1", "A2", "Biji Kopi"); err != nil {
		t.Fatal(err)
	}
	if err := workbook.SetCellValue("Sheet1", "B2", "BAHAN-001"); err != nil {
		t.Fatal(err)
	}
	content, err := workbook.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}

	rows, err := parseExcel(bytes.NewReader(content.Bytes()))
	if err != nil {
		t.Fatalf("parseExcel() error = %v", err)
	}
	if len(rows) != 2 || rows[1][0] != "Biji Kopi" || rows[1][1] != "BAHAN-001" {
		t.Fatalf("parseExcel() rows = %#v", rows)
	}
}

func TestParseExcelRejectsInvalidWorkbook(t *testing.T) {
	if _, err := parseExcel(bytes.NewBufferString("not an xlsx workbook")); err == nil {
		t.Fatal("parseExcel() accepted invalid workbook bytes")
	}
}

func TestValidateImportRows(t *testing.T) {
	tests := []struct {
		name        string
		rows        [][]string
		ingredients bool
		wantError   bool
	}{
		{name: "valid ingredient template", rows: [][]string{{"name", "sku"}, {"Biji Kopi", "BAHAN-001"}}, ingredients: true},
		{name: "missing ingredient SKU column", rows: [][]string{{"name"}, {"Biji Kopi"}}, ingredients: true, wantError: true},
		{name: "duplicate columns", rows: [][]string{{"name", "NAME", "sku"}, {"Biji Kopi", "Coffee", "BAHAN-001"}}, ingredients: true, wantError: true},
		{name: "header without data", rows: [][]string{{"name", "sku"}}, ingredients: true, wantError: true},
		{name: "product SKU column is required", rows: [][]string{{"name"}, {"Coffee"}}, wantError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateImportRows(tt.rows, tt.ingredients)
			if (err != nil) != tt.wantError {
				t.Fatalf("validateImportRows() error = %v, wantError %t", err, tt.wantError)
			}
		})
	}
}

func TestParseIngredientCostConvertsPerThousandToPerUnit(t *testing.T) {
	perUnit, err := parseIngredientCost("24", "1")
	if err != nil || perUnit != 24 {
		t.Fatalf("per-unit cost = %v, %v; want 24, nil", perUnit, err)
	}
	perThousand, err := parseIngredientCost("24000", "1000")
	if err != nil || perThousand != 24 {
		t.Fatalf("per-thousand cost = %v, %v; want 24, nil", perThousand, err)
	}
	if _, err := parseIngredientCost("24000", "100"); err == nil {
		t.Fatal("parseIngredientCost() accepted unsupported cost basis")
	}
}

func TestParseImportItemsRejectsMissingSKUAndNegativeValues(t *testing.T) {
	rows := [][]string{
		{"name", "sku", "cost_price", "selling_price", "stock", "minimum_stock"},
		{"Valid", "SKU-1", "10", "20", "2", "0"},
		{"No SKU", "", "10", "20", "2", "0"},
		{"Negative stock", "SKU-3", "10", "20", "-1", "0"},
	}
	items, parseErrors := parseImportItems(rows, false)
	if len(items) != 1 || len(parseErrors) != 2 {
		t.Fatalf("items=%#v parseErrors=%#v; want one valid and two rejected rows", items, parseErrors)
	}
	if parseErrors[0].Row != 3 || parseErrors[1].Row != 4 {
		t.Fatalf("parse errors are not attached to file rows: %#v", parseErrors)
	}
}

func TestParseRecipeImportRowsGroupsIngredientsByProductSKU(t *testing.T) {
	rows := [][]string{
		{"product_name", "product_sku", "category", "selling_price", "ingredient_sku", "quantity"},
		{"Es Kopi Susu", "KOPI-001", "Minuman", "18000", "BAHAN-KOPI", "18"},
		{"Es Kopi Susu", "KOPI-001", "Minuman", "18000", "BAHAN-SUSU", "120"},
	}

	groups, err := parseRecipeImportRows(rows)
	if err != nil {
		t.Fatalf("parseRecipeImportRows() error = %v", err)
	}
	if len(groups) != 1 || len(groups[0].ingredients) != 2 {
		t.Fatalf("expected one recipe with two ingredients, got %#v", groups)
	}
	if groups[0].ingredients[0].quantity != 18 || groups[0].ingredients[1].sku != "BAHAN-SUSU" {
		t.Fatalf("unexpected recipe ingredients: %#v", groups[0].ingredients)
	}
}

func TestParseRecipeImportRowsRejectsInvalidRowsAndMarksConflictingGroups(t *testing.T) {
	header := []string{"product_name", "product_sku", "category", "selling_price", "ingredient_sku", "quantity"}
	if _, err := parseRecipeImportRows([][]string{header, {"Es Kopi", "KOPI-001", "Minuman", "18000", "BAHAN-KOPI", "0"}}); err == nil {
		t.Fatal("parseRecipeImportRows() accepted a zero ingredient quantity")
	}

	groups, err := parseRecipeImportRows([][]string{
		header,
		{"Es Kopi", "KOPI-001", "Minuman", "18000", "BAHAN-KOPI", "18"},
		{"Es Kopi", "KOPI-001", "Minuman", "19000", "BAHAN-SUSU", "120"},
	})
	if err != nil {
		t.Fatalf("parseRecipeImportRows() error = %v", err)
	}
	if len(groups) != 1 || groups[0].err == "" {
		t.Fatalf("expected conflicting recipe rows to be marked invalid, got %#v", groups)
	}
}
