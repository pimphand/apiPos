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
		{name: "products may generate SKU", rows: [][]string{{"name"}, {"Coffee"}}, wantError: false},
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
