package sale

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"apiPos/internal/accounting"
	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/kds"
	"apiPos/internal/realtime"
	"apiPos/internal/repository"
)

// Sale status constants
const (
	StatusPending   = "PENDING"
	StatusPaid      = "PAID"
	StatusCancelled = "CANCELLED"
	StatusRefunded  = "REFUNDED"
)

// Payment method constants
const (
	PaymentMethodCash         = "CASH"
	PaymentMethodCard         = "CARD"
	PaymentMethodBankTransfer = "BANK_TRANSFER"
	PaymentMethodEWallet      = "EWALLET"
	PaymentMethodOther        = "OTHER"
	maxPaymentAmount          = 9999999999999.99
)

// Service handles sale business logic
type Service struct {
	repos   *repository.Repositories
	posting *accounting.PostingService
}

// NewService creates a new sale Service
func NewService(repos *repository.Repositories) *Service {
	return &Service{repos: repos, posting: accounting.NewPostingService(repos.DB())}
}

// CreateSaleRequest represents the request to create a sale
type CreateSaleRequest struct {
	StoreID          string
	CustomerID       string
	CustomerName     string
	Notes            string
	OrderChannel     string
	TableID          string
	Items            []SaleItemInput
	Discount         float64
	DiscountType     string
	TaxRate          float64
	PaymentMethod    string
	AmountPaid       float64
	PaymentReference string
	Payments         []PaymentTender
	CreatedBy        string
	CheckoutID       string
	ExpectedShiftID  string
}

type PaymentTender struct {
	Method    string
	Amount    float64
	Reference string
}

// SaleItemInput represents an item in the sale
type SaleItemInput struct {
	ProductID string
	SKUID     string
	Quantity  int32
	UnitPrice float64
	Discount  float64
}

// SaleDetail holds sale with items and payments
type SaleDetail struct {
	Sale       gormdb.Sale
	Items      []gormdb.SaleItem
	Payments   []gormdb.Payment
	AmountPaid float64
	Change     float64
	Replayed   bool
}

// PaginationResult holds pagination metadata
type PaginationResult struct {
	TotalCount int64
	Page       int32
	PerPage    int32
}

// ListResult holds the result of listing sales
type ListResult struct {
	Sales      []gormdb.Sale
	Pagination PaginationResult
}

// ActiveSelfOrderSalesResult contains the cashier inbox rows and pagination.
type ActiveSelfOrderSalesResult struct {
	Sales      []repository.ActiveSelfOrderSale
	Pagination PaginationResult
}

// CreateSale creates a new sale with atomic checkout
func (s *Service) CreateSale(ctx context.Context, req CreateSaleRequest) (*SaleDetail, error) {
	// Validate inputs
	if !isValidUUID(req.StoreID) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid store ID", nil)
	}
	if !isValidUUID(req.CreatedBy) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid user ID", nil)
	}
	if len(req.Items) == 0 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Sale must have at least one item", nil)
	}
	for _, item := range req.Items {
		if !isValidUUID(item.ProductID) || item.Quantity <= 0 || (item.SKUID != "" && !isValidUUID(item.SKUID)) {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Sale items require valid product/SKU IDs and a positive quantity", nil)
		}
		if item.UnitPrice < 0 || item.Discount < 0 {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Price and item discount cannot be negative", nil)
		}
	}

	storeID, _ := uuid.Parse(req.StoreID)
	cashierID, _ := uuid.Parse(req.CreatedBy)
	checkoutID, err := parseOptionalCheckoutUUID(req.CheckoutID)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid idempotency key", nil)
	}
	expectedShiftID, err := parseOptionalCheckoutUUID(req.ExpectedShiftID)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid cashier shift ID", nil)
	}

	orderChannel := strings.ToUpper(strings.TrimSpace(req.OrderChannel))
	if orderChannel == "" {
		orderChannel = "TAKEAWAY"
	}
	if orderChannel != "DINE_IN" && orderChannel != "TAKEAWAY" && orderChannel != "DELIVERY" && orderChannel != "OTHER" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid order channel", nil)
	}
	var tableID *uuid.UUID
	if strings.TrimSpace(req.TableID) != "" {
		parsed, err := uuid.Parse(req.TableID)
		if err != nil {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid table ID", nil)
		}
		if orderChannel != "DINE_IN" {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Only dine-in orders can use a table", nil)
		}
		tableID = &parsed
	}
	if orderChannel == "DINE_IN" && tableID == nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "A table is required for dine-in orders", nil)
	}

	pricing, err := s.loadPricingSettings(ctx, storeID.String())
	if err != nil {
		return nil, err
	}
	totals, err := ComputeSaleTotalsWithRules(req.Items, req.Discount, req.DiscountType, pricing.MaxDiscountRate, pricing.TaxRate, pricing.ServiceChargeRate, pricing.ServiceChargeTaxable)
	if err != nil {
		return nil, err
	}
	subtotal, discount, taxAmount, grandTotal := totals.Subtotal, totals.Discount, totals.Tax, totals.GrandTotal

	tenders := append([]PaymentTender(nil), req.Payments...)
	if len(tenders) == 0 && req.PaymentMethod != "" {
		tenders = append(tenders, PaymentTender{Method: req.PaymentMethod, Amount: req.AmountPaid, Reference: req.PaymentReference})
	}
	tenders, paidAmount, err := normalizePaymentTenders(tenders)
	if err != nil {
		return nil, err
	}
	if len(tenders) > 0 && paidAmount < grandTotal {
		return nil, apperror.Wrap(apperror.ErrPaymentInsufficient,
			fmt.Sprintf("Payment amount insufficient. Grand total: %.2f, Amount paid: %.2f", grandTotal, paidAmount), nil)
	}
	for _, tender := range tenders {
		if tender.Method == "QRIS" {
			return nil, apperror.Wrap(apperror.ErrFailedPrecondition, "QRIS payments must use the configured payment gateway", nil)
		}
		enabled, err := s.repos.PaymentMethod.IsEnabled(ctx, storeID.String(), tender.Method)
		if err != nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "Failed to check payment method settings", err)
		}
		if !enabled {
			return nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Payment method is disabled for this store", nil)
		}
	}

	// Generate invoice number
	invoiceNumber := generateInvoiceNumber()

	// Execute checkout in a database transaction
	var saleDetail SaleDetail
	var replay *gormdb.Sale
	ticketsCreated := false
	shiftPaymentMethod := ""
	if len(tenders) == 1 {
		shiftPaymentMethod = tenders[0].Method
	} else if len(tenders) > 1 {
		shiftPaymentMethod = "SPLIT"
	}

	err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if checkoutID != nil {
			// Serialize retries before checking the current shift or mutating stock.
			key := storeID.String() + ":" + cashierID.String() + ":" + checkoutID.String()
			if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", key).Error; err != nil {
				return apperror.Wrap(apperror.ErrInternal, "Failed to lock checkout", err)
			}
			var existing gormdb.Sale
			err := tx.Where("store_id = ? AND cashier_id = ? AND checkout_id = ?", storeID, cashierID, checkoutID).Take(&existing).Error
			if err == nil {
				if expectedShiftID != nil && (existing.ShiftID == nil || *existing.ShiftID != *expectedShiftID) {
					return apperror.Wrap(apperror.ErrShiftNotOpen, "Checkout belongs to a different shift", nil)
				}
				replay = &existing
				return nil
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return apperror.Wrap(apperror.ErrInternal, "Failed to look up checkout", err)
			}
		}
		// B5: a shift-capable cashier (role with cashier.* permissions) can only
		// check out while they have an OPEN shift. The sale is linked to that
		// shift so reconciliation later uses real relations, not a time window.
		shiftID, err := s.openShiftForSale(ctx, tx, cashierID, storeID)
		if err != nil {
			return err
		}

		if expectedShiftID != nil && (shiftID == nil || *shiftID != *expectedShiftID) {
			return apperror.Wrap(apperror.ErrShiftNotOpen, "Original cashier shift is no longer open", nil)
		}

		var table *gormdb.Table
		if tableID != nil {
			var lockedTable gormdb.Table
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("id = ? AND store_id = ? AND is_active = TRUE", *tableID, storeID).
				First(&lockedTable).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperror.Wrap(apperror.ErrNotFound, "Active table not found in this store", nil)
			}
			if err != nil {
				return apperror.Wrap(apperror.ErrInternal, "Failed to load table", err)
			}
			table = &lockedTable
		}

		// Resolve customer: explicit ID, or find-or-create by typed name.
		customerID, useCustomer, err := s.resolveCustomer(ctx, tx, req, storeID)
		if err != nil {
			return err
		} // 1. Create sale
		sale := &gormdb.Sale{
			InvoiceNumber:        invoiceNumber,
			StoreID:              storeID,
			CashierID:            cashierID,
			Subtotal:             subtotal,
			Discount:             discount,
			DiscountType:         totals.DiscountType,
			Tax:                  taxAmount,
			TaxRate:              totals.TaxRate,
			ServiceChargeRate:    totals.ServiceChargeRate,
			ServiceCharge:        totals.ServiceCharge,
			ServiceChargeTaxable: pricing.ServiceChargeTaxable,
			GrandTotal:           grandTotal,
			Status:               StatusPending,
			OrderChannel:         orderChannel,
			ShiftID:              shiftID,
			CheckoutID:           checkoutID,
		}
		if table != nil {
			sale.TableID = &table.ID
			sale.TableNo = table.Code
		}
		if n := strings.TrimSpace(req.Notes); n != "" {
			sale.Notes = &n
		}
		if useCustomer {
			sale.CustomerID = customerID
			if err := tx.Create(sale).Error; err != nil {
				return apperror.Wrap(apperror.ErrInternal, "Failed to create sale", err)
			}
		} else {
			if err := tx.Omit("CustomerID").Create(sale).Error; err != nil {
				return apperror.Wrap(apperror.ErrInternal, "Failed to create sale", err)
			}
		}

		// 2. Create sale items and decrease stock
		recipeStocks, recipeCosts, err := ConsumeRecipeMaterials(tx, storeID, cashierID, sale.ID, req.Items)
		if err != nil {
			return err
		}
		var saleItems []gormdb.SaleItem
		var shiftItems []gormdb.ShiftItem // per-item OUT ledger rows (B9)
		for _, item := range req.Items {
			productID, _ := uuid.Parse(item.ProductID)

			// Get product with row locking (scoped to the current store)
			var product gormdb.Product
			if err := tx.Raw("SELECT * FROM products WHERE id = ? AND (store_id = ? OR store_id IS NULL) FOR UPDATE", productID, storeID).Scan(&product).Error; err != nil {
				return apperror.Wrap(apperror.ErrNotFound, fmt.Sprintf("Product not found: %s", item.ProductID), err)
			}
			// Scan() does not error on zero rows; detect a missing product.
			if product.ID == uuid.Nil {
				return apperror.Wrap(apperror.ErrNotFound, fmt.Sprintf("Product not found: %s", item.ProductID), nil)
			}

			beforeStock := product.Stock
			afterStock := product.Stock
			unitCost := product.CostPrice

			// Ledger snapshot fields for this line (B9).
			lineType := "PRODUCT"
			lineRecipeManaged := false
			var lineSkuID *uuid.UUID
			lineSkuCode := ""
			lineVariant := ""

			if item.SKUID != "" && isValidUUID(item.SKUID) {
				// A specific variant was selected: the SKU stock is the source
				// of truth (the POS shows per-SKU stock). products.stock is the
				// aggregate of all SKU stocks and is kept in sync afterwards.
				skuID, _ := uuid.Parse(item.SKUID)

				// Get SKU with row locking (scoped to the current store)
				var sku gormdb.ProductSKU
				if err := tx.Raw("SELECT * FROM product_skus WHERE id = ? AND (store_id = ? OR store_id IS NULL) FOR UPDATE", skuID, storeID).Scan(&sku).Error; err != nil {
					return apperror.Wrap(apperror.ErrNotFound, fmt.Sprintf("Product SKU not found: %s", item.SKUID), err)
				}
				// Scan() does not error on zero rows; a missing SKU leaves the
				// struct zero-valued, so detect it explicitly to return a proper
				// NOT_FOUND instead of a misleading "does not belong" error.
				if sku.ID == uuid.Nil {
					return apperror.Wrap(apperror.ErrNotFound, fmt.Sprintf("Product SKU not found: %s", item.SKUID), nil)
				}

				// SKU must belong to the selected product
				if sku.ProductID != productID {
					return apperror.Wrap(apperror.ErrInvalidRequest,
						fmt.Sprintf("Product SKU %s does not belong to product %s", item.SKUID, item.ProductID), nil)
				}
				if decimal.NewFromFloat(item.UnitPrice).Round(2).Cmp(decimal.NewFromFloat(sku.SellingPrice).Round(2)) != 0 {
					return apperror.Wrap(apperror.ErrInvalidRequest, "Sale item price does not match the current SKU price", nil)
				}

				if sku.StockTrackingMode == "RECIPE" {
					lineRecipeManaged = true
					beforeStock = recipeStocks[skuID]
					afterStock = beforeStock - item.Quantity
					unitCost = recipeCosts[skuID]
				} else if sku.Stock < item.Quantity {
					return apperror.Wrap(apperror.ErrInsufficientStock,
						fmt.Sprintf("Insufficient stock for SKU %s. Available: %d, Requested: %d", sku.SKU, sku.Stock, item.Quantity), nil)
				} else {
					unitCost = sku.CostPrice
				}

				if sku.StockTrackingMode != "RECIPE" {
					if err := tx.Model(&gormdb.ProductSKU{}).
						Where("store_id = ? AND id = ?", storeID, skuID).
						Update("stock", gorm.Expr("stock - ?", item.Quantity)).Error; err != nil {
						return apperror.Wrap(apperror.ErrInternal, "Failed to update SKU stock", err)
					}
					if err := repository.RecomputeProductStocksForSKUs(tx, []uuid.UUID{skuID}, productID); err != nil {
						return apperror.Wrap(apperror.ErrInternal, "Failed to update product stock", err)
					}
					beforeStock = sku.Stock
					afterStock = sku.Stock - item.Quantity
				}
				lineType = "SKU"
				skuIDCopy := skuID
				lineSkuID = &skuIDCopy
				lineSkuCode = sku.SKU
				lineVariant = skuVariantLabel(sku)
			} else {
				if decimal.NewFromFloat(item.UnitPrice).Round(2).Cmp(decimal.NewFromFloat(product.SellingPrice).Round(2)) != 0 {
					return apperror.Wrap(apperror.ErrInvalidRequest, "Sale item price does not match the current product price", nil)
				}
				// No variant selected: validate against the product stock.
				if product.Stock < item.Quantity {
					return apperror.Wrap(apperror.ErrInsufficientStock,
						fmt.Sprintf("Insufficient stock for %s. Available: %d, Requested: %d", product.Name, product.Stock, item.Quantity), nil)
				}

				// Decrease stock
				if err := tx.Model(&gormdb.Product{}).
					Where("id = ?", productID).
					Update("stock", gorm.Expr("stock - ?", item.Quantity)).Error; err != nil {
					return apperror.Wrap(apperror.ErrInternal, "Failed to update stock", err)
				}
				afterStock = product.Stock - item.Quantity
			}

			// Create sale item
			itemSubtotal, _ := decimal.NewFromFloat(item.UnitPrice).
				Mul(decimal.NewFromInt(int64(item.Quantity))).Sub(decimal.NewFromFloat(item.Discount)).
				Round(2).Float64()

			saleItem := &gormdb.SaleItem{
				SaleID:       sale.ID,
				StoreID:      storeID,
				ProductID:    productID,
				ProductSKUID: lineSkuID, // exact SKU sold -> exact restore on refund
				KDSStation:   product.KDSStation,
				Quantity:     item.Quantity,
				UnitPrice:    item.UnitPrice,
				UnitCost:     &unitCost,
				Discount:     item.Discount,
				Subtotal:     itemSubtotal,
			}

			if err := tx.Create(saleItem).Error; err != nil {
				return apperror.Wrap(apperror.ErrInternal, "Failed to create sale item", err)
			}

			saleItems = append(saleItems, *saleItem)

			// Recipe sales already wrote ingredient ledger rows in this transaction.
			if !lineRecipeManaged {
				inventoryTxn := &gormdb.InventoryTransaction{
					ProductID: productID, StoreID: storeID, Type: "SALE", Quantity: item.Quantity,
					ReferenceType: "SALE", ReferenceID: sale.ID, BeforeStock: beforeStock,
					AfterStock: afterStock, CreatedBy: cashierID,
				}
				if lineSkuID != nil {
					inventoryTxn.ProductSKUID = lineSkuID
				}
				if err := tx.Create(inventoryTxn).Error; err != nil {
					return apperror.Wrap(apperror.ErrInternal, "Failed to create inventory transaction", err)
				}
			}

			// B9: per-item OUT ledger row, written in this same transaction so
			// the shift ledger can never drift from stock movements.
			if shiftID != nil {
				shiftItems = append(shiftItems, gormdb.ShiftItem{
					ShiftID:        *shiftID,
					StoreID:        storeID,
					SaleID:         &sale.ID,
					Direction:      "OUT",
					ItemType:       lineType,
					ProductID:      productID,
					ProductSKUID:   lineSkuID,
					ProductName:    product.Name,
					SKUCode:        lineSkuCode,
					VariantLabel:   lineVariant,
					Quantity:       float64(item.Quantity),
					UnitPrice:      item.UnitPrice,
					DiscountAmount: item.Discount,
					LineAmount:     itemSubtotal,
					PaymentMethod:  shiftPaymentMethod,
					ReferenceNo:    invoiceNumber,
					CreatedBy:      cashierID,
				})
			}
		}

		// 3. Create one immutable payment row per tender.
		payments := make([]gormdb.Payment, 0, len(tenders))
		remainingPayment := accounting.COGSMoney(grandTotal)
		for _, tender := range tenders {
			tenderAmount := accounting.COGSMoney(tender.Amount)
			amount, cashReceived, change := tenderAmount, accounting.COGSMoney(0), accounting.COGSMoney(0)
			if tender.Method == PaymentMethodCash {
				cashReceived = tenderAmount
				if amount.GreaterThan(remainingPayment) {
					change = amount.Sub(remainingPayment)
					amount = remainingPayment
				}
			} else if amount.GreaterThan(remainingPayment) {
				return apperror.Wrap(apperror.ErrInvalidRequest, "Non-cash payment cannot exceed the remaining sale total", nil)
			}
			if !amount.IsPositive() {
				return apperror.Wrap(apperror.ErrInvalidRequest, "Payment amount exceeds the sale total", nil)
			}
			payment := gormdb.Payment{
				SaleID: sale.ID, PaymentMethod: tender.Method,
				Amount: amount.InexactFloat64(), CashReceived: cashReceived.InexactFloat64(),
				ChangeAmount: change.InexactFloat64(), Reference: tender.Reference, PaidAt: time.Now(),
			}
			if err := tx.Create(&payment).Error; err != nil {
				return apperror.Wrap(apperror.ErrInternal, "Failed to create payment", err)
			}
			payments = append(payments, payment)
			remainingPayment = remainingPayment.Sub(amount)
		}
		if len(payments) > 0 {
			// Update sale status to PAID
			sale.Status = StatusPaid
			if err := tx.Model(&gormdb.Sale{}).
				Where("id = ?", sale.ID).
				Update("status", sale.Status).Error; err != nil {
				return apperror.Wrap(apperror.ErrInternal, "Failed to update sale status", err)
			}
			ticketsCreated, err = kds.CreateTicketsTx(tx, sale)
			if err != nil {
				return err
			}
		}

		// Persist the shift OUT ledger rows (insert-only) in the same transaction.
		if len(shiftItems) > 0 {
			if err := tx.Create(&shiftItems).Error; err != nil {
				return apperror.Wrap(apperror.ErrInternal, "Failed to record shift items", err)
			}
		}

		// Accounting: post journal for PAID sales (idempotent, passive).
		if sale.Status == StatusPaid {
			if _, err := s.posting.PostSale(ctx, tx, sale, saleItems, payments); err != nil {
				return err
			}
		}

		// Calculate change
		change := paidAmount - grandTotal
		if change < 0 {
			change = 0
		}

		saleDetail = SaleDetail{
			Sale:       *sale,
			Items:      saleItems,
			Payments:   payments,
			AmountPaid: paidAmount,
			Change:     change,
		}

		return nil
	})

	if err != nil {
		return nil, err
	}

	if replay != nil {
		detail, err := s.getSaleDetail(ctx, replay)
		if err != nil {
			return nil, err
		}
		detail.Replayed = true
		return detail, nil
	}

	// Notify connected POS/inventory clients that stock changed.
	realtime.PublishFromContext(ctx, realtime.Event{
		Event:      realtime.EventSaleCreated,
		Resource:   "sales",
		ResourceID: saleDetail.Sale.ID.String(),
		Data: map[string]any{
			"invoice_number": saleDetail.Sale.InvoiceNumber,
			"store_id":       storeID.String(),
			"order_source":   saleDetail.Sale.OrderSource, // "CASHIER" unless self order
			"status":         saleDetail.Sale.Status,      // always PAID at this point
		},
	})
	if ticketsCreated {
		realtime.Publish(realtime.Event{Event: realtime.EventKDSTicketCreated, Resource: "kds_tickets", StoreID: storeID.String()})
	}
	// Also emit an inventory change so product browsers refresh stock levels.
	realtime.PublishFromContext(ctx, realtime.Event{
		Event:      realtime.EventInventoryAdjusted,
		Resource:   "sales",
		ResourceID: saleDetail.Sale.ID.String(),
		StoreID:    storeID.String(),
	})

	return &saleDetail, nil
}

func (s *Service) loadPricingSettings(ctx context.Context, storeID string) (*gormdb.StoreSetting, error) {
	defaults := &gormdb.StoreSetting{TaxRate: 11, ServiceChargeTaxable: true, MaxDiscountRate: 100}
	if s.repos.Settings == nil {
		return defaults, nil
	}
	configured, err := s.repos.Settings.GetByStoreID(ctx, storeID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return defaults, nil
	}
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load store pricing settings", err)
	}
	return configured, nil
}

// consumeRecipeMaterials locks recipe SKUs and ingredients in stable ID order,
// then consumes the materials and writes their ledger rows in checkout's transaction.
func ConsumeRecipeMaterials(tx *gorm.DB, storeID, cashierID, saleID uuid.UUID, saleItems []SaleItemInput) (map[uuid.UUID]int32, map[uuid.UUID]float64, error) {
	outputIDs := make([]uuid.UUID, 0, len(saleItems))
	seen := make(map[uuid.UUID]bool, len(saleItems))
	for _, item := range saleItems {
		if item.SKUID == "" {
			continue
		}
		id, _ := uuid.Parse(item.SKUID)
		if !seen[id] {
			seen[id] = true
			outputIDs = append(outputIDs, id)
		}
	}
	result := make(map[uuid.UUID]int32)
	costs := make(map[uuid.UUID]float64)
	if len(outputIDs) == 0 {
		return result, costs, nil
	}

	var outputs []gormdb.ProductSKU
	if err := tx.Raw("SELECT * FROM product_skus WHERE id IN ? AND store_id = ? ORDER BY id FOR UPDATE", outputIDs, storeID).Scan(&outputs).Error; err != nil {
		return nil, nil, apperror.Wrap(apperror.ErrInternal, "Failed to lock sale SKUs", err)
	}
	outputByID := make(map[uuid.UUID]gormdb.ProductSKU, len(outputs))
	recipeIDs := make([]uuid.UUID, 0)
	for _, output := range outputs {
		outputByID[output.ID] = output
		if output.StockTrackingMode == "RECIPE" {
			recipeIDs = append(recipeIDs, output.ID)
		}
	}
	if len(recipeIDs) == 0 {
		return result, costs, nil
	}

	var recipeItems []gormdb.ProductSKURecipeItem
	if err := tx.Where("store_id = ? AND output_sku_id IN ?", storeID, recipeIDs).
		Order("ingredient_sku_id").Find(&recipeItems).Error; err != nil {
		return nil, nil, apperror.Wrap(apperror.ErrInternal, "Failed to load sale recipes", err)
	}
	byOutput := make(map[uuid.UUID][]gormdb.ProductSKURecipeItem)
	for _, item := range recipeItems {
		byOutput[item.OutputSKUID] = append(byOutput[item.OutputSKUID], item)
	}

	outputQuantity := make(map[uuid.UUID]int64)
	ingredientNeed := make(map[uuid.UUID]int64)
	for _, item := range saleItems {
		if item.SKUID == "" {
			continue
		}
		outputID, _ := uuid.Parse(item.SKUID)
		if outputByID[outputID].StockTrackingMode != "RECIPE" {
			continue
		}
		components := byOutput[outputID]
		if len(components) == 0 {
			return nil, nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Recipe SKU has no ingredients", nil)
		}
		outputQuantity[outputID] += int64(item.Quantity)
		for _, component := range components {
			ingredientNeed[component.IngredientSKUID] += int64(item.Quantity) * int64(component.Quantity)
		}
	}
	if len(ingredientNeed) == 0 {
		return result, costs, nil
	}

	ingredientIDs := make([]uuid.UUID, 0, len(ingredientNeed))
	for id := range ingredientNeed {
		ingredientIDs = append(ingredientIDs, id)
	}
	sort.Slice(ingredientIDs, func(i, j int) bool { return ingredientIDs[i].String() < ingredientIDs[j].String() })
	var ingredients []gormdb.ProductSKU
	if err := tx.Raw("SELECT * FROM product_skus WHERE id IN ? AND store_id = ? ORDER BY id FOR UPDATE", ingredientIDs, storeID).Scan(&ingredients).Error; err != nil {
		return nil, nil, apperror.Wrap(apperror.ErrInternal, "Failed to lock recipe ingredients", err)
	}
	if len(ingredients) != len(ingredientIDs) {
		return nil, nil, apperror.Wrap(apperror.ErrNotFound, "Recipe ingredient not found in this store", nil)
	}
	ingredientByID := make(map[uuid.UUID]gormdb.ProductSKU, len(ingredients))
	for _, ingredient := range ingredients {
		if ingredient.StockTrackingMode != "DIRECT" {
			return nil, nil, apperror.Wrap(apperror.ErrFailedPrecondition, "Recipe ingredients must use direct stock", nil)
		}
		ingredientByID[ingredient.ID] = ingredient
	}

	for outputID, components := range byOutput {
		if outputByID[outputID].StockTrackingMode != "RECIPE" {
			continue
		}
		available := int64(-1)
		cost := decimal.Zero
		for _, component := range components {
			ingredient := ingredientByID[component.IngredientSKUID]
			limit := int64(ingredient.Stock / component.Quantity)
			if available < 0 || limit < available {
				available = limit
			}
			cost = cost.Add(decimal.NewFromFloat(ingredient.CostPrice).Mul(decimal.NewFromInt(int64(component.Quantity))))
		}
		result[outputID] = int32(available)
		costs[outputID] = cost.Round(6).InexactFloat64()
		if outputQuantity[outputID] > available {
			return nil, nil, apperror.Wrap(apperror.ErrInsufficientStock,
				fmt.Sprintf("Insufficient ingredients for SKU %s. Available: %d, Requested: %d", outputByID[outputID].SKU, available, outputQuantity[outputID]), nil)
		}
	}

	for _, id := range ingredientIDs {
		ingredient := ingredientByID[id]
		needed := ingredientNeed[id]
		if needed > int64(ingredient.Stock) {
			return nil, nil, apperror.Wrap(apperror.ErrInsufficientStock,
				fmt.Sprintf("Insufficient stock for ingredient SKU %s. Available: %d, Requested: %d", ingredient.SKU, ingredient.Stock, needed), nil)
		}
		after := ingredient.Stock - int32(needed)
		if err := tx.Model(&gormdb.ProductSKU{}).Where("store_id = ? AND id = ?", storeID, id).Update("stock", after).Error; err != nil {
			return nil, nil, apperror.Wrap(apperror.ErrInternal, "Failed to decrease recipe ingredient stock", err)
		}
		inventoryTxn := &gormdb.InventoryTransaction{
			ProductID: ingredient.ProductID, ProductSKUID: &id, StoreID: storeID,
			Type: "SALE", Quantity: int32(needed), ReferenceType: "SALE", ReferenceID: saleID,
			BeforeStock: ingredient.Stock, AfterStock: after, CreatedBy: cashierID,
		}
		var err error
		if cashierID == uuid.Nil {
			err = tx.Omit("CreatedBy").Create(inventoryTxn).Error
		} else {
			err = tx.Create(inventoryTxn).Error
		}
		if err != nil {
			return nil, nil, apperror.Wrap(apperror.ErrInternal, "Failed to create recipe ingredient transaction", err)
		}
	}
	affectedProducts := make(map[uuid.UUID]bool)
	changedSKUs := make([]uuid.UUID, 0, len(outputQuantity)+len(ingredientIDs))
	for outputID := range outputQuantity {
		changedSKUs = append(changedSKUs, outputID)
		affectedProducts[outputByID[outputID].ProductID] = true
	}
	for _, ingredient := range ingredients {
		changedSKUs = append(changedSKUs, ingredient.ID)
		affectedProducts[ingredient.ProductID] = true
	}
	productIDs := make([]uuid.UUID, 0, len(affectedProducts))
	for id := range affectedProducts {
		productIDs = append(productIDs, id)
	}
	sort.Slice(productIDs, func(i, j int) bool { return productIDs[i].String() < productIDs[j].String() })
	if err := repository.RecomputeProductStocksForSKUs(tx, changedSKUs, productIDs...); err != nil {
		return nil, nil, apperror.Wrap(apperror.ErrInternal, "Failed to update product stock", err)
	}
	return result, costs, nil
}

func parseOptionalCheckoutUUID(value string) (*uuid.UUID, error) {
	if value == "" {
		return nil, nil
	}
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil {
		return nil, errors.New("invalid UUID")
	}
	return &id, nil
}

// GetSale gets a sale by ID with items and payments. storeID is the caller's
// store (from the JWT); sales that belong to another store are reported as not
// found so their existence is not disclosed.
func (s *Service) GetSale(ctx context.Context, id, storeID string) (*SaleDetail, error) {
	if !isValidUUID(id) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid sale ID", nil)
	}

	sale, err := s.repos.Sale.GetByID(ctx, id)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrNotFound, "Sale not found", err)
	}
	if !saleBelongsToStore(sale, storeID) {
		return nil, apperror.Wrap(apperror.ErrNotFound, "Sale not found", nil)
	}

	return s.getSaleDetail(ctx, sale)
}

// GetSaleByInvoice gets a sale by invoice number, scoped to the caller's store.
func (s *Service) GetSaleByInvoice(ctx context.Context, invoiceNumber, storeID string) (*SaleDetail, error) {
	if invoiceNumber == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invoice number is required", nil)
	}

	sale, err := s.repos.Sale.GetByInvoiceNumber(ctx, invoiceNumber)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrNotFound, "Sale not found", err)
	}
	if !saleBelongsToStore(sale, storeID) {
		return nil, apperror.Wrap(apperror.ErrNotFound, "Sale not found", nil)
	}

	return s.getSaleDetail(ctx, sale)
}

// saleBelongsToStore reports whether the sale is inside the caller's store. An
// empty storeID never matches, so an unresolved claim cannot widen the scope.
func saleBelongsToStore(sale *gormdb.Sale, storeID string) bool {
	return storeID != "" && sale.StoreID.String() == storeID
}

// getSaleDetail gets sale detail with items and payments
func (s *Service) getSaleDetail(ctx context.Context, sale *gormdb.Sale) (*SaleDetail, error) {
	items, err := s.repos.Sale.GetItemsBySaleID(ctx, sale.ID.String())
	if err != nil {
		items = []gormdb.SaleItem{}
	}

	payments, err := s.repos.Payment.GetBySaleID(ctx, sale.ID.String())
	if err != nil {
		payments = []gormdb.Payment{}
	}

	totalPaid, _ := s.repos.Payment.GetTotalBySaleID(ctx, sale.ID.String())
	change := totalPaid - sale.GrandTotal
	if change < 0 {
		change = 0
	}

	return &SaleDetail{
		Sale:       *sale,
		Items:      items,
		Payments:   payments,
		AmountPaid: totalPaid,
		Change:     change,
	}, nil
}

// ListSales lists sales with filters
func (s *Service) ListSales(ctx context.Context, params repository.SaleListParams) (*ListResult, error) {
	if params.Page <= 0 {
		params.Page = 1
	}
	if params.PerPage <= 0 {
		params.PerPage = 20
	}
	if params.PerPage > 100 {
		params.PerPage = 100
	}

	sales, totalCount, err := s.repos.Sale.List(ctx, params)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to list sales", err)
	}

	return &ListResult{
		Sales: sales,
		Pagination: PaginationResult{
			TotalCount: totalCount,
			Page:       params.Page,
			PerPage:    params.PerPage,
		},
	}, nil
}

// ListActiveSelfOrderSales includes pending self-orders of any age and paid
// self-orders from today in Jakarta time.
func (s *Service) ListActiveSelfOrderSales(ctx context.Context, storeID string, page, perPage int32) (*ActiveSelfOrderSalesResult, error) {
	if !isValidUUID(storeID) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid store ID", nil)
	}
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}
	paidFrom, paidUntil := jakartaDayBounds(time.Now())
	sales, totalCount, err := s.repos.Sale.ListActiveSelfOrderSales(
		ctx, storeID, paidFrom, paidUntil, int((int64(page)-1)*int64(perPage)), int(perPage),
	)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to list active self-orders", err)
	}
	return &ActiveSelfOrderSalesResult{
		Sales: sales,
		Pagination: PaginationResult{
			TotalCount: totalCount,
			Page:       page,
			PerPage:    perPage,
		},
	}, nil
}

func jakartaDayBounds(now time.Time) (time.Time, time.Time) {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		loc = time.FixedZone("WIB", 7*60*60)
	}
	local := now.In(loc)
	start := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
	return start, start.AddDate(0, 0, 1)
}

// CancelSale cancels a sale and restores stock. actorID is the acting user
// (from the JWT); when they have an OPEN shift, the restored goods are
// recorded as IN ledger rows on that shift.
func (s *Service) CancelSale(ctx context.Context, id, actorID, storeID, reason string) error {
	if !isValidUUID(id) {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Invalid sale ID", nil)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Cancellation reason is required", nil)
	}

	sale, err := s.repos.Sale.GetByID(ctx, id)
	if err != nil {
		return apperror.Wrap(apperror.ErrNotFound, "Sale not found", err)
	}
	if !saleBelongsToStore(sale, storeID) {
		return apperror.Wrap(apperror.ErrNotFound, "Sale not found", nil)
	}

	actorUUID, actorErr := uuid.Parse(actorID)
	if actorErr != nil {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Invalid user ID", nil)
	}

	// Restore stock in a transaction
	err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND store_id = ?", sale.ID, sale.StoreID).First(sale).Error; err != nil {
			return err
		}
		switch sale.Status {
		case StatusCancelled:
			return apperror.Wrap(apperror.ErrInvalidRequest, "Sale is already cancelled", nil)
		case StatusRefunded:
			return apperror.Wrap(apperror.ErrInvalidRequest, "Cannot cancel a refunded sale", nil)
		case StatusPaid:
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Paid sales must be refunded", nil)
		}

		// Get sale items
		var items []gormdb.SaleItem
		if err := tx.Where("sale_id = ?", sale.ID).Find(&items).Error; err != nil {
			return err
		}

		if _, err := s.restoreSaleIntoShift(ctx, tx, sale, items, actorUUID, "SALE_CANCEL"); err != nil {
			return err
		}

		// Update sale status (column-only: Save() would re-write customer_id,
		// which is the zero UUID for walk-in sales and would violate the FK).
		sale.Status = StatusCancelled
		sale.CancelReason = &reason
		if err := kds.CancelTicketsTx(tx, sale.ID, sale.StoreID); err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to cancel KDS tickets", err)
		}
		return tx.Model(&gormdb.Sale{}).Where("id = ?", sale.ID).
			Updates(map[string]any{"status": sale.Status, "cancel_reason": reason}).Error
	})

	if err != nil {
		return err
	}

	realtime.PublishFromContext(ctx, realtime.Event{
		Event:      realtime.EventSaleCancelled,
		Resource:   "sales",
		ResourceID: sale.ID.String(),
		StoreID:    sale.StoreID.String(),
	})
	realtime.Publish(realtime.Event{Event: realtime.EventKDSTicketUpdated, Resource: "kds_tickets", StoreID: sale.StoreID.String()})
	realtime.PublishFromContext(ctx, realtime.Event{
		Event:      realtime.EventInventoryAdjusted,
		Resource:   "sales",
		ResourceID: sale.ID.String(),
		StoreID:    sale.StoreID.String(),
	})

	return nil
}

// CancelPendingSaleTx cancels an unpaid sale and restores its recorded stock
// movements using the caller's transaction. It is safe to retry: a sale that
// is no longer pending is left untouched.
func (s *Service) CancelPendingSaleTx(ctx context.Context, tx *gorm.DB, saleID, storeID uuid.UUID, reason, referenceType string) (bool, error) {
	var current gormdb.Sale
	if err := tx.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("id = ? AND store_id = ?", saleID, storeID).First(&current).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, apperror.Wrap(apperror.ErrInternal, "Failed to load pending sale for cancellation", err)
	}
	if current.Status != StatusPending {
		return false, nil
	}
	var items []gormdb.SaleItem
	if err := tx.WithContext(ctx).Where("sale_id = ? AND store_id = ?", current.ID, current.StoreID).Find(&items).Error; err != nil {
		return false, apperror.Wrap(apperror.ErrInternal, "Failed to load pending sale items", err)
	}
	if _, err := s.restoreSaleIntoShift(ctx, tx, &current, items, current.CashierID, referenceType); err != nil {
		return false, err
	}
	if err := kds.CancelTicketsTx(tx, current.ID, current.StoreID); err != nil {
		return false, apperror.Wrap(apperror.ErrInternal, "Failed to cancel KDS tickets", err)
	}
	if err := tx.WithContext(ctx).Model(&gormdb.Sale{}).
		Where("id = ? AND store_id = ? AND status = ?", current.ID, current.StoreID, StatusPending).
		Updates(map[string]any{"status": StatusCancelled, "cancel_reason": reason}).Error; err != nil {
		return false, apperror.Wrap(apperror.ErrInternal, "Failed to cancel pending sale", err)
	}
	return true, nil
}

// RefundSale refunds a sale and restores stock. actorID is the acting user;
// when they have an OPEN shift the returned goods are recorded as IN ledger
// rows and (for sales paid in CASH) the shift's cash_refund is increased so
// drawer reconciliation stays correct.
func (s *Service) RefundSale(ctx context.Context, id, actorID, storeID, reason, providerRefundID string) error {
	if !isValidUUID(id) {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Invalid sale ID", nil)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Refund reason is required", nil)
	}

	sale, err := s.repos.Sale.GetByID(ctx, id)
	if err != nil {
		return apperror.Wrap(apperror.ErrNotFound, "Sale not found", err)
	}
	if !saleBelongsToStore(sale, storeID) {
		return apperror.Wrap(apperror.ErrNotFound, "Sale not found", nil)
	}

	if sale.Status == StatusRefunded {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Sale is already refunded", nil)
	}
	if sale.Status == StatusCancelled {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Cannot refund a cancelled sale", nil)
	}
	if sale.Status != StatusPaid {
		return apperror.Wrap(apperror.ErrFailedPrecondition, "Only paid sales can be refunded", nil)
	}

	actorUUID, actorErr := uuid.Parse(actorID)
	if actorErr != nil {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Invalid user ID", nil)
	}

	// Restore stock in a transaction
	err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND store_id = ?", sale.ID, sale.StoreID).First(sale).Error; err != nil {
			return err
		}
		if sale.Status == StatusRefunded {
			return apperror.Wrap(apperror.ErrInvalidRequest, "Sale is already refunded", nil)
		}
		if sale.Status == StatusCancelled {
			return apperror.Wrap(apperror.ErrInvalidRequest, "Cannot refund a cancelled sale", nil)
		}
		if sale.Status != StatusPaid {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Only paid sales can be refunded", nil)
		}
		// Get sale items
		var items []gormdb.SaleItem
		if err := tx.Where("sale_id = ?", sale.ID).Find(&items).Error; err != nil {
			return err
		}

		shift, err := s.restoreSaleIntoShift(ctx, tx, sale, items, actorUUID, "SALE_REFUND")
		if err != nil {
			return err
		}

		payments := make([]gormdb.Payment, 0)
		if err := tx.Where("sale_id = ?", sale.ID).Order("paid_at ASC, id ASC").Find(&payments).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to load sale payments", err)
		}
		if len(payments) == 0 {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "A paid sale without payment records cannot be refunded", nil)
		}
		remaining := sale.GrandTotal
		cashRefund := 0.0
		for _, payment := range payments {
			amount := payment.Amount
			if amount > remaining {
				amount = remaining
			}
			if amount <= 0 {
				continue
			}
			remaining -= amount
			if payment.PaymentMethod == PaymentMethodCash {
				cashRefund += amount
			}
			refundStatus := "COMPLETED"
			provider := ""
			if payment.PaymentMethod == "QRIS" && providerRefundID != "" {
				refundStatus = "PENDING"
				provider = "MIDTRANS"
			}
			refund := gormdb.SaleRefund{
				StoreID: sale.StoreID, SaleID: sale.ID, Amount: amount,
				PaymentMethod: payment.PaymentMethod, Reference: payment.Reference,
				Provider: provider, ProviderRefundID: providerRefundID,
				Status: refundStatus, Reason: reason, CreatedBy: actorUUID,
			}
			if shift != nil {
				shiftID := shift.ID
				refund.ShiftID = &shiftID
			}
			var existing gormdb.SaleRefund
			existingErr := gorm.ErrRecordNotFound
			if payment.PaymentMethod == "QRIS" && providerRefundID != "" {
				existingErr = tx.Clauses(clause.Locking{Strength: "UPDATE"}).
					Where("sale_id = ? AND payment_method = ? AND provider_refund_id = ?", sale.ID, "QRIS", providerRefundID).First(&existing).Error
			}
			if existingErr == nil {
				if err := tx.Model(&existing).Updates(map[string]any{
					"amount": amount, "provider": provider, "provider_refund_id": providerRefundID,
					"reason": reason, "created_by": actorUUID, "shift_id": refund.ShiftID,
				}).Error; err != nil {
					return apperror.Wrap(apperror.ErrInternal, "Failed to update provider refund", err)
				}
			} else if !errors.Is(existingErr, gorm.ErrRecordNotFound) {
				return apperror.Wrap(apperror.ErrInternal, "Failed to load pending provider refund", existingErr)
			} else if err := tx.Create(&refund).Error; err != nil {
				return apperror.Wrap(apperror.ErrInternal, "Failed to record sale refund", err)
			}
		}
		if remaining > 0.009 {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Recorded payments do not cover the sale total", nil)
		}
		if shift != nil && cashRefund > 0 {
			if err := tx.Model(&gormdb.CashierShift{}).
				Where("id = ? AND status = ?", shift.ID, "OPEN").
				Update("cash_refund", gorm.Expr("cash_refund + ?", cashRefund)).Error; err != nil {
				return apperror.Wrap(apperror.ErrInternal, "Failed to record cash refund", err)
			}
		}

		// Accounting: reverse the SALE journal (idempotent).
		if sale.Status == StatusPaid {
			if err := s.reverseSaleJournal(ctx, tx, sale); err != nil {
				return err
			}
		}

		// Update sale status (column-only: Save() would re-write customer_id,
		// which is the zero UUID for walk-in sales and would violate the FK).
		sale.Status = StatusRefunded
		sale.RefundReason = &reason
		if err := kds.CancelTicketsTx(tx, sale.ID, sale.StoreID); err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to cancel KDS tickets", err)
		}
		return tx.Model(&gormdb.Sale{}).Where("id = ?", sale.ID).
			Updates(map[string]any{"status": sale.Status, "refund_reason": reason}).Error
	})

	if err != nil {
		return err
	}

	realtime.PublishFromContext(ctx, realtime.Event{
		Event:      realtime.EventSaleRefunded,
		Resource:   "sales",
		ResourceID: sale.ID.String(),
		StoreID:    sale.StoreID.String(),
	})
	realtime.Publish(realtime.Event{Event: realtime.EventKDSTicketUpdated, Resource: "kds_tickets", StoreID: sale.StoreID.String()})
	realtime.PublishFromContext(ctx, realtime.Event{
		Event:      realtime.EventInventoryAdjusted,
		Resource:   "sales",
		ResourceID: sale.ID.String(),
		StoreID:    sale.StoreID.String(),
	})

	return nil
}

// restoreSaleIntoShift restores product stock, records RETURN inventory
// transactions, and when the acting user has an OPEN shift appends IN ledger
// rows (insert-only) for that shift inside the given transaction. It returns
// the actor's open shift (nil when none).
func (s *Service) restoreSaleIntoShift(ctx context.Context, tx *gorm.DB, sale *gormdb.Sale, items []gormdb.SaleItem, actorID uuid.UUID, referenceType string) (*gormdb.CashierShift, error) {
	actorID = effectiveActor(actorID, sale.CashierID)

	shift, err := s.openShiftOfActor(ctx, tx, actorID)
	if err != nil {
		return nil, err
	}
	restoredFromLedger, err := s.restoreStockFromSaleLedger(tx, sale, actorID, referenceType)
	if err != nil {
		return nil, err
	}

	for _, item := range items {
		// Load the product row (also supplies the snapshot name below).
		var product gormdb.Product
		if err := tx.Where("id = ?", item.ProductID).First(&product).Error; err != nil {
			return nil, apperror.Wrap(apperror.ErrNotFound, "Product not found", err)
		}

		// Legacy sales without SKU-level inventory rows need their stock restored
		// from sale items. New SKU and recipe sales replay their exact ledger rows.
		if !restoredFromLedger {
			// Restore stock at the exact level it was taken from: SKU sales
			// decremented product_skus.stock (products.stock is their sum), while
			// product-level sales decremented products.stock directly.
			var beforeStock, afterStock int32
			if item.ProductSKUID != nil {
				var sku gormdb.ProductSKU
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
					Where("id = ? AND product_id = ? AND store_id = ?", *item.ProductSKUID, item.ProductID, sale.StoreID).
					First(&sku).Error; err != nil {
					return nil, apperror.Wrap(apperror.ErrNotFound, "Product SKU not found", err)
				}
				beforeStock = sku.Stock
				afterStock = beforeStock + item.Quantity
				if err := tx.Model(&gormdb.ProductSKU{}).
					Where("id = ? AND store_id = ?", *item.ProductSKUID, sale.StoreID).
					Update("stock", afterStock).Error; err != nil {
					return nil, apperror.Wrap(apperror.ErrInternal, "Failed to restore SKU stock", err)
				}

				// Recompute the aggregate so products.stock never drifts.
				if err := repository.RecomputeProductStocksForSKUs(tx, []uuid.UUID{*item.ProductSKUID}, product.ID); err != nil {
					return nil, apperror.Wrap(apperror.ErrInternal, "Failed to update product stock", err)
				}
			} else {
				beforeStock = product.Stock
				afterStock = beforeStock + item.Quantity
				if err := tx.Model(&gormdb.Product{}).
					Where("id = ? AND store_id = ?", item.ProductID, sale.StoreID).
					Update("stock", afterStock).Error; err != nil {
					return nil, apperror.Wrap(apperror.ErrInternal, "Failed to restore stock", err)
				}
			}

			inventoryTxn := &gormdb.InventoryTransaction{
				ProductID: item.ProductID, StoreID: sale.StoreID, Type: "RETURN", Quantity: item.Quantity,
				ReferenceType: referenceType, ReferenceID: sale.ID, CreatedBy: actorID,
				BeforeStock: beforeStock, AfterStock: afterStock,
			}
			if item.ProductSKUID != nil {
				inventoryTxn.ProductSKUID = item.ProductSKUID
			}
			if err := createInventoryReturn(tx, inventoryTxn); err != nil {
				return nil, apperror.Wrap(apperror.ErrInternal, "Failed to create inventory transaction", err)
			}
		}

		// IN ledger row on the actor's open shift (SKU-level when known).
		if shift != nil {
			lineAmount := (item.UnitPrice * float64(item.Quantity)) - item.Discount
			if lineAmount < 0 {
				lineAmount = 0
			}
			in := &gormdb.ShiftItem{
				ShiftID:        shift.ID,
				StoreID:        sale.StoreID,
				SaleID:         &sale.ID,
				Direction:      "IN",
				ItemType:       "PRODUCT",
				ProductID:      item.ProductID,
				ProductName:    product.Name,
				Quantity:       float64(item.Quantity),
				UnitPrice:      item.UnitPrice,
				DiscountAmount: item.Discount,
				LineAmount:     lineAmount,
				ReferenceNo:    sale.InvoiceNumber,
				CreatedBy:      actorID,
			}

			if item.ProductSKUID != nil {
				// Enrich with the exact SKU (code + variant) for the ledger.
				var sku gormdb.ProductSKU
				if err := tx.Where("id = ?", *item.ProductSKUID).First(&sku).Error; err == nil {
					in.ItemType = "SKU"
					id := sku.ID
					in.ProductSKUID = &id
					in.SKUCode = sku.SKU
					in.VariantLabel = skuVariantLabel(sku)
				}
			}

			if err := tx.Create(in).Error; err != nil {
				return nil, apperror.Wrap(apperror.ErrInternal, "Failed to record shift item", err)
			}
		}
	}

	return shift, nil
}

func (s *Service) restoreStockFromSaleLedger(tx *gorm.DB, sale *gormdb.Sale, actorID uuid.UUID, referenceType string) (bool, error) {
	var movements []gormdb.InventoryTransaction
	if err := tx.Where("type = ? AND reference_type = ? AND reference_id = ?", "SALE", "SALE", sale.ID).
		Order("created_at, id").Find(&movements).Error; err != nil {
		return false, apperror.Wrap(apperror.ErrInternal, "Failed to load sale inventory ledger", err)
	}
	usesSKULedger := false
	for _, movement := range movements {
		usesSKULedger = usesSKULedger || movement.ProductSKUID != nil
	}
	if !usesSKULedger {
		return false, nil
	}
	for _, movement := range movements {
		if movement.ProductSKUID != nil {
			var sku gormdb.ProductSKU
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("id = ? AND product_id = ? AND store_id = ?", *movement.ProductSKUID, movement.ProductID, sale.StoreID).
				First(&sku).Error; err != nil {
				return false, apperror.Wrap(apperror.ErrNotFound, "Sale inventory SKU not found", err)
			}
			before := sku.Stock
			after := before + movement.Quantity
			if err := tx.Model(&gormdb.ProductSKU{}).Where("id = ?", sku.ID).Update("stock", after).Error; err != nil {
				return false, apperror.Wrap(apperror.ErrInternal, "Failed to restore SKU stock", err)
			}
			if err := repository.RecomputeProductStocksForSKUs(tx, []uuid.UUID{sku.ID}, movement.ProductID); err != nil {
				return false, apperror.Wrap(apperror.ErrInternal, "Failed to update product stock", err)
			}
			returnTxn := &gormdb.InventoryTransaction{
				ProductID: movement.ProductID, ProductSKUID: movement.ProductSKUID, StoreID: sale.StoreID,
				Type: "RETURN", Quantity: movement.Quantity, ReferenceType: referenceType,
				ReferenceID: sale.ID, BeforeStock: before, AfterStock: after, CreatedBy: actorID,
			}
			if err := createInventoryReturn(tx, returnTxn); err != nil {
				return false, apperror.Wrap(apperror.ErrInternal, "Failed to create return transaction", err)
			}
		} else {
			var product gormdb.Product
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND store_id = ?", movement.ProductID, sale.StoreID).First(&product).Error; err != nil {
				return false, apperror.Wrap(apperror.ErrNotFound, "Sale inventory product not found", err)
			}
			after := product.Stock + movement.Quantity
			if err := tx.Model(&gormdb.Product{}).Where("id = ?", product.ID).Update("stock", after).Error; err != nil {
				return false, apperror.Wrap(apperror.ErrInternal, "Failed to restore product stock", err)
			}
			returnTxn := &gormdb.InventoryTransaction{
				ProductID: product.ID, StoreID: sale.StoreID, Type: "RETURN", Quantity: movement.Quantity,
				ReferenceType: referenceType, ReferenceID: sale.ID, BeforeStock: product.Stock,
				AfterStock: after, CreatedBy: actorID,
			}
			if err := createInventoryReturn(tx, returnTxn); err != nil {
				return false, apperror.Wrap(apperror.ErrInternal, "Failed to create return transaction", err)
			}
		}
	}
	return true, nil
}

func createInventoryReturn(tx *gorm.DB, movement *gormdb.InventoryTransaction) error {
	if movement.CreatedBy == uuid.Nil {
		return tx.Omit("CreatedBy").Create(movement).Error
	}
	return tx.Create(movement).Error
}

// reverseSaleJournal mirrors the PAID sale's journal (idempotent).
// If the SALE journal does not exist (pre-accounting data or PENDING sale),
// this is a no-op.
func (s *Service) reverseSaleJournal(ctx context.Context, tx *gorm.DB, sale *gormdb.Sale) error {
	var orig gormdb.JournalEntry
	err := tx.WithContext(ctx).Where("store_id = ? AND source_type = ? AND source_id = ? AND status = ?",
		sale.StoreID, accounting.SourceTypeSale, sale.ID, accounting.JournalStatusPosted).First(&orig).Error
	if err != nil {
		// No journal to reverse (e.g. PENDING sale or pre-accounting data) — skip.
		return nil
	}
	_, err = s.posting.PostReversal(ctx, tx, &orig, "sale "+sale.InvoiceNumber+" cancelled/refunded", time.Now())
	return err
}

// effectiveActor falls back to the sale's cashier when no actor is supplied.
func effectiveActor(actorID, fallback uuid.UUID) uuid.UUID {
	if actorID == uuid.Nil {
		return fallback
	}
	return actorID
}

// generateInvoiceNumber generates a unique invoice number
func generateInvoiceNumber() string {
	now := time.Now()
	return fmt.Sprintf("INV-%s-%s", now.Format("20060102"), uuid.New().String()[:8])
}

// resolveCustomer determines the customer for a sale. It returns the customer
// ID and whether it should be set on the sale. Precedence:
//  1. An explicit valid customer_id.
//  2. A customer name typed at checkout: reuse an existing customer with the
//     same name in the store (case-insensitive), or create a new one.
//  3. No customer: the sale is stored with a NULL customer_id.
func (s *Service) resolveCustomer(ctx context.Context, tx *gorm.DB, req CreateSaleRequest, storeID uuid.UUID) (uuid.UUID, bool, error) {
	// 1. Explicit customer ID takes precedence, but it must belong to the store
	// running the sale: a client-supplied ID from another tenant is rejected
	// instead of being referenced across stores.
	if req.CustomerID != "" && isValidUUID(req.CustomerID) {
		customerID, _ := uuid.Parse(req.CustomerID)
		var customer gormdb.Customer
		err := tx.Where("id = ? AND store_id = ?", customerID, storeID).First(&customer).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return uuid.Nil, false, apperror.Wrap(apperror.ErrNotFound, "Customer not found", nil)
			}
			return uuid.Nil, false, apperror.Wrap(apperror.ErrInternal, "Failed to load customer", err)
		}
		return customer.ID, true, nil
	}

	// 2. Customer typed by name: find-or-create.
	if name := strings.TrimSpace(req.CustomerName); name != "" {
		var existing gormdb.Customer
		err := tx.Where("LOWER(name) = LOWER(?)", name).
			Where("store_id = ?", storeID).
			First(&existing).Error
		if err == nil {
			return existing.ID, true, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return uuid.Nil, false, apperror.Wrap(apperror.ErrInternal, "Failed to find customer", err)
		}

		customer := &gormdb.Customer{
			StoreID:  storeID,
			Code:     generateCustomerCode(),
			Name:     name,
			IsActive: true,
		}
		if err := tx.Create(customer).Error; err != nil {
			return uuid.Nil, false, apperror.Wrap(apperror.ErrInternal, "Failed to create customer", err)
		}
		return customer.ID, true, nil
	}

	// 3. No customer: NULL.
	return uuid.Nil, false, nil
}

// generateCustomerCode generates a unique customer code for customers created
// on the fly during checkout.
func generateCustomerCode() string {
	return fmt.Sprintf("CUS-%s", strings.ToUpper(uuid.New().String()[:8]))
}

// openShiftForSale resolves the shift a new sale must be linked to (B5/B8).
// Shift-capable cashiers (roles holding any cashier.* permission) MUST have an
// OPEN shift; non-cashier roles (e.g. manager) are not gated and return nil.
func (s *Service) openShiftForSale(ctx context.Context, tx *gorm.DB, cashierID, storeID uuid.UUID) (*uuid.UUID, error) {
	var shiftCapable bool
	if err := tx.Raw(`SELECT EXISTS (
		SELECT 1 FROM role_permissions rp
		JOIN permissions p ON p.id = rp.permission_id
		JOIN users u ON u.role_id = rp.role_id
		WHERE u.id = ?
		  AND p.name IN ('cashier.open_shift','cashier.close_shift','cashier.view_shift')
	)`, cashierID).Scan(&shiftCapable).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to check cashier permissions", err)
	}

	if !shiftCapable {
		return nil, nil
	}

	shift, err := s.openShiftOfActor(ctx, tx, cashierID)
	if err != nil {
		return nil, err
	}
	if shift == nil {
		return nil, apperror.Wrap(apperror.ErrShiftNotOpen, "You must open a shift before making a sale", nil)
	}
	if shift.StoreID != storeID {
		return nil, apperror.Wrap(apperror.ErrForbidden, "Open shift belongs to a different store", nil)
	}
	id := shift.ID
	return &id, nil
}

// openShiftOfActor returns the actor's current OPEN shift (nil when none).
// The row is locked FOR UPDATE so the sale and the shift state cannot race.
func (s *Service) openShiftOfActor(ctx context.Context, tx *gorm.DB, actorID uuid.UUID) (*gormdb.CashierShift, error) {
	if actorID == uuid.Nil {
		return nil, nil
	}
	var shift gormdb.CashierShift
	if err := tx.Raw(
		"SELECT * FROM cashier_shifts WHERE user_id = ? AND status = 'OPEN' ORDER BY opened_at DESC LIMIT 1 FOR UPDATE",
		actorID,
	).Scan(&shift).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load open shift", err)
	}
	if shift.ID == uuid.Nil {
		return nil, nil
	}
	return &shift, nil
}

// skuVariantLabel builds a compact human label from a SKU's variant fields
// (e.g. "Large / Red / M") for the shift_items snapshot.
func skuVariantLabel(sku gormdb.ProductSKU) string {
	var parts []string
	for _, p := range []string{sku.Variant, sku.Color, sku.Size} {
		if strings.TrimSpace(p) != "" {
			parts = append(parts, strings.TrimSpace(p))
		}
	}
	return strings.Join(parts, " / ")
}

// isValidUUID validates UUID format
func isValidUUID(s string) bool {
	if s == "" {
		return false
	}
	_, err := uuid.Parse(s)
	return err == nil
}

type SaleTotals struct {
	Subtotal          float64
	Discount          float64
	DiscountType      string
	ServiceCharge     float64
	ServiceChargeRate float64
	Tax               float64
	TaxRate           float64
	GrandTotal        float64
}

func ComputeSaleTotalsWithRules(items []SaleItemInput, discount float64, discountType string, maxDiscountRate, taxRate, serviceChargeRate float64, serviceChargeTaxable bool) (SaleTotals, error) {
	if !isFinite(maxDiscountRate) || !isFinite(taxRate) || !isFinite(serviceChargeRate) || !isFinite(discount) || maxDiscountRate < 0 || maxDiscountRate > 100 || taxRate < 0 || taxRate > 100 || serviceChargeRate < 0 || serviceChargeRate > 100 {
		return SaleTotals{}, apperror.Wrap(apperror.ErrInvalidRequest, "Pricing rates must be between 0 and 100", nil)
	}
	if discount < 0 {
		return SaleTotals{}, apperror.Wrap(apperror.ErrInvalidRequest, "Discount cannot be negative", nil)
	}
	if discountType == "" {
		discountType = "AMOUNT"
	}
	if discountType != "AMOUNT" && discountType != "PERCENT" {
		return SaleTotals{}, apperror.Wrap(apperror.ErrInvalidRequest, "Discount type must be AMOUNT or PERCENT", nil)
	}

	totals := SaleTotals{DiscountType: discountType, TaxRate: taxRate, ServiceChargeRate: serviceChargeRate}
	subtotal := decimal.Zero
	for _, item := range items {
		if !isFinite(item.UnitPrice) || !isFinite(item.Discount) || item.UnitPrice < 0 || item.Discount < 0 || item.Quantity <= 0 {
			return SaleTotals{}, apperror.Wrap(apperror.ErrInvalidRequest, "Price and item discount cannot be negative", nil)
		}
		lineGross := decimal.NewFromFloat(item.UnitPrice).Mul(decimal.NewFromInt(int64(item.Quantity)))
		itemDiscount := decimal.NewFromFloat(item.Discount)
		if itemDiscount.GreaterThan(lineGross) {
			return SaleTotals{}, apperror.Wrap(apperror.ErrInvalidRequest, "Item discount cannot exceed the item subtotal", nil)
		}
		subtotal = subtotal.Add(lineGross.Sub(itemDiscount))
	}
	subtotal = subtotal.Round(2)
	totals.Subtotal, _ = subtotal.Float64()

	maxDiscount := subtotal.Mul(decimal.NewFromFloat(maxDiscountRate)).Div(decimal.NewFromInt(100))
	discountValue := decimal.NewFromFloat(discount)
	if discountType == "PERCENT" {
		if discount > maxDiscountRate {
			return SaleTotals{}, apperror.Wrap(apperror.ErrInvalidRequest, "Discount percentage exceeds the store limit", nil)
		}
		discountValue = subtotal.Mul(discountValue).Div(decimal.NewFromInt(100))
	} else {
		if discountValue.GreaterThan(maxDiscount) {
			return SaleTotals{}, apperror.Wrap(apperror.ErrInvalidRequest, "Discount exceeds the store limit", nil)
		}
	}
	discountValue = discountValue.Round(2)
	totals.Discount, _ = discountValue.Float64()

	net := subtotal.Sub(discountValue)
	serviceCharge := net.Mul(decimal.NewFromFloat(serviceChargeRate)).Div(decimal.NewFromInt(100)).Round(2)
	totals.ServiceCharge, _ = serviceCharge.Float64()
	taxBase := net
	if serviceChargeTaxable {
		taxBase = taxBase.Add(serviceCharge)
	}
	tax := taxBase.Mul(decimal.NewFromFloat(taxRate)).Div(decimal.NewFromInt(100)).Round(2)
	totals.Tax, _ = tax.Float64()
	grandTotal := net.Add(serviceCharge).Add(tax).Round(2)
	totals.GrandTotal, _ = grandTotal.Float64()
	return totals, nil
}

func isFinite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

func normalizePaymentTenders(tenders []PaymentTender) ([]PaymentTender, float64, error) {
	total := decimal.Zero
	for i := range tenders {
		tenders[i].Method = strings.ToUpper(strings.TrimSpace(tenders[i].Method))
		if tenders[i].Method == "" || !isFinite(tenders[i].Amount) || tenders[i].Amount <= 0 {
			return nil, 0, apperror.Wrap(apperror.ErrInvalidRequest, "Each payment requires a method and a positive amount", nil)
		}
		amount := decimal.NewFromFloat(tenders[i].Amount).Round(2)
		if amount.Sign() <= 0 || amount.GreaterThan(decimal.NewFromFloat(maxPaymentAmount)) {
			return nil, 0, apperror.Wrap(apperror.ErrInvalidRequest, "Payment amount must round to at least 0.01 and fit the supported amount range", nil)
		}
		tenders[i].Amount, _ = amount.Float64()
		total = total.Add(amount)
	}
	amount, _ := total.Float64()
	if !isFinite(amount) {
		return nil, 0, apperror.Wrap(apperror.ErrInvalidRequest, "Payment total is too large", nil)
	}
	return tenders, amount, nil
}

// computeSaleTotals keeps the legacy unit test helper's old four-value shape.
func computeSaleTotals(items []SaleItemInput, discount, taxRate float64) (subtotal, discountOut, tax, grandTotal float64) {
	safeItems := append([]SaleItemInput(nil), items...)
	for i := range safeItems {
		maxDiscount := safeItems[i].UnitPrice * float64(safeItems[i].Quantity)
		if safeItems[i].Discount > maxDiscount {
			safeItems[i].Discount = maxDiscount
		}
		subtotal += maxDiscount - safeItems[i].Discount
	}
	if discount > 0 {
		if discount > subtotal {
			discount = subtotal
		}
	}
	totals, err := ComputeSaleTotalsWithRules(safeItems, discount, "AMOUNT", 100, taxRate, 0, false)
	if err != nil {
		return 0, 0, 0, 0
	}
	return totals.Subtotal, totals.Discount, totals.Tax, totals.GrandTotal
}

// validatePayment rejects a sale when the amount paid is insufficient to cover
// the grand total, regardless of payment method.
func validatePayment(paymentMethod string, amountPaid, grandTotal float64) error {
	if paymentMethod == "" {
		return nil
	}
	if amountPaid < grandTotal {
		return apperror.Wrap(apperror.ErrPaymentInsufficient,
			fmt.Sprintf("Payment amount insufficient. Grand total: %.2f, Amount paid: %.2f", grandTotal, amountPaid), nil)
	}
	return nil
}
