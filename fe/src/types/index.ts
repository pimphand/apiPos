// Base types
export interface PaginationParams {
  page: number;
  per_page: number;
}

export interface PaginationResponse {
  total_count: number;
  page: number;
  per_page: number;
}

// Auth types
export interface User {
  id: string;
  username: string;
  email: string;
  full_name: string;
  role_id: string;
  role_name?: string;
  store_id: string;
  is_active: boolean;
  /** Actual permissions granted to this user's role from the backend. */
  permissions?: string[];
  created_at?: string;
  updated_at?: string;
}

export interface LoginRequest {
  username: string;
  password: string;
}

export interface LoginResponse {
  access_token: string;
  refresh_token: string;
  expires_at: number;
  user: User;
}

export interface RegisterRequest {
  username: string;
  email: string;
  password: string;
  full_name: string;
  store_name: string;
}

export interface RefreshTokenRequest {
  refresh_token: string;
}

export interface RefreshTokenResponse {
  access_token: string;
  refresh_token: string;
  expires_at: number;
}

export interface LogoutResponse {
  success: boolean;
  message: string;
}

// Category types
export interface Category {
  id: string;
  name: string;
  description: string;
  is_active: boolean;
  created_at: string;
  updated_at: string;
}

export interface CreateCategoryRequest {
  name: string;
  description?: string;
}

export interface UpdateCategoryRequest {
  name?: string;
  description?: string;
  is_active?: boolean;
}

export interface ListCategoriesResponse extends PaginationResponse {
  categories: Category[];
}

// Product types
export interface Product {
  id: string;
  name: string;
  kds_station: 'BAR' | 'KITCHEN';
  description: string;
  image_url: string;
  category_id: string;
  category_name?: string;
  cost_price: number;
  selling_price: number;
  stock: number;
  minimum_stock: number;
  is_active: boolean;
  sku_count?: number;
  skus?: ProductSKU[];
  created_at: string;
  updated_at: string;
}

export interface ProductSKU {
  id: string;
  product_id: string;
  sku: string;
  barcode: string;
  variant: string;
  color: string;
  size: string;
  unit: string;
  cost_price: number;
  selling_price: number;
  stock: number;
  stock_tracking_mode: 'DIRECT' | 'RECIPE';
  is_ingredient: boolean;
  minimum_stock: number;
  weight: number;
  volume: number;
  expiry_date?: string;
  batch_number: string;
  location: string;
  image_url: string;
  is_active: boolean;
  metadata?: Record<string, string>;
  created_at: string;
  updated_at: string;
}

export interface CreateProductRequest {
  name: string;
  kds_station?: 'BAR' | 'KITCHEN';
  description?: string;
  category_id: string;
  cost_price: number;
  selling_price: number;
  stock: number;
  minimum_stock?: number;
  sku?: string;
  barcode?: string;
  variant?: string;
  color?: string;
  size?: string;
  unit?: string;
  weight?: number;
  volume?: number;
  batch_number?: string;
  location?: string;
  sku_updates?: ProductSKUUpdate[];
}

export interface UpdateProductRequest {
  name?: string;
  kds_station?: 'BAR' | 'KITCHEN';
  description?: string;
  category_id?: string;
  cost_price?: number;
  selling_price?: number;
  minimum_stock?: number;
  is_active?: boolean;
  sku_updates?: ProductSKUUpdate[];
  sku_ids_to_delete?: string[];
}

export interface ProductSKUUpdate {
  id?: string;
  sku: string;
  barcode?: string;
  variant?: string;
  color?: string;
  size?: string;
  unit?: string;
  cost_price?: number;
  selling_price?: number;
  stock?: number;
  minimum_stock?: number;
  weight?: number;
  volume?: number;
  expiry_date?: string;
  batch_number?: string;
  location?: string;
  image_url?: string;
  is_active?: boolean;
  metadata?: Record<string, string>;
  stock_tracking_mode?: 'DIRECT' | 'RECIPE';
  is_ingredient?: boolean;
  recipe_ingredients?: Array<{ ingredient_sku_id: string; quantity: number }>;
}

export interface ListProductsResponse extends PaginationResponse {
  products: Product[];
}

export interface ImportResult {
  total: number;
  imported: number;
  skipped?: number;
  failed: number;
  errors?: { row: number; msg: string }[];
}

export interface ImportPreview {
  total: number;
  valid: number;
  failed: number;
  duplicate_skus: string[];
  existing_skus: string[];
  stock_overwrite_count: number;
  rows: { row: number; name: string; sku: string; status: string; message?: string; stock_will_be_overwritten?: boolean }[];
}

// Customer types
export interface Customer {
  id: string;
  code: string;
  name: string;
  email: string;
  phone: string;
  address: string;
  is_active: boolean;
  created_at: string;
  updated_at: string;
}

export interface CreateCustomerRequest {
  code: string;
  name: string;
  email?: string;
  phone?: string;
  address?: string;
}

export interface UpdateCustomerRequest {
  code?: string;
  name?: string;
  email?: string;
  phone?: string;
  address?: string;
  is_active?: boolean;
}

export interface ListCustomersResponse extends PaginationResponse {
  customers: Customer[];
}

// Sale types
export interface Sale {
  id: string;
  invoice_number: string;
  store_id: string;
  store_name?: string;
  cashier_id: string;
  cashier_name?: string;
  customer_id: string;
  customer_name?: string;
  table_no?: string;
  table_id?: string;
  order_channel?: string;
  discount_type?: string;
  tax_rate?: number;
  service_charge?: number;
  service_charge_rate?: number;
  cancel_reason?: string;
  refund_reason?: string;
  subtotal: number;
  discount: number;
  tax: number;
  grand_total: number;
  status: 'PENDING' | 'PAID' | 'CANCELLED' | 'REFUNDED';
  order_source?: string;
  item_count?: number;
  notes?: string;
  created_at: string;
  updated_at: string;
}

export interface SaleItem {
  id: string;
  sale_id: string;
  product_id: string;
  product_name?: string;
  sku_id?: string;
  sku_code?: string;
  variant?: string;
  quantity: number;
  unit_price: number;
  discount: number;
  subtotal: number;
  created_at: string;
}

export interface CreateSaleRequest {
  store_id: string;
  customer_id?: string;
  // Customer can also be given by name only (cashier types the name). The
  // backend reuses an existing customer with the same name in the store, or
  // creates one — never a duplicate for an existing name.
  customer_name?: string;
  order_channel?: 'DINE_IN' | 'TAKEAWAY' | 'DELIVERY' | 'OTHER';
  table_id?: string;
  items: SaleItemInput[];
  discount?: number;
  discount_type?: 'AMOUNT' | 'PERCENT';
  tax_rate?: number;
  payment_method: string;
  amount_paid: number;
  payments?: { payment_method: string; amount: number; reference?: string }[];
  payment_reference?: string;
  notes?: string;
}

export interface SaleItemInput {
  product_id: string;
  sku_id?: string;
  quantity: number;
  unit_price: number;
  discount?: number;
}

export interface SaleDetailResponse {
  sale: Sale;
  items: SaleItem[];
  payments: Payment[];
  amount_paid: number;
  change: number;
}

export interface ListSalesResponse extends PaginationResponse {
  sales: Sale[];
}

// POS hold order types (docs/pos-hold-order.md)
/** One snapshot cart line at the moment the order was held. */
export interface HeldOrderItem {
  product_id: string;
  sku_id: string;
  name: string; // product name snapshot (display only)
  sku_code: string; // SKU/variant code snapshot (display only)
  barcode?: string; // barcode snapshot for the struk (show_item_barcode)
  unit_price: number; // selling price AT hold time (R7)
  quantity: number;
  stock: number; // stock at hold time (snapshot reference)
  original_stock: number; // same as stock — kept to match CartItem shape
}

export interface HeldOrder {
  id: string;
  store_id: string; // local tenancy scope (R11)
  user_id: string; // cashier scope (R11)
  username: string;
  label: string; // e.g. "Hold #1 · Budi" (display in list)
  items: HeldOrderItem[];
  discount: number; // cart discount snapshot
  discount_type?: 'AMOUNT' | 'PERCENT';
  tax_rate: number; // cart tax-rate snapshot
  service_charge_rate?: number;
  service_charge_taxable?: boolean;
  order_channel?: OrderChannel;
  table_id?: string;
  customer_id: string; // '' = walk-in
  customer_name?: string;
  created_at: string;
  updated_at: string;
}

/** Shape persisted in localStorage (pos.held_orders.v1). */
export interface HeldOrderStore {
  version: number;
  holds: HeldOrder[];
}

// Offline sales + sync (docs/pos-offline-sync.md)
/** One display line snapshotted when a sale was queued offline. */
export interface OfflineSaleItem {
  name: string;
  sku_code: string;
  quantity: number;
  unit_price: number;
}

/** Locally computed totals of an offline sale (server recomputes on sync). */
export interface OfflineSaleTotals {
  subtotal: number;
  discount: number;
  tax: number;
  total: number;
  paid: number;
}

/** A checkout that could not reach the gateway and waits for sync. */
export interface OfflineSaleRecord {
  id: string;
  store_id: string;
  user_id: string;
  username: string;
  created_at: string;
  /** Exact request body replayed against POST /v1/sales. */
  payload: CreateSaleRequest;
  /** Display-only snapshot for the sync page. */
  items: OfflineSaleItem[];
  totals: OfflineSaleTotals;
  customer_name: string;
  payment_method: string;
  tax_rate: number;
  status: 'pending' | 'syncing' | 'failed';
  error?: string;
  attempts: number;
  last_attempt_at?: string;
}

/** Shape persisted in localStorage (pos.offline_queue.v1). */
export interface OfflineQueueStore {
  version: number;
  entries: OfflineSaleRecord[];
}

/** Cached data so the POS stays usable without a connection. */
export interface OfflineSnapshot {
  products?: Product[];
  customers?: Customer[];
  settings?: StoreSettings | null;
  storeInfo?: StoreInfo;
  shift?: CashierShift | null;
  updated_at: string;
}

/** Shape persisted in localStorage (pos.offline_cache.v1). */
export interface OfflineCacheStore {
  version: number;
  stores: Record<string, OfflineSnapshot>;
}

// Payment types
export interface Payment {
  id: string;
  sale_id: string;
  payment_method: 'CASH' | 'CARD' | 'BANK_TRANSFER' | 'QRIS' | 'EWALLET' | 'OTHER';
  amount: number;
  cash_received: number;
  change_amount: number;
  reference: string;
  paid_at: string;
  created_at: string;
}

export interface CreatePaymentRequest {
  sale_id: string;
  payment_method: string;
  amount: number;
  reference?: string;
}

export interface PaymentSummary {
  sale_id: string;
  grand_total: number;
  total_paid: number;
  remaining: number;
  change: number;
  status: 'PENDING' | 'PARTIAL' | 'PAID';
  payments: Payment[];
}

export interface ListPaymentsResponse extends PaginationResponse {
  payments: Payment[];
}

// Cashier Shift types
export interface CashierShift {
  id: string;
  user_id: string;
  user_name?: string;
  store_id: string;
  store_name?: string;
  opening_cash: number;
  closing_cash: number;
  cash_sales: number;
  cash_refund: number;
  cash_in: number;
  cash_out: number;
  review_status: 'NOT_REQUIRED' | 'PENDING' | 'APPROVED' | 'REJECTED';
  review_note?: string;
  reviewed_by?: string;
  reviewed_at?: string;
  expected_cash: number;
  actual_cash: number;
  cash_difference: number;
  status: 'OPEN' | 'CLOSED';
  opened_at: string;
  closed_at?: string;
  created_at: string;
}

export interface ShiftSummary {
  shift_id: string;
  cashier_name: string;
  store_name: string;
  opening_cash: number;
  cash_sales: number;
  cash_refund: number;
  cash_in: number;
  cash_out: number;
  review_status: 'NOT_REQUIRED' | 'PENDING' | 'APPROVED' | 'REJECTED';
  review_note?: string;
  reviewed_by?: string;
  reviewed_at?: string;
  expected_cash: number;
  actual_cash: number;
  cash_difference: number;
  total_transactions: number;
  total_sales_amount: number;
  status: string;
  opened_at: string;
  closed_at?: string;
  sales: ShiftSale[];
  /** Grand total per payment method, e.g. { CASH: 50000, CARD: 0 }. */
  revenue_by_method?: Record<string, number>;
  items_out_total?: number;
  items_in_total?: number;
}

export interface ShiftSale {
  id: string;
  invoice_number: string;
  grand_total: number;
  payment_method: string;
  created_at: string;
}

/** One row of the insert-only per-item shift ledger (goods OUT/IN). */
export interface ShiftItem {
  id: string;
  shift_id: string;
  sale_id?: string;
  direction: 'OUT' | 'IN';
  item_type: 'PRODUCT' | 'SKU';
  product_id: string;
  product_sku_id?: string;
  product_name: string;
  sku_code?: string;
  variant_label?: string;
  quantity: number;
  unit_price: number;
  discount_amount: number;
  line_amount: number;
  payment_method?: string;
  reference_no?: string;
  created_at: string;
}

export interface ListShiftItemsResponse extends PaginationResponse {
  items: ShiftItem[];
}

export interface ListShiftsResponse extends PaginationResponse {
  shifts: CashierShift[];
}

// Inventory types
export interface InventoryTransaction {
  id: string;
  product_id: string;
  product_sku_id?: string;
  product_name?: string;
  store_id: string;
  store_name?: string;
  type: 'PURCHASE' | 'SALE' | 'RETURN' | 'ADJUSTMENT' | 'DAMAGE' | 'TRANSFER';
  quantity: number;
  reference_type: string;
  reference_id: string;
  before_stock: number;
  after_stock: number;
  description: string;
  created_by: string;
  creator_name?: string;
  created_at: string;
}

export interface ListTransactionsResponse extends PaginationResponse {
  transactions: InventoryTransaction[];
}

// Report types
export interface DailySalesReport {
  date: string;
  total_sales: number;
  total_amount: number;
}

export interface DailySalesReportResponse {
  reports: DailySalesReport[];
  total_sales: number;
  total_amount: number;
}

export interface SaleReport {
  id: string;
  invoice_number: string;
  store_name: string;
  cashier_name: string;
  customer_name: string;
  subtotal: number;
  discount: number;
  tax: number;
  grand_total: number;
  status: string;
  created_at: string;
}

export interface CashierSalesReport {
  cashier_id: string;
  cashier_name: string;
  total_transactions: number;
  total_amount: number;
}

export interface ProductSalesReport {
  product_id: string;
  product_name: string;
  quantity_sold: number;
  total_amount: number;
}

export interface CategorySalesReport {
  category_id: string;
  category_name: string;
  product_count: number;
  quantity_sold: number;
  total_amount: number;
}

export interface PaymentMethodReport {
  payment_method: string;
  count: number;
  total_amount: number;
}

export interface InventoryReport {
  category_name: string;
  product_count: number;
  total_stock: number;
  total_value: number;
}

export interface LowStockReport {
  product_id: string;
  product_name: string;
  category_name: string;
  current_stock: number;
  minimum_stock: number;
  deficit: number;
}

// Accounting types (financial statements — merged into /reports)
export interface AccountingStatementLine {
  account_code: string;
  account_name: string;
  account_type: string;
  debit: string;
  credit: string;
  balance: string;
  prior_balance: string;
  delta: string;
  is_subtotal: boolean;
  is_total: boolean;
}

export interface AccountingValidationWarning {
  code: string;
  severity: string;
  message: string;
  account_code: string;
  expected: string;
  actual: string;
}

export interface AccountingStatementResponse {
  title: string;
  start_date: string;
  end_date: string;
  lines: AccountingStatementLine[];
  total_debit: string;
  total_credit: string;
  total_balance: string;
  warnings: AccountingValidationWarning[];
  generated_at: string;
}

export interface AccountingLedgerLine {
  entry_date: string;
  entry_number: string;
  source_type: string;
  source_id: string;
  debit: string;
  credit: string;
  balance: string;
  memo: string;
  entry_id: string;
}

export interface AccountingLedgerResponse {
  lines: AccountingLedgerLine[];
  total_count: number;
  page: number;
  per_page: number;
  running_balance: string;
}

export interface AccountingJournalLine {
  id: string;
  account_id: string;
  account_code: string;
  account_name: string;
  debit: string;
  credit: string;
  memo: string;
}

export interface AccountingJournal {
  id: string;
  entry_number: string;
  entry_date: string;
  entry_type: string;
  source_type: string;
  source_id: string;
  description: string;
  status: string;
  reversal_of_id: string;
  reversed_by_id: string;
  created_at: string;
  lines: AccountingJournalLine[];
}

export interface AccountingJournalListResponse {
  journals: AccountingJournal[];
  total_count: number;
  page: number;
  per_page: number;
}

export interface AccountingAccount {
  id: string;
  code: string;
  name: string;
  account_type: string;
  normal_balance: string;
  parent_id: string;
  is_cash_equiv: boolean;
  is_active: boolean;
  created_at: string;
  store_id: string;
}

export interface AccountingAccountListResponse {
  accounts: AccountingAccount[];
  total_count: number;
  page: number;
  per_page: number;
}

export interface AccountingExpense {
  id: string;
  expense_account_id: string;
  expense_account_name: string;
  payment_account_id: string;
  payment_account_name: string;
  amount: string;
  description: string;
  vendor: string;
  reference: string;
  proof_url: string;
  status: string;
  paid_at: string;
  journal_entry_id: string;
  created_at: string;
  store_id: string;
}

export interface AccountingExpenseListResponse {
  expenses: AccountingExpense[];
  total_count: number;
  page: number;
  per_page: number;
}

export interface AccountingPeriod {
  id: string;
  period_name: string;
  start_date: string;
  end_date: string;
  status: string;
  closed_at: string;
}

export interface AccountingValidateResponse {
  warnings: AccountingValidationWarning[];
  generated_at: string;
}

// Role types
export interface Role {
  id: string;
  store_id: string;
  name: string;
  description: string;
  created_at: string;
  updated_at: string;
}

export interface Permission {
  id: string;
  name: string;
  resource: string;
  action: string;
  description: string;
  created_at: string;
  updated_at: string;
}

// Activity Log types
export interface ActivityLog {
  id: string;
  user_id: string;
  username: string;
  action: string;
  resource: string;
  resource_id: string;
  description: string;
  ip_address: string;
  user_agent: string;
  metadata: string;
  created_at: string;
  /** Tenant store the activity belongs to (empty for system-level actions). */
  store_id?: string;
  store_name?: string;
}

// Store types (superadmin)
export interface Store {
  id: string;
  name: string;
  address: string;
  phone: string;
  is_active: string;   // "true" | "false" (string from proto)
  is_verified: string; // "true" | "false" (string from proto)
  created_at: string;
  updated_at: string;
}

// Per-store settings (docs/pos-store-settings.md)
export interface StoreSettings {
  store_id: string;
  tax_rate: number; // default tax % for new POS carts
  service_charge_rate: number;
  service_charge_taxable: boolean;
  max_discount_rate: number;
  receipt_header: string;
  receipt_footer: string;
  // Footer text alignment: 'left' | 'center' | 'right' (empty = center).
  receipt_footer_align: string;
  show_store_name: boolean;
  show_store_contact: boolean;
  show_cashier: boolean;
  show_customer: boolean;
  show_item_sku: boolean;
  show_item_barcode: boolean;
  show_discount: boolean;
  show_tax: boolean;
  show_payment: boolean;
  show_change: boolean;
  show_kitchen_print: boolean;
  /** Whether self ordering (dine-in via QR table) is enabled for the store. */
  self_order_enabled: boolean;
  payment_methods: StorePaymentMethodSetting[];
  updated_by: string;
  updated_at: string;
}

export interface StorePaymentMethodSetting {
  code: 'CASH' | 'CARD' | 'BANK_TRANSFER' | 'QRIS' | 'OTHER';
  enabled: boolean;
  available: boolean;
  requires_gateway: boolean;
  account_id: string;
}

// Order channel / jenis channel di POS
// Nanti bisa dipetakan ke kolom `order_channel` / `order_type` bila backend
// pernah migrasi; saat ini hanya dipakai di sisi FE.
export type OrderChannel = 'dinein' | 'takeaway' | 'delivery' | 'other';

export const ORDER_CHANNEL_LABELS: Record<OrderChannel, string> = {
  dinein: 'Dine-in',
  takeaway: 'Take-away',
  delivery: 'Delivery',
  other: 'Other',
};

// Editable identity block of the user's store (settings page)
export interface StoreInfo {
  name: string;    // read-only
  address: string;
  phone: string;
  time_zone: string;
}

// Self order (dine-in via QR table — docs/pos-self-order.md) ---------------
/** A dine-in table managed in the admin panel (self ordering). */
export interface Table {
  id: string;
  store_id: string;
  code: string;
  name: string;
  /** Relative URL "/o/<qr_token>" used to render/print the QR. */
  qr_url: string;
  is_active: boolean;
  created_at: string;
  updated_at: string;
}

export interface ListTablesResponse extends PaginationResponse {
  tables: Table[];
}

export interface CreateTableRequest {
  code: string;
  name?: string;
}

export interface UpdateTableRequest {
  code?: string;
  name?: string;
  is_active?: boolean;
}

/** Public (unauthenticated) self-order flow types. */
export interface PublicTableInfo {
  id: string;
  store_id: string;
  store_name: string;
  code: string;
  name: string;
  self_order_enabled: boolean;
  qris_available: boolean;
  cashier_payment_available: boolean;
  store_address: string;
}

export interface PublicCategory {
  id: string;
  name: string;
}

export interface PublicVariant {
  sku_id: string;
  sku_code: string;
  variant: string;
  color: string;
  size: string;
  selling_price: number;
  available: boolean;
  image_url: string;
}

export interface PublicProduct {
  id: string;
  name: string;
  description: string;
  category_id: string;
  category_name: string;
  image_url: string;
  available: boolean;
  selling_price: number;
  variants: PublicVariant[];
}

export interface PublicMenu {
  store_name: string;
  table_code: string;
  table_name: string;
  tax_rate: number;
  service_charge_rate: number;
  service_charge_taxable: boolean;
  categories: PublicCategory[];
  products: PublicProduct[];
}

export interface SelfOrder {
  id: string;
  invoice_number: string;
  store_id: string;
  table_id: string;
  table_no: string;
  status: 'PENDING' | 'PAID' | 'CANCELLED' | 'REFUNDED';
  order_status: string;
  order_source: string;
  cashier_payment_requested: boolean;
  customer_name: string;
  subtotal: number;
  discount: number;
  tax: number;
  grand_total: number;
  order_token: string;
  created_at: string;
  updated_at: string;
}

export interface CreatePublicOrderRequest {
  table_token: string;
  items: { product_id: string; product_sku_id: string; quantity: number }[];
  customer_name: string;
  customer_phone: string;
  notes?: string;
}

export interface PayPublicOrderRequest {
  order_token: string;
  payment_method: string;
  reference?: string;
}

// Error types
export interface ApiError {
  code: string;
  message: string;
  status?: number;
}
