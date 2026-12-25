package integration

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"apiPos/internal/accounting"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/purchasing"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPurchasingFlowAndTenantIsolation(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if strings.TrimSpace(dsn) == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping database-backed purchasing test")
	}
	db := newTestDB(t, dsn)
	role := gormdb.Role{ID: uuid.New(), Name: "admin"}
	require.NoError(t, db.Create(&role).Error)
	a := seedTenant(t, db, role, "purchase-a", 100)
	b := seedTenant(t, db, role, "purchase-b", 100)
	approver := gormdb.User{ID: uuid.New(), Username: "approver-a", Email: "approver-a@example.com", PasswordHash: "x", FullName: "Approver A", RoleID: role.ID, StoreID: a.store.ID, IsActive: true}
	require.NoError(t, db.Create(&approver).Error)

	ctx := context.Background()
	posting := accounting.NewPostingService(db)
	require.NoError(t, accounting.EnsureCOAForStore(ctx, db, a.store.ID))
	service := purchasing.NewService(db, posting)
	supplierA, err := service.CreateSupplier(ctx, a.store.ID, purchasing.SupplierInput{Code: "SUP-A", Name: "Supplier A", IsActive: true})
	require.NoError(t, err)
	supplierB, err := service.CreateSupplier(ctx, b.store.ID, purchasing.SupplierInput{Code: "SUP-B", Name: "Supplier B", IsActive: true})
	require.NoError(t, err)

	skuA := gormdb.ProductSKU{ID: uuid.New(), StoreID: a.store.ID, ProductID: a.product.ID, SKU: "SKU-PURCHASE-A", Unit: "pcs", Stock: 12, CostPrice: 8, IsActive: true}
	skuB := gormdb.ProductSKU{ID: uuid.New(), StoreID: b.store.ID, ProductID: b.product.ID, SKU: "SKU-PURCHASE-B", Unit: "pcs", Stock: 0, IsActive: true}
	require.NoError(t, db.Create(&skuA).Error)
	require.NoError(t, db.Create(&skuB).Error)
	require.NoError(t, db.Model(&gormdb.Product{}).Where("store_id = ? AND id = ?", a.store.ID, a.product.ID).Update("stock", 12).Error)
	_, err = service.UpsertSupplierPrice(ctx, a.store.ID, supplierA.ID, skuA.ID, "A-CASE", "case", 12, 120)
	require.NoError(t, err)
	_, err = service.GetSupplier(ctx, a.store.ID, supplierB.ID)
	require.Error(t, err, "a store cannot read another store's supplier")
	_, err = service.CreatePurchaseRequest(ctx, a.store.ID, a.user.ID, "", "cross tenant", []purchasing.RequestItemInput{{ProductSKUID: skuB.ID.String(), RequestedStockQty: 1}})
	require.Error(t, err, "a purchase request cannot refer to another store's SKU")

	request, err := service.CreatePurchaseRequest(ctx, a.store.ID, a.user.ID, supplierA.ID.String(), "restock", []purchasing.RequestItemInput{{ProductSKUID: skuA.ID.String(), RequestedStockQty: 48}})
	require.NoError(t, err)
	request, err = service.TransitionPurchaseRequest(ctx, a.store.ID, a.user.ID, request.ID, "submit", "")
	require.NoError(t, err)
	request, err = service.TransitionPurchaseRequest(ctx, a.store.ID, approver.ID, request.ID, "approve", "")
	require.NoError(t, err)
	assert.Equal(t, purchasing.RequestApproved, request.Status)

	order, err := service.CreatePurchaseOrder(ctx, a.store.ID, a.user.ID, request.ID, "", "", "approved stock order")
	require.NoError(t, err)
	require.Len(t, order.Items, 1)
	assert.EqualValues(t, 4, order.Items[0].OrderQty, "48 stock units at 12 per case rounds to four cases")
	_, err = service.UpsertSupplierPrice(ctx, a.store.ID, supplierA.ID, skuA.ID, "A-CASE", "case", 12, 999)
	require.NoError(t, err)
	order, err = service.GetPurchaseOrder(ctx, a.store.ID, order.ID)
	require.NoError(t, err)
	assert.True(t, order.Items[0].UnitPrice.Equal(decimal.NewFromInt(120)), "PO price must be a historical snapshot")

	first, err := service.CreateGoodsReceipt(ctx, a.store.ID, a.user.ID, order.ID, "GR-A-1", "partial delivery", []purchasing.ReceiptItemInput{{PurchaseOrderItemID: order.Items[0].ID.String(), ReceivedQty: 2, AcceptedQty: 1, DamagedQty: 1}})
	require.NoError(t, err)
	first, err = service.PostGoodsReceipt(ctx, a.store.ID, first.ID)
	require.NoError(t, err)
	assert.Equal(t, purchasing.ReceiptPosted, first.Status)

	// Force an inventory ledger write failure after the SKU update. Stock and
	// receipt state must both roll back, then the same draft can be posted.
	second, err := service.CreateGoodsReceipt(ctx, a.store.ID, a.user.ID, order.ID, "GR-A-2", "final delivery", []purchasing.ReceiptItemInput{{PurchaseOrderItemID: order.Items[0].ID.String(), ReceivedQty: 2, AcceptedQty: 2}})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`CREATE FUNCTION reject_purchasing_inventory() RETURNS trigger AS $$ BEGIN RAISE EXCEPTION 'forced inventory ledger failure'; END; $$ LANGUAGE plpgsql`).Error)
	require.NoError(t, db.Exec(`CREATE TRIGGER reject_purchasing_inventory BEFORE INSERT ON inventory_transactions FOR EACH ROW EXECUTE FUNCTION reject_purchasing_inventory()`).Error)
	_, err = service.PostGoodsReceipt(ctx, a.store.ID, second.ID)
	require.Error(t, err)
	var currentSKU gormdb.ProductSKU
	require.NoError(t, db.Where("store_id = ? AND id = ?", a.store.ID, skuA.ID).First(&currentSKU).Error)
	assert.EqualValues(t, 24, currentSKU.Stock, "failed receipt must roll back the stock update")
	var currentReceipt gormdb.GoodsReceipt
	require.NoError(t, db.Where("store_id = ? AND id = ?", a.store.ID, second.ID).First(&currentReceipt).Error)
	assert.Equal(t, purchasing.ReceiptDraft, currentReceipt.Status)
	require.NoError(t, db.Exec(`DROP TRIGGER reject_purchasing_inventory ON inventory_transactions`).Error)
	require.NoError(t, db.Exec(`DROP FUNCTION reject_purchasing_inventory()`).Error)
	_, err = service.PostGoodsReceipt(ctx, a.store.ID, second.ID)
	require.NoError(t, err)
	require.NoError(t, db.Where("store_id = ? AND id = ?", a.store.ID, skuA.ID).First(&currentSKU).Error)
	assert.EqualValues(t, 48, currentSKU.Stock, "accepted purchase units must be converted into SKU stock units")
	assert.InDelta(t, 9.5, currentSKU.CostPrice, 0.000001, "receipt posting must update weighted average unit cost")
	require.NoError(t, db.Where("store_id = ? AND id = ?", a.store.ID, a.product.ID).First(&a.product).Error)
	assert.EqualValues(t, 48, a.product.Stock, "parent product total must track SKU stock")

	invoiceDate := time.Now().Format("2006-01-02")
	dueDate := time.Now().AddDate(0, 0, 30).Format("2006-01-02")
	invoice, err := service.CreateSupplierInvoice(ctx, a.store.ID, a.user.ID, supplierA.ID.String(), "INV-SUP-A-1", invoiceDate, dueDate, 13, []purchasing.InvoiceItemInput{{GoodsReceiptItemID: first.Items[0].ID.String(), InvoiceQty: 1, UnitPrice: 130}})
	require.NoError(t, err)
	invoice, err = service.PostSupplierInvoice(ctx, a.store.ID, a.user.ID, invoice.ID)
	require.NoError(t, err)
	assert.EqualValues(t, 143, invoice.TotalAmount.InexactFloat64())
	_, err = service.PostSupplierInvoice(ctx, a.store.ID, a.user.ID, invoice.ID)
	require.NoError(t, err, "invoice post is idempotent")

	payment, err := service.CreateSupplierPayment(ctx, a.store.ID, a.user.ID, supplierA.ID, purchasing.PaymentBank, 143, "BANK-1", "", "invoice payment")
	require.NoError(t, err)
	payment, err = service.AllocateSupplierPayment(ctx, a.store.ID, payment.ID, []purchasing.AllocationInput{{SupplierInvoiceID: invoice.ID.String(), Amount: 143}})
	require.NoError(t, err)
	assert.Zero(t, payment.Amount.Sub(payment.Allocations[0].Amount).InexactFloat64())
	balances, _, _, _, err := service.SupplierBalances(ctx, a.store.ID, "", "", "", 1, 20)
	require.NoError(t, err)
	require.Len(t, balances, 1)
	assert.InDelta(t, 143, balances[0].Invoiced, 0.001)
	assert.InDelta(t, 143, balances[0].Paid, 0.001)
	assert.InDelta(t, 0, balances[0].Outstanding, 0.001)
	assert.InDelta(t, 0, balances[0].UnallocatedCredit, 0.001)
	subledger, ledger, difference, err := service.ReconcilePayables(ctx, a.store.ID)
	require.NoError(t, err)
	assert.InDelta(t, 0, subledger, 0.001)
	assert.InDelta(t, 0, ledger, 0.001)
	assert.InDelta(t, 0, difference, 0.001)

	var receiptJournals, invoiceJournals, paymentJournals int64
	require.NoError(t, db.Model(&gormdb.JournalEntry{}).Where("store_id = ? AND source_type = ?", a.store.ID, "PURCHASE_RECEIPT").Count(&receiptJournals).Error)
	require.NoError(t, db.Model(&gormdb.JournalEntry{}).Where("store_id = ? AND source_type = ?", a.store.ID, "SUPPLIER_INVOICE").Count(&invoiceJournals).Error)
	require.NoError(t, db.Model(&gormdb.JournalEntry{}).Where("store_id = ? AND source_type = ?", a.store.ID, "SUPPLIER_PAYMENT").Count(&paymentJournals).Error)
	assert.EqualValues(t, 2, receiptJournals)
	assert.EqualValues(t, 1, invoiceJournals)
	assert.EqualValues(t, 1, paymentJournals)
}

func TestPurchasingSummaryCountsOnlyPaymentsAllocatedToPostedInvoices(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if strings.TrimSpace(dsn) == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping database-backed purchasing summary test")
	}
	db := newTestDB(t, dsn)
	role := gormdb.Role{ID: uuid.New(), Name: "admin"}
	require.NoError(t, db.Create(&role).Error)
	tenant := seedTenant(t, db, role, "unallocated-payment", 100)
	supplier := gormdb.Supplier{ID: uuid.New(), StoreID: tenant.store.ID, Code: "SUP-UNALLOCATED", Name: "Supplier", IsActive: true}
	require.NoError(t, db.Create(&supplier).Error)
	require.NoError(t, db.Create(&gormdb.SupplierPayment{
		ID: uuid.New(), StoreID: tenant.store.ID, SupplierID: supplier.ID, PaymentMethod: "BANK_TRANSFER",
		Amount: decimal.NewFromInt(100000), PaidAt: time.Now(), CreatedBy: tenant.user.ID,
	}).Error)

	summary, err := purchasing.NewService(db, accounting.NewPostingService(db)).PurchasingSummary(context.Background(), tenant.store.ID, supplier.ID.String(), "", "")
	require.NoError(t, err)
	assert.Zero(t, summary.InvoicedAmount)
	assert.Zero(t, summary.PaidAmount, "unallocated supplier cash must not be reported as paid invoices")
}
