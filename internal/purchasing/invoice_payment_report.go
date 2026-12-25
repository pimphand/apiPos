package purchasing

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"apiPos/internal/accounting"
	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
)

func (s *Service) CreateSupplierInvoice(ctx context.Context, storeID, userID uuid.UUID, supplierID string, number, invoiceDate, dueDate string, tax float64, inputs []InvoiceItemInput) (*gormdb.SupplierInvoice, error) {
	if len(inputs) == 0 {
		return nil, invalid("supplier invoice requires at least one received item")
	}
	supplier, err := parseID(supplierID, "supplier_id")
	if err != nil {
		return nil, err
	}
	invDate, err := date(invoiceDate, false)
	if err != nil {
		return nil, err
	}
	due, err := date(dueDate, true)
	if err != nil {
		return nil, err
	}
	if due != nil && due.Before(*invDate) {
		return nil, invalid("due date cannot be before invoice date")
	}
	taxAmount, err := money(tax)
	if err != nil || taxAmount.IsNegative() {
		return nil, invalid("tax amount must be non-negative")
	}
	var row gormdb.SupplierInvoice
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var vendor gormdb.Supplier
		if err := tx.Where("store_id = ? AND id = ?", storeID, supplier).First(&vendor).Error; err != nil {
			return lookupFailure("supplier not found", err)
		}
		subtotal, err := validateInvoiceItems(ctx, tx, storeID, supplier, inputs)
		if err != nil {
			return err
		}
		total := subtotal.Add(taxAmount).Round(2)
		if total.LessThanOrEqual(decimal.Zero) {
			return invalid("supplier invoice total must be positive")
		}
		row = gormdb.SupplierInvoice{StoreID: storeID, SupplierID: supplier, InvoiceNumber: strings.TrimSpace(number), InvoiceDate: *invDate, DueDate: due, Subtotal: subtotal, TaxAmount: taxAmount, TotalAmount: total, Status: InvoiceDraft}
		if row.InvoiceNumber == "" {
			return invalid("invoice number is required")
		}
		if err := tx.Create(&row).Error; err != nil {
			return dbFailure("failed to create supplier invoice", err)
		}
		return insertInvoiceItems(ctx, tx, storeID, row.ID, inputs)
	})
	if err != nil {
		return nil, err
	}
	return s.GetSupplierInvoice(ctx, storeID, row.ID)
}

func validateInvoiceItems(ctx context.Context, tx *gorm.DB, storeID, supplierID uuid.UUID, inputs []InvoiceItemInput) (decimal.Decimal, error) {
	subtotal := decimal.Zero
	seen := map[uuid.UUID]bool{}
	for _, input := range inputs {
		receiptItemID, err := parseID(input.GoodsReceiptItemID, "goods_receipt_item_id")
		if err != nil {
			return decimal.Zero, err
		}
		if input.InvoiceQty <= 0 {
			return decimal.Zero, invalid("invoice_qty must be positive")
		}
		if seen[receiptItemID] {
			return decimal.Zero, invalid("invoice contains a duplicate receipt item")
		}
		seen[receiptItemID] = true
		price, err := money(input.UnitPrice)
		if err != nil || price.IsNegative() {
			return decimal.Zero, invalid("invoice unit price must be non-negative")
		}
		var receiptItem gormdb.GoodsReceiptItem
		err = tx.Table("goods_receipt_items gri").Select("gri.*").Joins("JOIN goods_receipts gr ON gr.id = gri.goods_receipt_id AND gr.store_id = gri.store_id").Joins("JOIN purchase_orders po ON po.id = gr.purchase_order_id AND po.store_id = gr.store_id").Where("gri.store_id = ? AND gri.id = ? AND gr.status = ? AND po.supplier_id = ?", storeID, receiptItemID, ReceiptPosted, supplierID).Scan(&receiptItem).Error
		if err != nil {
			return decimal.Zero, dbFailure("failed to validate received item", err)
		}
		if receiptItem.ID == uuid.Nil {
			return decimal.Zero, failed("invoice item must reference a posted receipt from the same supplier")
		}
		subtotal = subtotal.Add(price.Mul(decimal.NewFromInt(int64(input.InvoiceQty))))
	}
	return subtotal.Round(2), nil
}

func insertInvoiceItems(ctx context.Context, tx *gorm.DB, storeID, invoiceID uuid.UUID, inputs []InvoiceItemInput) error {
	for _, input := range inputs {
		receiptItemID, _ := uuid.Parse(input.GoodsReceiptItemID)
		price, _ := money(input.UnitPrice)
		row := gormdb.SupplierInvoiceItem{StoreID: storeID, SupplierInvoiceID: invoiceID, GoodsReceiptItemID: receiptItemID, InvoiceQty: input.InvoiceQty, UnitPrice: price}
		if err := tx.WithContext(ctx).Create(&row).Error; err != nil {
			return dbFailure("failed to create supplier invoice item", err)
		}
	}
	return nil
}

func (s *Service) UpdateSupplierInvoice(ctx context.Context, storeID, id, userID uuid.UUID, supplierID, number, invoiceDate, dueDate string, tax float64, inputs []InvoiceItemInput) (*gormdb.SupplierInvoice, error) {
	if len(inputs) == 0 {
		return nil, invalid("supplier invoice requires at least one received item")
	}
	supplier, err := parseID(supplierID, "supplier_id")
	if err != nil {
		return nil, err
	}
	invDate, err := date(invoiceDate, false)
	if err != nil {
		return nil, err
	}
	due, err := date(dueDate, true)
	if err != nil {
		return nil, err
	}
	if due != nil && due.Before(*invDate) {
		return nil, invalid("due date cannot be before invoice date")
	}
	taxAmount, err := money(tax)
	if err != nil || taxAmount.IsNegative() {
		return nil, invalid("tax amount must be non-negative")
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row gormdb.SupplierInvoice
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", storeID, id).First(&row).Error; err != nil {
			return lookupFailure("supplier invoice not found", err)
		}
		if row.Status != InvoiceDraft {
			return failed("only a draft supplier invoice can be edited")
		}
		subtotal, err := validateInvoiceItems(ctx, tx, storeID, supplier, inputs)
		if err != nil {
			return err
		}
		total := subtotal.Add(taxAmount).Round(2)
		if total.LessThanOrEqual(decimal.Zero) {
			return invalid("supplier invoice total must be positive")
		}
		if err := tx.Where("store_id = ? AND supplier_invoice_id = ?", storeID, id).Delete(&gormdb.SupplierInvoiceItem{}).Error; err != nil {
			return dbFailure("failed to replace supplier invoice items", err)
		}
		row.SupplierID, row.InvoiceNumber, row.InvoiceDate, row.DueDate, row.Subtotal, row.TaxAmount, row.TotalAmount = supplier, strings.TrimSpace(number), *invDate, due, subtotal, taxAmount, total
		if row.InvoiceNumber == "" {
			return invalid("invoice number is required")
		}
		if err := tx.Save(&row).Error; err != nil {
			return dbFailure("failed to update supplier invoice", err)
		}
		return insertInvoiceItems(ctx, tx, storeID, id, inputs)
	})
	if err != nil {
		return nil, err
	}
	return s.GetSupplierInvoice(ctx, storeID, id)
}

func (s *Service) PostSupplierInvoice(ctx context.Context, storeID, userID, id uuid.UUID) (*gormdb.SupplierInvoice, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var invoice gormdb.SupplierInvoice
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("Items").Where("store_id = ? AND id = ?", storeID, id).First(&invoice).Error; err != nil {
			return lookupFailure("supplier invoice not found", err)
		}
		if invoice.Status == InvoicePosted {
			return nil
		}
		if invoice.Status != InvoiceDraft || len(invoice.Items) == 0 {
			return failed("only a non-empty draft supplier invoice can be posted")
		}
		grni := decimal.Zero
		for _, item := range invoice.Items {
			var receiptItem gormdb.GoodsReceiptItem
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", storeID, item.GoodsReceiptItemID).First(&receiptItem).Error; err != nil {
				return lookupFailure("goods receipt item not found", err)
			}
			var receipt gormdb.GoodsReceipt
			if err := tx.Where("store_id = ? AND id = ? AND status = ?", storeID, receiptItem.GoodsReceiptID, ReceiptPosted).First(&receipt).Error; err != nil {
				return failed("invoice items must reference posted receipts")
			}
			var order gormdb.PurchaseOrder
			if err := tx.Where("store_id = ? AND id = ? AND supplier_id = ?", storeID, receipt.PurchaseOrderID, invoice.SupplierID).First(&order).Error; err != nil {
				return failed("invoice supplier does not match the purchase order supplier")
			}
			var poItem gormdb.PurchaseOrderItem
			if err := tx.Where("store_id = ? AND id = ?", storeID, receiptItem.PurchaseOrderItemID).First(&poItem).Error; err != nil {
				return lookupFailure("purchase order item not found", err)
			}
			var already int64
			if err := tx.Table("supplier_invoice_items sii").Select("COALESCE(SUM(sii.invoice_qty),0)").Joins("JOIN supplier_invoices si ON si.id = sii.supplier_invoice_id AND si.store_id = sii.store_id").Where("sii.store_id = ? AND sii.goods_receipt_item_id = ? AND si.status = ? AND si.id <> ?", storeID, receiptItem.ID, InvoicePosted, invoice.ID).Scan(&already).Error; err != nil {
				return dbFailure("failed to check previously invoiced quantity", err)
			}
			if int64(item.InvoiceQty)+already > int64(receiptItem.AcceptedQty) {
				return failed("invoice quantity exceeds the accepted received quantity")
			}
			grni = grni.Add(poItem.UnitPrice.Mul(decimal.NewFromInt(int64(item.InvoiceQty))))
		}
		if invoice.Subtotal.Add(invoice.TaxAmount).Round(2).Cmp(invoice.TotalAmount) != 0 {
			return failed("invoice total does not match subtotal and tax")
		}
		if !invoice.TotalAmount.IsZero() {
			lines := []accounting.LineInput{}
			if grni.GreaterThan(decimal.Zero) {
				lines = append(lines, accounting.LineInput{AccountCode: accounting.CodeGRNI, Debit: grni.Round(2), Memo: "clear received goods"})
			}
			diff := invoice.Subtotal.Sub(grni).Round(2)
			if diff.IsPositive() {
				lines = append(lines, accounting.LineInput{AccountCode: accounting.CodeInventory, Debit: diff, Memo: "approved invoice price variance"})
			} else if diff.IsNegative() {
				lines = append(lines, accounting.LineInput{AccountCode: accounting.CodeInventory, Credit: diff.Abs(), Memo: "approved invoice price variance"})
			}
			if invoice.TaxAmount.IsPositive() {
				lines = append(lines, accounting.LineInput{AccountCode: accounting.CodeInputVAT, Debit: invoice.TaxAmount, Memo: "supplier input tax"})
			}
			lines = append(lines, accounting.LineInput{AccountCode: accounting.CodePayables, Credit: invoice.TotalAmount, Memo: "supplier invoice payable"})
			invoiceID, createdBy := invoice.ID, userID
			if _, err := s.posting.PostJournal(ctx, tx, accounting.PostParams{StoreID: storeID, Date: invoice.InvoiceDate, EntryType: accounting.EntryTypePurchase, SourceType: "SUPPLIER_INVOICE", SourceID: &invoiceID, IdempotencyKey: "SUPPLIER_INVOICE:" + invoice.ID.String(), Description: "Supplier invoice " + invoice.InvoiceNumber, CreatedBy: &createdBy, Lines: lines}); err != nil {
				return err
			}
		}
		now := time.Now()
		invoice.Status, invoice.PostedBy, invoice.PostedAt = InvoicePosted, &userID, &now
		if err := tx.Save(&invoice).Error; err != nil {
			return dbFailure("failed to post supplier invoice", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetSupplierInvoice(ctx, storeID, id)
}

func (s *Service) GetSupplierInvoice(ctx context.Context, storeID, id uuid.UUID) (*gormdb.SupplierInvoice, error) {
	var row gormdb.SupplierInvoice
	if err := s.db.WithContext(ctx).Preload("Items").Where("store_id = ? AND id = ?", storeID, id).First(&row).Error; err != nil {
		return nil, lookupFailure("supplier invoice not found", err)
	}
	return &row, nil
}

func (s *Service) ListSupplierInvoices(ctx context.Context, storeID uuid.UUID, supplierID, status, start, end string, pageNum, perPage int32) ([]gormdb.SupplierInvoice, int64, int32, int32, error) {
	pageNum, perPage, offset := page(pageNum, perPage)
	q := s.db.WithContext(ctx).Model(&gormdb.SupplierInvoice{}).Where("store_id = ?", storeID)
	if supplierID != "" {
		id, err := parseID(supplierID, "supplier_id")
		if err != nil {
			return nil, 0, pageNum, perPage, err
		}
		q = q.Where("supplier_id = ?", id)
	}
	if status != "" {
		q = q.Where("status = ?", strings.ToUpper(status))
	}
	if start != "" {
		d, err := date(start, false)
		if err != nil {
			return nil, 0, pageNum, perPage, err
		}
		q = q.Where("invoice_date >= ?", *d)
	}
	if end != "" {
		d, err := date(end, false)
		if err != nil {
			return nil, 0, pageNum, perPage, err
		}
		q = q.Where("invoice_date <= ?", *d)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to list supplier invoices", err)
	}
	var rows []gormdb.SupplierInvoice
	if err := q.Preload("Items").Order("invoice_date DESC, id").Offset(offset).Limit(int(perPage)).Find(&rows).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to list supplier invoices", err)
	}
	return rows, total, pageNum, perPage, nil
}

func (s *Service) CreateSupplierPayment(ctx context.Context, storeID, userID, supplierID uuid.UUID, method string, amount float64, reference, paidAt, note string) (*gormdb.SupplierPayment, error) {
	value, err := money(amount)
	if err != nil || !value.IsPositive() {
		return nil, invalid("payment amount must be positive")
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	if method != PaymentCash && method != PaymentBank && method != PaymentCard && method != PaymentEWallet && method != PaymentOther {
		return nil, invalid("unsupported supplier payment method")
	}
	when := time.Now()
	if paidAt != "" {
		parsed, err := time.Parse(time.RFC3339, paidAt)
		if err != nil {
			parsed, err = time.Parse("2006-01-02", paidAt)
		}
		if err != nil {
			return nil, invalid("paid_at must be RFC3339 or YYYY-MM-DD")
		}
		when = parsed
	}
	var row gormdb.SupplierPayment
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var supplier gormdb.Supplier
		if err := tx.Where("store_id = ? AND id = ?", storeID, supplierID).First(&supplier).Error; err != nil {
			return lookupFailure("supplier not found", err)
		}
		row = gormdb.SupplierPayment{StoreID: storeID, SupplierID: supplierID, PaymentMethod: method, Amount: value, Reference: strings.TrimSpace(reference), PaidAt: when, CreatedBy: userID, Note: strings.TrimSpace(note)}
		if err := tx.Create(&row).Error; err != nil {
			return dbFailure("failed to create supplier payment", err)
		}
		account, err := accounting.ResolvePaymentAccountCode(ctx, tx, storeID, method)
		if err != nil {
			return err
		}
		paymentID, createdBy := row.ID, userID
		_, err = s.posting.PostJournal(ctx, tx, accounting.PostParams{StoreID: storeID, Date: when, EntryType: accounting.EntryTypePayment, SourceType: "SUPPLIER_PAYMENT", SourceID: &paymentID, IdempotencyKey: "SUPPLIER_PAYMENT:" + row.ID.String(), Description: "Supplier payment", CreatedBy: &createdBy, Lines: []accounting.LineInput{{AccountCode: accounting.CodeSupplierAdvances, Debit: value, Memo: "supplier advance"}, {AccountCode: account, Credit: value, Memo: "supplier payment"}}})
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.GetSupplierPayment(ctx, storeID, row.ID)
}

func (s *Service) AllocateSupplierPayment(ctx context.Context, storeID, paymentID uuid.UUID, inputs []AllocationInput) (*gormdb.SupplierPayment, error) {
	if len(inputs) == 0 {
		return nil, invalid("at least one payment allocation is required")
	}
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var payment gormdb.SupplierPayment
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", storeID, paymentID).First(&payment).Error; err != nil {
			return lookupFailure("supplier payment not found", err)
		}
		type requested struct {
			id     uuid.UUID
			amount decimal.Decimal
		}
		rows := make([]requested, 0, len(inputs))
		seen := map[uuid.UUID]bool{}
		for _, input := range inputs {
			id, err := parseID(input.SupplierInvoiceID, "supplier_invoice_id")
			if err != nil {
				return err
			}
			value, err := money(input.Amount)
			if err != nil || !value.IsPositive() {
				return invalid("allocation amount must be positive")
			}
			if seen[id] {
				return invalid("duplicate invoice allocation")
			}
			seen[id] = true
			rows = append(rows, requested{id, value})
		}
		var existing []gormdb.SupplierPaymentAllocation
		if err := tx.Where("store_id = ? AND supplier_payment_id = ?", storeID, payment.ID).Find(&existing).Error; err != nil {
			return dbFailure("failed to load payment allocations", err)
		}
		remainingPayment := payment.Amount
		alreadyAllocated := map[uuid.UUID]bool{}
		for _, allocation := range existing {
			remainingPayment = remainingPayment.Sub(allocation.Amount)
			alreadyAllocated[allocation.SupplierInvoiceID] = true
		}
		for _, input := range rows {
			if alreadyAllocated[input.id] {
				return failed("payment is already allocated to this invoice")
			}
			var invoice gormdb.SupplierInvoice
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", storeID, input.id).First(&invoice).Error; err != nil {
				return lookupFailure("supplier invoice not found", err)
			}
			if invoice.Status != InvoicePosted || invoice.SupplierID != payment.SupplierID {
				return failed("payment and invoice must belong to the same supplier and posted invoice")
			}
			var sum decimal.Decimal
			if err := tx.Model(&gormdb.SupplierPaymentAllocation{}).Select("COALESCE(SUM(amount),0)").Where("store_id = ? AND supplier_invoice_id = ?", storeID, invoice.ID).Scan(&sum).Error; err != nil {
				return dbFailure("failed to calculate invoice balance", err)
			}
			if input.amount.GreaterThan(invoice.TotalAmount.Sub(sum)) {
				return failed("allocation exceeds the invoice balance")
			}
			if input.amount.GreaterThan(remainingPayment) {
				return failed("allocation exceeds the unallocated payment amount")
			}
			remainingPayment = remainingPayment.Sub(input.amount)
			allocation := gormdb.SupplierPaymentAllocation{StoreID: storeID, SupplierPaymentID: payment.ID, SupplierInvoiceID: invoice.ID, Amount: input.amount}
			if err := tx.Create(&allocation).Error; err != nil {
				return dbFailure("failed to create payment allocation", err)
			}
			alreadyAllocated[input.id] = true
			allocationID, createdBy := allocation.ID, payment.CreatedBy
			if _, err := s.posting.PostJournal(ctx, tx, accounting.PostParams{StoreID: storeID, Date: allocation.CreatedAt, EntryType: accounting.EntryTypePayment, SourceType: "SUPPLIER_ALLOCATION", SourceID: &allocationID, IdempotencyKey: "SUPPLIER_ALLOCATION:" + allocation.ID.String(), Description: "Allocate supplier payment to invoice " + invoice.InvoiceNumber, CreatedBy: &createdBy, Lines: []accounting.LineInput{{AccountCode: accounting.CodePayables, Debit: input.amount, Memo: "settle supplier payable"}, {AccountCode: accounting.CodeSupplierAdvances, Credit: input.amount, Memo: "apply supplier advance"}}}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetSupplierPayment(ctx, storeID, paymentID)
}

func (s *Service) GetSupplierPayment(ctx context.Context, storeID, id uuid.UUID) (*gormdb.SupplierPayment, error) {
	var row gormdb.SupplierPayment
	if err := s.db.WithContext(ctx).Preload("Allocations").Where("store_id = ? AND id = ?", storeID, id).First(&row).Error; err != nil {
		return nil, lookupFailure("supplier payment not found", err)
	}
	return &row, nil
}
func (s *Service) ListSupplierPayments(ctx context.Context, storeID uuid.UUID, supplierID, start, end string, pageNum, perPage int32) ([]gormdb.SupplierPayment, int64, int32, int32, error) {
	pageNum, perPage, offset := page(pageNum, perPage)
	q := s.db.WithContext(ctx).Model(&gormdb.SupplierPayment{}).Where("store_id = ?", storeID)
	if supplierID != "" {
		id, err := parseID(supplierID, "supplier_id")
		if err != nil {
			return nil, 0, pageNum, perPage, err
		}
		q = q.Where("supplier_id = ?", id)
	}
	if start != "" {
		d, err := date(start, false)
		if err != nil {
			return nil, 0, pageNum, perPage, err
		}
		q = q.Where("paid_at >= ?", *d)
	}
	if end != "" {
		d, err := date(end, false)
		if err != nil {
			return nil, 0, pageNum, perPage, err
		}
		q = q.Where("paid_at < ?", d.AddDate(0, 0, 1))
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to list supplier payments", err)
	}
	var rows []gormdb.SupplierPayment
	if err := q.Preload("Allocations").Order("paid_at DESC, id").Offset(offset).Limit(int(perPage)).Find(&rows).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to list supplier payments", err)
	}
	return rows, total, pageNum, perPage, nil
}

type Balance struct {
	SupplierID                                     uuid.UUID
	SupplierName                                   string
	Invoiced, Paid, Outstanding, UnallocatedCredit float64
}
type DueInvoice struct {
	Invoice      gormdb.SupplierInvoice `gorm:"embedded"`
	SupplierName string
	Paid         decimal.Decimal
}
type SupplierPurchase struct {
	SupplierID                                                  uuid.UUID
	SupplierName                                                string
	OrderedUnits, ReceivedUnits, DamagedUnits, OutstandingUnits int64
	OrderedAmount                                               float64
}
type Summary struct {
	OrderedAmount                                               float64
	OrderedUnits, ReceivedUnits, DamagedUnits, OutstandingUnits int64
	InvoicedAmount, PaidAmount                                  float64
}

func applyDateRange(q *gorm.DB, col, start, end string) (*gorm.DB, error) {
	if start != "" {
		d, err := date(start, false)
		if err != nil {
			return nil, err
		}
		q = q.Where(col+" >= ?", *d)
	}
	if end != "" {
		d, err := date(end, false)
		if err != nil {
			return nil, err
		}
		q = q.Where(col+" < ?", d.AddDate(0, 0, 1))
	}
	return q, nil
}

func (s *Service) SupplierBalances(ctx context.Context, storeID uuid.UUID, supplierFilter, start, end string, pageNum, perPage int32) ([]Balance, int64, int32, int32, error) {
	pageNum, perPage, offset := page(pageNum, perPage)
	q := s.db.WithContext(ctx).Model(&gormdb.Supplier{}).Where("store_id = ?", storeID)
	if supplierFilter != "" {
		id, err := parseID(supplierFilter, "supplier_id")
		if err != nil {
			return nil, 0, pageNum, perPage, err
		}
		q = q.Where("id = ?", id)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to count suppliers", err)
	}
	var suppliers []gormdb.Supplier
	if err := q.Order("name").Offset(offset).Limit(int(perPage)).Find(&suppliers).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to list supplier balances", err)
	}
	balances := make([]Balance, 0, len(suppliers))
	for _, supplier := range suppliers {
		invQ := s.db.WithContext(ctx).Model(&gormdb.SupplierInvoice{}).Where("store_id = ? AND supplier_id = ? AND status = ?", storeID, supplier.ID, InvoicePosted)
		invQ, err := applyDateRange(invQ, "invoice_date", start, end)
		if err != nil {
			return nil, 0, pageNum, perPage, err
		}
		var invoiced decimal.Decimal
		if err := invQ.Select("COALESCE(SUM(total_amount),0)").Scan(&invoiced).Error; err != nil {
			return nil, 0, pageNum, perPage, dbFailure("failed to total supplier invoices", err)
		}
		allocationQ := s.db.WithContext(ctx).Model(&gormdb.SupplierPaymentAllocation{}).Joins("JOIN supplier_invoices si ON si.id = supplier_payment_allocations.supplier_invoice_id AND si.store_id = supplier_payment_allocations.store_id").Where("supplier_payment_allocations.store_id = ? AND si.supplier_id = ? AND si.status = ?", storeID, supplier.ID, InvoicePosted)
		allocationQ, err = applyDateRange(allocationQ, "si.invoice_date", start, end)
		if err != nil {
			return nil, 0, pageNum, perPage, err
		}
		var paid decimal.Decimal
		if err := allocationQ.Select("COALESCE(SUM(supplier_payment_allocations.amount),0)").Scan(&paid).Error; err != nil {
			return nil, 0, pageNum, perPage, dbFailure("failed to total supplier allocations", err)
		}
		paymentQ := s.db.WithContext(ctx).Model(&gormdb.SupplierPayment{}).Where("store_id = ? AND supplier_id = ?", storeID, supplier.ID)
		paymentQ, err = applyDateRange(paymentQ, "paid_at", start, end)
		if err != nil {
			return nil, 0, pageNum, perPage, err
		}
		var paymentTotal decimal.Decimal
		if err := paymentQ.Select("COALESCE(SUM(amount),0)").Scan(&paymentTotal).Error; err != nil {
			return nil, 0, pageNum, perPage, dbFailure("failed to total supplier payments", err)
		}
		paymentAllocationQ := s.db.WithContext(ctx).Model(&gormdb.SupplierPaymentAllocation{}).Joins("JOIN supplier_payments sp ON sp.id = supplier_payment_allocations.supplier_payment_id AND sp.store_id = supplier_payment_allocations.store_id").Where("supplier_payment_allocations.store_id = ? AND sp.supplier_id = ?", storeID, supplier.ID)
		paymentAllocationQ, err = applyDateRange(paymentAllocationQ, "sp.paid_at", start, end)
		if err != nil {
			return nil, 0, pageNum, perPage, err
		}
		var allocated decimal.Decimal
		if err := paymentAllocationQ.Select("COALESCE(SUM(supplier_payment_allocations.amount),0)").Scan(&allocated).Error; err != nil {
			return nil, 0, pageNum, perPage, dbFailure("failed to total payment allocations", err)
		}
		balances = append(balances, Balance{SupplierID: supplier.ID, SupplierName: supplier.Name, Invoiced: invoiced.InexactFloat64(), Paid: paid.InexactFloat64(), Outstanding: invoiced.Sub(paid).InexactFloat64(), UnallocatedCredit: paymentTotal.Sub(allocated).InexactFloat64()})
	}
	return balances, total, pageNum, perPage, nil
}

func (s *Service) ReconcilePayables(ctx context.Context, storeID uuid.UUID) (float64, float64, float64, error) {
	var invoiced, allocated, gl decimal.Decimal
	if err := s.db.WithContext(ctx).Model(&gormdb.SupplierInvoice{}).Select("COALESCE(SUM(total_amount),0)").Where("store_id = ? AND status = ?", storeID, InvoicePosted).Scan(&invoiced).Error; err != nil {
		return 0, 0, 0, dbFailure("failed to total posted supplier invoices", err)
	}
	if err := s.db.WithContext(ctx).Model(&gormdb.SupplierPaymentAllocation{}).
		Joins("JOIN supplier_invoices ON supplier_invoices.id = supplier_payment_allocations.supplier_invoice_id AND supplier_invoices.store_id = supplier_payment_allocations.store_id").
		Select("COALESCE(SUM(supplier_payment_allocations.amount),0)").
		Where("supplier_payment_allocations.store_id = ? AND supplier_invoices.status = ?", storeID, InvoicePosted).Scan(&allocated).Error; err != nil {
		return 0, 0, 0, dbFailure("failed to total supplier payment allocations", err)
	}
	if err := s.db.WithContext(ctx).Table("journal_lines").
		Select("COALESCE(SUM(journal_lines.credit - journal_lines.debit),0)").
		Joins("JOIN journal_entries ON journal_entries.id = journal_lines.entry_id AND journal_entries.store_id = journal_lines.store_id").
		Joins("JOIN chart_of_accounts ON chart_of_accounts.id = journal_lines.account_id AND chart_of_accounts.store_id = journal_lines.store_id").
		Where("journal_lines.store_id = ? AND journal_entries.status = ? AND chart_of_accounts.code = ?", storeID, accounting.JournalStatusPosted, accounting.CodePayables).Scan(&gl).Error; err != nil {
		return 0, 0, 0, dbFailure("failed to total accounts payable ledger", err)
	}
	subledger := invoiced.Sub(allocated)
	return subledger.InexactFloat64(), gl.InexactFloat64(), subledger.Sub(gl).InexactFloat64(), nil
}

func (s *Service) PurchasingSummary(ctx context.Context, storeID uuid.UUID, supplierFilter, start, end string) (*Summary, error) {
	var items []gormdb.PurchaseOrderItem
	q := s.db.WithContext(ctx).Model(&gormdb.PurchaseOrderItem{}).Joins("JOIN purchase_orders po ON po.id = purchase_order_items.purchase_order_id AND po.store_id = purchase_order_items.store_id").Where("purchase_order_items.store_id = ? AND po.status <> ?", storeID, "CANCELLED")
	var supplierID uuid.UUID
	if supplierFilter != "" {
		id, err := parseID(supplierFilter, "supplier_id")
		if err != nil {
			return nil, err
		}
		supplierID = id
		q = q.Where("po.supplier_id = ?", supplierID)
	}
	q, err := applyDateRange(q, "po.ordered_at", start, end)
	if err != nil {
		return nil, err
	}
	if err := q.Find(&items).Error; err != nil {
		return nil, dbFailure("failed to build purchasing summary", err)
	}
	result := &Summary{}
	for _, item := range items {
		result.OrderedUnits += int64(item.OrderQty)
		result.OrderedAmount += item.UnitPrice.Mul(decimal.NewFromInt(int64(item.OrderQty))).InexactFloat64()
		var receipts []gormdb.GoodsReceiptItem
		if err := s.db.WithContext(ctx).Model(&gormdb.GoodsReceiptItem{}).Joins("JOIN goods_receipts gr ON gr.id = goods_receipt_items.goods_receipt_id AND gr.store_id = goods_receipt_items.store_id").Where("goods_receipt_items.store_id = ? AND goods_receipts.purchase_order_id = ? AND goods_receipt_items.purchase_order_item_id = ? AND gr.status = ?", storeID, item.PurchaseOrderID, item.ID, ReceiptPosted).Find(&receipts).Error; err != nil {
			return nil, dbFailure("failed to total received goods", err)
		}
		var received int64
		for _, receipt := range receipts {
			result.ReceivedUnits += int64(receipt.AcceptedQty)
			result.DamagedUnits += int64(receipt.DamagedQty)
			received += int64(receipt.ReceivedQty)
		}
		result.OutstandingUnits += max(int64(item.OrderQty)-received, 0)
	}
	var invoices []gormdb.SupplierInvoice
	invoiceQ := s.db.WithContext(ctx).Where("store_id = ? AND status = ?", storeID, InvoicePosted)
	if supplierID != uuid.Nil {
		invoiceQ = invoiceQ.Where("supplier_id = ?", supplierID)
	}
	invoiceQ, err = applyDateRange(invoiceQ, "invoice_date", start, end)
	if err != nil {
		return nil, err
	}
	if err := invoiceQ.Find(&invoices).Error; err != nil {
		return nil, dbFailure("failed to total posted invoices", err)
	}
	for _, invoice := range invoices {
		result.InvoicedAmount += invoice.TotalAmount.InexactFloat64()
	}
	var paid decimal.Decimal
	paymentQ := s.db.WithContext(ctx).Model(&gormdb.SupplierPaymentAllocation{}).
		Joins("JOIN supplier_payments ON supplier_payments.id = supplier_payment_allocations.supplier_payment_id AND supplier_payments.store_id = supplier_payment_allocations.store_id").
		Joins("JOIN supplier_invoices ON supplier_invoices.id = supplier_payment_allocations.supplier_invoice_id AND supplier_invoices.store_id = supplier_payment_allocations.store_id").
		Where("supplier_payment_allocations.store_id = ? AND supplier_invoices.status = ?", storeID, InvoicePosted)
	if supplierID != uuid.Nil {
		paymentQ = paymentQ.Where("supplier_payments.supplier_id = ?", supplierID)
	}
	paymentQ, err = applyDateRange(paymentQ, "supplier_payments.paid_at", start, end)
	if err != nil {
		return nil, err
	}
	if err := paymentQ.Select("COALESCE(SUM(supplier_payment_allocations.amount), 0)").Scan(&paid).Error; err != nil {
		return nil, dbFailure("failed to total supplier payments", err)
	}
	result.PaidAmount = paid.InexactFloat64()
	return result, nil
}

func (s *Service) DueInvoices(ctx context.Context, storeID uuid.UUID, start, end string, pageNum, perPage int32) ([]DueInvoice, int64, int32, int32, error) {
	pageNum, perPage, offset := page(pageNum, perPage)
	q := s.db.WithContext(ctx).Model(&gormdb.SupplierInvoice{}).
		Select("supplier_invoices.*, suppliers.name AS supplier_name, COALESCE(payment_totals.paid, 0) AS paid").
		Joins("JOIN suppliers ON suppliers.id = supplier_invoices.supplier_id AND suppliers.store_id = supplier_invoices.store_id").
		Joins("LEFT JOIN (SELECT store_id, supplier_invoice_id, SUM(amount) AS paid FROM supplier_payment_allocations GROUP BY store_id, supplier_invoice_id) AS payment_totals ON payment_totals.store_id = supplier_invoices.store_id AND payment_totals.supplier_invoice_id = supplier_invoices.id").
		Where("supplier_invoices.store_id = ? AND supplier_invoices.status = ? AND supplier_invoices.due_date IS NOT NULL AND supplier_invoices.total_amount > COALESCE(payment_totals.paid, 0)", storeID, InvoicePosted)
	q, err := applyDateRange(q, "supplier_invoices.due_date", start, end)
	if err != nil {
		return nil, 0, pageNum, perPage, err
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to count due invoices", err)
	}
	var result []DueInvoice
	if err := q.Order("supplier_invoices.due_date, supplier_invoices.id").Offset(offset).Limit(int(perPage)).Scan(&result).Error; err != nil {
		return nil, 0, pageNum, perPage, dbFailure("failed to list due invoices", err)
	}
	return result, total, pageNum, perPage, nil
}

func (s *Service) SupplierPurchaseReport(ctx context.Context, storeID uuid.UUID, supplierFilter, start, end string, pageNum, perPage int32) ([]SupplierPurchase, int64, int32, int32, error) {
	balances, total, pageNum, perPage, err := s.SupplierBalances(ctx, storeID, supplierFilter, start, end, pageNum, perPage)
	if err != nil {
		return nil, 0, pageNum, perPage, err
	}
	rows := make([]SupplierPurchase, 0, len(balances))
	for _, balance := range balances {
		var orders []gormdb.PurchaseOrder
		q := s.db.WithContext(ctx).Where("store_id = ? AND supplier_id = ? AND status <> ?", storeID, balance.SupplierID, "CANCELLED")
		q, err = applyDateRange(q, "ordered_at", start, end)
		if err != nil {
			return nil, 0, pageNum, perPage, err
		}
		if err := q.Find(&orders).Error; err != nil {
			return nil, 0, pageNum, perPage, dbFailure("failed to load supplier orders", err)
		}
		item := SupplierPurchase{SupplierID: balance.SupplierID, SupplierName: balance.SupplierName}
		for _, order := range orders {
			var poItems []gormdb.PurchaseOrderItem
			if err := s.db.WithContext(ctx).Where("store_id = ? AND purchase_order_id = ?", storeID, order.ID).Find(&poItems).Error; err != nil {
				return nil, 0, pageNum, perPage, dbFailure("failed to load supplier order items", err)
			}
			for _, poItem := range poItems {
				item.OrderedUnits += int64(poItem.OrderQty)
				item.OrderedAmount += poItem.UnitPrice.Mul(decimal.NewFromInt(int64(poItem.OrderQty))).InexactFloat64()
				var receipts []gormdb.GoodsReceiptItem
				if err := s.db.WithContext(ctx).Model(&gormdb.GoodsReceiptItem{}).Joins("JOIN goods_receipts gr ON gr.id = goods_receipt_items.goods_receipt_id AND gr.store_id = goods_receipt_items.store_id").Where("goods_receipt_items.store_id = ? AND goods_receipt_items.purchase_order_item_id = ? AND gr.status = ?", storeID, poItem.ID, ReceiptPosted).Find(&receipts).Error; err != nil {
					return nil, 0, pageNum, perPage, dbFailure("failed to load receipt totals", err)
				}
				var received int64
				for _, receipt := range receipts {
					item.ReceivedUnits += int64(receipt.AcceptedQty)
					item.DamagedUnits += int64(receipt.DamagedQty)
					received += int64(receipt.ReceivedQty)
				}
				item.OutstandingUnits += max(int64(poItem.OrderQty)-received, 0)
			}
		}
		rows = append(rows, item)
	}
	return rows, total, pageNum, perPage, nil
}

func (s *Service) InvoicePaidAmount(ctx context.Context, storeID, invoiceID uuid.UUID) (decimal.Decimal, error) {
	var paid decimal.Decimal
	if err := s.db.WithContext(ctx).Model(&gormdb.SupplierPaymentAllocation{}).Select("COALESCE(SUM(amount),0)").Where("store_id = ? AND supplier_invoice_id = ?", storeID, invoiceID).Scan(&paid).Error; err != nil {
		return decimal.Zero, apperror.Wrap(apperror.ErrInternal, "failed to load invoice allocations", err)
	}
	return paid, nil
}
