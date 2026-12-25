// Package selforder implements the public dine-in self-ordering flow
// (docs/pos-self-order.md). All operations are resolved server-side from a
// table token; the client can never choose a tenant.
package selforder

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/realtime"
	"apiPos/internal/repository"
	salesvc "apiPos/internal/sale"
)

// Statuses copied from the sale package (kept local to avoid a cycle).
const (
	StatusPending   = "PENDING"
	StatusPaid      = "PAID"
	StatusCancelled = "CANCELLED"
)

// Payment methods accepted when a cashier confirms a self order.
var allowedPaymentMethods = map[string]bool{
	"CASH":          true,
	"CARD":          true,
	"BANK_TRANSFER": true,
	"QRIS":          true,
}

// SelfOrderCashierPaymentTimeout is the payment deadline unless checkout starts online.
const SelfOrderCashierPaymentTimeout = 5 * time.Minute

const GatewayNotificationGracePeriod = time.Minute

// PaymentExpiredAt reports whether the order's payment window has ended.
func PaymentExpiredAt(createdAt, now time.Time) bool {
	return !now.Before(createdAt.Add(SelfOrderCashierPaymentTimeout))
}

// Service handles the public self-order business logic.
type Service struct {
	repos *repository.Repositories
}

// NewService creates a new selforder Service
func NewService(repos *repository.Repositories) *Service {
	return &Service{repos: repos}
}

// TableInfo is the resolved table + store for the public flow.
type TableInfo struct {
	Table                   *gormdb.Table
	Store                   *gormdb.Store
	Setting                 *gormdb.StoreSetting
	QRISAvailable           bool
	CashierPaymentAvailable bool
}

// ResolveTable looks up a table by its globally-unique QR token and verifies
// the store + table are accepting self orders.
func (s *Service) ResolveTable(ctx context.Context, tableToken string) (*TableInfo, error) {
	token := strings.TrimSpace(tableToken)
	if token == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Table token is required", nil)
	}

	table, err := s.repos.Table.GetByQRToken(ctx, token)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.Wrap(apperror.ErrNotFound, "QR meja tidak valid", nil)
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to resolve table", err)
	}

	if err := s.validateTableActive(ctx, table); err != nil {
		return nil, err
	}
	return s.tableInfo(ctx, table)
}

// validateTableActive ensures the table and its store are operational.
func (s *Service) validateTableActive(ctx context.Context, table *gormdb.Table) error {
	var store gormdb.Store
	if err := s.repos.DB().WithContext(ctx).Where("id = ?", table.StoreID).First(&store).Error; err != nil {
		return apperror.Wrap(apperror.ErrNotFound, "QR meja tidak valid atau layanan nonaktif", err)
	}
	if !store.IsActive || !store.IsVerified {
		return apperror.Wrap(apperror.ErrFailedPrecondition, "QR meja tidak valid atau layanan nonaktif", nil)
	}

	setting, err := s.repos.Settings.GetByStoreID(ctx, store.ID.String())
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return apperror.Wrap(apperror.ErrInternal, "Failed to load store settings", err)
	}
	if setting == nil {
		// A store without settings rows defaults to disabled.
		return apperror.Wrap(apperror.ErrFailedPrecondition, "QR meja tidak valid atau layanan nonaktif", nil)
	}
	if !setting.SelfOrderEnabled {
		return apperror.Wrap(apperror.ErrFailedPrecondition, "QR meja tidak valid atau layanan nonaktif", nil)
	}
	if !table.IsActive {
		return apperror.Wrap(apperror.ErrFailedPrecondition, "QR meja tidak valid atau layanan nonaktif", nil)
	}
	return nil
}

// tableInfo loads the store + settings for a resolved table.
func (s *Service) tableInfo(ctx context.Context, table *gormdb.Table) (*TableInfo, error) {
	var store gormdb.Store
	if err := s.repos.DB().WithContext(ctx).Where("id = ?", table.StoreID).First(&store).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrNotFound, "Store not found", err)
	}
	setting, _ := s.repos.Settings.GetByStoreID(ctx, store.ID.String())
	qrisEnabled, err := s.repos.PaymentMethod.IsEnabled(ctx, store.ID.String(), "QRIS")
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to check QRIS settings", err)
	}
	cashierPaymentEnabled, err := s.repos.PaymentMethod.IsEnabled(ctx, store.ID.String(), "CASH")
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to check cashier payment settings", err)
	}
	gatewayReady, err := s.repos.PaymentMethod.HasActiveGateway(ctx, store.ID.String())
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to check payment gateway", err)
	}
	return &TableInfo{Table: table, Store: &store, Setting: setting, QRISAvailable: qrisEnabled && gatewayReady, CashierPaymentAvailable: cashierPaymentEnabled}, nil
}

// PublicProduct is a menu product with safe fields only.
type PublicProduct struct {
	Product      gormdb.Product
	CategoryName string
	Variants     []gormdb.ProductSKU
}

// GetPublicMenu returns the dine-in menu for the store of the table token.
func (s *Service) GetPublicMenu(ctx context.Context, tableToken string) (*TableInfo, []gormdb.Category, []PublicProduct, error) {
	info, err := s.ResolveTable(ctx, tableToken)
	if err != nil {
		return nil, nil, nil, err
	}

	storeID := info.Table.StoreID

	var categories []gormdb.Category
	if err := s.repos.DB().WithContext(ctx).
		Where("store_id = ? AND is_active = ?", storeID, true).
		Order("name ASC").Find(&categories).Error; err != nil {
		return nil, nil, nil, apperror.Wrap(apperror.ErrInternal, "Failed to load menu", err)
	}

	var products []gormdb.Product
	if err := s.repos.DB().WithContext(ctx).
		Where("store_id = ? AND is_active = ?", storeID, true).
		Order("name ASC").Find(&products).Error; err != nil {
		return nil, nil, nil, apperror.Wrap(apperror.ErrInternal, "Failed to load menu", err)
	}

	catName := map[string]string{}
	for _, c := range categories {
		catName[c.ID.String()] = c.Name
	}

	// Load SKUs for the store's active products in one query.
	var skus []gormdb.ProductSKU
	if len(products) > 0 {
		productIDs := make([]string, 0, len(products))
		for _, p := range products {
			productIDs = append(productIDs, p.ID.String())
		}
		if err := s.repos.DB().WithContext(ctx).
			Where("store_id = ? AND product_id IN ?", storeID, productIDs).
			Find(&skus).Error; err != nil {
			return nil, nil, nil, apperror.Wrap(apperror.ErrInternal, "Failed to load menu", err)
		}
	}
	var recipes []gormdb.ProductSKURecipeItem
	if err := s.repos.DB().WithContext(ctx).Where("store_id = ?", storeID).Find(&recipes).Error; err != nil {
		return nil, nil, nil, apperror.Wrap(apperror.ErrInternal, "Failed to load menu recipes", err)
	}
	recipeOutputs := make(map[uuid.UUID]bool, len(recipes))
	recipeIngredients := make(map[uuid.UUID]bool, len(recipes))
	for _, recipe := range recipes {
		recipeOutputs[recipe.OutputSKUID] = true
		recipeIngredients[recipe.IngredientSKUID] = true
	}

	skusByProduct := map[string][]gormdb.ProductSKU{}
	for _, sku := range skus {
		if !sku.IsActive || sku.IsIngredient || recipeIngredients[sku.ID] || (sku.StockTrackingMode == "RECIPE" && !recipeOutputs[sku.ID]) {
			continue
		}
		if sku.StockTrackingMode == "RECIPE" {
			available, err := s.repos.ProductSKU.GetByID(ctx, sku.ID)
			if err != nil {
				return nil, nil, nil, apperror.Wrap(apperror.ErrInternal, "Failed to load menu stock", err)
			}
			sku.Stock = available.Stock
		}
		skusByProduct[sku.ProductID.String()] = append(skusByProduct[sku.ProductID.String()], sku)
	}

	menu := make([]PublicProduct, 0, len(products))
	for _, p := range products {
		variants := skusByProduct[p.ID.String()]
		if len(variants) == 0 && hasProductSKUs(skus, p.ID) {
			continue
		}
		menu = append(menu, PublicProduct{
			Product:      p,
			CategoryName: catName[p.CategoryID.String()],
			Variants:     variants,
		})
	}

	return info, categories, menu, nil
}

func hasProductSKUs(skus []gormdb.ProductSKU, productID uuid.UUID) bool {
	for _, sku := range skus {
		if sku.ProductID == productID {
			return true
		}
	}
	return false
}

// CreatePublicOrder validates the cart and creates a PENDING self-order sale,
// locking stock in one DB transaction.
func (s *Service) CreatePublicOrder(ctx context.Context, tableToken string, items []OrderItem, customerName, customerPhone, notes string) (*gormdb.Sale, error) {
	customerName = strings.TrimSpace(customerName)
	customerPhone = strings.TrimSpace(customerPhone)
	if customerName == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Nama pemesan wajib diisi", nil)
	}
	if utf8.RuneCountInString(customerName) > 100 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Nama pemesan maksimal 100 karakter", nil)
	}
	if customerPhone == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Nomor HP wajib diisi", nil)
	}
	if utf8.RuneCountInString(customerPhone) > 20 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Nomor HP maksimal 20 karakter", nil)
	}
	info, err := s.ResolveTable(ctx, tableToken)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Order must have at least one item", nil)
	}

	storeID := info.Table.StoreID
	taxRate := 11.0
	serviceChargeRate := 0.0
	serviceChargeTaxable := true
	if info.Setting != nil {
		taxRate = info.Setting.TaxRate
		serviceChargeRate = info.Setting.ServiceChargeRate
		serviceChargeTaxable = info.Setting.ServiceChargeTaxable
	}
	if taxRate < 0 {
		taxRate = 0
	}

	token := uuid.New()
	invoice := generateInvoiceNumber()

	var saved *gormdb.Sale
	err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		customerID, err := s.resolveCustomer(ctx, tx, storeID, customerName, customerPhone)
		if err != nil {
			return err
		}

		var saleItems []gormdb.SaleItem
		var pricingItems []salesvc.SaleItemInput
		var inventoryTransactions []gormdb.InventoryTransaction
		var recipeSaleItems []salesvc.SaleItemInput
		var recipeIngredientIDs []uuid.UUID
		if err := tx.Model(&gormdb.ProductSKURecipeItem{}).
			Where("store_id = ?", storeID).Pluck("ingredient_sku_id", &recipeIngredientIDs).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to validate menu ingredients", err)
		}
		recipeIngredients := make(map[uuid.UUID]bool, len(recipeIngredientIDs))
		for _, id := range recipeIngredientIDs {
			recipeIngredients[id] = true
		}
		for _, item := range items {
			var unitPrice float64
			productID, perr := uuid.Parse(item.ProductID)
			if perr != nil || item.Quantity <= 0 {
				return apperror.Wrap(apperror.ErrInvalidRequest, "Invalid order item", nil)
			}

			var product gormdb.Product
			if err := tx.Raw("SELECT * FROM products WHERE id = ? AND (store_id = ? OR store_id IS NULL) FOR UPDATE", productID, storeID).Scan(&product).Error; err != nil {
				return apperror.Wrap(apperror.ErrNotFound, "Product not found", err)
			}
			if product.ID == uuid.Nil {
				return apperror.Wrap(apperror.ErrNotFound, "Product tidak tersedia", nil)
			}
			if !product.IsActive {
				return apperror.Wrap(apperror.ErrFailedPrecondition, "Product tidak tersedia", nil)
			}

			skuID, err := uuid.Parse(item.ProductSKUID)
			if err != nil {
				skuID = uuid.Nil
			}

			var beforeStock, afterStock int32
			var skuIDRef *uuid.UUID
			var unitCost *float64
			if skuID != uuid.Nil {
				var sku gormdb.ProductSKU
				if err := tx.Raw("SELECT * FROM product_skus WHERE id = ? AND (store_id = ? OR store_id IS NULL) FOR UPDATE", skuID, storeID).Scan(&sku).Error; err != nil {
					return apperror.Wrap(apperror.ErrNotFound, "Product tidak tersedia", err)
				}
				if sku.ID == uuid.Nil {
					return apperror.Wrap(apperror.ErrNotFound, "Product tidak tersedia", nil)
				}
				if sku.ProductID != productID {
					return apperror.Wrap(apperror.ErrInvalidRequest, "SKU tidak cocok dengan produk", nil)
				}
				if !sku.IsActive {
					return apperror.Wrap(apperror.ErrFailedPrecondition, "Product tidak tersedia", nil)
				}
				if sku.IsIngredient || recipeIngredients[skuID] {
					return apperror.Wrap(apperror.ErrFailedPrecondition, "Bahan baku tidak dapat dipesan", nil)
				}
				if sku.StockTrackingMode != "RECIPE" && sku.Stock < item.Quantity {
					return apperror.Wrap(apperror.ErrInsufficientStock, fmt.Sprintf("Stok tidak cukup untuk %s", sku.SKU), nil)
				}
				beforeStock = sku.Stock
				afterStock = sku.Stock - item.Quantity
				if sku.StockTrackingMode == "RECIPE" {
					recipeSaleItems = append(recipeSaleItems, salesvc.SaleItemInput{ProductID: productID.String(), SKUID: skuID.String(), Quantity: item.Quantity})
				} else {
					if err := tx.Model(&gormdb.ProductSKU{}).Where("store_id = ? AND id = ?", storeID, skuID).Update("stock", gorm.Expr("stock - ?", item.Quantity)).Error; err != nil {
						return apperror.Wrap(apperror.ErrInternal, "Failed to update stock", err)
					}
					if err := repository.RecomputeProductStocksForSKUs(tx, []uuid.UUID{skuID}, productID); err != nil {
						return apperror.Wrap(apperror.ErrInternal, "Failed to update product stock", err)
					}
					inventoryTransactions = append(inventoryTransactions, gormdb.InventoryTransaction{
						ProductID: productID, ProductSKUID: &skuID, StoreID: storeID, Type: "SALE",
						Quantity: item.Quantity, ReferenceType: "SELF_ORDER", BeforeStock: beforeStock, AfterStock: afterStock,
					})
					cost := sku.CostPrice
					unitCost = &cost
				}
				id := skuID
				skuIDRef = &id
				unitPrice = sku.SellingPrice
			} else {
				var ingredientCount int64
				if err := tx.Model(&gormdb.ProductSKU{}).Where("store_id = ? AND product_id = ? AND is_ingredient = ?", storeID, productID, true).Count(&ingredientCount).Error; err != nil {
					return apperror.Wrap(apperror.ErrInternal, "Failed to validate product type", err)
				}
				if ingredientCount > 0 {
					return apperror.Wrap(apperror.ErrFailedPrecondition, "Bahan baku tidak dapat dipesan", nil)
				}
				if product.Stock < item.Quantity {
					return apperror.Wrap(apperror.ErrInsufficientStock, fmt.Sprintf("Stok tidak cukup untuk %s", product.Name), nil)
				}
				beforeStock = product.Stock
				afterStock = product.Stock - item.Quantity
				if err := tx.Model(&gormdb.Product{}).Where("id = ?", productID).Update("stock", gorm.Expr("stock - ?", item.Quantity)).Error; err != nil {
					return apperror.Wrap(apperror.ErrInternal, "Failed to update stock", err)
				}
				unitPrice = product.SellingPrice
				cost := product.CostPrice
				unitCost = &cost
			}

			saleItem := &gormdb.SaleItem{
				SaleID:       uuid.Nil, // assigned after sale creation
				StoreID:      storeID,
				ProductID:    productID,
				ProductSKUID: skuIDRef,
				KDSStation:   product.KDSStation,
				Quantity:     item.Quantity,
				UnitPrice:    unitPrice,
				UnitCost:     unitCost,
				Discount:     0,
				Subtotal:     unitPrice * float64(item.Quantity),
			}
			saleItems = append(saleItems, *saleItem)
			pricingItems = append(pricingItems, salesvc.SaleItemInput{
				ProductID: productID.String(), Quantity: item.Quantity, UnitPrice: unitPrice,
			})

			if skuIDRef == nil {
				inventoryTransactions = append(inventoryTransactions, gormdb.InventoryTransaction{
					ProductID: productID, StoreID: storeID, Type: "SALE", Quantity: item.Quantity,
					ReferenceType: "SELF_ORDER", BeforeStock: beforeStock, AfterStock: afterStock,
				})
			}
		}

		totals, err := salesvc.ComputeSaleTotalsWithRules(pricingItems, 0, "AMOUNT", 100, taxRate, serviceChargeRate, serviceChargeTaxable)
		if err != nil {
			return err
		}
		sale := &gormdb.Sale{
			InvoiceNumber: invoice, StoreID: storeID, CustomerID: customerID,
			Subtotal: totals.Subtotal, Discount: totals.Discount, DiscountType: totals.DiscountType,
			Tax: totals.Tax, TaxRate: totals.TaxRate, ServiceChargeRate: totals.ServiceChargeRate,
			ServiceCharge: totals.ServiceCharge, ServiceChargeTaxable: serviceChargeTaxable,
			GrandTotal: totals.GrandTotal, Status: StatusPending, OrderSource: "SELF_ORDER",
			OrderChannel: "DINE_IN", OrderStatus: "ORDERED", TableID: &info.Table.ID,
			TableNo: info.Table.Code, OrderToken: &token,
		}
		if n := strings.TrimSpace(notes); n != "" {
			sale.Notes = &n
		}

		// Customer actions have no cashier at the table; customer_id is resolved
		// from the required name and phone above.
		if err := tx.Omit("CashierID").Create(sale).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to create order", err)
		}
		_, recipeCosts, err := salesvc.ConsumeRecipeMaterials(tx, storeID, uuid.Nil, sale.ID, recipeSaleItems)
		if err != nil {
			return err
		}

		for i := range saleItems {
			saleItems[i].SaleID = sale.ID
			if saleItems[i].ProductSKUID != nil {
				if unitCost, ok := recipeCosts[*saleItems[i].ProductSKUID]; ok {
					saleItems[i].UnitCost = &unitCost
				}
			}
			if err := tx.Create(&saleItems[i]).Error; err != nil {
				return apperror.Wrap(apperror.ErrInternal, "Failed to create order items", err)
			}
		}
		for i := range inventoryTransactions {
			inventoryTransactions[i].ReferenceID = sale.ID
		}
		if len(inventoryTransactions) > 0 {
			if err := tx.Omit("CreatedBy").Create(&inventoryTransactions).Error; err != nil {
				return apperror.Wrap(apperror.ErrInternal, "Failed to record inventory", err)
			}
		}

		// Customer row (if any) must reference this sale's store — already
		// created before; the sale row references it via CustomerID.
		saved = sale
		return nil
	})
	if err != nil {
		return nil, err
	}
	saved.Customer = gormdb.Customer{ID: saved.CustomerID, Name: customerName, Phone: customerPhone}
	realtime.Publish(realtime.Event{
		Event: realtime.EventSelfOrderCreated, Resource: "sales", ResourceID: saved.ID.String(), StoreID: saved.StoreID.String(),
		Data: map[string]any{
			"invoice_number": saved.InvoiceNumber,
			"order_source":   saved.OrderSource,
			"status":         saved.Status,
			"table_no":       saved.TableNo,
		},
	})
	realtime.Publish(realtime.Event{
		Event: realtime.EventInventoryAdjusted, Resource: "sales", ResourceID: saved.ID.String(), StoreID: saved.StoreID.String(),
	})
	return saved, nil
}

// resolveCustomer finds a customer by phone in the store, or creates one.
func (s *Service) resolveCustomer(ctx context.Context, tx *gorm.DB, storeID uuid.UUID, name, phone string) (uuid.UUID, error) {
	var existing gormdb.Customer
	err := tx.Where("store_id = ? AND phone = ?", storeID, phone).Order("created_at DESC").First(&existing).Error
	if err == nil {
		if existing.Name != name {
			if err := tx.Model(&existing).Update("name", name).Error; err != nil {
				return uuid.Nil, apperror.Wrap(apperror.ErrInternal, "Failed to update customer", err)
			}
		}
		return existing.ID, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return uuid.Nil, apperror.Wrap(apperror.ErrInternal, "Failed to find customer", err)
	}
	customer := &gormdb.Customer{
		StoreID:  storeID,
		Code:     generateCustomerCode(),
		Name:     name,
		Phone:    phone,
		IsActive: true,
	}
	if err := tx.Create(customer).Error; err != nil {
		return uuid.Nil, apperror.Wrap(apperror.ErrInternal, "Failed to create customer", err)
	}
	return customer.ID, nil
}

// RequestCashierPayment marks an unpaid self-order for counter payment.
func (s *Service) RequestCashierPayment(ctx context.Context, orderToken string) (*gormdb.Sale, error) {
	orderToken = strings.TrimSpace(orderToken)
	if orderToken == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Order token is required", nil)
	}
	var sale gormdb.Sale
	err := s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Preload("Customer").Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("order_token = ? AND order_source = ?", orderToken, "SELF_ORDER").First(&sale).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperror.Wrap(apperror.ErrNotFound, "Order not found", nil)
			}
			return err
		}
		if sale.Status == StatusPaid {
			return nil
		}
		if sale.Status != StatusPending {
			return apperror.Wrap(apperror.ErrInvalidSaleStatus, "Order is not awaiting payment", nil)
		}
		if PaymentExpiredAt(sale.CreatedAt, time.Now()) {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Order has expired, please submit again", nil)
		}
		cashEnabled, err := s.repos.PaymentMethod.IsEnabled(ctx, sale.StoreID.String(), "CASH")
		if err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to check cashier payment settings", err)
		}
		if !cashEnabled {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Cashier payment is disabled for this store", nil)
		}

		var activeAttempts int64
		if err := tx.Model(&gormdb.PaymentAttempt{}).
			Where("sale_id = ? AND store_id = ? AND status IN ? AND (expires_at IS NULL OR expires_at > ?)",
				sale.ID, sale.StoreID, []string{"CREATING", "PENDING"}, time.Now()).Count(&activeAttempts).Error; err != nil {
			return err
		}
		if activeAttempts > 0 {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Online checkout is already active", nil)
		}
		if err := tx.Model(&sale).Update("cashier_payment_requested", true).Error; err != nil {
			return err
		}
		sale.CashierPaymentRequested = true
		return nil
	})
	if err != nil {
		var appErr *apperror.AppError
		if errors.As(err, &appErr) {
			return nil, err
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to request cashier payment", err)
	}
	return &sale, nil
}

// PayPublicOrder reports success to older clients only after staff records payment.
func (s *Service) PayPublicOrder(ctx context.Context, orderToken, paymentMethod string) (*gormdb.Sale, error) {
	orderToken = strings.TrimSpace(orderToken)
	if orderToken == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Order token is required", nil)
	}
	if err := ValidatePaymentMethod(paymentMethod); err != nil {
		return nil, err
	}

	sale, err := s.saleByOrderToken(ctx, orderToken)
	if err != nil {
		return nil, err
	}
	if sale.OrderSource != "SELF_ORDER" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Order is not a self order", nil)
	}
	if sale.Status == StatusPaid {
		return sale, nil
	}
	if sale.Status != StatusPending {
		return nil, apperror.Wrap(apperror.ErrInvalidSaleStatus, "Order is not awaiting payment", nil)
	}
	if PaymentExpiredAt(sale.CreatedAt, time.Now()) {
		return nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Order has expired, please submit again", nil)
	}
	return nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Payment must be confirmed at the counter", nil)
}

// GetOrderStatus returns the current status of the customer's order.
func (s *Service) GetOrderStatus(ctx context.Context, orderToken string) (*gormdb.Sale, error) {
	ot := strings.TrimSpace(orderToken)
	if ot == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Order token is required", nil)
	}
	sale, err := s.saleByOrderToken(ctx, ot)
	if err != nil {
		return nil, err
	}
	return sale, nil
}

type PublicReceipt struct {
	Sale     gormdb.Sale
	Store    gormdb.Store
	Settings *gormdb.StoreSetting
	Items    []gormdb.SaleItem
	Payment  gormdb.Payment
}

func (s *Service) GetPublicOrderReceipt(ctx context.Context, orderToken string) (*PublicReceipt, error) {
	sale, err := s.saleByOrderToken(ctx, strings.TrimSpace(orderToken))
	if err != nil {
		return nil, err
	}
	if sale.OrderSource != "SELF_ORDER" {
		return nil, apperror.Wrap(apperror.ErrNotFound, "Order not found", nil)
	}
	if sale.Status != StatusPaid {
		return nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Receipt is available after payment is confirmed", nil)
	}
	var receipt PublicReceipt
	receipt.Sale = *sale
	settings, settingsErr := s.repos.Settings.GetByStoreID(ctx, sale.StoreID.String())
	if settingsErr != nil && !errors.Is(settingsErr, gorm.ErrRecordNotFound) {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load receipt settings", settingsErr)
	}
	receipt.Settings = settings
	if err := s.repos.DB().WithContext(ctx).Where("id = ?", sale.StoreID).First(&receipt.Store).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load receipt store", err)
	}
	if err := s.repos.DB().WithContext(ctx).
		Preload("Product").Preload("ProductSKU").
		Where("sale_id = ? AND store_id = ?", sale.ID, sale.StoreID).
		Order("created_at ASC").Find(&receipt.Items).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load receipt items", err)
	}
	if err := s.repos.DB().WithContext(ctx).
		Where("sale_id = ? AND store_id = ?", sale.ID, sale.StoreID).
		Order("paid_at DESC").First(&receipt.Payment).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load receipt payment", err)
	}
	return &receipt, nil
}

// saleByOrderToken loads a sale by its unique order token.
func (s *Service) saleByOrderToken(ctx context.Context, token string) (*gormdb.Sale, error) {
	var sale gormdb.Sale
	if err := s.repos.DB().WithContext(ctx).Preload("Customer").Where("order_token = ?", token).First(&sale).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.Wrap(apperror.ErrNotFound, "Order tidak ditemukan", nil)
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load order", err)
	}
	return &sale, nil
}

// OrderItem is a validated cart line (server-side pricing).
type OrderItem struct {
	ProductID    string
	ProductSKUID string
	Quantity     int32
}

// CancelExpiredPending cancels self orders past the cashier payment timeout,
// allowing an active gateway attempt one minute for its final notification.
// Runs per sale in its own transaction.
// Returns the number of cancelled orders.
func (s *Service) CancelExpiredPending(ctx context.Context) (int, error) {
	cutoff := time.Now().Add(-SelfOrderCashierPaymentTimeout)

	var expired []gormdb.Sale
	if err := s.repos.DB().WithContext(ctx).
		Where("order_source = ? AND status = ? AND created_at <= ?", "SELF_ORDER", StatusPending, cutoff).
		Find(&expired).Error; err != nil {
		return 0, apperror.Wrap(apperror.ErrInternal, "Failed to find expired orders", err)
	}

	cancelled := 0
	for i := range expired {
		sale := &expired[i]
		restored := false
		err := s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			var current gormdb.Sale
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("id = ? AND store_id = ? AND status = ?", sale.ID, sale.StoreID, StatusPending).
				First(&current).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			var activeGatewayAttempts int64
			if err := tx.Model(&gormdb.PaymentAttempt{}).
				Where("sale_id = ? AND store_id = ? AND status IN ? AND expires_at > ?", sale.ID, sale.StoreID,
					[]string{"CREATING", "PENDING"}, time.Now().Add(-GatewayNotificationGracePeriod)).
				Count(&activeGatewayAttempts).Error; err != nil {
				return err
			}
			if activeGatewayAttempts > 0 {
				return nil
			}
			var items []gormdb.SaleItem
			if err := tx.Where("sale_id = ?", sale.ID).Find(&items).Error; err != nil {
				return err
			}
			for _, item := range items {
				// Restore stock at the exact level it was taken from.
				if item.ProductSKUID != nil {
					if err := tx.Model(&gormdb.ProductSKU{}).
						Where("id = ?", *item.ProductSKUID).
						Update("stock", gorm.Expr("stock + ?", item.Quantity)).Error; err != nil {
						return apperror.Wrap(apperror.ErrInternal, "Failed to restore stock", err)
					}
					var agg int64
					if err := tx.Model(&gormdb.ProductSKU{}).
						Where("product_id = ?", item.ProductID).
						Select("COALESCE(SUM(stock), 0)").Scan(&agg).Error; err != nil {
						return apperror.Wrap(apperror.ErrInternal, "Failed to recompute stock", err)
					}
					if err := tx.Model(&gormdb.Product{}).Where("id = ?", item.ProductID).Update("stock", agg).Error; err != nil {
						return apperror.Wrap(apperror.ErrInternal, "Failed to update product stock", err)
					}
				} else {
					if err := tx.Model(&gormdb.Product{}).
						Where("id = ?", item.ProductID).
						Update("stock", gorm.Expr("stock + ?", item.Quantity)).Error; err != nil {
						return apperror.Wrap(apperror.ErrInternal, "Failed to restore stock", err)
					}
				}
				invTxn := &gormdb.InventoryTransaction{
					ProductID:     item.ProductID,
					StoreID:       sale.StoreID,
					Type:          "RETURN",
					Quantity:      item.Quantity,
					ReferenceType: "SELF_ORDER_EXPIRED",
					ReferenceID:   sale.ID,
				}
				if err := tx.Omit("CreatedBy").Create(invTxn).Error; err != nil {
					return apperror.Wrap(apperror.ErrInternal, "Failed to record inventory", err)
				}
			}
			restored = true
			return tx.Model(&current).Where("store_id = ?", sale.StoreID).Update("status", StatusCancelled).Error
		})
		if err != nil {
			return cancelled, err
		}
		if restored {
			cancelled++
		}
	}
	return cancelled, nil
}

// ValidatePaymentMethod rejects unsupported methods for self orders.
func ValidatePaymentMethod(method string) error {
	if !allowedPaymentMethods[method] {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Payment method is not supported for self ordering", nil)
	}
	return nil
}

// computeOrderTotals applies the store tax rate to the item subtotal.
// Self orders have no discounts, so grand total is simply subtotal + tax.
func computeOrderTotals(subtotal, taxRate float64) (tax, grandTotal float64) {
	if taxRate < 0 {
		taxRate = 0
	}
	tax = subtotal * taxRate / 100
	return tax, subtotal + tax
}

// generateInvoiceNumber generates a unique invoice number.
func generateInvoiceNumber() string {
	return fmt.Sprintf("INV-%s-%s", time.Now().Format("20060102"), uuid.New().String()[:8])
}

// generateCustomerCode generates a unique customer code.
func generateCustomerCode() string {
	return fmt.Sprintf("CUS-%s", strings.ToUpper(uuid.New().String()[:8]))
}
