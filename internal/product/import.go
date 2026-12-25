package product

import (
	"context"
	"errors"
	"math"
	"sort"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/repository"
)

type ImportItem struct {
	Row          int
	Name         string
	Category     string
	SKU          string
	Barcode      string
	Unit         string
	Variant      string
	CostPrice    float64
	SellingPrice float64
	Stock        int32
	MinimumStock int32
	IsIngredient bool
}

type ImportParseError struct {
	Row     int
	Message string
}

type ImportPreviewRow struct {
	Row                    int    `json:"row"`
	Name                   string `json:"name"`
	SKU                    string `json:"sku"`
	Status                 string `json:"status"`
	Message                string `json:"message,omitempty"`
	StockWillBeOverwritten bool   `json:"stock_will_be_overwritten,omitempty"`
}

type ImportPreview struct {
	Total               int                `json:"total"`
	Valid               int                `json:"valid"`
	Failed              int                `json:"failed"`
	DuplicateSKUs       []string           `json:"duplicate_skus"`
	ExistingSKUs        []string           `json:"existing_skus"`
	StockOverwriteCount int                `json:"stock_overwrite_count"`
	Rows                []ImportPreviewRow `json:"rows"`
}

type ImportCommitResult struct {
	Imported int
	Skipped  int
}

func (s *Service) PreviewImport(ctx context.Context, storeID uuid.UUID, items []ImportItem, parseErrors []ImportParseError) (*ImportPreview, error) {
	if storeID == uuid.Nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Store is required for import", nil)
	}
	preview := &ImportPreview{
		Total: len(items) + len(parseErrors), DuplicateSKUs: []string{}, ExistingSKUs: []string{},
		Rows: make([]ImportPreviewRow, 0, len(items)+len(parseErrors)),
	}
	counts := make(map[string]int, len(items))
	for _, item := range items {
		counts[normalizedSKU(item.SKU)]++
	}
	var existing []gormdb.ProductSKU
	if err := s.repos.DB().WithContext(ctx).Where("store_id = ?", storeID).Find(&existing).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to check existing SKUs", err)
	}
	existingBySKU := make(map[string]gormdb.ProductSKU, len(existing))
	for _, sku := range existing {
		existingBySKU[normalizedSKU(sku.SKU)] = sku
	}
	duplicateSeen, existingSeen := map[string]bool{}, map[string]bool{}
	for _, item := range items {
		row := ImportPreviewRow{Row: item.Row, Name: item.Name, SKU: item.SKU, Status: "valid"}
		key := normalizedSKU(item.SKU)
		if counts[key] > 1 {
			row.Status = "duplicate_in_file"
			if !duplicateSeen[key] {
				preview.DuplicateSKUs = append(preview.DuplicateSKUs, item.SKU)
				duplicateSeen[key] = true
			}
		}
		if current, found := existingBySKU[key]; found {
			if row.Status == "valid" {
				row.Status = "exists"
			}
			row.StockWillBeOverwritten = true
			if !existingSeen[key] {
				preview.ExistingSKUs = append(preview.ExistingSKUs, current.SKU)
				preview.StockOverwriteCount++
				existingSeen[key] = true
			}
		}
		preview.Rows = append(preview.Rows, row)
		preview.Valid++
	}
	for _, parseErr := range parseErrors {
		preview.Rows = append(preview.Rows, ImportPreviewRow{Row: parseErr.Row, Status: "invalid", Message: parseErr.Message})
		preview.Failed++
	}
	sort.Slice(preview.Rows, func(i, j int) bool { return preview.Rows[i].Row < preview.Rows[j].Row })
	return preview, nil
}

func (s *Service) CommitImport(ctx context.Context, storeID uuid.UUID, items []ImportItem, mode string) (*ImportCommitResult, error) {
	if storeID == uuid.Nil || len(items) == 0 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "A valid store and at least one import row are required", nil)
	}
	if mode != "skip" && mode != "update" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Choose whether to skip or update duplicate SKUs", nil)
	}
	result := &ImportCommitResult{}
	err := s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		lastRow := map[string]int{}
		for i, item := range items {
			lastRow[normalizedSKU(item.SKU)] = i
		}
		seen := map[string]bool{}
		for i, item := range items {
			key := normalizedSKU(item.SKU)
			if mode == "skip" {
				if seen[key] {
					result.Skipped++
					continue
				}
				seen[key] = true
			} else if lastRow[key] != i {
				result.Skipped++
				continue
			}

			var current gormdb.ProductSKU
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("store_id = ? AND lower(btrim(sku)) = ?", storeID, key).First(&current).Error
			if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			if errors.Is(err, gorm.ErrRecordNotFound) {
				if err := s.saveImportedItem(ctx, tx, storeID, item, nil); err != nil {
					return err
				}
				result.Imported++
				continue
			}
			if mode == "skip" {
				result.Skipped++
				continue
			}
			if current.IsIngredient != item.IsIngredient || current.StockTrackingMode != "DIRECT" {
				return apperror.Wrap(apperror.ErrFailedPrecondition, "Duplicate SKU belongs to a different item type or recipe-managed product", nil)
			}
			if err := s.saveImportedItem(ctx, tx, storeID, item, &current); err != nil {
				return err
			}
			result.Imported++
		}
		return nil
	})
	if err != nil {
		var appErr *apperror.AppError
		if errors.As(err, &appErr) {
			return nil, err
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Import failed; no rows were saved", err)
	}
	return result, nil
}

func (s *Service) saveImportedItem(ctx context.Context, tx *gorm.DB, storeID uuid.UUID, item ImportItem, existing *gormdb.ProductSKU) error {
	if strings.TrimSpace(item.Name) == "" || strings.TrimSpace(item.SKU) == "" || len(item.Name) > 200 || len(item.SKU) > 100 ||
		len(item.Category) > 100 || len(item.Barcode) > 100 || len(item.Unit) > 50 || len(item.Variant) > 255 ||
		item.Stock < 0 || item.MinimumStock < 0 || !validProductAmounts(item.CostPrice, item.SellingPrice) ||
		math.IsNaN(item.CostPrice) || math.IsInf(item.CostPrice, 0) || math.IsNaN(item.SellingPrice) || math.IsInf(item.SellingPrice, 0) {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Import row has invalid name, SKU, price, or stock", nil)
	}
	categoryID := uuid.Nil
	if name := strings.TrimSpace(item.Category); name != "" {
		var category gormdb.Category
		err := tx.Where("store_id = ? AND lower(name) = lower(?)", storeID, name).First(&category).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			category = gormdb.Category{StoreID: storeID, Name: name, IsActive: true}
			if err := tx.Create(&category).Error; err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		categoryID = category.ID
	}

	var product gormdb.Product
	if existing != nil {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND store_id = ?", existing.ProductID, storeID).First(&product).Error; err != nil {
			return err
		}
	} else {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("store_id = ? AND lower(name) = lower(?)", storeID, strings.TrimSpace(item.Name)).First(&product).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			product = gormdb.Product{StoreID: storeID, IsActive: true}
		}
	}
	product.Name, product.CategoryID = strings.TrimSpace(item.Name), categoryID
	product.CostPrice, product.SellingPrice = item.CostPrice, item.SellingPrice
	unit := strings.TrimSpace(item.Unit)
	if unit == "" {
		unit = "pcs"
	}
	stock := item.Stock
	isIngredient := item.IsIngredient
	sku := gormdb.ProductSKU{
		SKU: strings.TrimSpace(item.SKU), Barcode: strings.TrimSpace(item.Barcode), Variant: strings.TrimSpace(item.Variant),
		Unit: unit, CostPrice: item.CostPrice, SellingPrice: item.SellingPrice, Stock: stock,
		MinimumStock: item.MinimumStock, IsActive: true,
	}
	if existing != nil {
		sku.ID, sku.ProductID, sku.StoreID = existing.ID, existing.ProductID, storeID
	}
	configuration := repository.ProductSKUConfiguration{
		SKU: sku, StockTrackingMode: "DIRECT", IsIngredient: &isIngredient, StockProvided: true,
	}
	if err := repository.SaveProductConfiguration(ctx, tx, &product, []repository.ProductSKUConfiguration{configuration}, nil); err != nil {
		return mapProductConfigurationError(err)
	}
	return nil
}

func normalizedSKU(value string) string { return strings.ToLower(strings.TrimSpace(value)) }
