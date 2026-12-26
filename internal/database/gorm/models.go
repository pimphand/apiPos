package gorm

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Role represents the roles table
type Role struct {
	ID          uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID     *uuid.UUID `gorm:"type:uuid;index:idx_roles_store_id" json:"store_id,omitempty"`
	Name        string     `gorm:"type:varchar(50);not null" json:"name"`
	Description string     `gorm:"type:text" json:"description"`
	CreatedAt   time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt   time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName returns the table name for Role
func (Role) TableName() string {
	return "roles"
}

// Store represents the stores table
type Store struct {
	ID         uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	Name       string    `gorm:"type:varchar(100);uniqueIndex;not null" json:"name"`
	Address    string    `gorm:"type:text" json:"address"`
	Phone      string    `gorm:"type:varchar(20)" json:"phone"`
	TimeZone   string    `gorm:"type:varchar(64);not null;default:Asia/Jakarta" json:"time_zone"`
	IsActive   bool      `json:"is_active"`
	IsVerified bool      `json:"is_verified"`
	CreatedAt  time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt  time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName returns the table name for Store
func (Store) TableName() string {
	return "stores"
}

// Table represents a dine-in table for self ordering (QR per meja).
// `code` is unique per store (UNIQUE(store_id, code)); `qr_token` is globally
// unique so a QR code can never resolve to another tenant's table.
type Table struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID   uuid.UUID `gorm:"type:uuid;not null;index:idx_tables_store_id;uniqueIndex:idx_tables_store_code,priority:1" json:"store_id"`
	Code      string    `gorm:"type:varchar(20);not null;uniqueIndex:idx_tables_store_code,priority:2" json:"code"`
	Name      string    `gorm:"type:varchar(100)" json:"name"`
	QRToken   string    `gorm:"type:varchar(64);uniqueIndex;not null" json:"-"` // never expose
	IsActive  bool      `gorm:"default:true" json:"is_active"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`

	// Relations
	Store Store `gorm:"foreignKey:StoreID" json:"store,omitempty"`
}

// TableName returns the table name for Table
func (Table) TableName() string {
	return "tables"
}

// User represents the users table
type User struct {
	ID           uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	Username     string     `gorm:"type:varchar(50);uniqueIndex;not null" json:"username"`
	Email        string     `gorm:"type:varchar(100);uniqueIndex;not null" json:"email"`
	PasswordHash string     `gorm:"type:varchar(255);not null" json:"-"`
	FullName     string     `gorm:"type:varchar(100);not null" json:"full_name"`
	RoleID       uuid.UUID  `gorm:"type:uuid;not null" json:"role_id"`
	StoreID      uuid.UUID  `gorm:"type:uuid" json:"store_id"`
	IsActive     bool       `gorm:"default:true" json:"is_active"`
	LastLogin    *time.Time `gorm:"type:timestamptz" json:"last_login"`
	CreatedAt    time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt    time.Time  `gorm:"autoUpdateTime" json:"updated_at"`

	// Relations
	Role  Role  `gorm:"foreignKey:RoleID" json:"role,omitempty"`
	Store Store `gorm:"foreignKey:StoreID" json:"store,omitempty"`
}

// TableName returns the table name for User
func (User) TableName() string {
	return "users"
}

// Category represents the categories table
type Category struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID     uuid.UUID `gorm:"type:uuid;not null;index:idx_categories_store_id;default:00000000-0000-0000-0000-000000000001" json:"store_id"`
	Name        string    `gorm:"type:varchar(100);uniqueIndex:idx_categories_store_name;not null" json:"name"`
	Description string    `gorm:"type:text" json:"description"`
	IsActive    bool      `gorm:"default:true" json:"is_active"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt   time.Time `gorm:"autoUpdateTime" json:"updated_at"`

	// Relations
	Store Store `gorm:"foreignKey:StoreID" json:"store,omitempty"`
}

// TableName returns the table name for Category
func (Category) TableName() string {
	return "categories"
}

// Product represents the products table
type Product struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID      uuid.UUID `gorm:"type:uuid;not null;index:idx_products_store_id;default:00000000-0000-0000-0000-000000000001" json:"store_id"`
	SKU          string    `gorm:"type:varchar(50);index:idx_products_sku" json:"sku"`
	Barcode      string    `gorm:"type:varchar(50);index:idx_products_barcode" json:"barcode"`
	Name         string    `gorm:"type:varchar(200);not null" json:"name"`
	KDSStation   string    `gorm:"type:varchar(16);not null;default:KITCHEN" json:"kds_station"`
	Description  string    `gorm:"type:text" json:"description"`
	ImageURL     string    `gorm:"type:varchar(500)" json:"image_url"`
	CategoryID   uuid.UUID `gorm:"type:uuid" json:"category_id"`
	CostPrice    float64   `gorm:"type:numeric(15,2);default:0" json:"cost_price"`
	SellingPrice float64   `gorm:"type:numeric(15,2);default:0" json:"selling_price"`
	Stock        int32     `gorm:"default:0" json:"stock"`
	MinimumStock int32     `gorm:"default:0" json:"minimum_stock"`
	IsActive     bool      `gorm:"default:true" json:"is_active"`
	CreatedAt    time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt    time.Time `gorm:"autoUpdateTime" json:"updated_at"`

	// Relations
	Store       Store        `gorm:"foreignKey:StoreID" json:"store,omitempty"`
	Category    Category     `gorm:"foreignKey:CategoryID" json:"category,omitempty"`
	ProductSKUs []ProductSKU `gorm:"foreignKey:ProductID" json:"product_skus,omitempty"`
}

// TableName returns the table name for Product
func (Product) TableName() string {
	return "products"
}

// ProductSKU represents the product_skus table
type ProductSKU struct {
	ID                uuid.UUID      `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ProductID         uuid.UUID      `gorm:"type:uuid;not null" json:"product_id"`
	StoreID           uuid.UUID      `gorm:"type:uuid;not null;index:idx_product_skus_store_id;default:00000000-0000-0000-0000-000000000001" json:"store_id"`
	SKU               string         `gorm:"type:varchar(100);not null" json:"sku"`
	Barcode           string         `gorm:"type:varchar(100)" json:"barcode"`
	Variant           string         `gorm:"type:varchar(255)" json:"variant"`
	Color             string         `gorm:"type:varchar(100)" json:"color"`
	Size              string         `gorm:"type:varchar(50)" json:"size"`
	Unit              string         `gorm:"type:varchar(50);default:'pcs'" json:"unit"`
	StockTrackingMode string         `gorm:"type:varchar(20);not null;default:'DIRECT'" json:"stock_tracking_mode"`
	IsIngredient      bool           `gorm:"not null;default:false" json:"is_ingredient"`
	CostPrice         float64        `gorm:"type:numeric(15,6);default:0" json:"cost_price"`
	SellingPrice      float64        `gorm:"type:numeric(15,2);default:0" json:"selling_price"`
	Stock             int32          `gorm:"default:0" json:"stock"`
	MinimumStock      int32          `gorm:"default:0" json:"minimum_stock"`
	Weight            float64        `gorm:"type:numeric(10,2)" json:"weight"`
	Volume            float64        `gorm:"type:numeric(10,2)" json:"volume"`
	ExpiryDate        *time.Time     `gorm:"type:timestamptz" json:"expiry_date"`
	BatchNumber       string         `gorm:"type:varchar(100)" json:"batch_number"`
	Location          string         `gorm:"type:varchar(100)" json:"location"`
	ImageURL          string         `gorm:"type:varchar(500)" json:"image_url"`
	IsActive          bool           `gorm:"default:true" json:"is_active"`
	Metadata          map[string]any `gorm:"type:jsonb" json:"metadata"`
	CreatedAt         time.Time      `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt         time.Time      `gorm:"autoUpdateTime" json:"updated_at"`

	// Relations
	Product Product `gorm:"foreignKey:ProductID" json:"product,omitempty"`
}

// TableName returns the table name for ProductSKU
func (ProductSKU) TableName() string {
	return "product_skus"
}

// Customer represents the customers table
type Customer struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID   uuid.UUID `gorm:"type:uuid;not null;index:idx_customers_store_id;default:00000000-0000-0000-0000-000000000001" json:"store_id"`
	Code      string    `gorm:"type:varchar(50);uniqueIndex;not null" json:"code"`
	Name      string    `gorm:"type:varchar(100);not null" json:"name"`
	Email     string    `gorm:"type:varchar(100)" json:"email"`
	Phone     string    `gorm:"type:varchar(20)" json:"phone"`
	Address   string    `gorm:"type:text" json:"address"`
	IsActive  bool      `gorm:"default:true" json:"is_active"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`

	// Relations
	Store Store `gorm:"foreignKey:StoreID" json:"store,omitempty"`
}

// TableName returns the table name for Customer
func (Customer) TableName() string {
	return "customers"
}

// Sale represents the sales table
type Sale struct {
	ID            uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	InvoiceNumber string    `gorm:"type:varchar(50);uniqueIndex;not null" json:"invoice_number"`
	StoreID       uuid.UUID `gorm:"type:uuid;not null" json:"store_id"`
	// CashierID is NULL for self-order sales (no cashier at the table — customer
	// action). It is kept as a plain uuid.UUID and the self-order flow writes
	// NULL via tx.Omit("CashierID"), the same pattern used for CustomerID.
	CashierID               uuid.UUID  `gorm:"type:uuid" json:"cashier_id"`
	CustomerID              uuid.UUID  `gorm:"type:uuid" json:"customer_id"`
	Subtotal                float64    `gorm:"type:numeric(15,2);default:0" json:"subtotal"`
	Discount                float64    `gorm:"type:numeric(15,2);default:0" json:"discount"`
	DiscountType            string     `gorm:"type:varchar(10);not null;default:AMOUNT" json:"discount_type"`
	Tax                     float64    `gorm:"type:numeric(15,2);default:0" json:"tax"`
	TaxRate                 float64    `gorm:"type:numeric(5,2);not null;default:11" json:"tax_rate"`
	ServiceChargeRate       float64    `gorm:"type:numeric(5,2);not null;default:0" json:"service_charge_rate"`
	ServiceCharge           float64    `gorm:"type:numeric(15,2);not null;default:0" json:"service_charge"`
	ServiceChargeTaxable    bool       `gorm:"not null;default:true" json:"service_charge_taxable"`
	GrandTotal              float64    `gorm:"type:numeric(15,2);default:0" json:"grand_total"`
	Status                  string     `gorm:"type:varchar(20);default:PENDING" json:"status"`
	OrderSource             string     `gorm:"type:varchar(20);default:CASHIER" json:"order_source"`
	OrderChannel            string     `gorm:"type:varchar(20);not null;default:DINE_IN" json:"order_channel"`
	OrderStatus             string     `gorm:"type:varchar(20);default:COMPLETED" json:"order_status"`
	CashierPaymentRequested bool       `gorm:"not null;default:false" json:"cashier_payment_requested"`
	TableID                 *uuid.UUID `gorm:"type:uuid;index:idx_sales_table_id" json:"table_id"`
	TableNo                 string     `gorm:"type:varchar(20)" json:"table_no"`
	OrderToken              *uuid.UUID `gorm:"type:uuid;uniqueIndex" json:"order_token"`
	Notes                   *string    `gorm:"type:text" json:"notes"`
	CheckoutID              *uuid.UUID `gorm:"type:uuid" json:"-"`
	ShiftID                 *uuid.UUID `gorm:"type:uuid;index:idx_sales_shift_id" json:"shift_id"`
	OrderGroupID            *uuid.UUID `gorm:"type:uuid;index:idx_sales_order_group_id" json:"order_group_id"`
	ParentSaleID            *uuid.UUID `gorm:"type:uuid" json:"parent_sale_id"`
	CancelReason            *string    `gorm:"type:text" json:"cancel_reason"`
	RefundReason            *string    `gorm:"type:text" json:"refund_reason"`
	CreatedAt               time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt               time.Time  `gorm:"autoUpdateTime" json:"updated_at"`

	// Relations
	Store    Store    `gorm:"foreignKey:StoreID" json:"store,omitempty"`
	Cashier  User     `gorm:"foreignKey:CashierID" json:"cashier,omitempty"`
	Customer Customer `gorm:"foreignKey:CustomerID" json:"customer,omitempty"`
	Table    Table    `gorm:"foreignKey:TableID" json:"table,omitempty"`
}

// TableName returns the table name for Sale
func (Sale) TableName() string {
	return "sales"
}

// SaleItem represents the sale_items table
type SaleItem struct {
	ID           uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	SaleID       uuid.UUID  `gorm:"type:uuid;not null" json:"sale_id"`
	StoreID      uuid.UUID  `gorm:"type:uuid;not null;index:idx_sale_items_store_id;default:00000000-0000-0000-0000-000000000001" json:"store_id"`
	ProductID    uuid.UUID  `gorm:"type:uuid;not null" json:"product_id"`
	ProductSKUID *uuid.UUID `gorm:"type:uuid;column:product_sku_id" json:"product_sku_id"`
	KDSStation   string     `gorm:"type:varchar(16);not null;default:KITCHEN" json:"kds_station"`
	Quantity     int32      `gorm:"not null" json:"quantity"`
	UnitPrice    float64    `gorm:"type:numeric(15,2);not null" json:"unit_price"`
	UnitCost     *float64   `gorm:"type:numeric(15,6)" json:"unit_cost,omitempty"`
	Discount     float64    `gorm:"type:numeric(15,2);default:0" json:"discount"`
	Subtotal     float64    `gorm:"type:numeric(15,2);not null" json:"subtotal"`
	CreatedAt    time.Time  `gorm:"autoCreateTime" json:"created_at"`

	// Relations
	Sale       Sale       `gorm:"foreignKey:SaleID" json:"sale,omitempty"`
	Store      Store      `gorm:"foreignKey:StoreID" json:"store,omitempty"`
	Product    Product    `gorm:"foreignKey:ProductID" json:"product,omitempty"`
	ProductSKU ProductSKU `gorm:"foreignKey:ProductSKUID" json:"product_sku,omitempty"`
}

// TableName returns the table name for SaleItem
func (SaleItem) TableName() string {
	return "sale_items"
}

// KDSTicket tracks one sale's work at one preparation station.
type KDSTicket struct {
	ID         uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID    uuid.UUID  `gorm:"type:uuid;not null;index:idx_kds_tickets_store_queue,priority:1;uniqueIndex:idx_kds_store_sale_station,priority:1" json:"store_id"`
	SaleID     uuid.UUID  `gorm:"type:uuid;not null;index;uniqueIndex:idx_kds_store_sale_station,priority:2" json:"sale_id"`
	Station    string     `gorm:"type:varchar(16);not null;index:idx_kds_tickets_store_queue,priority:2;uniqueIndex:idx_kds_store_sale_station,priority:3" json:"station"`
	Status     string     `gorm:"type:varchar(16);not null;default:QUEUED;index:idx_kds_tickets_store_queue,priority:3" json:"status"`
	IsPriority bool       `gorm:"not null;default:false;index:idx_kds_tickets_store_queue,priority:4,sort:desc" json:"is_priority"`
	StartedAt  *time.Time `gorm:"type:timestamptz" json:"started_at"`
	ReadyAt    *time.Time `gorm:"type:timestamptz" json:"ready_at"`
	CreatedAt  time.Time  `gorm:"autoCreateTime;index:idx_kds_tickets_store_queue,priority:5" json:"created_at"`
	UpdatedAt  time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (KDSTicket) TableName() string { return "kds_tickets" }

// Payment represents the payments table
type Payment struct {
	ID            uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	SaleID        uuid.UUID `gorm:"type:uuid;not null" json:"sale_id"`
	StoreID       uuid.UUID `gorm:"type:uuid;not null;index:idx_payments_store_id;default:00000000-0000-0000-0000-000000000001" json:"store_id"`
	PaymentMethod string    `gorm:"type:varchar(20);not null" json:"payment_method"`
	Amount        float64   `gorm:"type:numeric(15,2);not null" json:"amount"`
	CashReceived  float64   `gorm:"type:numeric(15,2);not null;default:0" json:"cash_received"`
	ChangeAmount  float64   `gorm:"type:numeric(15,2);not null;default:0" json:"change_amount"`
	Reference     string    `gorm:"type:varchar(100)" json:"reference"`
	PaidAt        time.Time `gorm:"type:timestamptz;not null" json:"paid_at"`
	CreatedAt     time.Time `gorm:"autoCreateTime" json:"created_at"`

	// Relations
	Sale  Sale  `gorm:"foreignKey:SaleID" json:"sale,omitempty"`
	Store Store `gorm:"foreignKey:StoreID" json:"store,omitempty"`
}

// TableName returns the table name for Payment
func (Payment) TableName() string {
	return "payments"
}

// PaymentGatewayAccount stores one encrypted Midtrans credential set per
// store and environment. Only safe hints are exposed by gateway APIs.
type PaymentGatewayAccount struct {
	ID                   uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID              uuid.UUID  `gorm:"type:uuid;not null;uniqueIndex:idx_payment_gateway_accounts_store_provider_env,priority:1;index:idx_payment_gateway_accounts_store_active" json:"store_id"`
	Provider             string     `gorm:"type:varchar(20);not null;uniqueIndex:idx_payment_gateway_accounts_store_provider_env,priority:2" json:"provider"`
	Environment          string     `gorm:"type:varchar(20);not null;uniqueIndex:idx_payment_gateway_accounts_store_provider_env,priority:3" json:"environment"`
	Enabled              bool       `gorm:"not null;default:true" json:"enabled"`
	Active               bool       `gorm:"not null;default:false;index:idx_payment_gateway_accounts_store_active" json:"active"`
	ConnectionVerifiedAt *time.Time `gorm:"type:timestamptz" json:"-"`
	EncryptedCredentials []byte     `gorm:"type:bytea;not null" json:"-"`
	ServerKeyHint        string     `gorm:"type:varchar(8);not null;default:''" json:"server_key_hint"`
	ClientKeyHint        string     `gorm:"type:varchar(8);not null;default:''" json:"client_key_hint"`
	SignatureKeyHint     string     `gorm:"type:varchar(8);not null;default:''" json:"signature_key_hint"`
	CreatedAt            time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt            time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (PaymentGatewayAccount) TableName() string { return "payment_gateway_accounts" }

// StorePaymentMethod controls which payment methods a store can use.
// QRIS is available only when the store has an active payment gateway.
type StorePaymentMethod struct {
	ID        uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID   uuid.UUID  `gorm:"type:uuid;not null;index:idx_store_payment_methods_store;uniqueIndex:idx_store_payment_methods_store_code,priority:1" json:"store_id"`
	Code      string     `gorm:"type:varchar(30);not null;uniqueIndex:idx_store_payment_methods_store_code,priority:2" json:"code"`
	AccountID *uuid.UUID `gorm:"type:uuid" json:"account_id"`
	Enabled   bool       `gorm:"not null;default:true" json:"enabled"`
	CreatedAt time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (StorePaymentMethod) TableName() string { return "store_payment_methods" }

// PaymentAttempt tracks provider checkout and reconciliation state, including
// delayed charges that require a provider refund after the sale has closed.
type PaymentAttempt struct {
	ID                    uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID               uuid.UUID  `gorm:"type:uuid;not null;index:idx_payment_attempts_store_status,priority:1" json:"store_id"`
	SaleID                uuid.UUID  `gorm:"type:uuid;not null;index:idx_payment_attempts_sale_created,priority:1" json:"sale_id"`
	Provider              string     `gorm:"type:varchar(20);not null;uniqueIndex:idx_payment_attempts_provider_order,priority:1" json:"provider"`
	Environment           string     `gorm:"type:varchar(20);not null" json:"environment"`
	InternalOrderID       string     `gorm:"type:varchar(50);not null;uniqueIndex:idx_payment_attempts_provider_order,priority:2" json:"internal_order_id"`
	ProviderTransactionID *string    `gorm:"type:varchar(100)" json:"provider_transaction_id,omitempty"`
	Status                string     `gorm:"type:varchar(20);not null;index:idx_payment_attempts_store_status,priority:2" json:"status"`
	ExpectedAmount        float64    `gorm:"type:numeric(15,2);not null" json:"expected_amount"`
	Currency              string     `gorm:"type:char(3);not null;default:'IDR'" json:"currency"`
	ExpiresAt             *time.Time `gorm:"type:timestamptz" json:"expires_at,omitempty"`
	CheckoutToken         string     `gorm:"type:text" json:"-"`
	CheckoutURL           string     `gorm:"type:text" json:"-"`
	ProviderStatus        string     `gorm:"type:varchar(50)" json:"provider_status,omitempty"`
	CreatedAt             time.Time  `gorm:"autoCreateTime;index:idx_payment_attempts_sale_created,priority:2" json:"created_at"`
	UpdatedAt             time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (PaymentAttempt) TableName() string { return "payment_attempts" }

// InventoryTransaction represents the inventory_transactions table
type InventoryTransaction struct {
	ID            uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ProductID     uuid.UUID  `gorm:"type:uuid;not null" json:"product_id"`
	ProductSKUID  *uuid.UUID `gorm:"column:product_sku_id;type:uuid;index" json:"product_sku_id,omitempty"`
	StoreID       uuid.UUID  `gorm:"type:uuid;not null" json:"store_id"`
	Type          string     `gorm:"type:varchar(20);not null" json:"type"`
	Quantity      int32      `gorm:"not null" json:"quantity"`
	ReferenceType string     `gorm:"type:varchar(50)" json:"reference_type"`
	ReferenceID   uuid.UUID  `gorm:"type:uuid" json:"reference_id"`
	BeforeStock   int32      `gorm:"not null" json:"before_stock"`
	AfterStock    int32      `gorm:"not null" json:"after_stock"`
	// CreatedBy is NULL for customer/system actions (e.g. self-order submit /
	// expired-order cleanup). Kept as plain uuid.UUID; NULL is written via
	// tx.Omit("CreatedBy") like Sale.CashierID/CustomerID.
	CreatedBy   uuid.UUID `gorm:"type:uuid" json:"created_by"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"created_at"`
	ProductName string    `gorm:"-" json:"product_name,omitempty"`
	CreatorName string    `gorm:"-" json:"creator_name,omitempty"`

	// Relations
	Product Product `gorm:"foreignKey:ProductID" json:"product,omitempty"`
	Store   Store   `gorm:"foreignKey:StoreID" json:"store,omitempty"`
}

// TableName returns the table name for InventoryTransaction
func (InventoryTransaction) TableName() string {
	return "inventory_transactions"
}

// InventoryStocktake records one posted physical count session.
type InventoryStocktake struct {
	ID        uuid.UUID                `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID   uuid.UUID                `gorm:"type:uuid;not null;index:idx_inventory_stocktakes_store_date" json:"store_id"`
	CountedBy uuid.UUID                `gorm:"type:uuid;not null" json:"counted_by"`
	Note      string                   `gorm:"type:text" json:"note"`
	CountedAt time.Time                `gorm:"type:timestamptz;not null;index:idx_inventory_stocktakes_store_date" json:"counted_at"`
	CreatedAt time.Time                `gorm:"autoCreateTime" json:"created_at"`
	Items     []InventoryStocktakeItem `gorm:"foreignKey:StocktakeID" json:"items,omitempty"`
}

func (InventoryStocktake) TableName() string { return "inventory_stocktakes" }

// InventoryStocktakeItem records the system balance and the physical count.
type InventoryStocktakeItem struct {
	ID            uuid.UUID          `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID       uuid.UUID          `gorm:"type:uuid;not null;index:idx_inventory_stocktake_items_store_id" json:"store_id"`
	StocktakeID   uuid.UUID          `gorm:"type:uuid;not null;index:idx_inventory_stocktake_items_session" json:"stocktake_id"`
	ProductID     uuid.UUID          `gorm:"type:uuid;not null" json:"product_id"`
	ProductSKUID  uuid.UUID          `gorm:"type:uuid;not null" json:"product_sku_id"`
	ExpectedStock int32              `gorm:"not null" json:"expected_stock"`
	CountedStock  int32              `gorm:"not null" json:"counted_stock"`
	Variance      int32              `gorm:"not null" json:"variance"`
	CreatedAt     time.Time          `gorm:"autoCreateTime" json:"created_at"`
	Stocktake     InventoryStocktake `gorm:"foreignKey:StocktakeID" json:"stocktake,omitempty"`
	Product       Product            `gorm:"foreignKey:ProductID" json:"product,omitempty"`
	ProductSKU    ProductSKU         `gorm:"foreignKey:ProductSKUID" json:"product_sku,omitempty"`
}

func (InventoryStocktakeItem) TableName() string { return "inventory_stocktake_items" }

// ProductSKURecipeItem describes material consumption for one sellable SKU.
type ProductSKURecipeItem struct {
	ID              uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID         uuid.UUID  `gorm:"type:uuid;not null;index:idx_product_sku_recipe_items_store_id" json:"store_id"`
	OutputSKUID     uuid.UUID  `gorm:"column:output_sku_id;type:uuid;not null;uniqueIndex:uq_recipe_output_ingredient,priority:1" json:"output_sku_id"`
	IngredientSKUID uuid.UUID  `gorm:"column:ingredient_sku_id;type:uuid;not null;uniqueIndex:uq_recipe_output_ingredient,priority:2;index:idx_product_sku_recipe_items_ingredient" json:"ingredient_sku_id"`
	Quantity        int32      `gorm:"not null;check:quantity > 0" json:"quantity"`
	CreatedAt       time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt       time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
	IngredientSKU   ProductSKU `gorm:"foreignKey:IngredientSKUID" json:"ingredient_sku,omitempty"`
}

func (ProductSKURecipeItem) TableName() string { return "product_sku_recipe_items" }

// CashierShift represents the cashier_shifts table
type CashierShift struct {
	ID             uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	UserID         uuid.UUID  `gorm:"type:uuid;not null" json:"user_id"`
	StoreID        uuid.UUID  `gorm:"type:uuid;not null" json:"store_id"`
	OpeningCash    float64    `gorm:"type:numeric(15,2);default:0" json:"opening_cash"`
	ClosingCash    float64    `gorm:"type:numeric(15,2);default:0" json:"closing_cash"`
	CashSales      float64    `gorm:"type:numeric(15,2);default:0" json:"cash_sales"`
	CashRefund     float64    `gorm:"type:numeric(15,2);default:0" json:"cash_refund"`
	ExpectedCash   float64    `gorm:"type:numeric(15,2);default:0" json:"expected_cash"`
	ActualCash     float64    `gorm:"type:numeric(15,2);default:0" json:"actual_cash"`
	CashDifference float64    `gorm:"type:numeric(15,2);default:0" json:"cash_difference"`
	CashIn         float64    `gorm:"type:numeric(15,2);not null;default:0" json:"cash_in"`
	CashOut        float64    `gorm:"type:numeric(15,2);not null;default:0" json:"cash_out"`
	Status         string     `gorm:"type:varchar(20);default:OPEN" json:"status"`
	ReviewStatus   string     `gorm:"type:varchar(12);not null;default:NOT_REQUIRED" json:"review_status"`
	ReviewedBy     *uuid.UUID `gorm:"type:uuid" json:"reviewed_by"`
	ReviewedAt     *time.Time `gorm:"type:timestamptz" json:"reviewed_at"`
	ReviewNote     string     `gorm:"type:text;not null;default:''" json:"review_note"`
	OpenedAt       time.Time  `gorm:"type:timestamptz;not null" json:"opened_at"`
	ClosedAt       *time.Time `gorm:"type:timestamptz" json:"closed_at"`
	CreatedAt      time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt      time.Time  `gorm:"autoUpdateTime" json:"updated_at"`

	// Snapshot aggregates (frozen at close time)
	TotalTransactions int32   `gorm:"default:0" json:"total_transactions"`
	TotalSalesAmount  float64 `gorm:"type:numeric(15,2);default:0" json:"total_sales_amount"`
	TotalRevenue      float64 `gorm:"type:numeric(15,2);default:0" json:"total_revenue"`
	RevenueCash       float64 `gorm:"type:numeric(15,2);default:0" json:"revenue_cash"`
	TotalItemsOut     float64 `gorm:"type:numeric(12,3);default:0" json:"total_items_out"`
	TotalItemsIn      float64 `gorm:"type:numeric(12,3);default:0" json:"total_items_in"`

	// Relations
	User  User  `gorm:"foreignKey:UserID" json:"user,omitempty"`
	Store Store `gorm:"foreignKey:StoreID" json:"store,omitempty"`
}

// TableName returns the table name for CashierShift
func (CashierShift) TableName() string {
	return "cashier_shifts"
}

// CashMovement is an append-only cash drawer movement tied to one shift.
type CashMovement struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID   uuid.UUID `gorm:"type:uuid;not null;index:idx_cash_movements_shift,priority:1" json:"store_id"`
	ShiftID   uuid.UUID `gorm:"type:uuid;not null;index:idx_cash_movements_shift,priority:2" json:"shift_id"`
	Type      string    `gorm:"type:varchar(3);not null" json:"type"`
	Amount    float64   `gorm:"type:numeric(15,2);not null" json:"amount"`
	Reason    string    `gorm:"type:text;not null" json:"reason"`
	Reference string    `gorm:"type:varchar(100);not null;default:''" json:"reference"`
	CreatedBy uuid.UUID `gorm:"type:uuid;not null" json:"created_by"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (CashMovement) TableName() string { return "cash_movements" }

// SaleRefund records a completed, pending or failed refund without mutating
// the original payment rows.
type SaleRefund struct {
	ID               uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID          uuid.UUID  `gorm:"type:uuid;not null;index:idx_sale_refunds_sale,priority:1" json:"store_id"`
	SaleID           uuid.UUID  `gorm:"type:uuid;not null;index:idx_sale_refunds_sale,priority:2" json:"sale_id"`
	ShiftID          *uuid.UUID `gorm:"type:uuid" json:"shift_id"`
	Amount           float64    `gorm:"type:numeric(15,2);not null" json:"amount"`
	PaymentMethod    string     `gorm:"type:varchar(20);not null" json:"payment_method"`
	Reference        string     `gorm:"type:varchar(100);not null;default:''" json:"reference"`
	Provider         string     `gorm:"type:varchar(30);not null;default:''" json:"provider"`
	ProviderRefundID string     `gorm:"type:varchar(100);not null;default:''" json:"provider_refund_id"`
	Status           string     `gorm:"type:varchar(12);not null" json:"status"`
	Reason           string     `gorm:"type:text;not null" json:"reason"`
	CreatedBy        uuid.UUID  `gorm:"type:uuid;not null" json:"created_by"`
	CreatedAt        time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt        time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SaleRefund) TableName() string { return "sale_refunds" }

// ShiftItem is the insert-only per-item ledger of goods moving OUT (sale) or
// IN (refund/cancel) during a cashier shift. Rows are never updated or
// deleted; they are written inside the same DB transaction as the sale or
// refund so the ledger can never drift from stock/inventory movements.
type ShiftItem struct {
	ID             uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ShiftID        uuid.UUID  `gorm:"type:uuid;not null" json:"shift_id"`
	StoreID        uuid.UUID  `gorm:"type:uuid;not null" json:"store_id"`
	SaleID         *uuid.UUID `gorm:"type:uuid" json:"sale_id"`
	Direction      string     `gorm:"type:varchar(10);not null" json:"direction"`
	ItemType       string     `gorm:"type:varchar(10);not null" json:"item_type"`
	ProductID      uuid.UUID  `gorm:"type:uuid;not null" json:"product_id"`
	ProductSKUID   *uuid.UUID `gorm:"type:uuid;column:product_sku_id" json:"product_sku_id"`
	ProductName    string     `gorm:"type:varchar(200);not null" json:"product_name"`
	SKUCode        string     `gorm:"type:varchar(100)" json:"sku_code"`
	VariantLabel   string     `gorm:"type:varchar(255)" json:"variant_label"`
	Quantity       float64    `gorm:"type:numeric(12,3);not null" json:"quantity"`
	UnitPrice      float64    `gorm:"type:numeric(15,2);not null" json:"unit_price"`
	DiscountAmount float64    `gorm:"type:numeric(15,2);default:0" json:"discount_amount"`
	LineAmount     float64    `gorm:"type:numeric(15,2);not null" json:"line_amount"`
	PaymentMethod  string     `gorm:"type:varchar(20)" json:"payment_method"`
	ReferenceNo    string     `gorm:"type:varchar(100)" json:"reference_no"`
	CreatedBy      uuid.UUID  `gorm:"type:uuid;not null" json:"created_by"`
	CreatedAt      time.Time  `gorm:"autoCreateTime" json:"created_at"`

	// Relations
	Shift   CashierShift `gorm:"foreignKey:ShiftID" json:"shift,omitempty"`
	Store   Store        `gorm:"foreignKey:StoreID" json:"store,omitempty"`
	Product Product      `gorm:"foreignKey:ProductID" json:"product,omitempty"`
}

// TableName returns the table name for ShiftItem
func (ShiftItem) TableName() string {
	return "shift_items"
}

// RefreshToken represents the refresh_tokens table
type RefreshToken struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	UserID    uuid.UUID `gorm:"type:uuid;not null" json:"user_id"`
	Token     string    `gorm:"type:varchar(255);not null" json:"token"`
	DeviceID  string    `gorm:"type:varchar(255);not null;default:''" json:"device_id"`
	ExpiresAt time.Time `gorm:"type:timestamptz;not null" json:"expires_at"`
	IsRevoked bool      `gorm:"default:false" json:"is_revoked"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`

	// Relations
	User User `gorm:"foreignKey:UserID" json:"user,omitempty"`
}

// TableName returns the table name for RefreshToken
func (RefreshToken) TableName() string {
	return "refresh_tokens"
}

// Permission represents the permissions table
type Permission struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	Name        string    `gorm:"type:varchar(100);uniqueIndex;not null" json:"name"`
	Resource    string    `gorm:"type:varchar(100);not null" json:"resource"`
	Action      string    `gorm:"type:varchar(50);not null" json:"action"`
	Description string    `gorm:"type:text" json:"description"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt   time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

// TableName returns the table name for Permission
func (Permission) TableName() string {
	return "permissions"
}

// RolePermission represents the role_permissions junction table
type RolePermission struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	RoleID       uuid.UUID `gorm:"type:uuid;not null" json:"role_id"`
	PermissionID uuid.UUID `gorm:"type:uuid;not null" json:"permission_id"`
	CreatedAt    time.Time `gorm:"autoCreateTime" json:"created_at"`

	// Relations
	Role       Role       `gorm:"foreignKey:RoleID" json:"role,omitempty"`
	Permission Permission `gorm:"foreignKey:PermissionID" json:"permission,omitempty"`
}

// TableName returns the table name for RolePermission
func (RolePermission) TableName() string {
	return "role_permissions"
}

// ActivityLog represents the activity_logs table
type ActivityLog struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	UserID      uuid.UUID `gorm:"type:uuid" json:"user_id"`
	StoreID     uuid.UUID `gorm:"type:uuid;index:idx_activity_logs_store_id" json:"store_id"`
	Username    string    `gorm:"type:varchar(50)" json:"username"`
	Action      string    `gorm:"type:varchar(50);not null" json:"action"`
	Resource    string    `gorm:"type:varchar(100);not null" json:"resource"`
	ResourceID  string    `gorm:"type:varchar(100)" json:"resource_id"`
	Description string    `gorm:"type:text;not null" json:"description"`
	IPAddress   string    `gorm:"type:varchar(50)" json:"ip_address"`
	UserAgent   string    `gorm:"type:text" json:"user_agent"`
	Metadata    string    `gorm:"type:jsonb" json:"metadata"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"created_at"`

	// Relations
	User  User  `gorm:"foreignKey:UserID" json:"user,omitempty"`
	Store Store `gorm:"foreignKey:StoreID" json:"store,omitempty"`
}

type Employee struct {
	ID            uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID       uuid.UUID  `gorm:"type:uuid;not null;index" json:"store_id"`
	UserID        *uuid.UUID `gorm:"type:uuid;index" json:"user_id,omitempty"`
	EmployeeNo    string     `gorm:"type:varchar(50);not null" json:"employee_no"`
	FullName      string     `gorm:"type:varchar(150);not null" json:"full_name"`
	PositionTitle string     `gorm:"type:varchar(100);not null" json:"position_title"`
	Status        string     `gorm:"type:varchar(20);not null;default:ACTIVE" json:"status"`
	Phone         string     `gorm:"type:varchar(30);not null;default:''" json:"phone"`
	Email         string     `gorm:"type:varchar(150);not null;default:''" json:"email"`
	StartedAt     *time.Time `gorm:"type:date" json:"started_at,omitempty"`
	EndedAt       *time.Time `gorm:"type:date" json:"ended_at,omitempty"`
	CreatedAt     time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt     time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (Employee) TableName() string { return "employees" }

type EmployeeDocument struct {
	ID           uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID      uuid.UUID  `gorm:"type:uuid;not null;index" json:"store_id"`
	EmployeeID   uuid.UUID  `gorm:"type:uuid;not null;index" json:"employee_id"`
	DocumentType string     `gorm:"type:varchar(50);not null" json:"document_type"`
	FileName     string     `gorm:"type:varchar(255);not null" json:"file_name"`
	ObjectKey    string     `gorm:"type:text;not null" json:"-"`
	ContentType  string     `gorm:"type:varchar(100);not null" json:"content_type"`
	SizeBytes    int64      `gorm:"not null" json:"size_bytes"`
	ExpiresAt    *time.Time `gorm:"type:date" json:"expires_at,omitempty"`
	CreatedBy    uuid.UUID  `gorm:"type:uuid;not null" json:"created_by"`
	CreatedAt    time.Time  `gorm:"autoCreateTime" json:"created_at"`
}

func (EmployeeDocument) TableName() string { return "employee_documents" }

type EmployeeSchedule struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID      uuid.UUID `gorm:"type:uuid;not null;index" json:"store_id"`
	EmployeeID   uuid.UUID `gorm:"type:uuid;not null;index" json:"employee_id"`
	Kind         string    `gorm:"type:varchar(20);not null;default:WORK" json:"kind"`
	Title        string    `gorm:"type:varchar(100);not null;default:''" json:"title"`
	StartsAt     time.Time `gorm:"type:timestamptz;not null" json:"starts_at"`
	EndsAt       time.Time `gorm:"type:timestamptz;not null" json:"ends_at"`
	BreakMinutes int32     `gorm:"not null;default:0" json:"break_minutes"`
	Status       string    `gorm:"type:varchar(20);not null;default:PUBLISHED" json:"status"`
	CreatedBy    uuid.UUID `gorm:"type:uuid;not null" json:"created_by"`
	CreatedAt    time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt    time.Time `gorm:"autoUpdateTime" json:"updated_at"`
	Employee     Employee  `gorm:"foreignKey:EmployeeID" json:"employee,omitempty"`
}

func (EmployeeSchedule) TableName() string { return "employee_schedules" }

type EmployeeTimeOffRequest struct {
	ID         uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID    uuid.UUID  `gorm:"type:uuid;not null;index" json:"store_id"`
	EmployeeID uuid.UUID  `gorm:"type:uuid;not null;index" json:"employee_id"`
	StartsAt   time.Time  `gorm:"type:timestamptz;not null" json:"starts_at"`
	EndsAt     time.Time  `gorm:"type:timestamptz;not null" json:"ends_at"`
	Reason     string     `gorm:"type:text;not null" json:"reason"`
	Status     string     `gorm:"type:varchar(20);not null;default:PENDING" json:"status"`
	ReviewedBy *uuid.UUID `gorm:"type:uuid" json:"reviewed_by,omitempty"`
	ReviewNote string     `gorm:"type:text;not null;default:''" json:"review_note"`
	ReviewedAt *time.Time `gorm:"type:timestamptz" json:"reviewed_at,omitempty"`
	CreatedAt  time.Time  `gorm:"autoCreateTime" json:"created_at"`
}

func (EmployeeTimeOffRequest) TableName() string { return "employee_time_off_requests" }

type EmployeeShiftSwap struct {
	ID               uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID          uuid.UUID  `gorm:"type:uuid;not null;index" json:"store_id"`
	ScheduleID       uuid.UUID  `gorm:"type:uuid;not null;index" json:"schedule_id"`
	TargetScheduleID uuid.UUID  `gorm:"type:uuid;not null" json:"target_schedule_id"`
	RequestedBy      uuid.UUID  `gorm:"type:uuid;not null" json:"requested_by"`
	Status           string     `gorm:"type:varchar(20);not null;default:PENDING" json:"status"`
	ReviewedBy       *uuid.UUID `gorm:"type:uuid" json:"reviewed_by,omitempty"`
	ReviewNote       string     `gorm:"type:text;not null;default:''" json:"review_note"`
	ReviewedAt       *time.Time `gorm:"type:timestamptz" json:"reviewed_at,omitempty"`
	CreatedAt        time.Time  `gorm:"autoCreateTime" json:"created_at"`
}

func (EmployeeShiftSwap) TableName() string { return "employee_shift_swaps" }

type EmployeeAttendanceCredential struct {
	ID             uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID        uuid.UUID  `gorm:"type:uuid;not null;index" json:"store_id"`
	EmployeeID     uuid.UUID  `gorm:"type:uuid;not null;uniqueIndex" json:"employee_id"`
	PINHash        string     `gorm:"type:varchar(255);not null" json:"-"`
	FailedAttempts int32      `gorm:"not null;default:0" json:"-"`
	LockedUntil    *time.Time `gorm:"type:timestamptz" json:"-"`
	UpdatedAt      time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (EmployeeAttendanceCredential) TableName() string { return "employee_attendance_credentials" }

type EmployeeAttendanceSession struct {
	ID             uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID        uuid.UUID  `gorm:"type:uuid;not null;index" json:"store_id"`
	EmployeeID     uuid.UUID  `gorm:"type:uuid;not null;index" json:"employee_id"`
	ScheduleID     *uuid.UUID `gorm:"type:uuid;index" json:"schedule_id,omitempty"`
	CheckInAt      time.Time  `gorm:"type:timestamptz;not null" json:"check_in_at"`
	CheckOutAt     *time.Time `gorm:"type:timestamptz" json:"check_out_at,omitempty"`
	CheckInMethod  string     `gorm:"type:varchar(20);not null" json:"check_in_method"`
	CheckOutMethod string     `gorm:"type:varchar(20)" json:"check_out_method,omitempty"`
	CorrectionNote string     `gorm:"type:text;not null;default:''" json:"correction_note"`
	CorrectedBy    *uuid.UUID `gorm:"type:uuid" json:"corrected_by,omitempty"`
	CreatedAt      time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt      time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (EmployeeAttendanceSession) TableName() string { return "employee_attendance_sessions" }

type EmployeeAttendanceCorrection struct {
	ID            uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID       uuid.UUID  `gorm:"type:uuid;not null;index" json:"store_id"`
	SessionID     uuid.UUID  `gorm:"type:uuid;not null;index" json:"session_id"`
	OldCheckInAt  time.Time  `gorm:"type:timestamptz;not null" json:"old_check_in_at"`
	OldCheckOutAt *time.Time `gorm:"type:timestamptz" json:"old_check_out_at,omitempty"`
	NewCheckInAt  time.Time  `gorm:"type:timestamptz;not null" json:"new_check_in_at"`
	NewCheckOutAt *time.Time `gorm:"type:timestamptz" json:"new_check_out_at,omitempty"`
	Reason        string     `gorm:"type:text;not null" json:"reason"`
	ApprovedBy    uuid.UUID  `gorm:"type:uuid;not null" json:"approved_by"`
	CreatedAt     time.Time  `gorm:"autoCreateTime" json:"created_at"`
}

func (EmployeeAttendanceCorrection) TableName() string { return "employee_attendance_corrections" }

type EmployeeCompensation struct {
	ID            uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID       uuid.UUID       `gorm:"type:uuid;not null;index" json:"store_id"`
	EmployeeID    uuid.UUID       `gorm:"type:uuid;not null;index" json:"employee_id"`
	BaseSalary    decimal.Decimal `gorm:"type:numeric(15,2);not null" json:"base_salary"`
	Allowances    decimal.Decimal `gorm:"type:numeric(15,2);not null;default:0" json:"allowances"`
	EffectiveFrom time.Time       `gorm:"type:date;not null" json:"effective_from"`
	CreatedBy     uuid.UUID       `gorm:"type:uuid;not null" json:"created_by"`
	CreatedAt     time.Time       `gorm:"autoCreateTime" json:"created_at"`
}

func (EmployeeCompensation) TableName() string { return "employee_compensation" }

type EmployeePayrollRun struct {
	ID             uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID        uuid.UUID       `gorm:"type:uuid;not null;index" json:"store_id"`
	PeriodStart    time.Time       `gorm:"type:date;not null" json:"period_start"`
	PeriodEnd      time.Time       `gorm:"type:date;not null" json:"period_end"`
	Status         string          `gorm:"type:varchar(20);not null;default:DRAFT" json:"status"`
	GrossTotal     decimal.Decimal `gorm:"type:numeric(15,2);not null;default:0" json:"gross_total"`
	DeductionTotal decimal.Decimal `gorm:"type:numeric(15,2);not null;default:0" json:"deduction_total"`
	NetTotal       decimal.Decimal `gorm:"type:numeric(15,2);not null;default:0" json:"net_total"`
	CreatedBy      uuid.UUID       `gorm:"type:uuid;not null" json:"created_by"`
	ApprovedBy     *uuid.UUID      `gorm:"type:uuid" json:"approved_by,omitempty"`
	ApprovedAt     *time.Time      `gorm:"type:timestamptz" json:"approved_at,omitempty"`
	PaidAt         *time.Time      `gorm:"type:timestamptz" json:"paid_at,omitempty"`
	CreatedAt      time.Time       `gorm:"autoCreateTime" json:"created_at"`
}

func (EmployeePayrollRun) TableName() string { return "employee_payroll_runs" }

type EmployeePayrollItem struct {
	ID                     uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID                uuid.UUID       `gorm:"type:uuid;not null;index" json:"store_id"`
	RunID                  uuid.UUID       `gorm:"type:uuid;not null;index" json:"run_id"`
	EmployeeID             uuid.UUID       `gorm:"type:uuid;not null;index" json:"employee_id"`
	ItemType               string          `gorm:"type:varchar(20);not null" json:"item_type"`
	Description            string          `gorm:"type:varchar(200);not null" json:"description"`
	Amount                 decimal.Decimal `gorm:"type:numeric(15,2);not null" json:"amount"`
	DeductionCategory      string          `gorm:"type:varchar(30);not null;default:''" json:"deduction_category"`
	LegalBasis             string          `gorm:"type:text;not null;default:''" json:"legal_basis"`
	AuthorizationReference string          `gorm:"type:varchar(200);not null;default:''" json:"authorization_reference"`
}

func (EmployeePayrollItem) TableName() string { return "employee_payroll_items" }

type EmployeePerformanceReview struct {
	ID                     uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID                uuid.UUID       `gorm:"type:uuid;not null;index" json:"store_id"`
	EmployeeID             uuid.UUID       `gorm:"type:uuid;not null;index" json:"employee_id"`
	ReviewerID             uuid.UUID       `gorm:"type:uuid;not null" json:"reviewer_id"`
	PeriodStart            time.Time       `gorm:"type:date;not null" json:"period_start"`
	PeriodEnd              time.Time       `gorm:"type:date;not null" json:"period_end"`
	AttendanceScore        decimal.Decimal `gorm:"type:numeric(4,2);not null" json:"attendance_score"`
	PunctualityScore       decimal.Decimal `gorm:"type:numeric(4,2);not null" json:"punctuality_score"`
	PerformanceScore       decimal.Decimal `gorm:"type:numeric(4,2);not null" json:"performance_score"`
	ScheduledShifts        int32           `gorm:"not null;default:0" json:"scheduled_shifts"`
	AttendedShifts         int32           `gorm:"not null;default:0" json:"attended_shifts"`
	LateShifts             int32           `gorm:"not null;default:0" json:"late_shifts"`
	Comments               string          `gorm:"type:text;not null;default:''" json:"comments"`
	EmployeeAcknowledgedAt *time.Time      `gorm:"type:timestamptz" json:"employee_acknowledged_at,omitempty"`
	CreatedAt              time.Time       `gorm:"autoCreateTime" json:"created_at"`
}

func (EmployeePerformanceReview) TableName() string { return "employee_performance_reviews" }

// TableName returns the table name for ActivityLog
func (ActivityLog) TableName() string {
	return "activity_logs"
}

// StoreSetting holds per-store business settings (default tax rate and
// receipt/nota format). One row per store (store_id is the primary key).
//
// NOTE: no `default:` gorm tags on purpose — GORM omits zero-valued fields
// that carry a default tag from INSERT statements, so saving tax_rate=0 or
// show_x=false would silently be replaced by the DB default (11.00/true) via
// ON CONFLICT ... EXCLUDED. The DB column defaults in the migration remain as
// raw-SQL safety nets only.
type StoreSetting struct {
	StoreID              uuid.UUID `gorm:"type:uuid;primaryKey" json:"store_id"`
	TaxRate              float64   `gorm:"type:numeric(5,2);not null" json:"tax_rate"`
	ServiceChargeRate    float64   `gorm:"type:numeric(5,2);not null" json:"service_charge_rate"`
	ServiceChargeTaxable bool      `gorm:"not null" json:"service_charge_taxable"`
	MaxDiscountRate      float64   `gorm:"type:numeric(5,2);not null" json:"max_discount_rate"`
	ReceiptHeader        string    `gorm:"type:text;not null" json:"receipt_header"`
	ReceiptFooter        string    `gorm:"type:text;not null" json:"receipt_footer"`
	// Footer text alignment on the nota: left | center | right.
	ReceiptFooterAlign string     `gorm:"type:varchar(10);not null;default:'center'" json:"receipt_footer_align"`
	ShowStoreName      bool       `gorm:"not null" json:"show_store_name"`
	ShowStoreContact   bool       `gorm:"not null" json:"show_store_contact"`
	ShowCashier        bool       `gorm:"not null" json:"show_cashier"`
	ShowCustomer       bool       `gorm:"not null" json:"show_customer"`
	ShowItemSKU        bool       `gorm:"not null" json:"show_item_sku"`
	ShowItemBarcode    bool       `gorm:"not null" json:"show_item_barcode"`
	ShowDiscount       bool       `gorm:"not null" json:"show_discount"`
	ShowTax            bool       `gorm:"not null" json:"show_tax"`
	ShowPayment        bool       `gorm:"not null" json:"show_payment"`
	ShowChange         bool       `gorm:"not null" json:"show_change"`
	ShowKitchenPrint   bool       `gorm:"not null" json:"show_kitchen_print"`
	SelfOrderEnabled   bool       `gorm:"not null" json:"self_order_enabled"`
	UpdatedBy          *uuid.UUID `gorm:"type:uuid" json:"updated_by"`
	CreatedAt          time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt          time.Time  `gorm:"autoUpdateTime" json:"updated_at"`

	// Relations
	Store Store `gorm:"foreignKey:StoreID" json:"store,omitempty"`
}

// TableName returns the table name for StoreSetting
func (StoreSetting) TableName() string {
	return "store_settings"
}

// AccountingPeriod represents the accounting_periods table.
// One row per fiscal month per store; status OPEN|CLOSED.
type AccountingPeriod struct {
	ID         uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID    uuid.UUID  `gorm:"type:uuid;not null;index:idx_periods_store_dates;uniqueIndex:idx_periods_store_name,priority:1" json:"store_id"`
	PeriodName string     `gorm:"type:varchar(20);not null;uniqueIndex:idx_periods_store_name,priority:2" json:"period_name"`
	StartDate  time.Time  `gorm:"type:date;not null" json:"start_date"`
	EndDate    time.Time  `gorm:"type:date;not null" json:"end_date"`
	Status     string     `gorm:"type:varchar(10);default:'OPEN'" json:"status"`
	ClosedAt   *time.Time `gorm:"type:timestamptz" json:"closed_at"`
	ClosedBy   *uuid.UUID `gorm:"type:uuid" json:"closed_by"`
	CreatedAt  time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt  time.Time  `gorm:"autoUpdateTime" json:"updated_at"`

	Store Store `gorm:"foreignKey:StoreID" json:"store,omitempty"`
}

// TableName returns the table name for AccountingPeriod
func (AccountingPeriod) TableName() string {
	return "accounting_periods"
}

// ChartOfAccount represents the chart_of_accounts table (per-store COA).
type ChartOfAccount struct {
	ID            uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID       uuid.UUID  `gorm:"type:uuid;not null;index:idx_coa_store_type;uniqueIndex:idx_coa_store_code,priority:1" json:"store_id"`
	Code          string     `gorm:"type:varchar(20);not null;uniqueIndex:idx_coa_store_code,priority:2" json:"code"`
	Name          string     `gorm:"type:varchar(150);not null" json:"name"`
	AccountType   string     `gorm:"type:varchar(15);not null;index:idx_coa_store_type" json:"account_type"`
	NormalBalance string     `gorm:"type:varchar(10);not null" json:"normal_balance"`
	ParentID      *uuid.UUID `gorm:"type:uuid" json:"parent_id"`
	IsCashEquiv   bool       `gorm:"default:false" json:"is_cash_equiv"`
	IsActive      bool       `gorm:"default:true" json:"is_active"`
	CreatedAt     time.Time  `gorm:"autoCreateTime" json:"created_at"`

	Store Store `gorm:"foreignKey:StoreID" json:"store,omitempty"`
}

// TableName returns the table name for ChartOfAccount
func (ChartOfAccount) TableName() string {
	return "chart_of_accounts"
}

// JournalEntry represents the journal_entries table (double-entry header).
// POSTED entries are the only ones included in official reports (via general_ledger view).
type JournalEntry struct {
	ID             uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID        uuid.UUID  `gorm:"type:uuid;not null;index:idx_je_store_date;uniqueIndex:idx_je_store_idempotency,priority:1" json:"store_id"`
	PeriodID       uuid.UUID  `gorm:"type:uuid;not null;index:idx_je_period" json:"period_id"`
	EntryNumber    string     `gorm:"type:varchar(30);not null" json:"entry_number"`
	EntryDate      time.Time  `gorm:"type:date;not null;index:idx_je_store_date" json:"entry_date"`
	EntryType      string     `gorm:"type:varchar(20);not null" json:"entry_type"`
	SourceType     string     `gorm:"type:varchar(30);index:idx_je_source" json:"source_type"`
	SourceID       *uuid.UUID `gorm:"type:uuid;index:idx_je_source" json:"source_id"`
	IdempotencyKey string     `gorm:"type:varchar(100);not null;uniqueIndex:idx_je_store_idempotency,priority:2" json:"idempotency_key"`
	Description    string     `gorm:"type:text;not null;default:''" json:"description"`
	Status         string     `gorm:"type:varchar(10);default:'DRAFT';index:idx_je_period" json:"status"`
	ReversalOfID   *uuid.UUID `gorm:"type:uuid" json:"reversal_of_id"`
	ReversedByID   *uuid.UUID `gorm:"type:uuid" json:"reversed_by_id"`
	CreatedBy      *uuid.UUID `gorm:"type:uuid" json:"created_by"`
	PostedAt       *time.Time `gorm:"type:timestamptz" json:"posted_at"`
	CreatedAt      time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt      time.Time  `gorm:"autoUpdateTime" json:"updated_at"`

	Period AccountingPeriod `gorm:"foreignKey:PeriodID" json:"period,omitempty"`
	Store  Store            `gorm:"foreignKey:StoreID" json:"store,omitempty"`
	Lines  []JournalLine    `gorm:"foreignKey:EntryID" json:"lines,omitempty"`
}

// TableName returns the table name for JournalEntry
func (JournalEntry) TableName() string {
	return "journal_entries"
}

// JournalLine represents the journal_lines table (double-entry line).
type JournalLine struct {
	ID        uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID   uuid.UUID       `gorm:"type:uuid;not null;index:idx_jl_account_date" json:"store_id"`
	EntryID   uuid.UUID       `gorm:"type:uuid;not null;index:idx_jl_entry" json:"entry_id"`
	AccountID uuid.UUID       `gorm:"type:uuid;not null;index:idx_jl_account_date" json:"account_id"`
	Debit     decimal.Decimal `gorm:"type:numeric(15,2);not null;default:0" json:"debit"`
	Credit    decimal.Decimal `gorm:"type:numeric(15,2);not null;default:0" json:"credit"`
	Memo      string          `gorm:"type:varchar(255)" json:"memo"`
	CreatedAt time.Time       `gorm:"autoCreateTime" json:"created_at"`

	Account ChartOfAccount `gorm:"foreignKey:AccountID" json:"account,omitempty"`
}

// TableName returns the table name for JournalLine
func (JournalLine) TableName() string {
	return "journal_lines"
}

// Expense is a paid store operating expense with a linked double-entry journal.
type Expense struct {
	ID               uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID          uuid.UUID       `gorm:"type:uuid;not null;index:idx_expenses_store_paid" json:"store_id"`
	ExpenseAccountID uuid.UUID       `gorm:"type:uuid;not null" json:"expense_account_id"`
	PaymentAccountID uuid.UUID       `gorm:"type:uuid;not null" json:"payment_account_id"`
	Amount           decimal.Decimal `gorm:"type:numeric(15,2);not null" json:"amount"`
	Description      string          `gorm:"type:text;not null" json:"description"`
	Vendor           string          `gorm:"type:varchar(150)" json:"vendor"`
	Reference        string          `gorm:"type:varchar(100)" json:"reference"`
	ProofURL         string          `gorm:"type:text" json:"proof_url"`
	Status           string          `gorm:"type:varchar(10);not null;default:'PAID';index:idx_expenses_store_paid" json:"status"`
	PaidAt           time.Time       `gorm:"type:timestamptz;not null" json:"paid_at"`
	JournalEntryID   uuid.UUID       `gorm:"type:uuid;not null;uniqueIndex" json:"journal_entry_id"`
	CreatedBy        *uuid.UUID      `gorm:"type:uuid" json:"created_by"`
	CreatedAt        time.Time       `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt        time.Time       `gorm:"autoUpdateTime" json:"updated_at"`
}

func (Expense) TableName() string { return "expenses" }

// GeneralLedgerEntry is a read-only projection of the general_ledger view.
type GeneralLedgerEntry struct {
	StoreID     uuid.UUID       `gorm:"column:store_id;type:uuid" json:"store_id"`
	AccountID   uuid.UUID       `gorm:"column:account_id;type:uuid" json:"account_id"`
	EntryDate   time.Time       `gorm:"column:entry_date;type:date" json:"entry_date"`
	EntryNumber string          `gorm:"column:entry_number;type:varchar(30)" json:"entry_number"`
	SourceType  string          `gorm:"column:source_type;type:varchar(30)" json:"source_type"`
	SourceID    *uuid.UUID      `gorm:"column:source_id;type:uuid" json:"source_id"`
	Debit       decimal.Decimal `gorm:"column:debit;type:numeric(15,2)" json:"debit"`
	Credit      decimal.Decimal `gorm:"column:credit;type:numeric(15,2)" json:"credit"`
	Memo        string          `gorm:"column:memo;type:varchar(255)" json:"memo"`
	EntryID     uuid.UUID       `gorm:"column:entry_id;type:uuid" json:"entry_id"`
}

// TableName returns the table name for GeneralLedgerEntry
func (GeneralLedgerEntry) TableName() string {
	return "general_ledger"
}

// Supplier is a store-scoped purchasing vendor.
type Supplier struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID   uuid.UUID `gorm:"type:uuid;not null;index:idx_suppliers_store_id" json:"store_id"`
	Code      string    `gorm:"type:varchar(50);not null" json:"code"`
	Name      string    `gorm:"type:varchar(150);not null" json:"name"`
	Email     string    `gorm:"type:varchar(150)" json:"email"`
	Phone     string    `gorm:"type:varchar(50)" json:"phone"`
	Address   string    `gorm:"type:text" json:"address"`
	TaxNumber string    `gorm:"type:varchar(100)" json:"tax_number"`
	IsActive  bool      `gorm:"not null;default:true" json:"is_active"`
	CreatedAt time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (Supplier) TableName() string { return "suppliers" }

// SupplierPrice is the current supplier quote; PO item rows snapshot its terms.
type SupplierPrice struct {
	ID                        uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID                   uuid.UUID       `gorm:"type:uuid;not null;index:idx_supplier_prices_store_id" json:"store_id"`
	SupplierID                uuid.UUID       `gorm:"type:uuid;not null" json:"supplier_id"`
	ProductSKUID              uuid.UUID       `gorm:"type:uuid;column:product_sku_id;not null" json:"product_sku_id"`
	SupplierItemCode          string          `gorm:"type:varchar(100)" json:"supplier_item_code"`
	PurchaseUnit              string          `gorm:"type:varchar(50);not null" json:"purchase_unit"`
	StockUnitsPerPurchaseUnit int32           `gorm:"not null" json:"stock_units_per_purchase_unit"`
	UnitPrice                 decimal.Decimal `gorm:"type:numeric(15,2);not null" json:"unit_price"`
	UpdatedAt                 time.Time       `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SupplierPrice) TableName() string { return "supplier_prices" }

type PurchaseRequest struct {
	ID              uuid.UUID             `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID         uuid.UUID             `gorm:"type:uuid;not null;index:idx_purchase_requests_store_id" json:"store_id"`
	RequestNumber   string                `gorm:"type:varchar(40);not null" json:"request_number"`
	SupplierID      *uuid.UUID            `gorm:"type:uuid" json:"supplier_id,omitempty"`
	RequestedBy     uuid.UUID             `gorm:"type:uuid;not null" json:"requested_by"`
	Status          string                `gorm:"type:varchar(20);not null;default:DRAFT" json:"status"`
	Note            string                `gorm:"type:text" json:"note"`
	SubmittedAt     *time.Time            `gorm:"type:timestamptz" json:"submitted_at,omitempty"`
	ApprovedBy      *uuid.UUID            `gorm:"type:uuid" json:"approved_by,omitempty"`
	ApprovedAt      *time.Time            `gorm:"type:timestamptz" json:"approved_at,omitempty"`
	RejectionReason string                `gorm:"type:text" json:"rejection_reason"`
	CreatedAt       time.Time             `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt       time.Time             `gorm:"autoUpdateTime" json:"updated_at"`
	Items           []PurchaseRequestItem `gorm:"foreignKey:PurchaseRequestID" json:"items,omitempty"`
}

func (PurchaseRequest) TableName() string { return "purchase_requests" }

type PurchaseRequestItem struct {
	ID                uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID           uuid.UUID `gorm:"type:uuid;not null;index:idx_purchase_request_items_store_id" json:"store_id"`
	PurchaseRequestID uuid.UUID `gorm:"type:uuid;not null" json:"purchase_request_id"`
	ProductSKUID      uuid.UUID `gorm:"type:uuid;column:product_sku_id;not null" json:"product_sku_id"`
	RequestedStockQty int32     `gorm:"not null" json:"requested_stock_qty"`
	Note              string    `gorm:"type:text" json:"note"`
	CreatedAt         time.Time `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt         time.Time `gorm:"autoUpdateTime" json:"updated_at"`
}

func (PurchaseRequestItem) TableName() string { return "purchase_request_items" }

type PurchaseOrder struct {
	ID                uuid.UUID           `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID           uuid.UUID           `gorm:"type:uuid;not null;index:idx_purchase_orders_store_id" json:"store_id"`
	PurchaseRequestID uuid.UUID           `gorm:"type:uuid;not null" json:"purchase_request_id"`
	SupplierID        uuid.UUID           `gorm:"type:uuid;not null" json:"supplier_id"`
	PONumber          string              `gorm:"type:varchar(40);not null" json:"po_number"`
	Status            string              `gorm:"type:varchar(24);not null;default:ORDERED" json:"status"`
	OrderedAt         time.Time           `gorm:"type:timestamptz;not null" json:"ordered_at"`
	Note              string              `gorm:"type:text" json:"note"`
	CreatedBy         uuid.UUID           `gorm:"type:uuid;not null" json:"created_by"`
	CreatedAt         time.Time           `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt         time.Time           `gorm:"autoUpdateTime" json:"updated_at"`
	Items             []PurchaseOrderItem `gorm:"foreignKey:PurchaseOrderID" json:"items,omitempty"`
}

func (PurchaseOrder) TableName() string { return "purchase_orders" }

type PurchaseOrderItem struct {
	ID                        uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID                   uuid.UUID       `gorm:"type:uuid;not null;index:idx_purchase_order_items_store_id" json:"store_id"`
	PurchaseOrderID           uuid.UUID       `gorm:"type:uuid;not null" json:"purchase_order_id"`
	ProductSKUID              uuid.UUID       `gorm:"type:uuid;column:product_sku_id;not null" json:"product_sku_id"`
	OrderQty                  int32           `gorm:"not null" json:"order_qty"`
	PurchaseUnit              string          `gorm:"type:varchar(50);not null" json:"purchase_unit"`
	StockUnitsPerPurchaseUnit int32           `gorm:"not null" json:"stock_units_per_purchase_unit"`
	UnitPrice                 decimal.Decimal `gorm:"type:numeric(15,2);not null" json:"unit_price"`
	CreatedAt                 time.Time       `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt                 time.Time       `gorm:"autoUpdateTime" json:"updated_at"`
}

func (PurchaseOrderItem) TableName() string { return "purchase_order_items" }

type GoodsReceipt struct {
	ID              uuid.UUID          `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID         uuid.UUID          `gorm:"type:uuid;not null;index:idx_goods_receipts_store_id" json:"store_id"`
	PurchaseOrderID uuid.UUID          `gorm:"type:uuid;not null" json:"purchase_order_id"`
	ReceiptNumber   string             `gorm:"type:varchar(40);not null" json:"receipt_number"`
	Status          string             `gorm:"type:varchar(12);not null;default:DRAFT" json:"status"`
	ReceivedBy      uuid.UUID          `gorm:"type:uuid;not null" json:"received_by"`
	ReceivedAt      time.Time          `gorm:"type:timestamptz;not null" json:"received_at"`
	Note            string             `gorm:"type:text" json:"note"`
	CreatedAt       time.Time          `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt       time.Time          `gorm:"autoUpdateTime" json:"updated_at"`
	Items           []GoodsReceiptItem `gorm:"foreignKey:GoodsReceiptID" json:"items,omitempty"`
}

func (GoodsReceipt) TableName() string { return "goods_receipts" }

type GoodsReceiptItem struct {
	ID                  uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID             uuid.UUID  `gorm:"type:uuid;not null;index:idx_goods_receipt_items_store_id" json:"store_id"`
	GoodsReceiptID      uuid.UUID  `gorm:"type:uuid;not null" json:"goods_receipt_id"`
	PurchaseOrderItemID uuid.UUID  `gorm:"type:uuid;not null" json:"purchase_order_item_id"`
	ReceivedQty         int32      `gorm:"not null" json:"received_qty"`
	AcceptedQty         int32      `gorm:"not null" json:"accepted_qty"`
	DamagedQty          int32      `gorm:"not null" json:"damaged_qty"`
	BatchNumber         string     `gorm:"type:varchar(100)" json:"batch_number"`
	ExpiryDate          *time.Time `gorm:"type:date" json:"expiry_date,omitempty"`
	CreatedAt           time.Time  `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt           time.Time  `gorm:"autoUpdateTime" json:"updated_at"`
}

func (GoodsReceiptItem) TableName() string { return "goods_receipt_items" }

type SupplierInvoice struct {
	ID            uuid.UUID             `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID       uuid.UUID             `gorm:"type:uuid;not null;index:idx_supplier_invoices_store_id" json:"store_id"`
	SupplierID    uuid.UUID             `gorm:"type:uuid;not null" json:"supplier_id"`
	InvoiceNumber string                `gorm:"type:varchar(100);not null" json:"invoice_number"`
	InvoiceDate   time.Time             `gorm:"type:date;not null" json:"invoice_date"`
	DueDate       *time.Time            `gorm:"type:date" json:"due_date,omitempty"`
	Subtotal      decimal.Decimal       `gorm:"type:numeric(15,2);not null" json:"subtotal"`
	TaxAmount     decimal.Decimal       `gorm:"type:numeric(15,2);not null;default:0" json:"tax_amount"`
	TotalAmount   decimal.Decimal       `gorm:"type:numeric(15,2);not null" json:"total_amount"`
	Status        string                `gorm:"type:varchar(10);not null;default:DRAFT" json:"status"`
	PostedBy      *uuid.UUID            `gorm:"type:uuid" json:"posted_by,omitempty"`
	PostedAt      *time.Time            `gorm:"type:timestamptz" json:"posted_at,omitempty"`
	CreatedAt     time.Time             `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt     time.Time             `gorm:"autoUpdateTime" json:"updated_at"`
	Items         []SupplierInvoiceItem `gorm:"foreignKey:SupplierInvoiceID" json:"items,omitempty"`
}

func (SupplierInvoice) TableName() string { return "supplier_invoices" }

type SupplierInvoiceItem struct {
	ID                 uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID            uuid.UUID       `gorm:"type:uuid;not null;index:idx_supplier_invoice_items_store_id" json:"store_id"`
	SupplierInvoiceID  uuid.UUID       `gorm:"type:uuid;not null" json:"supplier_invoice_id"`
	GoodsReceiptItemID uuid.UUID       `gorm:"type:uuid;not null" json:"goods_receipt_item_id"`
	InvoiceQty         int32           `gorm:"not null" json:"invoice_qty"`
	UnitPrice          decimal.Decimal `gorm:"type:numeric(15,2);not null" json:"unit_price"`
	CreatedAt          time.Time       `gorm:"autoCreateTime" json:"created_at"`
	UpdatedAt          time.Time       `gorm:"autoUpdateTime" json:"updated_at"`
}

func (SupplierInvoiceItem) TableName() string { return "supplier_invoice_items" }

type SupplierPayment struct {
	ID            uuid.UUID                   `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID       uuid.UUID                   `gorm:"type:uuid;not null;index:idx_supplier_payments_store_id" json:"store_id"`
	SupplierID    uuid.UUID                   `gorm:"type:uuid;not null" json:"supplier_id"`
	PaymentMethod string                      `gorm:"type:varchar(30);not null" json:"payment_method"`
	Amount        decimal.Decimal             `gorm:"type:numeric(15,2);not null" json:"amount"`
	Reference     string                      `gorm:"type:varchar(150)" json:"reference"`
	PaidAt        time.Time                   `gorm:"type:timestamptz;not null" json:"paid_at"`
	CreatedBy     uuid.UUID                   `gorm:"type:uuid;not null" json:"created_by"`
	Note          string                      `gorm:"type:text" json:"note"`
	CreatedAt     time.Time                   `gorm:"autoCreateTime" json:"created_at"`
	Allocations   []SupplierPaymentAllocation `gorm:"foreignKey:SupplierPaymentID" json:"allocations,omitempty"`
}

func (SupplierPayment) TableName() string { return "supplier_payments" }

// PurchasingAttachment stores tenant-scoped metadata for an R2 object.
type PurchasingAttachment struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey" json:"id"`
	StoreID     uuid.UUID `gorm:"type:uuid;not null;index:idx_purchasing_attachments_owner,priority:1" json:"store_id"`
	OwnerType   string    `gorm:"type:varchar(24);not null;index:idx_purchasing_attachments_owner,priority:2" json:"owner_type"`
	OwnerID     uuid.UUID `gorm:"type:uuid;not null;index:idx_purchasing_attachments_owner,priority:3" json:"owner_id"`
	ObjectKey   string    `gorm:"type:varchar(500);not null;uniqueIndex" json:"-"`
	FileName    string    `gorm:"type:varchar(255);not null" json:"file_name"`
	ContentType string    `gorm:"type:varchar(100);not null;default:image/webp" json:"content_type"`
	SizeBytes   int64     `gorm:"not null" json:"size_bytes"`
	CreatedBy   uuid.UUID `gorm:"type:uuid;not null" json:"created_by"`
	CreatedAt   time.Time `gorm:"autoCreateTime" json:"created_at"`
}

func (PurchasingAttachment) TableName() string { return "purchasing_attachments" }

type SupplierPaymentAllocation struct {
	ID                uuid.UUID       `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	StoreID           uuid.UUID       `gorm:"type:uuid;not null;index:idx_supplier_payment_allocations_store_id" json:"store_id"`
	SupplierPaymentID uuid.UUID       `gorm:"type:uuid;not null" json:"supplier_payment_id"`
	SupplierInvoiceID uuid.UUID       `gorm:"type:uuid;not null" json:"supplier_invoice_id"`
	Amount            decimal.Decimal `gorm:"type:numeric(15,2);not null" json:"amount"`
	CreatedAt         time.Time       `gorm:"autoCreateTime" json:"created_at"`
}

func (SupplierPaymentAllocation) TableName() string { return "supplier_payment_allocations" }
