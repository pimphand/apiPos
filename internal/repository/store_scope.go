package repository

import (
	"context"

	"gorm.io/gorm"

	"apiPos/internal/auth"
)

// tenantTables is the set of tenant-scoped tables that MUST be isolated by
// store_id. System roles have a NULL store_id and remain visible to every
// store; custom roles have a store_id and are visible only to that store.
// role_permissions remains global but is always accessed through the role ID.
var tenantTables = map[string]bool{
	"roles":                           true,
	"users":                           true,
	"categories":                      true,
	"products":                        true,
	"product_skus":                    true,
	"customers":                       true,
	"sales":                           true,
	"sale_items":                      true,
	"payments":                        true,
	"payment_gateway_accounts":        true,
	"store_payment_methods":           true,
	"payment_attempts":                true,
	"inventory_transactions":          true,
	"inventory_stocktakes":            true,
	"inventory_stocktake_items":       true,
	"cashier_shifts":                  true,
	"cash_movements":                  true,
	"sale_refunds":                    true,
	"activity_logs":                   true,
	"tables":                          true,
	"accounting_periods":              true,
	"chart_of_accounts":               true,
	"journal_entries":                 true,
	"journal_lines":                   true,
	"suppliers":                       true,
	"supplier_prices":                 true,
	"purchase_requests":               true,
	"purchase_request_items":          true,
	"purchase_orders":                 true,
	"purchase_order_items":            true,
	"goods_receipts":                  true,
	"goods_receipt_items":             true,
	"supplier_invoices":               true,
	"supplier_invoice_items":          true,
	"supplier_payments":               true,
	"supplier_payment_allocations":    true,
	"purchasing_attachments":          true,
	"employees":                       true,
	"employee_documents":              true,
	"employee_schedules":              true,
	"employee_time_off_requests":      true,
	"employee_shift_swaps":            true,
	"employee_attendance_credentials": true,
	"employee_attendance_sessions":    true,
	"employee_attendance_corrections": true,
	"employee_compensation":           true,
	"employee_payroll_runs":           true,
	"employee_payroll_items":          true,
	"employee_performance_reviews":    true,
}

// defaultStoreID is used as a fallback tenant scope when a non-superadmin
// token does not carry a store_id. All pre-existing rows were backfilled to
// this store, so this prevents lookups from leaking across tenants.
const DefaultStoreID = "00000000-0000-0000-0000-000000000001"

// defaultStoreID exists for backwards compatibility with existing callers that
// reference the unexported symbol. Prefer DefaultStoreID in new code.
const defaultStoreID = DefaultStoreID

// storeIDFromContext returns the tenant scope for the authenticated user, or
// "" for system-wide access (superadmin, or contexts without claims such as
// the public login endpoint).
func storeIDFromContext(ctx context.Context) string {
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return ""
	}
	if claims.RoleName == "superadmin" {
		return ""
	}
	if claims.StoreID == "" {
		return defaultStoreID
	}
	return claims.StoreID
}

// isTenantTable reports whether the statement's target model is a tenant table.
func isTenantTable(db *gorm.DB) bool {
	if db.Statement.Schema == nil {
		dest := db.Statement.Dest
		if dest == nil {
			dest = db.Statement.Model
		}
		if dest != nil {
			_ = db.Statement.Parse(dest)
		}
	}
	return db.Statement.Schema != nil && tenantTables[db.Statement.Schema.Table]
}

// assignStoreIDOnCreate sets the store_id column on tenant records being
// created, derived from the authenticated user's tenant scope.
func assignStoreIDOnCreate(db *gorm.DB) {
	storeID := storeIDFromContext(db.Statement.Context)
	if storeID == "" || !isTenantTable(db) {
		return
	}
	db.Statement.SetColumn("store_id", storeID, true)
}

// scopeQuery injects a store_id filter into SELECT queries against tenant tables.
// Uses COALESCE so that rows with NULL store_id are still visible within the
// default tenant scope.
func scopeQuery(db *gorm.DB) {
	storeID := storeIDFromContext(db.Statement.Context)
	if storeID == "" || !isTenantTable(db) {
		return
	}
	tbl := db.Statement.Schema.Table
	db.Where("("+tbl+".store_id = ? OR "+tbl+".store_id IS NULL)", storeID)
}

// scopeUpdate injects a store_id filter into UPDATE queries against tenant tables.
func scopeUpdate(db *gorm.DB) {
	storeID := storeIDFromContext(db.Statement.Context)
	if storeID == "" || !isTenantTable(db) {
		return
	}
	tbl := db.Statement.Schema.Table
	db.Where("("+tbl+".store_id = ? OR "+tbl+".store_id IS NULL)", storeID)
}

// scopeDelete injects a store_id filter into DELETE queries against tenant tables.
func scopeDelete(db *gorm.DB) {
	storeID := storeIDFromContext(db.Statement.Context)
	if storeID == "" || !isTenantTable(db) {
		return
	}
	tbl := db.Statement.Schema.Table
	db.Where("("+tbl+".store_id = ? OR "+tbl+".store_id IS NULL)", storeID)
}

// registerStoreScopeCallbacks installs the automatic store_id scoping and
// store_id assignment callbacks on the shared GORM connection.
func registerStoreScopeCallbacks(db *gorm.DB) {
	db.Callback().Create().Before("gorm:create").
		Register("store_scope:assign_store_id", assignStoreIDOnCreate)
	db.Callback().Query().Before("gorm:query").
		Register("store_scope:scope_query", scopeQuery)
	db.Callback().Update().Before("gorm:update").
		Register("store_scope:scope_update", scopeUpdate)
	db.Callback().Delete().Before("gorm:delete").
		Register("store_scope:scope_delete", scopeDelete)
}
