package handler

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/xuri/excelize/v2"

	"apiPos/internal/auth"
	"apiPos/internal/category"
	"apiPos/internal/product"
	"apiPos/internal/repository"
)

// ProductImportHandler handles CSV/Excel product import via plain HTTP
// (multipart form upload). Registered directly on the HTTP mux because
// grpc-gateway does not support multipart file uploads.
type ProductImportHandler struct {
	productService  *product.Service
	categoryService *category.Service
	repos           *repository.Repositories
	authService     *auth.AuthService
	activityLogger  *ActivityLogger
}

const (
	maxImportFileBytes = 10 << 20
	maxExcelArchive    = 64 << 20
	maxExcelXML        = 16 << 20
)

func NewProductImportHandler(
	productService *product.Service,
	categoryService *category.Service,
	repos *repository.Repositories,
	authService *auth.AuthService,
	activityLogger *ActivityLogger,
) *ProductImportHandler {
	return &ProductImportHandler{
		productService:  productService,
		categoryService: categoryService,
		repos:           repos,
		authService:     authService,
		activityLogger:  activityLogger,
	}
}

// ImportResult summarizes a batch import.
type ImportResult struct {
	Total    int              `json:"total"`
	Imported int              `json:"imported"`
	Failed   int              `json:"failed"`
	Errors   []ImportRowError `json:"errors"`
}

type ImportRowError struct {
	Row int    `json:"row"`
	Msg string `json:"msg"`
}

// ServeHTTP handles POST /api/v1/products/import.
func (h *ProductImportHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.serveImport(w, r, false)
}

// ServeIngredientsHTTP handles POST /api/v1/ingredients/import.
func (h *ProductImportHandler) ServeIngredientsHTTP(w http.ResponseWriter, r *http.Request) {
	h.serveImport(w, r, true)
}

func (h *ProductImportHandler) serveImport(w http.ResponseWriter, r *http.Request, ingredientsOnly bool) {
	if r.Method != http.MethodPost {
		http.Error(w, `{"error":"method not allowed"}`, http.StatusMethodNotAllowed)
		return
	}

	// Authenticate via JWT.
	claims, err := h.authService.ClaimsFromRequest(r)
	if err != nil {
		http.Error(w, `{"error":"unauthenticated"}`, http.StatusUnauthorized)
		return
	}
	if ingredientsOnly && !h.requirePermission(w, r, claims, "products.create") {
		return
	}
	storeID, err := uuid.Parse(claims.StoreID)
	if err != nil {
		http.Error(w, `{"error":"no store"}`, http.StatusForbidden)
		return
	}
	userID, _ := uuid.Parse(claims.UserID)

	// Attach claims to context so store-scoped services/callbacks resolve the
	// importing store (e.g. category auto-create during import).
	r = r.WithContext(auth.ContextWithClaims(r.Context(), claims))

	// Reject uploads above 10 MB before parsing multipart data.
	r.Body = http.MaxBytesReader(w, r.Body, maxImportFileBytes)
	if err := r.ParseMultipartForm(maxImportFileBytes); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid upload or file exceeds 10 MB"})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "file field required"})
		return
	}
	defer file.Close()

	// Accept only formats the parser can read; Excelize does not read legacy .xls files.
	extension := strings.ToLower(filepath.Ext(header.Filename))
	var rows [][]string
	switch extension {
	case ".xlsx":
		rows, err = parseExcel(file)
	case ".csv":
		rows, err = parseCSV(file)
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "file must be CSV or XLSX"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid CSV or XLSX file"})
		return
	}
	if err := validateImportRows(rows, ingredientsOnly); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	result := h.processRows(r, storeID, userID, rows, ingredientsOnly)
	if ingredientsOnly && result.Imported > 0 && h.activityLogger != nil {
		h.activityLogger.Log(r.Context(), "CREATE", "ingredients", "", fmt.Sprintf(
			`{"total":%d,"imported":%d,"failed":%d}`, result.Total, result.Imported, result.Failed,
		))
	}
	writeJSON(w, http.StatusOK, result)
}

// ServeSampleCSV handles GET /api/v1/products/import-sample.
func (h *ProductImportHandler) ServeSampleCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="product_import_template.csv"`)
	io.WriteString(w, "\ufeff") // BOM for Excel
	w.Write([]byte(`name,sku,category,cost_price,selling_price,stock,minimum_stock,unit,barcode,variant
Es Kopi Susu,KOP-001,Minuman,8000,18000,100,10,pcs,8991234567890,Regular
Es Kopi Susu,KOP-002,Minuman,9000,21000,100,10,pcs,8991234567891,Large
Es Kopi Hitam,KPH-001,Minuman,4000,12000,100,10,pcs,8991234567892,Hot
Es Kopi Hitam,KPH-002,Minuman,5000,14000,100,10,pcs,8991234567893,Ice
Es Kopi Taro,TAR-001,Minuman,9000,22000,80,10,pcs,8991234567894,Hot
Es Kopi Taro,TAR-002,Minuman,10000,24000,80,10,pcs,8991234567895,Ice
Es Kopi Pandan,PDN-001,Minuman,9000,22000,80,10,pcs,8991234567896,Hot
Es Kopi Pandan,PDN-002,Minuman,10000,24000,80,10,pcs,8991234567897,Ice
Americano,AME-001,Minuman,5000,15000,120,15,pcs,8991234567901,Hot
Americano,AME-002,Minuman,6000,17000,120,15,pcs,8991234567902,Ice
Long Black,LBL-001,Minuman,5000,15000,100,10,pcs,8991234567903,Hot
Long Black,LBL-002,Minuman,6000,17000,100,10,pcs,8991234567904,Ice
Espresso,ESP-001,Minuman,4000,12000,150,15,pcs,8991234567905,Single
Espresso,ESP-002,Minuman,6000,18000,150,15,pcs,8991234567906,Double
Cappuccino,CAP-001,Minuman,7000,20000,100,10,pcs,8991234567911,Hot
Cappuccino,CAP-002,Minuman,8000,22000,100,10,pcs,8991234567912,Ice
Caffe Latte,LAT-001,Minuman,7000,20000,100,10,pcs,8991234567921,Hot
Caffe Latte,LAT-002,Minuman,8000,22000,100,10,pcs,8991234567922,Ice
Vanilla Latte,VNL-001,Minuman,9000,24000,80,10,pcs,8991234567923,Hot
Vanilla Latte,VNL-002,Minuman,10000,26000,80,10,pcs,8991234567924,Ice
Hazelnut Latte,HNL-001,Minuman,9000,24000,80,10,pcs,8991234567925,Hot
Hazelnut Latte,HNL-002,Minuman,10000,26000,80,10,pcs,8991234567926,Ice
Caramel Latte,CAR-001,Minuman,9000,24000,80,10,pcs,8991234567931,Hot
Caramel Latte,CAR-002,Minuman,10000,26000,80,10,pcs,8991234567932,Ice
Mocha,MOC-001,Minuman,9000,24000,80,10,pcs,8991234567941,Hot
Mocha,MOC-002,Minuman,10000,26000,80,10,pcs,8991234567942,Ice
White Chocolate Mocha,WCM-001,Minuman,10000,26000,80,10,pcs,8991234567943,Hot
White Chocolate Mocha,WCM-002,Minuman,11000,28000,80,10,pcs,8991234567944,Ice
Es Kopi Gula Aren,GAR-001,Minuman,8500,20000,100,10,pcs,8991234567951,Regular
Es Kopi Gula Aren,GAR-002,Minuman,9500,23000,100,10,pcs,8991234567952,Large
Kopi Susu Aren,KSA-001,Minuman,8500,20000,100,10,pcs,8991234567953,Hot
Kopi Susu Aren,KSA-002,Minuman,9500,23000,100,10,pcs,8991234567954,Ice
Salted Caramel Coffee,SCC-001,Minuman,9500,24000,80,10,pcs,8991234567955,Hot
Salted Caramel Coffee,SCC-002,Minuman,10500,26000,80,10,pcs,8991234567956,Ice
Dalgona Coffee,DAL-001,Minuman,9500,24000,80,10,pcs,8991234567957,Cold
Affogato,AFF-001,Minuman,10000,28000,60,5,pcs,8991234567958,Regular
Flat White,FLW-001,Minuman,8000,22000,80,10,pcs,8991234567959,Hot
Cortado,COR-001,Minuman,7000,19000,80,10,pcs,8991234567960,Hot
Cold Brew,CLB-001,Minuman,8000,20000,80,10,pcs,8991234567961,Regular
Cold Brew Latte,CBL-001,Minuman,9500,24000,80,10,pcs,8991234567962,Ice
Croissant,CRO-001,Makanan,5000,15000,50,5,pcs,8992234567890,Regular
Butter Croissant,BCR-001,Makanan,5500,17000,50,5,pcs,8992234567891,Regular
Chocolate Croissant,CCR-001,Makanan,6000,19000,50,5,pcs,8992234567892,Regular
Almond Croissant,ACR-001,Makanan,6500,21000,40,5,pcs,8992234567893,Regular
Roti Pisang,KUE-001,Makanan,3000,9000,60,10,pcs,8992234567894,Regular
Donat Coklat,DNT-001,Makanan,2500,8000,80,10,pcs,8992234567895,Coklat
Donat Gula,DNT-002,Makanan,2000,7000,80,10,pcs,8992234567896,Gula
Cheesecake Slice,CKE-001,Makanan,9000,25000,40,5,pcs,8992234567897,Regular
Brownies,BWN-001,Makanan,6000,15000,60,10,pcs,8992234567898,Regular
Muffin Coklat,MUF-001,Makanan,5000,14000,60,10,pcs,8992234567899,Coklat
`))
}

// ServeIngredientsSampleCSV downloads the ingredient CSV template.
func (h *ProductImportHandler) ServeIngredientsSampleCSV(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="ingredient_import_template.csv"`)
	_, _ = io.WriteString(w, "\ufeffname,sku,category,cost_price,stock,minimum_stock,unit\n")
	_, _ = io.WriteString(w, "Biji Kopi,BAHAN-KOPI-001,Bahan baku,120000,5000,500,g\n")
	_, _ = io.WriteString(w, "Susu Fresh,BAHAN-SUSU-001,Bahan baku,18000,10000,1000,ml\n")
	_, _ = io.WriteString(w, "Gula Aren,BAHAN-GULA-001,Bahan baku,35000,2000,250,g\n")
}

// ExportIngredientsCSV downloads the current store's ingredients.
func (h *ProductImportHandler) ExportIngredientsCSV(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	claims, err := h.authService.ClaimsFromRequest(r)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
		return
	}
	if !h.requirePermission(w, r, claims, "products.read") {
		return
	}
	if _, err := uuid.Parse(claims.StoreID); err != nil {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "no store"})
		return
	}
	r = r.WithContext(auth.ContextWithClaims(r.Context(), claims))

	categoryNames := make(map[string]string)
	firstCategories, err := h.categoryService.ListCategories(r.Context(), "", 1, 100)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to export ingredients"})
		return
	}
	for page := int64(1); page <= (firstCategories.Pagination.TotalCount+99)/100; page++ {
		categories := firstCategories
		if page > 1 {
			categories, err = h.categoryService.ListCategories(r.Context(), "", int32(page), 100)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to export ingredients"})
				return
			}
		}
		for _, category := range categories.Categories {
			categoryNames[category.ID.String()] = category.Name
		}
	}

	// shortcut: the CSV is buffered in memory; stream it if ingredient datasets become large.
	var output bytes.Buffer
	output.WriteString("\ufeff")
	writer := csv.NewWriter(&output)
	if err := writer.Write([]string{"name", "sku", "category", "cost_price", "stock", "minimum_stock", "unit"}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to export ingredients"})
		return
	}
	products, err := h.productService.ListProductsFiltered(r.Context(), "", "", true, 1, 100)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to export ingredients"})
		return
	}
	for productPage := int64(1); productPage <= (products.Pagination.TotalCount+99)/100; productPage++ {
		if productPage > 1 {
			products, err = h.productService.ListProductsFiltered(r.Context(), "", "", true, int32(productPage), 100)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to export ingredients"})
				return
			}
		}
		for _, product := range products.Products {
			for skuPage := 1; ; skuPage++ {
				skus, count, listErr := h.repos.ProductSKU.List(r.Context(), product.ID, "", "", "", "", nil, skuPage, 100)
				if listErr != nil {
					writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to export ingredients"})
					return
				}
				for _, sku := range skus {
					if !sku.IsIngredient {
						continue
					}
					if err := writer.Write([]string{
						spreadsheetSafe(product.Name), spreadsheetSafe(sku.SKU), spreadsheetSafe(categoryNames[product.CategoryID.String()]),
						strconv.FormatFloat(sku.CostPrice, 'f', -1, 64), strconv.FormatInt(int64(sku.Stock), 10),
						strconv.FormatInt(int64(sku.MinimumStock), 10), spreadsheetSafe(sku.Unit),
					}); err != nil {
						writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to export ingredients"})
						return
					}
				}
				if int64(skuPage*100) >= count {
					break
				}
			}
		}
	}
	writer.Flush()
	if writer.Error() != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to export ingredients"})
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="ingredients.csv"`)
	_, _ = w.Write(output.Bytes())
}

func (h *ProductImportHandler) requirePermission(w http.ResponseWriter, r *http.Request, claims *auth.Claims, required string) bool {
	if claims.RoleName == "superadmin" {
		return true
	}
	permissions, err := h.repos.RolePermission.GetByRoleID(r.Context(), claims.RoleID)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to check permissions"})
		return false
	}
	for _, permission := range permissions {
		if permission.Name == required {
			return true
		}
	}
	writeJSON(w, http.StatusForbidden, map[string]string{"error": "insufficient permissions"})
	return false
}

func spreadsheetSafe(value string) string {
	if value != "" && strings.ContainsRune("=+-@\t\r", rune(value[0])) {
		return "'" + value
	}
	return value
}

// parseCSV reads a CSV file and returns rows (header + data).
// The first cell may carry a UTF-8 BOM (U+FEFF); strip it so the header
// lookup works even when the file was saved from Excel.
func parseCSV(r io.Reader) ([][]string, error) {
	cr := csv.NewReader(r)
	cr.TrimLeadingSpace = true
	rows, err := cr.ReadAll()
	if err != nil || len(rows) == 0 {
		return rows, err
	}
	// Strip BOM from the first cell of the header row.
	rows[0][0] = strings.TrimPrefix(rows[0][0], "\ufeff")
	return rows, nil
}

// parseExcel reads the first sheet of an .xlsx file and returns rows.
func parseExcel(r io.Reader) ([][]string, error) {
	f, err := excelize.OpenReader(r, excelize.Options{
		UnzipSizeLimit:    maxExcelArchive,
		UnzipXMLSizeLimit: maxExcelXML,
	})
	if err != nil {
		return nil, fmt.Errorf("open xlsx: %w", err)
	}
	defer f.Close()
	sheet := f.GetSheetName(0)
	if sheet == "" {
		return nil, fmt.Errorf("no sheets found")
	}
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("read sheet: %w", err)
	}
	return rows, nil
}

func validateImportRows(rows [][]string, ingredientsOnly bool) error {
	if len(rows) < 2 || len(rows[0]) == 0 {
		return fmt.Errorf("file must include a header and at least one data row")
	}
	seen := make(map[string]struct{}, len(rows[0]))
	for _, raw := range rows[0] {
		column := normalizeHeaderCell(raw)
		if column == "" {
			continue
		}
		if _, exists := seen[column]; exists {
			return fmt.Errorf("duplicate column '%s'", column)
		}
		seen[column] = struct{}{}
	}
	header := normalizeHeader(rows[0])
	required := []string{"name"}
	if ingredientsOnly {
		required = append(required, "sku")
	}
	for _, column := range required {
		if _, ok := header[column]; !ok {
			return fmt.Errorf("required column '%s' is missing", column)
		}
	}
	return nil
}

// processRows validates and creates products from parsed rows.
func (h *ProductImportHandler) processRows(r *http.Request, storeID, userID uuid.UUID, rows [][]string, ingredientsOnly bool) ImportResult {
	result := ImportResult{Total: max(0, len(rows)-1)}
	if len(rows) < 2 {
		return result
	}

	// Build category lookup: lowercase name → id.
	catMap := h.loadCategoryMap(r)

	header := normalizeHeader(rows[0])
	for i, row := range rows[1:] {
		lineNum := i + 2
		if err := h.importRow(r, storeID, userID, header, row, catMap, ingredientsOnly); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, ImportRowError{Row: lineNum, Msg: err.Error()})
		} else {
			result.Imported++
		}
	}
	return result
}

func (h *ProductImportHandler) importRow(r *http.Request, storeID, userID uuid.UUID, header map[string]int, row []string, catMap map[string]string, ingredientsOnly bool) error {
	get := func(key string) string {
		if idx, ok := header[key]; ok && idx < len(row) {
			return strings.TrimSpace(row[idx])
		}
		return ""
	}

	name := get("name")
	if name == "" {
		return fmt.Errorf("name is required")
	}
	sku := get("sku")
	if sku == "" {
		if ingredientsOnly {
			return fmt.Errorf("sku is required")
		}
		sku = "SKU-" + strings.ToUpper(uuid.New().String()[:8])
	}

	var costPrice, sellPrice float64
	var stock, minStock int
	unit := get("unit")
	if ingredientsOnly {
		var err error
		costPrice, err = parseNonNegativeFloat(get("cost_price"))
		if err != nil {
			return fmt.Errorf("invalid cost_price")
		}
		stock, err = parseNonNegativeInt(get("stock"))
		if err != nil {
			return fmt.Errorf("invalid stock")
		}
		minStock, err = parseNonNegativeInt(get("minimum_stock"))
		if err != nil {
			return fmt.Errorf("invalid minimum_stock")
		}
		if unit == "" {
			unit = "g"
		}
		if unit != "g" && unit != "ml" && unit != "pcs" {
			return fmt.Errorf("unit must be g, ml, or pcs")
		}
		if stock > math.MaxInt32 || minStock > math.MaxInt32 {
			return fmt.Errorf("stock values are too large")
		}
	} else {
		costPrice = parseNum(get("cost_price"))
		sellPrice = parseNum(get("selling_price"))
		stock = parseInt(get("stock"))
		minStock = parseInt(get("minimum_stock"))
	}

	// Resolve category by name.
	catName := get("category")
	catID := catMap[strings.ToLower(catName)]
	if catID == "" && catName != "" {
		// Auto-create category if not found.
		cat, err := h.categoryService.CreateCategory(r.Context(), catName, "")
		if err != nil {
			return fmt.Errorf("category could not be resolved")
		}
		catID = cat.ID.String()
		catMap[strings.ToLower(catName)] = catID
	}

	// Check SKU uniqueness in this store.
	if existing, _ := h.repos.ProductSKU.GetBySKUInStore(r.Context(), sku, storeID.String()); existing != nil {
		return fmt.Errorf("SKU '%s' already exists", sku)
	}

	// Create product + default SKU via service.
	barcode := get("barcode")
	if unit == "" {
		unit = "pcs"
	}
	variant := get("variant")
	if ingredientsOnly {
		ingredient := true
		initialStock := int32(stock)
		_, err := h.productService.CreateProduct(r.Context(), product.CreateProductRequest{
			Name:         name,
			CategoryID:   catID,
			CostPrice:    costPrice,
			Stock:        initialStock,
			MinimumStock: int32(minStock),
			SKUUpdates: []product.SKUUpdateItem{{
				SKU:               sku,
				Unit:              unit,
				CostPrice:         costPrice,
				Stock:             &initialStock,
				MinimumStock:      int32(minStock),
				IsActive:          true,
				StockTrackingMode: "DIRECT",
				IsIngredient:      &ingredient,
			}},
		})
		if err != nil {
			return fmt.Errorf("could not create ingredient")
		}
		return nil
	}

	prod, err := h.productService.CreateProductFromImport(r.Context(), product.CreateProductFromImportParams{
		StoreID:      storeID,
		UserID:       userID,
		Name:         name,
		CategoryID:   catID,
		CostPrice:    costPrice,
		SellingPrice: sellPrice,
		Stock:        stock,
		MinimumStock: minStock,
		SKU:          sku,
		Barcode:      barcode,
		Unit:         unit,
		Variant:      variant,
	})
	if err != nil {
		return fmt.Errorf("create product: %w", err)
	}
	_ = prod
	return nil
}

func (h *ProductImportHandler) loadCategoryMap(r *http.Request) map[string]string {
	first, err := h.categoryService.ListCategories(r.Context(), "", 1, 100)
	if err != nil {
		return map[string]string{}
	}
	m := map[string]string{}
	for page := int64(1); page <= (first.Pagination.TotalCount+99)/100; page++ {
		result := first
		if page > 1 {
			result, err = h.categoryService.ListCategories(r.Context(), "", int32(page), 100)
			if err != nil {
				return m
			}
		}
		for _, c := range result.Categories {
			m[strings.ToLower(c.Name)] = c.ID.String()
		}
	}
	return m
}

func normalizeHeader(row []string) map[string]int {
	m := map[string]int{}
	for i, h := range row {
		m[normalizeHeaderCell(h)] = i
	}
	return m
}

func normalizeHeaderCell(header string) string {
	header = strings.ToLower(strings.TrimSpace(header))
	return strings.ReplaceAll(header, " ", "_")
}

func parseNum(s string) float64 {
	s = strings.ReplaceAll(s, ",", "")
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

func parseInt(s string) int {
	s = strings.ReplaceAll(s, ",", "")
	v, _ := strconv.Atoi(s)
	return v
}

func parseNonNegativeFloat(s string) (float64, error) {
	if strings.TrimSpace(s) == "" {
		return 0, nil
	}
	value, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(s), ",", ""), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return 0, fmt.Errorf("invalid non-negative number")
	}
	return value, nil
}

func parseNonNegativeInt(s string) (int, error) {
	if strings.TrimSpace(s) == "" {
		return 0, nil
	}
	value, err := strconv.Atoi(strings.ReplaceAll(strings.TrimSpace(s), ",", ""))
	if err != nil || value < 0 {
		return 0, fmt.Errorf("invalid non-negative integer")
	}
	return value, nil
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.Encode(data)
}

// max returns the larger of two ints.
