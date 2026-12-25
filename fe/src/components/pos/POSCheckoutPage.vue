<script setup lang="ts">
import { ref, computed, watch, onMounted, onUnmounted } from 'vue';
import { productService } from '@/services/product';
import { customerService } from '@/services/customer';
import { saleService } from '@/services/sale';
import { cashierService } from '@/services/cashier';
import { settingsService } from '@/services/settings';
import { paymentService, type GatewayCheckout } from '@/services/payment';
import { loadMidtransSnap, paymentReturnURL } from '@/lib/midtransSnap';
import { categoryService } from '@/services/category';
import { tableService } from '@/services/table';
import { useCashierShift } from '@/composables/useCashierShift';
import { useHeldOrders } from '@/composables/useHeldOrders';
import { useUiStore } from '@/stores/ui';
import { useLocaleStore } from '@/stores/locale';
import { usePageGuard } from '@/composables/usePageGuard';
import { apiMessage } from '@/lib/apiError';
import { formatCurrency, formatDateTime } from '@/lib/utils';
import { HOLD_LIMIT } from '@/lib/posHold';
import { enqueueOfflineSale, isOfflineError, isOnline as hasNetwork } from '@/lib/offlineQueue';
import { loadOfflineSnapshot, saveOfflineSnapshot } from '@/lib/offlineCache';
import { useOfflineQueueCount } from '@/composables/useOfflineQueueCount';
import { realtime, RealtimeEventType, type RealtimeEvent } from '@/lib/realtime';
import { notifyNative } from '@/lib/platform';
import {
  playSelfOrderSound,
  unlockSelfOrderAudio,
} from '@/lib/selfOrderSound';
import type {
  Category,
  Product,
  ProductSKU,
  Customer,
  CreateSaleRequest,
  ShiftItem,
  ShiftSummary,
  HeldOrder,
  HeldOrderItem,
  SaleDetailResponse,
  StoreSettings,
  StoreInfo,
  OrderChannel,
  Table,
} from '@/types';
import { ORDER_CHANNEL_LABELS } from '@/types';
import { RefreshCw, WifiOff } from '@lucide/vue';
import type { ReceiptData, ReceiptLine } from '@/components/pos/PosReceiptPaper.vue';
import DashboardShell from '@/components/layout/DashboardShell.vue';
import PosCartCard from '@/components/pos/PosCartCard.vue';
import PosPaymentDialog from '@/components/pos/PosPaymentDialog.vue';
import PosReceiptDialog from '@/components/pos/PosReceiptDialog.vue';
import PosOrderChannelSelector from '@/components/pos/PosOrderChannelSelector.vue';
import PosProductBrowser from '@/components/pos/PosProductBrowser.vue';
import PosShiftDialogs from '@/components/pos/PosShiftDialogs.vue';
import PosShiftStatusBar from '@/components/pos/PosShiftStatusBar.vue';
import SelfOrderOrdersInbox from '@/components/pos/SelfOrderOrdersInbox.vue';
import Button from '@/components/ui/button/Button.vue';
import Input from '@/components/ui/input/Input.vue';
import Label from '@/components/ui/label/Label.vue';
import Badge from '@/components/ui/badge/Badge.vue';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';


const { isReady, allowed, authStore } = usePageGuard('sales.create');
const ui = useUiStore();
const t = useLocaleStore().t;

// ---- Cashier shift (docs/pos-cashier-shift.md) --------------------------
const {
  currentShift,
  opening,
  closing,
  summary,
  summaryLoading,
  refreshShift,
  loadSummary,
  openShift,
  closeShift,
  ensureShiftOpen,
} = useCashierShift();

/** Gates the very first paint until the shift state is resolved. */
const checkingShift = ref(true);

// ---- Offline mode (docs/pos-offline-sync.md) -----------------------------
/** Network hint; the reliable signal is still an UNAVAILABLE API error. */
const isOnline = ref(hasNetwork());
const currentStoreId = computed(() => authStore.currentUser?.store_id ?? '');
/** Unsynced offline sales → badge chip next to the shift status bar. */
const { count: offlineCount } = useOfflineQueueCount();
let offlineNoticeShown = false;

function notifyOfflineOnce() {
  if (offlineNoticeShown) return;
  offlineNoticeShown = true;
  ui.addToast('warning', t('admin.pos.offlineModeActive'));
}

/** Persist what the POS just fetched so a later offline session still works. */
function cacheSnapshot() {
  if (!currentStoreId.value) return;
  saveOfflineSnapshot(currentStoreId.value, {
    products: rawSearchResults.value,
    customers: customers.value,
    settings: settings.value,
    storeInfo: storeInfo.value,
    shift: currentShift.value,
  });
}

/** Restore the last data this device received. Returns false when empty. */
function applyCachedSnapshot(): boolean {
  const snapshot = loadOfflineSnapshot(currentStoreId.value);
  if (!snapshot) return false;
  if (snapshot.products?.length) rawSearchResults.value = snapshot.products;
  if (snapshot.customers?.length) customers.value = snapshot.customers;
  if (snapshot.settings) settings.value = snapshot.settings;
  if (snapshot.storeInfo) storeInfo.value = snapshot.storeInfo;
  currentShift.value = snapshot.shift ?? null;
  return true;
}

/** Template refs to the child views that own the shift-dialog / product UI. */
const shiftDialogsRef = ref<InstanceType<typeof PosShiftDialogs> | null>(null);
const productBrowserRef = ref<InstanceType<typeof PosProductBrowser> | null>(null);

async function refreshLive() {
  // Offline refresh would wipe the cached OPEN shift; keep the last state.
  if (!isOnline.value) return;
  await refreshShift();
  if (currentShift.value) {
    await loadSummary();
  }
  cacheSnapshot();
}

/** PosShiftDialogs → open the shift; refreshes POS state on success. */
async function handleOpenShift(openingCash: number): Promise<boolean> {
  try {
    await openShift(openingCash);
    ui.addToast('success', t('posShift.toastOpened'));
    await refreshLive();
    searchProducts(); // product list only renders while a shift is open
    return true;
  } catch (err) {
    ui.addToast('error', apiMessage(err));
    return false;
  }
}

/** PosShiftDialogs → close the shift (composable handles idempotency). */
async function handleCloseShift(
  shiftId: string,
  actualCash: number,
  closingCash: number
): Promise<ShiftSummary> {
  return closeShift(shiftId, actualCash, closingCash);
}

async function handleCashMovement(input: { shiftId: string; type: 'IN' | 'OUT'; amount: number; reason: string; reference: string }) {
  await cashierService.recordCashMovement({
    shift_id: input.shiftId, type: input.type, amount: input.amount,
    reason: input.reason, reference: input.reference || undefined,
  });
  ui.addToast('success', t('posShift.cashMovementSaved'));
  await loadSummary(input.shiftId);
  cacheSnapshot();
}

/** PosShiftDialogs → OUT/IN item ledger rows for the close dialog. */
async function handleFetchShiftItems(
  shiftId: string
): Promise<{ out: ShiftItem[]; in: ShiftItem[] }> {
  try {
    const [outRes, inRes] = await Promise.all([
      cashierService.listShiftItems({ id: shiftId, direction: 'OUT', page: 1, per_page: 50 }),
      cashierService.listShiftItems({ id: shiftId, direction: 'IN', page: 1, per_page: 50 }),
    ]);
    return { out: outRes.items ?? [], in: inRes.items ?? [] };
  } catch {
    // Items are auxiliary; ignore failures so the dialogs still work.
    return { out: [], in: [] };
  }
}

// ---- Cart / POS state ----------------------------------------------------
interface CartItem {
  product_id: string;
  sku_id: string;
  name: string;
  sku_code: string;
  /** SKU barcode snapshot so the struk can print it when enabled. */
  barcode?: string;
  unit_price: number;
  quantity: number;
  stock: number;
  original_stock: number;
}

const searchQuery = ref('');
const categoryFilter = ref('all');
const categories = ref<Category[]>([]);
const rawSearchResults = ref<Product[]>([]);
const searching = ref(false);

/** Apply active category filter on top of the fetched product list. */
const searchResults = computed(() => {
  const list = rawSearchResults.value;
  if (categoryFilter.value === 'all' || !categoryFilter.value) return list;
  return list.filter((p) => p.category_id === categoryFilter.value);
});

async function loadCategories() {
  try {
    const res = await categoryService.list({ page: 1, per_page: 100, is_active: 'true' });
    categories.value = res.categories ?? [];
  } catch {
    categories.value = [];
  }
}

async function loadTables() {
  try {
    const res = await tableService.list({ is_active: 'true', page: 1, per_page: 100 });
    tables.value = res.tables ?? [];
  } catch {
    tables.value = [];
  }
}

const cart = ref<CartItem[]>([]);
const discount = ref(0);
const discountType = ref<'AMOUNT' | 'PERCENT'>('AMOUNT');
const taxRate = ref(11);
const tables = ref<Table[]>([]);
const selectedTableId = ref('');
/** Free-text customer name typed by the cashier ('' = walk-in). */
const customerName = ref('');
const customers = ref<Customer[]>([]);
const customersLoading = ref(false);

const paymentOpen = ref(false);
const processing = ref(false);
const pendingSaleForPayment = ref<SaleDetailResponse | null>(null);
const pendingGatewaySale = ref<{
  detail: Awaited<ReturnType<typeof saleService.create>>;
  lines: ReceiptLine[];
  typedName: string;
  notes: string;
} | null>(null);

// ---- Store settings (docs/pos-store-settings.md) -------------------------
const settings = ref<StoreSettings | null>(null);
const gatewayAvailable = ref(false);
const enabledPaymentMethods = computed(() => {
  const methods = settings.value?.payment_methods;
  if (!methods?.length) return ['CASH', 'CARD', 'BANK_TRANSFER', 'OTHER'];
  return methods
    .filter((method) => method.enabled && method.available && (method.code !== 'QRIS' || gatewayAvailable.value))
    .map((method) => method.code);
});
/** Store identity (name/address/phone) from GET /settings — printed on the nota. */
const storeInfo = ref<StoreInfo>({ name: '', address: '', phone: '', time_zone: 'Asia/Jakarta' });
/** Default tax % for fresh carts — from store settings, fallback 11. */
const defaultTaxRate = computed(() => {
  const v = settings.value?.tax_rate;
  return typeof v === 'number' && Number.isFinite(v) ? v : 11;
});

/** Order channel (dine-in / take-away). */
const orderChannel = ref<OrderChannel>('dinein');

/** Last successful sale → receipt/struk dialog after payment. */
const receiptOpen = ref(false);
const lastReceipt = ref<ReceiptData | null>(null);

/** Map payment-method code to a localized label (reuses admin.payments keys). */
const PAY_METHOD_KEYS: Record<string, string> = {
  CASH: 'cash',
  CARD: 'card',
  BANK_TRANSFER: 'bankTransfer',
  QRIS: 'qris',
  EWALLET: 'ewallet',
  MIDTRANS: 'midtrans',
  SPLIT: 'split',
  OTHER: 'other',
};

async function loadStoreSettings() {
  try {
    const res = await settingsService.get();
    settings.value = res.settings;
    storeInfo.value = res.store_info || { name: '', address: '', phone: '' };
    const gateways = await settingsService.listPaymentGateways();
    gatewayAvailable.value = res.settings.payment_methods.some((method) => method.code === 'QRIS' && method.enabled && method.available) &&
      gateways.some((gateway) => gateway.available && gateway.active && gateway.enabled);
    cacheSnapshot();
  } catch {
    // Best-effort only — fall back to the last snapshot, then to the built-in
    // 11% default so checkout never depends on this call succeeding.
    const snapshot = loadOfflineSnapshot(currentStoreId.value);
    settings.value = snapshot?.settings ?? null;
    gatewayAvailable.value = false;
    if (snapshot?.storeInfo) storeInfo.value = snapshot.storeInfo;
  }
}

async function openGatewayCheckout(checkout: GatewayCheckout, onSuccess: () => void = completeGatewaySale) {
  if (!checkout.snap_token || !checkout.snap_js_url || !checkout.client_key) {
    ui.addToast('warning', t('admin.pos.midtransPending'));
    return;
  }
  await loadMidtransSnap(checkout.snap_js_url, checkout.client_key);
  const snap = (window as any).snap;
  if (!snap?.pay) throw new Error('QRIS checkout is unavailable');
  const returnURL = (result: 'failure' | 'pending') => paymentReturnURL(result, { attempt_id: checkout.attempt_id });
  snap.pay(checkout.snap_token, {
    onSuccess,
    onPending: () => { window.location.assign(returnURL('pending')); },
    onError: () => { window.location.assign(returnURL('failure')); },
    onClose: () => ui.addToast('warning', t('admin.pos.midtransClosed')),
  });
}

function completeGatewaySale() {
  paymentOpen.value = false;
  pendingGatewaySale.value = null;
  clearCart();
  ui.addToast('success', t('admin.pos.midtransSuccess'));
  void searchProducts();
  void loadSummary();
}

async function resumeGatewayPayment() {
  const url = new URL(window.location.href);
  const attemptID = url.searchParams.get('attempt_id');
  if (!attemptID) return;

  window.history.replaceState(window.history.state, '', `${url.pathname}${url.hash}`);
  try {
    if (!await authStore.restoreSession()) throw new Error(t('paymentReturn.loginRequired'));
    const checkout = await paymentService.getGatewayCheckoutStatus(attemptID);
    if (checkout.status === 'PAID') completeGatewaySale();
    else if (['FAILED', 'EXPIRED', 'CANCELLED', 'REFUNDED'].includes(checkout.status)) {
      ui.addToast('error', t('admin.pos.midtransFailed'));
    } else {
      ui.addToast('warning', t('admin.pos.midtransPending'));
    }
  } catch (err) {
    ui.addToast('error', err instanceof Error ? err.message : apiMessage(err));
  }
}

async function startPendingGatewayPayment(pending: NonNullable<typeof pendingGatewaySale.value>) {
  await startGatewayCheckout(pending.detail.sale.id);
}

async function startGatewayCheckout(saleID: string, onSuccess: () => void = completeGatewaySale) {
  const checkout = await paymentService.createGatewayCheckout({ sale_id: saleID });
  if (checkout.status === 'PAID') {
    onSuccess();
    return;
  }
  await openGatewayCheckout(checkout, onSuccess);
}

async function startSelfOrderGatewayCheckout(saleID: string, onSuccess: () => void) {
  await startGatewayCheckout(saleID, onSuccess);
}

const subtotal = computed(() => pendingSaleForPayment.value?.sale.subtotal ?? cart.value.reduce((sum, item) => sum + item.unit_price * item.quantity, 0));
const discountAmount = computed(() => pendingSaleForPayment.value?.sale.discount ?? (discountType.value === 'PERCENT' ? subtotal.value * discount.value / 100 : discount.value));
const netSubtotal = computed(() => Math.max(0, subtotal.value - discountAmount.value));
const serviceChargeRate = computed(() => pendingSaleForPayment.value?.sale.service_charge_rate ?? settings.value?.service_charge_rate ?? 0);
const serviceChargeAmount = computed(() => pendingSaleForPayment.value?.sale.service_charge ?? netSubtotal.value * serviceChargeRate.value / 100);
const taxAmount = computed(() => pendingSaleForPayment.value?.sale.tax ?? Math.round((netSubtotal.value + (settings.value?.service_charge_taxable ? serviceChargeAmount.value : 0)) * (defaultTaxRate.value / 100)));
const grandTotal = computed(() => pendingSaleForPayment.value?.sale.grand_total ?? netSubtotal.value + serviceChargeAmount.value + taxAmount.value);
const paymentDue = computed(() => Math.max(0, Math.round((grandTotal.value - (pendingSaleForPayment.value?.amount_paid ?? 0)) * 100) / 100));
/** SKU → total quantity in the cart (live stock badges in PosProductBrowser). */
const cartQuantities = computed(() => {
  const quantities: Record<string, number> = {};
  for (const i of cart.value) quantities[i.sku_id] = (quantities[i.sku_id] ?? 0) + i.quantity;
  return quantities;
});

async function searchProducts() {
  const q = searchQuery.value.trim();
  searching.value = true;
  try {
    if (!q) {
      const res = await productService.list({ page: 1, per_page: 100, get_sku: true });
      rawSearchResults.value = res.products ?? [];
    } else {
      const res = await productService.search({ name: q, page: 1, per_page: 100, get_sku: true });
      let list = res.products ?? [];
      // Single search box: if name search finds nothing, try barcode/SKU code
      // so scanning or typing a code in the same field still works.
      if (list.length === 0) {
        try {
          let sku: ProductSKU;
          try {
            sku = await productService.getSKUByBarcode(q);
          } catch {
            sku = await productService.getSKUBySKU(q);
          }
          const product = await productService.get(sku.product_id, true);
          list = [product];
        } catch {
          // no code match either — keep empty list
        }
      }
      rawSearchResults.value = list;
    }
    cacheSnapshot();
  } catch (err) {
    if (isOfflineError(err) || !isOnline.value) {
      // Keep selling from the last catalogue this device received.
      const snapshot = loadOfflineSnapshot(currentStoreId.value);
      const cached = snapshot?.products ?? [];
      const qLower = q.toLowerCase();
      rawSearchResults.value = qLower
        ? cached.filter(
            (p) =>
              p.name.toLowerCase().includes(qLower) ||
              (p.skus ?? []).some(
                (s) =>
                  s.sku.toLowerCase().includes(qLower) ||
                  (s.barcode || '').toLowerCase().includes(qLower)
              )
          )
        : cached;
      notifyOfflineOnce();
    } else {
      ui.addToast('error', apiMessage(err));
      rawSearchResults.value = [];
    }
  } finally {
    searching.value = false;
  }
}

/** Find a product/SKU in the cached catalogue. */
function findCachedSku(code: string): { product: Product; sku: ProductSKU } | null {
  const snapshot = loadOfflineSnapshot(currentStoreId.value);
  const products = rawSearchResults.value.length > 0 ? rawSearchResults.value : snapshot?.products ?? [];
  for (const product of products) {
    for (const sku of product.skus ?? []) {
      if (sku.barcode === code || sku.sku === code) return { product, sku };
    }
  }
  return null;
}

function addToCart(product: Product, sku?: ProductSKU) {
  const skuData = sku ?? product.skus?.[0];
  if (!skuData) return;

  // Inactive products/SKUs must not be sellable.
  if (!product.is_active || !skuData.is_active) {
    ui.addToast('error', t('admin.pos.toastUnavailable', { name: product.name }));
    return;
  }

  // Calculate remaining stock for this SKU (original stock minus what's already in cart)
  const inCart = cart.value.filter(i => i.sku_id === skuData.id).reduce((sum, i) => sum + i.quantity, 0);
  const remaining = skuData.stock - inCart;
  if (remaining <= 0) {
    ui.addToast('error', t('admin.pos.toastStockIssue', { name: product.name }));
    return;
  }

  const existing = cart.value.find(i => i.sku_id === skuData.id);
  if (existing) {
    existing.quantity++;
  } else {
    cart.value.push({
      product_id: product.id,
      sku_id: skuData.id,
      name: product.name,
      sku_code: skuData.sku,
      barcode: skuData.barcode || undefined,
      unit_price: skuData.selling_price,
      quantity: 1,
      stock: skuData.stock,
      original_stock: skuData.stock,
    });
  }
}

function updateQty(item: CartItem, delta: number) {
  const newQty = item.quantity + delta;
  if (newQty <= 0) {
    cart.value = cart.value.filter(i => i.sku_id !== item.sku_id);
  } else if (newQty <= item.stock) {
    item.quantity = newQty;
  } else {
    ui.addToast('error', t('admin.pos.toastStockIssue', { name: item.name }));
  }
}

function removeItem(item: CartItem) {
  cart.value = cart.value.filter(i => i.sku_id !== item.sku_id);
  ui.addToast('success', t('admin.pos.toastRemoved'));
}

function clearCart() {
  cart.value = [];
  discount.value = 0;
  discountType.value = 'AMOUNT';
  taxRate.value = defaultTaxRate.value;
  customerName.value = '';
  orderChannel.value = 'dinein';
  selectedTableId.value = '';
}

function clearPendingSaleQuery() {
  const url = new URL(window.location.href);
  url.searchParams.delete('pending_sale_id');
  window.history.replaceState(window.history.state, '', `${url.pathname}${url.search}${url.hash}`);
}

async function loadPendingSaleFromURL() {
  const saleID = new URL(window.location.href).searchParams.get('pending_sale_id');
  if (!saleID) return;
  try {
    const detail = await saleService.get(saleID);
    if (detail.sale.status !== 'PENDING') {
      clearPendingSaleQuery();
      const statusKey = `admin.sales.status${detail.sale.status.charAt(0)}${detail.sale.status.slice(1).toLowerCase()}`;
      ui.addToast('warning', t(statusKey));
      return;
    }
    if (detail.sale.order_source === 'SELF_ORDER') {
      clearPendingSaleQuery();
      ui.addToast('warning', t('admin.sales.pendingSelfOrderUseInbox'));
      return;
    }
    pendingSaleForPayment.value = detail;
    cart.value = detail.items.map((item) => ({
      product_id: item.product_id,
      sku_id: item.sku_id || item.product_id,
      name: item.product_name || item.product_id,
      sku_code: [item.sku_code, item.variant].filter(Boolean).join(' · '),
      unit_price: item.unit_price,
      quantity: item.quantity,
      stock: item.quantity,
      original_stock: item.quantity,
    }));
    discount.value = detail.sale.discount;
    discountType.value = detail.sale.discount_type === 'PERCENT' ? 'PERCENT' : 'AMOUNT';
    taxRate.value = detail.sale.tax_rate ?? defaultTaxRate.value;
    orderChannel.value = detail.sale.order_channel === 'TAKEAWAY' ? 'takeaway' : detail.sale.order_channel === 'DELIVERY' ? 'delivery' : detail.sale.order_channel === 'OTHER' ? 'other' : 'dinein';
    selectedTableId.value = detail.sale.table_id ?? '';
    customerName.value = detail.sale.customer_name || '';
  } catch (error) {
    clearPendingSaleQuery();
    ui.addToast('error', apiMessage(error));
  }
}

// ---- Held orders (docs/pos-hold-order.md) --------------------------------
const heldOrdersApi = useHeldOrders();
const { holds, holdsCount } = heldOrdersApi;

const restoring = ref(false);
/** Single-flight guard so two rapid clicks cannot hold the same cart twice. */
let holdingCart = false;

/** Snapshot of the current cart lines (mirrors CartItem shape). */
const holdableCartItems = computed<HeldOrderItem[]>(() =>
  cart.value.map((i) => ({
    product_id: i.product_id,
    sku_id: i.sku_id,
    name: i.name,
    sku_code: i.sku_code,
    barcode: i.barcode,
    unit_price: i.unit_price,
    quantity: i.quantity,
    stock: i.stock,
    original_stock: i.original_stock,
  }))
);

/**
 * Hold the current cart (R2–R3): snapshot → save → clear cart so the cashier
 * can serve the next customer. Returns false when nothing was held.
 */
async function holdCurrentCart(opts: { silent?: boolean } = {}): Promise<boolean> {
  if (cart.value.length === 0) {
    if (!opts.silent) ui.addToast('error', t('posHold.toastHeldCartEmpty'));
    return false;
  }
  if (holdsCount.value >= HOLD_LIMIT) {
    ui.addToast('error', t('posHold.toastLimit', { limit: HOLD_LIMIT }));
    return false;
  }
  if (holdingCart) return false;
  holdingCart = true;
  try {
    // The typed customer name (if any) travels with the hold so restoring
    // keeps the same name for the next checkout.
    const holdName = customerName.value.trim();
    const n = holdsCount.value + 1;
    const label = holdName
      ? t('posHold.holdLabelWithCustomer', { n, customer: holdName })
      : t('posHold.holdLabel', { n });
    heldOrdersApi.holdCart({
      label,
      items: holdableCartItems.value,
      discount: discount.value,
      discount_type: discountType.value,
      tax_rate: taxRate.value,
      service_charge_rate: settings.value?.service_charge_rate ?? 0,
      service_charge_taxable: settings.value?.service_charge_taxable ?? true,
      order_channel: orderChannel.value,
      table_id: selectedTableId.value,
      customer_id: '',
      customer_name: holdName || undefined,
    });
    clearCart();
    if (!opts.silent) {
      ui.addToast('success', t('posHold.toastHeld'));
    }
    return true;
  } finally {
    holdingCart = false;
  }
}

/**
 * --- Actions triggered by <PosHeldOrders> ------------------------------
 * The component only asks; cart/hold business logic stays here so the POS page
 * remains the single owner of the cart and the shift state.
 */
function handleRestoreHeld(h: HeldOrder) {
  void performRestore(h); // child guarantees the cart is empty here
}

async function handleHoldCurrentAndRestore(h: HeldOrder) {
  const held = await holdCurrentCart({ silent: true });
  if (!held) return; // limit reached — current cart preserved, error toasted
  await performRestore(h);
}

async function handleReplaceAndRestore(h: HeldOrder) {
  clearCart();
  await performRestore(h);
}

function handleDeleteHeld(h: HeldOrder) {
  if (heldOrdersApi.deleteHold(h.id)) {
    ui.addToast('success', t('posHold.toastDeleted'));
  }
}

/**
 * Live stock/availability revalidation before filling the cart (spec §5.6,
 * R6). Best-effort: if the refresh fails (offline), items are restored from
 * the snapshot and the server still validates stock at payment time.
 */
async function resolveRestoredItems(items: HeldOrderItem[]): Promise<{
  items: HeldOrderItem[];
  notices: { type: 'error' | 'warning' | 'info'; text: string }[];
}> {
  const notices: { type: 'error' | 'warning' | 'info'; text: string }[] = [];
  const uniqueProductIds = [...new Set(items.map((i) => i.product_id))];
  const productsById = new Map<string, Product>();
  try {
    const settled = await Promise.allSettled(
      uniqueProductIds.map((id) => productService.get(id, true))
    );
    settled.forEach((res, idx) => {
      if (res.status === 'fulfilled') {
        productsById.set(uniqueProductIds[idx], res.value);
      }
    });
  } catch {
    // No refresh at all → fall back to snapshot below.
  }
  const liveKnown = productsById.size > 0;
  const resolved: HeldOrderItem[] = [];
  for (const it of items) {
    const product = productsById.get(it.product_id);
    const sku = product?.skus?.find((s) => s.id === it.sku_id);
    if (liveKnown && (!product || !sku)) {
      // The product/SKU no longer exists → drop the line (can't be paid).
      notices.push({ type: 'error', text: t('posHold.itemUnavailable', { name: it.name }) });
      continue;
    }
    if (product && sku) {
      if (!product.is_active || !sku.is_active || Number(sku.stock) <= 0) {
        notices.push({ type: 'error', text: t('posHold.itemUnavailable', { name: it.name }) });
        continue;
      }
      const liveStock = Number(sku.stock) || 0;
      if (it.quantity > liveStock) {
        notices.push({
          type: 'warning',
          text: t('posHold.stockAdjusted', {
            name: it.name,
            old: it.quantity,
            new: liveStock,
          }),
        });
      }
      resolved.push({
        ...it,
        barcode: it.barcode || sku.barcode || undefined,
        quantity: Math.min(it.quantity, liveStock),
        stock: liveStock,
        original_stock: liveStock,
      });
      continue;
    }
    // No live data (offline) → restore from snapshot as-is.
    resolved.push({ ...it });
  }
  return { items: resolved, notices };
}

function pushItemsToCart(items: HeldOrderItem[]) {
  for (const it of items) {
    const existing = cart.value.find((i) => i.sku_id === it.sku_id);
    if (existing) {
      existing.quantity += it.quantity;
      existing.barcode ||= it.barcode;
    } else {
      cart.value.push({
        product_id: it.product_id,
        sku_id: it.sku_id,
        name: it.name,
        sku_code: it.sku_code,
        barcode: it.barcode,
        unit_price: it.unit_price,
        quantity: it.quantity,
        stock: it.stock,
        original_stock: it.original_stock,
      });
    }
  }
}

async function performRestore(h: HeldOrder) {
  restoring.value = true;
  try {
    const order = heldOrdersApi.restoreHold(h.id);
    if (!order) return; // already restored/removed in another tab
    const { items, notices } = await resolveRestoredItems(order.items);
    for (const n of notices) ui.addToast(n.type, n.text);
    pushItemsToCart(items);
    discount.value = order.discount || 0;
    discountType.value = order.discount_type || 'AMOUNT';
    taxRate.value = order.tax_rate;
    orderChannel.value = order.order_channel || 'dinein';
    selectedTableId.value = order.table_id || '';
    // Holds saved before the name-input era only carry customer_id — resolve
    // its name (best-effort) so the field isn't silently blanked.
    customerName.value =
      order.customer_name ||
      customers.value.find((c) => c.id === order.customer_id)?.name ||
      '';
    ui.addToast('success', t('posHold.toastRestored'));
  } finally {
    restoring.value = false;
  }
}

function openPayment() {
  if (cart.value.length === 0) return;
  if (pendingSaleForPayment.value && !isOnline.value) {
    ui.addToast('error', t('admin.pos.pendingSaleRequiresOnline'));
    return;
  }
  paymentOpen.value = true;
  if (!pendingSaleForPayment.value) loadCustomers();
}

async function payPendingSale(payload: {
  customer_name: string;
  payment_method: string;
  amount_paid: number;
  notes: string;
}) {
  const pending = pendingSaleForPayment.value;
  if (!pending) return;
  if (!isOnline.value) {
    ui.addToast('error', t('admin.pos.pendingSaleRequiresOnline'));
    return;
  }
  if (!(await ensureShiftOpen())) return;
  if (payload.payment_method === 'MIDTRANS') {
    if (!gatewayAvailable.value || !isOnline.value) {
      ui.addToast('error', t('admin.pos.midtransUnavailable'));
      return;
    }
    processing.value = true;
    try {
      await startGatewayCheckout(pending.sale.id, () => {
        ui.addToast('success', t('admin.pos.midtransSuccess'));
        paymentOpen.value = false;
        pendingSaleForPayment.value = null;
        clearPendingSaleQuery();
        clearCart();
        void searchProducts();
        void loadSummary();
      });
    } catch (error) {
      ui.addToast('error', apiMessage(error));
    } finally {
      processing.value = false;
    }
    return;
  }
  const due = Math.max(0, Math.round((pending.sale.grand_total - pending.amount_paid) * 100) / 100);
  const amount = payload.payment_method === 'CASH' ? payload.amount_paid : due;
  if (amount < due) {
    ui.addToast('error', t('admin.pos.insufficient'));
    return;
  }
  processing.value = true;
  try {
    await paymentService.create({
      sale_id: pending.sale.id,
      payment_method: payload.payment_method,
      amount,
    });
    ui.addToast('success', t('admin.sales.paymentConfirmed'));
    paymentOpen.value = false;
    showReceipt({
      invoice: pending.sale.invoice_number,
      createdAt: pending.sale.created_at || new Date().toISOString(),
      lines: pending.items.map((item) => ({
        name: item.product_name || t('posReceipt.item'),
        sku_code: [item.sku_code, item.variant].filter(Boolean).join(' · '),
        quantity: item.quantity,
        unit_price: item.unit_price,
      })),
      subtotal: pending.sale.subtotal,
      discount: pending.sale.discount,
      serviceCharge: pending.sale.service_charge ?? 0,
      serviceChargeRate: pending.sale.service_charge_rate ?? 0,
      taxRate: pending.sale.tax_rate ?? 0,
      tax: pending.sale.tax,
      total: pending.sale.grand_total,
      paid: pending.amount_paid + amount,
      method: payload.payment_method,
      customerName: pending.sale.customer_name || '',
      notes: pending.sale.notes || '',
    });
    pendingSaleForPayment.value = null;
    clearPendingSaleQuery();
    clearCart();
    void searchProducts();
    void loadSummary();
    receiptOpen.value = true;
  } catch (error) {
    ui.addToast('error', apiMessage(error));
  } finally {
    processing.value = false;
  }
}

async function loadCustomers() {
  if (customers.value.length > 0) return;
  customersLoading.value = true;
  try {
    const res = await customerService.list({ is_active: 'true', page: 1, per_page: 100 });
    customers.value = res.customers ?? [];
  } catch {
    customers.value = [];
  } finally {
    customersLoading.value = false;
  }
}

function buildSalePayload(
  storeId: string,
  typedName: string,
  paymentMethod: string,
  paidAmount: number,
  notes: string,
  payments: { payment_method: string; amount: number }[] = []
): CreateSaleRequest {
  return {
    store_id: storeId,
    // Name only: the backend reuses an existing customer with the same
    // name in this store, or creates a new one. No duplicate records.
    customer_name: typedName || undefined,
    items: cart.value.map((i) => ({
      product_id: i.product_id,
      sku_id: i.sku_id,
      quantity: i.quantity,
      unit_price: i.unit_price,
    })),
    discount: discount.value,
    discount_type: discountType.value,
    tax_rate: taxRate.value,
    order_channel: orderChannel.value === 'dinein' ? 'DINE_IN' : orderChannel.value.toUpperCase() as CreateSaleRequest['order_channel'],
    table_id: selectedTableId.value || undefined,
    payment_method: paymentMethod,
    amount_paid: paidAmount,
    payments,
    notes: notes || undefined,
  };
}

/** Build the receipt/struk payload for a server-synced or offline sale. */
function showReceipt(opts: {
  invoice: string;
  createdAt: string;
  lines: ReceiptLine[];
  subtotal: number;
  discount: number;
  serviceCharge: number;
  serviceChargeRate: number;
  taxRate: number;
  tax: number;
  total: number;
  paid: number;
  method: string;
  customerName: string;
  notes: string;
}) {
  const methodLabelKey = PAY_METHOD_KEYS[opts.method] ?? 'other';
  const currentUser = authStore.currentUser as any;
  lastReceipt.value = {
    store_name: storeInfo.value.name || currentUser?.store_name || currentUser?.store?.name || '',
    store_address: storeInfo.value.address || currentUser?.store?.address || '',
    store_phone: storeInfo.value.phone || currentUser?.store?.phone || '',
    invoice_number: opts.invoice,
    created_at: opts.createdAt,
    cashier_name: authStore.userName,
    customer_name: opts.customerName,
    tax_rate: opts.taxRate,
    payment_method_label: t(`admin.payments.${methodLabelKey}`),
    items: opts.lines,
    subtotal: opts.subtotal,
    discount: opts.discount,
    service_charge: opts.serviceCharge,
    service_charge_rate: opts.serviceChargeRate,
    tax: opts.tax,
    total: opts.total,
    paid: opts.paid,
    change: Math.max(0, opts.paid - opts.total),
    orderChannel: orderChannel.value,
    notes: opts.notes || undefined,
  };
}

/**
 * Keep the cached catalogue honest while offline: the stock shown in the
 * product grid drops by the queued quantity. The server revalidates stock on
 * sync, so a rejected sync is still possible and stays visible in the queue.
 */
function decrementCachedStock(lines: { sku_id?: string; quantity: number }[]) {
  const byId = new Map<string, number>();
  for (const line of lines) {
    if (!line.sku_id) continue;
    byId.set(line.sku_id, (byId.get(line.sku_id) ?? 0) + line.quantity);
  }
  if (byId.size === 0) return;
  for (const product of rawSearchResults.value) {
    for (const sku of product.skus ?? []) {
      const qty = byId.get(sku.id);
      if (qty) sku.stock = Math.max(0, Number(sku.stock) - qty);
    }
  }
  if (currentStoreId.value) {
    saveOfflineSnapshot(currentStoreId.value, { products: rawSearchResults.value });
  }
}

/** Store the sale locally and show an OFFLINE- receipt. */
function queueOfflineSale(opts: {
  storeId: string;
  body: CreateSaleRequest;
  lines: Pick<CartItem, 'name' | 'sku_code' | 'barcode' | 'quantity' | 'unit_price'>[];
  typedName: string;
  paidAmount: number;
  method: string;
  notes: string;
}) {
  let record;
  try {
    record = enqueueOfflineSale({
      store_id: opts.storeId,
      user_id: authStore.currentUser?.id ?? '',
      username: authStore.userName,
      payload: opts.body,
      items: opts.lines.map((line) => ({ ...line })),
      totals: {
        subtotal: subtotal.value,
        discount: discount.value,
        tax: taxAmount.value,
        total: grandTotal.value,
        paid: opts.paidAmount,
      },
      customer_name: opts.typedName,
      payment_method: opts.method,
      tax_rate: taxRate.value,
    });
  } catch {
    ui.addToast('error', t('admin.pos.toastOfflineQueueFull'));
    return;
  }

  decrementCachedStock(
    opts.body.items.map((item) => ({ sku_id: item.sku_id, quantity: item.quantity }))
  );
  const offlineRef = `OFFLINE-${record.id.slice(0, 8).toUpperCase()}`;
  showReceipt({
    invoice: offlineRef,
    createdAt: record.created_at,
    lines: opts.lines,
    subtotal: subtotal.value,
    discount: discount.value,
    serviceCharge: serviceChargeAmount.value,
    serviceChargeRate: serviceChargeRate.value,
    taxRate: taxRate.value,
    tax: taxAmount.value,
    total: grandTotal.value,
    paid: opts.paidAmount,
    method: opts.method,
    customerName: opts.typedName,
    notes: opts.notes,
  });
  ui.addToast('warning', t('admin.pos.toastQueuedOffline'));
  // Desktop builds: raise an OS notification as well, so a queued sale is not
  // missed while the window is minimised. No-op in the browser.
  void notifyNative(
    t('admin.pos.notifyOfflineQueuedTitle'),
    t('admin.pos.notifyOfflineQueuedBody', {
      invoice: offlineRef,
      total: formatCurrency(grandTotal.value),
      count: offlineCount.value,
    })
  );
  paymentOpen.value = false;
  clearCart();
  receiptOpen.value = true;
}

async function submitSale(payload: {
  customer_name: string;
  payment_method: string;
  amount_paid: number;
  payments: { payment_method: string; amount: number }[];
  notes: string;
}) {
  const offlineNow = !isOnline.value;
  const onlineGateway = payload.payment_method === 'MIDTRANS';

  if (pendingSaleForPayment.value) {
    await payPendingSale(payload);
    return;
  }

  if (pendingGatewaySale.value) {
    if (!onlineGateway || offlineNow) {
      ui.addToast('warning', t('admin.pos.midtransPending'));
      return;
    }
    processing.value = true;
    try {
      await startPendingGatewayPayment(pendingGatewaySale.value);
    } catch (err) {
      ui.addToast('error', apiMessage(err));
    } finally {
      processing.value = false;
    }
    return;
  }

  if (onlineGateway && offlineNow) {
    ui.addToast('error', t('admin.pos.midtransUnavailable'));
    return;
  }

  // Gate: never send a sale while the shift is not OPEN (server enforces it
  // too). Offline we can only trust the last cached OPEN shift; without one
  // the cashier must reconnect and open a shift first.
  if (offlineNow) {
    if (!currentShift.value) {
      ui.addToast('error', t('offlineSync.noCachedShift'));
      return;
    }
  } else if (!(await ensureShiftOpen())) {
    ui.addToast('error', t('posShift.notOpened'));
    return;
  }
  if (!onlineGateway && payload.amount_paid < grandTotal.value) {
    ui.addToast('error', t('admin.pos.insufficient'));
    return;
  }
  const storeId = authStore.currentUser?.store_id;
  if (!storeId) {
    ui.addToast('error', 'No store assigned');
    return;
  }
  // Snapshot the sale line for the struk before the cart is cleared.
  const saleLines = cart.value.map(i => ({
    name: i.name,
    sku_code: i.sku_code,
    barcode: i.barcode,
    quantity: i.quantity,
    unit_price: i.unit_price,
  }));
  const typedName = payload.customer_name.trim();
  const paidAmount = payload.amount_paid;

  processing.value = true;
  try {
    const body = buildSalePayload(
      storeId,
      typedName,
      onlineGateway ? '' : payload.payment_method,
      onlineGateway ? 0 : paidAmount,
      payload.notes,
      payload.payments
    );

    if (offlineNow) {
      queueOfflineSale({
        storeId,
        body,
        lines: saleLines,
        typedName,
        paidAmount,
        method: payload.payment_method,
        notes: payload.notes,
      });
      return;
    }

    try {
      const detail = await saleService.create(body);
      if (onlineGateway) {
        pendingGatewaySale.value = { detail, lines: saleLines, typedName, notes: payload.notes };
        try {
          await startPendingGatewayPayment(pendingGatewaySale.value);
        } catch (err) {
          ui.addToast('error', apiMessage(err));
        }
        return;
      }
      ui.addToast('success', t('admin.pos.toastSaleCreated'));
      paymentOpen.value = false;

      // Server numbers are authoritative; fall back to local math when missing.
      showReceipt({
        invoice: detail.sale.invoice_number || '',
        createdAt: detail.sale.created_at || new Date().toISOString(),
        lines: saleLines,
        subtotal: Number(detail.sale.subtotal) || subtotal.value,
        discount: detail.sale.discount !== undefined && Number(detail.sale.discount) ? Number(detail.sale.discount) : discount.value,
        serviceCharge: detail.sale.service_charge ?? serviceChargeAmount.value,
        serviceChargeRate: detail.sale.service_charge_rate ?? serviceChargeRate.value,
        taxRate: detail.sale.tax_rate ?? taxRate.value,
        tax: detail.sale.tax !== undefined && Number(detail.sale.tax) ? Number(detail.sale.tax) : taxAmount.value,
        total: Number(detail.sale.grand_total) || grandTotal.value,
        paid: paidAmount,
        method: payload.payment_method,
        customerName: typedName,
        notes: payload.notes,
      });

      clearCart();
      searchProducts(); // Refresh stock levels shown in the product list
      loadSummary(); // Live sync: totals in the shift status bar
      receiptOpen.value = true;
    } catch (err) {
      // Connection dropped mid-checkout: keep the sale instead of losing it.
      if (isOfflineError(err)) {
        isOnline.value = false;
        notifyOfflineOnce();
        queueOfflineSale({
          storeId,
          body,
          lines: saleLines,
          typedName,
          paidAmount,
          method: payload.payment_method,
          notes: payload.notes,
        });
        return;
      }
      ui.addToast('error', apiMessage(err));
      // The shift may have been closed from another tab/device while the
      // payment dialog was open — re-sync so the POS shows the lock screen
      // (the cart is intentionally kept).
      if (/open a shift|no open shift|shift is closed|already closed/i.test(apiMessage(err))) {
        await refreshLive();
      }
    }
  } finally {
    processing.value = false;
  }
}

watch(isReady, async (r) => {
  if (r) {
    // Resolve the shift state before showing the checkout area so there is no
    // flash of "checkout allowed" while the shift is actually closed.
    checkingShift.value = true;
    try {
      if (isOnline.value) {
        await Promise.all([loadStoreSettings(), loadCategories(), loadTables()]);
        // Fresh carts adopt the store's default tax rate (settings).
        if (cart.value.length === 0) taxRate.value = defaultTaxRate.value;
        await refreshLive();
        heldOrdersApi.reload();
        loadCustomers(); // datalist suggestions for the customer name input
        if (currentShift.value) await searchProducts();
        cacheSnapshot();
      } else {
        // Offline boot: only the last data this device received is used. No
        // invented catalogue or shift — without a cached OPEN shift the POS
        // stays locked instead of accepting unsynchronisable sales.
        const restored = applyCachedSnapshot();
        await loadCategories();
        heldOrdersApi.reload();
        if (cart.value.length === 0) taxRate.value = defaultTaxRate.value;
        if (!restored) ui.addToast('warning', t('offlineSync.cacheUnavailable'));
        else if (currentShift.value) notifyOfflineOnce();
      }
      await loadPendingSaleFromURL();
    } finally {
      checkingShift.value = false;
    }
    productBrowserRef.value?.focusSearch();
  }
}, { immediate: true });

// ---- Realtime: keep POS product grid & cart stock in sync ----------------
/**
 * Refetch the product grid and revalidate each cart line's live stock. When a
 * SKU's stock dropped below the quantity in the cart, clamp it (or drop the
 * line) so the cashier never over-sells stock that another client just used.
 */
async function onRealtimeStockEvent(ev: RealtimeEvent) {
  if (currentShift.value) searchProducts();
  await revalidateCartStock();
  if (
    currentShift.value &&
    (ev.event === RealtimeEventType.saleCreated ||
      ev.event === RealtimeEventType.saleCancelled ||
      ev.event === RealtimeEventType.saleRefunded)
  ) {
    await loadSummary().catch(() => null);
  }
}

async function revalidateCartStock() {
  if (pendingSaleForPayment.value || cart.value.length === 0) return;
  try {
    const res = await productService.list({ page: 1, per_page: 100, get_sku: true });
    const byId = new Map<string, Product>();
    for (const p of res.products ?? []) byId.set(p.id, p);
    const updated: CartItem[] = [];
    for (const item of cart.value) {
      const p = byId.get(item.product_id);
      const sku = p?.skus?.find((s) => s.id === item.sku_id);
      if (!p || !sku || !p.is_active || !sku.is_active) {
        ui.addToast('error', t('admin.pos.toastUnavailable', { name: item.name }));
        continue; // drop line
      }
      const liveStock = Math.max(0, Number(sku.stock) || 0);
      if (item.quantity > liveStock) {
        ui.addToast('warning', t('posHold.stockAdjusted', {
          name: item.name, old: item.quantity, new: liveStock,
        }));
        if (liveStock <= 0) continue;
        updated.push({ ...item, quantity: liveStock, stock: liveStock, original_stock: liveStock });
      } else {
        updated.push({ ...item, stock: liveStock, original_stock: liveStock });
      }
    }
    cart.value = updated;
  } catch {
    // Best-effort revalidation; keep the current cart untouched on failure.
  }
}

// ---- Self-order notification (docs/pos-self-order.md §8.2) ----------------
/**
 * React to a newly submitted self order before it is paid.
 */
function onSelfOrderEvent(ev: RealtimeEvent) {
  const data = ev.data as Record<string, unknown> | undefined;
  if (data?.order_source !== 'SELF_ORDER' || data?.status !== 'PENDING') return;
  unlockSelfOrderAudio();
  playSelfOrderSound();
  const message = t('selfOrder.newOrderToast', {
    table: String(data?.table_no ?? ''),
    invoice: String(data?.invoice_number ?? ''),
  });
  ui.addToast('success', message);
  // Desktop builds: also raise an OS notification so an order is not missed
  // while the window is in the background. No-op in the browser.
  void notifyNative(t('selfOrder.newSelfOrder'), message);
}

const realtimeUnsubs: Array<() => void> = [];

onMounted(() => {
  void resumeGatewayPayment();
  realtime.connect();
  realtimeUnsubs.push(
    realtime.on(RealtimeEventType.productUpdated, onRealtimeStockEvent),
    realtime.on(RealtimeEventType.productSKUUpdated, onRealtimeStockEvent),
    realtime.on(RealtimeEventType.productSKUCreated, onRealtimeStockEvent),
    realtime.on(RealtimeEventType.inventoryAdjusted, onRealtimeStockEvent),
    realtime.on(RealtimeEventType.selfOrderCreated, onSelfOrderEvent),
    realtime.on(RealtimeEventType.saleCreated, onRealtimeStockEvent),
    realtime.on(RealtimeEventType.saleCancelled, onRealtimeStockEvent),
    realtime.on(RealtimeEventType.saleRefunded, onRealtimeStockEvent),
  );

  // Browsers block audio until the first user gesture; unlock on first
  // pointer/key interaction so the self-order bell can play.
  const unlock = () => unlockSelfOrderAudio();
  window.addEventListener('pointerdown', unlock, { once: true });
  window.addEventListener('keydown', unlock, { once: true });
  realtimeUnsubs.push(() => {
    window.removeEventListener('pointerdown', unlock);
    window.removeEventListener('keydown', unlock);
  });

  // Connectivity transitions: switch the POS between live and offline mode.
  const handleOnline = () => {
    isOnline.value = true;
    offlineNoticeShown = false;
    ui.addToast('success', t('offlineSync.toastBackOnline'));
    if (currentShift.value) searchProducts();
  };
  const handleOffline = () => {
    isOnline.value = false;
    ui.addToast('warning', t('admin.pos.offlineModeActive'));
  };
  window.addEventListener('online', handleOnline);
  window.addEventListener('offline', handleOffline);
  realtimeUnsubs.push(() => {
    window.removeEventListener('online', handleOnline);
    window.removeEventListener('offline', handleOffline);
  });
});

onUnmounted(() => {
  for (const unsub of realtimeUnsubs) unsub();
  realtimeUnsubs.length = 0;
});
</script>

<template>
  <DashboardShell>
    <div v-if="!allowed" class="flex flex-col items-center justify-center py-24 text-center bg-card rounded-xl border">
      <h3 class="text-xl font-semibold">{{ t('admin.shared.accessRestricted') }}</h3>
      <p class="text-muted-foreground mt-2 max-w-sm">{{ t('admin.shared.noPermission', { action: 'access POS' }) }}</p>
    </div>

    <!-- Shift state -->
    <div v-else-if="checkingShift" class="flex items-center justify-center h-[60vh]">
      <div class="animate-spin rounded-full h-8 w-8 border-b-2 border-primary"></div>
    </div>

    <!-- No open shift → POS locked -->
    <div v-else-if="!currentShift" class="flex flex-col items-center justify-center min-h-[calc(100vh-10rem)] bg-card rounded-xl border">
      <div class="flex flex-col items-center text-center max-w-md px-6">
        <div class="flex h-14 w-14 items-center justify-center rounded-full bg-muted">
          <svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" class="h-7 w-7 text-muted-foreground"><circle cx="12" cy="12" r="10" /><polyline points="12 6 12 12 16 14" /></svg>
        </div>
        <h3 class="mt-4 text-xl font-semibold">{{ t('posShift.notOpened') }}</h3>
        <p class="mt-2 text-sm text-muted-foreground">{{ t('posShift.notOpenedDesc') }}</p>
        <p class="mt-1 text-xs text-muted-foreground">{{ t('posShift.checkoutLocked') }}</p>
        <Button class="mt-6" @click="shiftDialogsRef?.openOpenShiftDialog()">{{ t('posShift.openShift') }}</Button>
      </div>
    </div>

    <!-- Open shift → POS usable -->
    <div v-else class="pos-checkout min-w-0 flex flex-col gap-3 sm:gap-4">
      <div v-if="pendingSaleForPayment" class="flex flex-wrap items-center gap-2 rounded-md border bg-card px-3 py-2 text-sm">
        <Badge variant="secondary">{{ t('admin.sales.statusPending') }}</Badge>
        <span class="font-mono">{{ pendingSaleForPayment.sale.invoice_number }}</span>
        <span class="text-muted-foreground">{{ t('admin.sales.confirmPaymentHint') }}</span>
      </div>

      <!-- Offline banner: checkout keeps working, sales wait in the sync queue -->
      <div
        v-if="!isOnline"
        class="flex flex-wrap items-center gap-2 rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-sm"
      >
        <WifiOff class="h-4 w-4 shrink-0 text-amber-600" aria-hidden="true" />
        <span class="min-w-0 flex-1">{{ t('admin.pos.offlineModeActive') }}</span>
        <a href="/admin/offline-sync" class="shrink-0 font-medium underline underline-offset-2">
          {{ t('sidebar.sync') }} ({{ offlineCount }})
        </a>
      </div>

      <!-- Shift status bar (live numbers synced with transactions) -->
      <div class="flex items-start gap-2 min-w-0">
        <PosShiftStatusBar
          class="flex-1 min-w-0"
          :current-shift="currentShift"
          :summary="summary"
          :refresh="refreshLive"
          :open-close-dialog="shiftDialogsRef?.openCloseDialog"
        />
        <a
          v-if="offlineCount > 0"
          href="/admin/offline-sync"
          class="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-md border px-2.5 text-sm font-medium hover:bg-muted sm:px-3"
          :title="t('offlineSync.pendingBadge', { count: offlineCount })"
        >
          <RefreshCw class="h-4 w-4" aria-hidden="true" />
          <span class="hidden sm:inline">{{ t('sidebar.sync') }}</span>
          <Badge variant="secondary" class="tabular-nums">
            {{ offlineCount > 99 ? '99+' : offlineCount }}
          </Badge>
        </a>
        <SelfOrderOrdersInbox
          :show-kitchen-print="!!settings?.show_kitchen_print"
          :ensure-shift-open="ensureShiftOpen"
          :enabled-methods="enabledPaymentMethods"
          :gateway-available="gatewayAvailable"
          :start-gateway-checkout="startSelfOrderGatewayCheckout"
        />
      </div>

      <div :class="['grid grid-cols-1 gap-3 sm:gap-4 min-w-0', pendingSaleForPayment ? 'xl:grid-cols-1' : 'xl:grid-cols-3']">
        <!-- Left: Search & Product List (PosProductBrowser.vue) -->
        <div v-if="!pendingSaleForPayment" class="xl:col-span-2 min-w-0 flex flex-col gap-4">
          <PosProductBrowser
            ref="productBrowserRef"
            :products="searchResults"
            :categories="categories"
            :searching="searching"
            :cart-quantities="cartQuantities"
            v-model:search-query="searchQuery"
            v-model:category-filter="categoryFilter"
            @search="searchProducts"
            @add="addToCart"
          />
        </div>

        <!-- Cart stays in document flow until XL; short screens remain scrollable. -->
        <div :class="['min-w-0 flex flex-col gap-3 sm:gap-4', pendingSaleForPayment && 'mx-auto w-full max-w-2xl']">
          <PosCartCard
            :cart="cart"
            :holds="holds"
            :restoring="restoring"
            :cart-count="cart.length"
            :read-only="!!pendingSaleForPayment"
            @add-to-cart="addToCart"
            @update-qty="updateQty"
            @remove-item="removeItem"
            @clear-cart="clearCart"
            @hold-cart="holdCurrentCart"
            @restore="handleRestoreHeld"
            @hold-and-restore="handleHoldCurrentAndRestore"
            @replace-and-restore="handleReplaceAndRestore"
            @delete-hold="handleDeleteHeld"
          />

          <!-- Totals & Payment -->
          <Card class="shrink-0">
            <CardContent class="p-4 space-y-3">

              <div class="space-y-2">
                <div class="flex justify-between text-sm">
                  <span class="text-muted-foreground">{{ t('admin.pos.subtotal') }}</span>
                  <span class="tabular-nums">{{ formatCurrency(subtotal) }}</span>
                </div>
                <div class="flex items-center justify-between text-sm">
                  <span class="text-muted-foreground">{{ t('admin.pos.discount') }}</span>
                  <div v-if="!pendingSaleForPayment" class="flex items-center gap-1">
                    <Input v-model.number="discount" type="number" min="0" :max="discountType === 'PERCENT' ? settings?.max_discount_rate ?? 100 : undefined" class="w-24 h-8 text-right text-sm tabular-nums" />
                    <select v-model="discountType" class="h-8 rounded-md border bg-background px-1 text-xs">
                      <option value="AMOUNT">Rp</option>
                      <option value="PERCENT">%</option>
                    </select>
                  </div>
                  <span v-else class="tabular-nums">-{{ formatCurrency(discountAmount) }}</span>
                </div>
                <div v-if="serviceChargeAmount > 0" class="flex justify-between text-sm">
                  <span class="text-muted-foreground">{{ t('admin.pos.serviceCharge') }}</span>
                  <span class="tabular-nums">{{ formatCurrency(serviceChargeAmount) }}</span>
                </div>
                <div class="flex items-center justify-between text-sm" v-if="taxRate > 0 ">
                  <span class="text-muted-foreground">{{ t('admin.pos.taxRate') }} {{ taxRate > 0 ? "("+taxRate+"%)" : "" }}</span>
                  <Input hidden v-model.number="taxRate" type="number" min="0" max="100" class="w-20 h-8 text-right text-sm tabular-nums" />
                  <span class="tabular-nums">{{ formatCurrency(taxAmount) }}</span>
                </div>
              </div>

              <!-- Grand total bar: channel selector, total, dan action terpisah -->
              <div class="flex flex-col gap-3 rounded-md border-t pt-3">
                <PosOrderChannelSelector v-if="!pendingSaleForPayment" v-model:model-value="orderChannel" v-model:table-id="selectedTableId" :tables="tables" />
                <div class="flex items-center justify-end gap-2">
                  <Button
                    class="h-10 min-w-0 flex-1 px-4 text-sm sm:h-8 sm:flex-none"
                    :disabled="cart.length === 0 || paymentDue <= 0 || (!pendingSaleForPayment && orderChannel === 'dinein' && !selectedTableId)"
                    @click="openPayment"
                  >
                    {{ t('admin.pos.pay') }} {{ formatCurrency(pendingSaleForPayment ? paymentDue : grandTotal) }}
                  </Button>
                </div>
              </div>
            </CardContent>
          </Card>
        </div>
      </div>
    </div>

    <!-- Cashier shift dialogs (PosShiftDialogs.vue) -->
    <PosShiftDialogs
      ref="shiftDialogsRef"
      :current-shift="currentShift"
      :summary="summary"
      :summary-loading="summaryLoading"
      :opening="opening"
      :closing="closing"
      :open-shift-action="handleOpenShift"
      :close-shift-action="handleCloseShift"
      :load-summary-action="loadSummary"
      :fetch-shift-items-action="handleFetchShiftItems"
      :cash-movement-action="handleCashMovement"
    />

    <!-- Payment dialog (PosPaymentDialog.vue) -->
    <PosPaymentDialog
      :open="paymentOpen"
      :customers="customers"
      :grand-total="pendingSaleForPayment ? paymentDue : grandTotal"
      :enabled-methods="enabledPaymentMethods"
      :processing="processing"
      :gateway-available="gatewayAvailable"
      :read-only-sale="!!pendingSaleForPayment"
      :customer-name="customerName"
      @update:open="paymentOpen = $event"
      @update:customer-name="customerName = $event"
      @cancel="paymentOpen = false"
      @submit="submitSale"
    />

    <!-- Receipt/struk dialog after a successful payment (PosReceiptDialog.vue) -->
    <PosReceiptDialog
      :open="receiptOpen"
      :settings="settings"
      :data="lastReceipt"
      @update:open="receiptOpen = $event"
      @new-sale="receiptOpen = false"
    />
  </DashboardShell>
</template>
