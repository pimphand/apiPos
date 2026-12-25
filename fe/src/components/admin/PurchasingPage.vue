<script setup lang="ts">
import { computed, nextTick, onUnmounted, reactive, ref, watch } from 'vue';
import { apiMessage } from '@/lib/apiError';
import { supplierSchema } from '@/lib/validators';
import { formatCurrency } from '@/lib/utils';
import { can } from '@/lib/rbac';
import { usePageGuard } from '@/composables/usePageGuard';
import { useUiStore } from '@/stores/ui';
import { useLocaleStore } from '@/stores/locale';
import { productService } from '@/services/product';
import {
  purchasingService,
  type DueInvoice,
  type GoodsReceipt,
  type PurchaseOrder,
  type PurchaseRequest,
  type Supplier,
  type SupplierBalance,
  type SupplierInvoice,
  type SupplierPayment,
  type SupplierPrice,
  type PurchasingSummary,
  type SupplierPurchaseReport,
  type PurchasingAttachment,
  type PurchasingAttachmentOwner,
} from '@/services/purchasing';
import type { Product, ProductSKU } from '@/types';
import DashboardShell from '@/components/layout/DashboardShell.vue';
import Button from '@/components/ui/button/Button.vue';
import Input from '@/components/ui/input/Input.vue';
import Label from '@/components/ui/label/Label.vue';
import Badge from '@/components/ui/badge/Badge.vue';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import PaginationBar from '@/components/ui/PaginationBar.vue';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';

type TabId = 'overview' | 'suppliers' | 'requests' | 'orders' | 'receipts' | 'invoices' | 'payments';
interface SkuOption { product: Product; sku: ProductSKU }
interface RequestDraftItem { product_sku_id: string; requested_stock_qty: number; note: string }
interface ReceiptDraftItem {
  purchase_order_item_id: string;
  product_sku_id: string;
  order_qty: number;
  purchase_unit: string;
  received_qty: number;
  accepted_qty: number;
  damaged_qty: number;
  batch_number: string;
  expiry_date: string;
}
interface InvoiceDraftItem {
  goods_receipt_item_id: string;
  label: string;
  invoice_qty: number;
  max_qty: number;
  unit_price: number;
}

const { isReady, allowed, authStore } = usePageGuard('purchasing.read');
const ui = useUiStore();
const t = useLocaleStore().t;
const perPage = 20;
const activeTab = ref<TabId>('overview');
const tabs = computed(() => [
  { id: 'overview' as const, label: t('admin.purchasing.overview') },
  { id: 'suppliers' as const, label: t('admin.purchasing.suppliers') },
  { id: 'requests' as const, label: t('admin.purchasing.requests') },
  { id: 'orders' as const, label: t('admin.purchasing.orders') },
  { id: 'receipts' as const, label: t('admin.purchasing.receipts') },
  { id: 'invoices' as const, label: t('admin.purchasing.invoices') },
  { id: 'payments' as const, label: t('admin.purchasing.payments') },
]);

const hasPermission = (permission: Parameters<typeof can>[1]) => can(authStore.currentUser, permission);
const canSupplierWrite = computed(() => hasPermission('suppliers.create') || hasPermission('suppliers.update'));
const canRequest = computed(() => hasPermission('purchasing.request'));
const canApprove = computed(() => hasPermission('purchasing.approve'));
const canOrder = computed(() => hasPermission('purchasing.order'));
const canReceive = computed(() => hasPermission('purchasing.receive'));
const canInvoice = computed(() => hasPermission('purchasing.invoice'));
const canPay = computed(() => hasPermission('purchasing.pay'));
const canUploadEvidence = computed(() => attachmentOwnerType.value === 'GOODS_RECEIPT' ? canReceive.value : canInvoice.value);

const loading = ref(false);
const lookupsLoading = ref(false);
const pending = ref(false);
const loadError = ref('');
const page = reactive<Record<TabId, number>>({ overview: 1, suppliers: 1, requests: 1, orders: 1, receipts: 1, invoices: 1, payments: 1 });
const totals = reactive<Record<TabId, number>>({ overview: 0, suppliers: 0, requests: 0, orders: 0, receipts: 0, invoices: 0, payments: 0 });
const reportPage = reactive({ balances: 1, dueInvoices: 1, supplierPurchases: 1 });
const reportTotal = reactive({ balances: 0, dueInvoices: 0, supplierPurchases: 0 });

const summary = ref<PurchasingSummary>({ ordered_amount: 0, ordered_units: 0, received_units: 0, damaged_units: 0, outstanding_units: 0, invoiced_amount: 0, paid_amount: 0 });
const reconciliationDifference = ref(0);
const balances = ref<SupplierBalance[]>([]);
const dueInvoices = ref<DueInvoice[]>([]);
const supplierPurchases = ref<SupplierPurchaseReport[]>([]);
const reportStartDate = ref('');
const reportEndDate = ref('');
const suppliers = ref<Supplier[]>([]);
const requests = ref<PurchaseRequest[]>([]);
const orders = ref<PurchaseOrder[]>([]);
const receipts = ref<GoodsReceipt[]>([]);
const invoices = ref<SupplierInvoice[]>([]);
const payments = ref<SupplierPayment[]>([]);
const supplierSearch = ref('');

const supplierLookup = ref<Supplier[]>([]);
const lookupOrders = ref<PurchaseOrder[]>([]);
const products = ref<Product[]>([]);
const activeSupplierOptions = computed(() => supplierLookup.value.filter(supplier => supplier.is_active));
const skuOptions = computed<SkuOption[]>(() => products.value.flatMap(product =>
  (product.skus ?? []).filter(sku => sku.is_active).map(sku => ({ product, sku }))
));

const supplierName = (id: string) => supplierLookup.value.find(item => item.id === id)?.name || (id ? id.slice(0, 8) : '—');
const orderName = (id: string) => lookupOrders.value.find(item => item.id === id)?.po_number || (id ? id.slice(0, 8) : '—');
const skuLabel = (id: string) => {
  const option = skuOptions.value.find(item => item.sku.id === id);
  if (!option) return id ? id.slice(0, 8) : '—';
  const variant = option.sku.variant || option.sku.sku;
  return `${option.product.name} · ${variant}${option.sku.unit ? ` (${option.sku.unit})` : ''}`;
};
function todayLocal() {
  const date = new Date();
  const month = String(date.getMonth() + 1).padStart(2, '0');
  const day = String(date.getDate()).padStart(2, '0');
  return `${date.getFullYear()}-${month}-${day}`;
}
const dateLabel = (value: string) => {
  if (!value) return '—';
  const dateOnly = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  const date = dateOnly ? new Date(Number(dateOnly[1]), Number(dateOnly[2]) - 1, Number(dateOnly[3])) : new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleDateString();
};
const statusText = (status: string) => {
  const keys: Record<string, string> = {
    DRAFT: 'statusDraft', SUBMITTED: 'statusSubmitted', APPROVED: 'statusApproved', REJECTED: 'statusRejected',
    ORDERED: 'statusOrdered', PARTIALLY_RECEIVED: 'statusPartial', RECEIVED: 'statusReceived', CANCELLED: 'statusCancelled',
    POSTED: 'statusPosted', VOID: 'statusVoid', UNPAID: 'statusUnpaid', PARTIAL: 'statusPartial', PAID: 'statusPaid',
    OVERDUE: 'statusOverdue',
  };
  return keys[status] ? t(`admin.purchasing.${keys[status]}`) : status;
};
const statusClass = (status: string) => {
  if (['APPROVED', 'RECEIVED', 'POSTED', 'PAID'].includes(status)) return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300';
  if (['SUBMITTED', 'ORDERED', 'PARTIAL', 'PARTIALLY_RECEIVED'].includes(status)) return 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300';
  if (['REJECTED', 'CANCELLED', 'VOID', 'OVERDUE'].includes(status)) return 'bg-rose-100 text-rose-700 dark:bg-rose-900/40 dark:text-rose-300';
  return 'bg-muted text-muted-foreground';
};
const requestItemSummary = (request: PurchaseRequest) => request.items.map(item => `${skuLabel(item.product_sku_id)} × ${item.requested_stock_qty}`).join(', ');
const receivedQty = (receipt: GoodsReceipt) => receipt.items.reduce((sum, item) => sum + item.received_qty, 0);

async function loadLookups() {
  lookupsLoading.value = true;
  try {
    // shortcut: these pickers load the first 100 suppliers, orders, and products; add remote search when a store outgrows that page.
    const [supplierResult, orderResult, productResult] = await Promise.all([
      purchasingService.listSuppliers({ page: 1, per_page: 100 }),
      purchasingService.listOrders({ page: 1, per_page: 100 }),
      productService.list({ page: 1, per_page: 100, is_active: 'true', get_sku: true }),
    ]);
    supplierLookup.value = supplierResult.rows;
    lookupOrders.value = orderResult.rows;
    products.value = productResult.products ?? [];
  } catch (error) {
    ui.addToast('error', apiMessage(error));
  } finally {
    lookupsLoading.value = false;
  }
}

async function loadActiveTab() {
  if (!isReady.value || !allowed.value) return;
  loading.value = true;
  loadError.value = '';
  try {
    if (activeTab.value === 'overview') {
      const reportParams = { start_date: reportStartDate.value || undefined, end_date: reportEndDate.value || undefined };
      const [report, balanceResult, dueResult, purchaseResult] = await Promise.all([
        purchasingService.summary(reportParams),
        purchasingService.balances({ ...reportParams, page: reportPage.balances, per_page: perPage }),
        purchasingService.dueInvoices({ ...reportParams, page: reportPage.dueInvoices, per_page: perPage }),
        purchasingService.supplierPurchases({ ...reportParams, page: reportPage.supplierPurchases, per_page: perPage }),
      ]);
      summary.value = report;
      balances.value = balanceResult.rows;
      dueInvoices.value = dueResult.rows;
      supplierPurchases.value = purchaseResult.rows;
      reconciliationDifference.value = balanceResult.reconciliation_difference;
      reportTotal.balances = balanceResult.total_count;
      reportTotal.dueInvoices = dueResult.total_count;
      reportTotal.supplierPurchases = purchaseResult.total_count;
    } else if (activeTab.value === 'suppliers') {
      const result = await purchasingService.listSuppliers({ search: supplierSearch.value || undefined, page: page.suppliers, per_page: perPage });
      suppliers.value = result.rows;
      totals.suppliers = result.total_count;
    } else if (activeTab.value === 'requests') {
      const result = await purchasingService.listRequests({ page: page.requests, per_page: perPage });
      requests.value = result.rows;
      totals.requests = result.total_count;
    } else if (activeTab.value === 'orders') {
      const result = await purchasingService.listOrders({ page: page.orders, per_page: perPage });
      orders.value = result.rows;
      totals.orders = result.total_count;
    } else if (activeTab.value === 'receipts') {
      const result = await purchasingService.listReceipts({ page: page.receipts, per_page: perPage });
      receipts.value = result.rows;
      totals.receipts = result.total_count;
    } else if (activeTab.value === 'invoices') {
      const result = await purchasingService.listInvoices({ page: page.invoices, per_page: perPage });
      invoices.value = result.rows;
      totals.invoices = result.total_count;
    } else {
      const result = await purchasingService.listPayments({ page: page.payments, per_page: perPage });
      payments.value = result.rows;
      totals.payments = result.total_count;
    }
  } catch (error) {
    loadError.value = apiMessage(error);
  } finally {
    loading.value = false;
  }
}

watch(isReady, ready => {
  if (ready) {
    void loadLookups();
    void loadActiveTab();
  }
}, { immediate: true });
watch(activeTab, () => { void loadActiveTab(); });

async function mutate<T>(action: () => Promise<T>, successMessage: string): Promise<T | null> {
  pending.value = true;
  try {
    const result = await action();
    ui.addToast('success', successMessage);
    await loadActiveTab();
    return result;
  } catch (error) {
    ui.addToast('error', apiMessage(error));
    return null;
  } finally {
    pending.value = false;
  }
}

function setPage(tab: TabId, value: number) {
  page[tab] = value;
  void loadActiveTab();
}
function setReportPage(section: keyof typeof reportPage, value: number) {
  reportPage[section] = value;
  void loadActiveTab();
}
function applyReportRange() {
  reportPage.balances = 1;
  reportPage.dueInvoices = 1;
  reportPage.supplierPurchases = 1;
  void loadActiveTab();
}

// Supplier and price list
const supplierDialogOpen = ref(false);
const supplierForm = reactive({ id: '', code: '', name: '', email: '', phone: '', address: '', tax_number: '', is_active: true });
const supplierFormValid = computed(() => supplierSchema.safeParse(supplierForm).success);
function openSupplier(supplier?: Supplier) {
  Object.assign(supplierForm, supplier ? { ...supplier } : { id: '', code: '', name: '', email: '', phone: '', address: '', tax_number: '', is_active: true });
  supplierDialogOpen.value = true;
}
async function saveSupplier() {
  if (!supplierFormValid.value) {
    ui.addToast('error', t('admin.purchasing.supplierRequired'));
    return;
  }
  const input = { code: supplierForm.code.trim(), name: supplierForm.name.trim(), email: supplierForm.email.trim(), phone: supplierForm.phone.trim(), address: supplierForm.address.trim(), tax_number: supplierForm.tax_number.trim(), is_active: supplierForm.is_active };
  const result = await mutate(() => supplierForm.id ? purchasingService.updateSupplier(supplierForm.id, input) : purchasingService.createSupplier(input), t(supplierForm.id ? 'admin.purchasing.supplierUpdated' : 'admin.purchasing.supplierCreated'));
  if (result) {
    supplierDialogOpen.value = false;
    await loadLookups();
  }
}

const priceDialogOpen = ref(false);
const priceSupplier = ref<Supplier | null>(null);
const prices = ref<SupplierPrice[]>([]);
const pricesLoading = ref(false);
const priceForm = reactive({ product_sku_id: '', supplier_item_code: '', purchase_unit: '', stock_units_per_purchase_unit: 1, unit_price: 0 });
async function openPrices(supplier: Supplier) {
  priceSupplier.value = supplier;
  Object.assign(priceForm, { product_sku_id: '', supplier_item_code: '', purchase_unit: '', stock_units_per_purchase_unit: 1, unit_price: 0 });
  priceDialogOpen.value = true;
  pricesLoading.value = true;
  try {
    const result = await purchasingService.listPrices(supplier.id, { page: 1, per_page: 100 });
    prices.value = result.rows;
  } catch (error) {
    ui.addToast('error', apiMessage(error));
  } finally {
    pricesLoading.value = false;
  }
}
function selectPriceSku(value: unknown) {
  if (typeof value !== 'string') return;
  const id = value;
  priceForm.product_sku_id = id;
  const selected = skuOptions.value.find(option => option.sku.id === id);
  if (selected) priceForm.purchase_unit = selected.sku.unit;
}
function selectRequestSupplier(value: unknown) {
  requestDraft.supplier_id = typeof value === 'string' && value !== '__none' ? value : '';
}
async function savePrice() {
  if (!priceSupplier.value || !priceForm.product_sku_id || !priceForm.purchase_unit.trim() || !Number.isInteger(priceForm.stock_units_per_purchase_unit) || priceForm.stock_units_per_purchase_unit <= 0 || !Number.isFinite(priceForm.unit_price) || priceForm.unit_price < 0) {
    ui.addToast('error', t('admin.purchasing.priceRequired'));
    return;
  }
  const result = await mutate(() => purchasingService.upsertPrice({
    supplier_id: priceSupplier.value!.id,
    product_sku_id: priceForm.product_sku_id,
    supplier_item_code: priceForm.supplier_item_code.trim(),
    purchase_unit: priceForm.purchase_unit.trim(),
    stock_units_per_purchase_unit: priceForm.stock_units_per_purchase_unit,
    unit_price: priceForm.unit_price,
  }), t('admin.purchasing.priceSaved'));
  if (result) {
    Object.assign(priceForm, { product_sku_id: '', supplier_item_code: '', purchase_unit: '', stock_units_per_purchase_unit: 1, unit_price: 0 });
    if (priceSupplier.value) {
      const response = await purchasingService.listPrices(priceSupplier.value.id, { page: 1, per_page: 100 });
      prices.value = response.rows;
    }
  }
}

// Purchase request and approval
const requestDialogOpen = ref(false);
const requestDraftId = ref('');
const requestDraft = reactive({ supplier_id: '', note: '', items: [{ product_sku_id: '', requested_stock_qty: 1, note: '' }] as RequestDraftItem[] });
function openRequest(request?: PurchaseRequest) {
  requestDraftId.value = request?.id || '';
  requestDraft.supplier_id = request?.supplier_id || '';
  requestDraft.note = request?.note || '';
  requestDraft.items.splice(0, requestDraft.items.length, ...(request?.items.map(item => ({
    product_sku_id: item.product_sku_id,
    requested_stock_qty: item.requested_stock_qty,
    note: item.note,
  })) || [{ product_sku_id: '', requested_stock_qty: 1, note: '' }]));
  requestDialogOpen.value = true;
}
function addRequestItem() { requestDraft.items.push({ product_sku_id: '', requested_stock_qty: 1, note: '' }); }
function removeRequestItem(index: number) { if (requestDraft.items.length > 1) requestDraft.items.splice(index, 1); }
async function saveRequest() {
  if (requestDraft.items.some(item => !item.product_sku_id || !Number.isInteger(item.requested_stock_qty) || item.requested_stock_qty <= 0)) {
    ui.addToast('error', t('admin.purchasing.requestItemsRequired'));
    return;
  }
  const input = {
    supplier_id: requestDraft.supplier_id || undefined,
    note: requestDraft.note.trim(),
    items: requestDraft.items.map(item => ({ ...item, note: item.note.trim() })),
  };
  const result = await mutate(() => requestDraftId.value ? purchasingService.updateRequest(requestDraftId.value, input) : purchasingService.createRequest(input), t(requestDraftId.value ? 'admin.purchasing.requestUpdated' : 'admin.purchasing.requestCreated'));
  if (result) requestDialogOpen.value = false;
}
const rejectDialogOpen = ref(false);
const rejectRequestId = ref('');
const rejectionReason = ref('');
function openReject(request: PurchaseRequest) { rejectRequestId.value = request.id; rejectionReason.value = ''; rejectDialogOpen.value = true; }
async function rejectRequest() {
  if (!rejectionReason.value.trim()) { ui.addToast('error', t('admin.purchasing.rejectionRequired')); return; }
  const result = await mutate(() => purchasingService.rejectRequest(rejectRequestId.value, rejectionReason.value.trim()), t('admin.purchasing.requestRejected'));
  if (result) rejectDialogOpen.value = false;
}

// Purchase orders
const orderDialogOpen = ref(false);
const orderRequest = ref<PurchaseRequest | null>(null);
const orderSupplierId = ref('');
const orderNote = ref('');
function openOrder(request: PurchaseRequest) {
  orderRequest.value = request;
  orderSupplierId.value = request.supplier_id;
  orderNote.value = '';
  orderDialogOpen.value = true;
}
async function saveOrder() {
  if (!orderRequest.value || !orderSupplierId.value) { ui.addToast('error', t('admin.purchasing.supplierRequired')); return; }
  const result = await mutate(() => purchasingService.createOrder({ purchase_request_id: orderRequest.value!.id, supplier_id: orderSupplierId.value, note: orderNote.value.trim() }), t('admin.purchasing.orderCreated'));
  if (result) {
    orderDialogOpen.value = false;
    await loadLookups();
  }
}

// Goods receipts and supplier invoices
const receiptDialogOpen = ref(false);
const receiptDraftId = ref('');
const receiptOrder = ref<PurchaseOrder | null>(null);
const receiptNote = ref('');
const receiptNumber = ref('');
const receiptDraftItems = ref<ReceiptDraftItem[]>([]);
async function openReceipt(orderId: string, existing?: GoodsReceipt) {
  try {
    receiptOrder.value = await purchasingService.getOrder(orderId);
    receiptDraftId.value = existing?.id || '';
    receiptNumber.value = existing?.receipt_number || '';
    receiptNote.value = existing?.note || '';
    const existingItems = new Map((existing?.items || []).map(item => [item.purchase_order_item_id, item]));
    receiptDraftItems.value = receiptOrder.value.items.map(item => ({
      purchase_order_item_id: item.id, product_sku_id: item.product_sku_id, order_qty: item.order_qty,
      purchase_unit: item.purchase_unit,
      received_qty: existingItems.get(item.id)?.received_qty || 0,
      accepted_qty: existingItems.get(item.id)?.accepted_qty || 0,
      damaged_qty: existingItems.get(item.id)?.damaged_qty || 0,
      batch_number: existingItems.get(item.id)?.batch_number || '',
      expiry_date: existingItems.get(item.id)?.expiry_date || '',
    }));
    receiptDialogOpen.value = true;
  } catch (error) { ui.addToast('error', apiMessage(error)); }
}
async function saveReceipt() {
  if (!receiptOrder.value) return;
  const items = receiptDraftItems.value.filter(item => item.received_qty > 0);
  if (!items.length || items.some(item => !Number.isInteger(item.received_qty) || !Number.isInteger(item.accepted_qty) || !Number.isInteger(item.damaged_qty) || item.accepted_qty < 0 || item.damaged_qty < 0 || item.accepted_qty + item.damaged_qty > item.received_qty)) {
    ui.addToast('error', t('admin.purchasing.receiptQuantitiesRequired'));
    return;
  }
  const input = {
    purchase_order_id: receiptOrder.value.id,
    receipt_number: receiptNumber.value.trim() || undefined,
    note: receiptNote.value.trim(),
    items: items.map(item => ({
      purchase_order_item_id: item.purchase_order_item_id,
      received_qty: item.received_qty,
      accepted_qty: item.accepted_qty,
      damaged_qty: item.damaged_qty,
      batch_number: item.batch_number,
      expiry_date: item.expiry_date,
    })),
  };
  const result = await mutate(() => receiptDraftId.value ? purchasingService.updateReceipt(receiptDraftId.value, input) : purchasingService.createReceipt(input), t(receiptDraftId.value ? 'admin.purchasing.receiptUpdated' : 'admin.purchasing.receiptCreated'));
  if (result) {
    receiptDialogOpen.value = false;
    await loadLookups();
  }
}

const invoiceDialogOpen = ref(false);
const invoiceDraftId = ref('');
const invoiceReceipt = ref<GoodsReceipt | null>(null);
const invoiceDraft = reactive({ supplier_id: '', invoice_number: '', invoice_date: todayLocal(), due_date: '', tax_amount: 0 });
const invoiceDraftItems = ref<InvoiceDraftItem[]>([]);
async function openInvoice(receipt: GoodsReceipt) {
  try {
    const order = await purchasingService.getOrder(receipt.purchase_order_id);
    // shortcut: duplicate invoice hints check the latest 100 supplier invoices; posting remains validated by the API.
    const posted = await purchasingService.listInvoices({ supplier_id: order.supplier_id, status: 'POSTED', page: 1, per_page: 100 });
    const invoicedQty = new Map<string, number>();
    for (const invoice of posted.rows) {
      for (const item of invoice.items) {
        invoicedQty.set(item.goods_receipt_item_id, (invoicedQty.get(item.goods_receipt_item_id) || 0) + item.invoice_qty);
      }
    }
    invoiceReceipt.value = receipt;
    invoiceDraftId.value = '';
    Object.assign(invoiceDraft, { supplier_id: order.supplier_id, invoice_number: '', invoice_date: todayLocal(), due_date: '', tax_amount: 0 });
    invoiceDraftItems.value = receipt.items.map(item => ({ item, remaining: item.accepted_qty - (invoicedQty.get(item.id) || 0) }))
      .filter(({ remaining }) => remaining > 0).map(({ item, remaining }) => {
      const orderItem = order.items.find(candidate => candidate.id === item.purchase_order_item_id);
      return {
        goods_receipt_item_id: item.id,
        label: skuLabel(orderItem?.product_sku_id || '') + ` · ${remaining} ${orderItem?.purchase_unit || ''}`,
        invoice_qty: remaining,
        max_qty: remaining,
        unit_price: orderItem?.unit_price || 0,
      };
    });
    if (!invoiceDraftItems.value.length) { ui.addToast('error', t('admin.purchasing.noAcceptedReceiptItems')); return; }
    invoiceDialogOpen.value = true;
  } catch (error) { ui.addToast('error', apiMessage(error)); }
}
async function editInvoice(invoice: SupplierInvoice) {
  try {
    const [receiptResult, posted] = await Promise.all([
      purchasingService.listReceipts({ status: 'POSTED', page: 1, per_page: 100 }),
      purchasingService.listInvoices({ supplier_id: invoice.supplier_id, status: 'POSTED', page: 1, per_page: 100 }),
    ]);
    const receiptItems = new Map<string, { receipt: GoodsReceipt; item: GoodsReceipt['items'][number] }>();
    for (const receipt of receiptResult.rows) {
      for (const item of receipt.items) receiptItems.set(item.id, { receipt, item });
    }
    const postedQty = new Map<string, number>();
    for (const row of posted.rows) {
      for (const item of row.items) postedQty.set(item.goods_receipt_item_id, (postedQty.get(item.goods_receipt_item_id) || 0) + item.invoice_qty);
    }
    const orderIds = [...new Set(invoice.items.map(item => receiptItems.get(item.goods_receipt_item_id)?.receipt.purchase_order_id).filter((id): id is string => Boolean(id)))];
    const orderCache = new Map(lookupOrders.value.map(order => [order.id, order]));
    const missingOrders = orderIds.filter(id => !orderCache.has(id));
    const fetchedOrders = await Promise.all(missingOrders.map(id => purchasingService.getOrder(id)));
    for (const order of fetchedOrders) orderCache.set(order.id, order);

    invoiceDraftId.value = invoice.id;
    invoiceReceipt.value = null;
    Object.assign(invoiceDraft, {
      supplier_id: invoice.supplier_id,
      invoice_number: invoice.invoice_number,
      invoice_date: invoice.invoice_date,
      due_date: invoice.due_date,
      tax_amount: invoice.tax_amount,
    });
    invoiceDraftItems.value = invoice.items.map(item => {
      const source = receiptItems.get(item.goods_receipt_item_id);
      const order = source ? orderCache.get(source.receipt.purchase_order_id) : undefined;
      const orderItem = order?.items.find(candidate => candidate.id === source?.item.purchase_order_item_id);
      const remaining = source ? source.item.accepted_qty - (postedQty.get(item.goods_receipt_item_id) || 0) : item.invoice_qty;
      return {
        goods_receipt_item_id: item.goods_receipt_item_id,
        label: orderItem ? `${skuLabel(orderItem.product_sku_id)} · ${source?.item.accepted_qty} ${orderItem.purchase_unit}` : item.goods_receipt_item_id.slice(0, 8),
        invoice_qty: item.invoice_qty,
        max_qty: Math.max(item.invoice_qty, remaining),
        unit_price: item.unit_price,
      };
    });
    invoiceDialogOpen.value = true;
  } catch (error) { ui.addToast('error', apiMessage(error)); }
}
const invoiceSubtotal = computed(() => invoiceDraftItems.value.reduce((sum, item) => sum + item.invoice_qty * item.unit_price, 0));
async function saveInvoice() {
  if (!invoiceDraft.invoice_number.trim() || !invoiceDraft.invoice_date || !Number.isFinite(invoiceDraft.tax_amount) || invoiceDraft.tax_amount < 0 || invoiceDraftItems.value.some(item => !Number.isInteger(item.invoice_qty) || item.invoice_qty <= 0 || item.invoice_qty > item.max_qty || !Number.isFinite(item.unit_price) || item.unit_price < 0)) {
    ui.addToast('error', t('admin.purchasing.invoiceRequired'));
    return;
  }
  const input = {
    supplier_id: invoiceDraft.supplier_id, invoice_number: invoiceDraft.invoice_number.trim(),
    invoice_date: invoiceDraft.invoice_date, due_date: invoiceDraft.due_date || undefined,
    tax_amount: invoiceDraft.tax_amount, items: invoiceDraftItems.value.map(item => ({
      goods_receipt_item_id: item.goods_receipt_item_id,
      invoice_qty: item.invoice_qty,
      unit_price: item.unit_price,
    })),
  };
  const result = await mutate(() => invoiceDraftId.value ? purchasingService.updateInvoice(invoiceDraftId.value, input) : purchasingService.createInvoice(input), t(invoiceDraftId.value ? 'admin.purchasing.invoiceUpdated' : 'admin.purchasing.invoiceCreated'));
  if (result) invoiceDialogOpen.value = false;
}

// Supplier payments and allocation
const paymentDialogOpen = ref(false);
const paymentDraft = reactive({ supplier_id: '', payment_method: 'CASH', amount: 0, reference: '', paid_at: todayLocal(), note: '' });
function openPayment() {
  Object.assign(paymentDraft, { supplier_id: '', payment_method: 'CASH', amount: 0, reference: '', paid_at: todayLocal(), note: '' });
  paymentDialogOpen.value = true;
}
const allocationDialogOpen = ref(false);
const allocationPayment = ref<SupplierPayment | null>(null);
const allocationInvoices = ref<DueInvoice[]>([]);
const allocationAmounts = reactive<Record<string, number>>({});

const attachmentDialogOpen = ref(false);
const attachmentLoading = ref(false);
const attachmentUploading = ref(false);
const attachmentOwnerType = ref<PurchasingAttachmentOwner>('GOODS_RECEIPT');
const attachmentOwnerID = ref('');
const attachmentTitle = ref('');
const attachments = ref<PurchasingAttachment[]>([]);
const cameraOpen = ref(false);
const cameraVideo = ref<HTMLVideoElement | null>(null);
const cameraStream = ref<MediaStream | null>(null);
let cameraRequest = 0;
async function openAllocation(payment: SupplierPayment) {
  allocationPayment.value = payment;
  for (const id of Object.keys(allocationAmounts)) delete allocationAmounts[id];
  try {
    const [invoiceResult, paymentResult] = await Promise.all([
      purchasingService.listInvoices({ supplier_id: payment.supplier_id, status: 'POSTED', page: 1, per_page: 100 }),
      purchasingService.listPayments({ supplier_id: payment.supplier_id, page: 1, per_page: 100 }),
    ]);
    const allocatedByInvoice = new Map<string, number>();
    for (const row of paymentResult.rows) {
      for (const allocation of row.allocations) {
        allocatedByInvoice.set(allocation.supplier_invoice_id, (allocatedByInvoice.get(allocation.supplier_invoice_id) || 0) + allocation.amount);
      }
    }
    // shortcut: the picker loads the first 100 invoices and payments; add server-side search when a store outgrows that page.
    allocationInvoices.value = invoiceResult.rows.map(invoice => {
      const paid = allocatedByInvoice.get(invoice.id) || 0;
      return {
        invoice_id: invoice.id,
        supplier_id: invoice.supplier_id,
        supplier_name: supplierName(invoice.supplier_id),
        invoice_number: invoice.invoice_number,
        due_date: invoice.due_date,
        total_amount: invoice.total_amount,
        paid_amount: paid,
        balance: Math.max(0, invoice.total_amount - paid),
      };
    }).filter(invoice => invoice.balance > 0);
    for (const invoice of allocationInvoices.value) allocationAmounts[invoice.invoice_id] = 0;
    allocationDialogOpen.value = true;
  } catch (error) { ui.addToast('error', apiMessage(error)); }
}
const allocationTotal = computed(() => Object.values(allocationAmounts).reduce((sum, amount) => sum + (Number(amount) || 0), 0));
async function savePayment() {
  if (!paymentDraft.supplier_id || !Number.isFinite(paymentDraft.amount) || paymentDraft.amount <= 0 || !paymentDraft.paid_at) { ui.addToast('error', t('admin.purchasing.paymentRequired')); return; }
  const result = await mutate(() => purchasingService.createPayment({
    supplier_id: paymentDraft.supplier_id, payment_method: paymentDraft.payment_method, amount: paymentDraft.amount,
    reference: paymentDraft.reference.trim(), paid_at: paymentDraft.paid_at, note: paymentDraft.note.trim(),
  }), t('admin.purchasing.paymentCreated'));
  if (result) {
    paymentDialogOpen.value = false;
    if (result.unallocated_amount > 0) await openAllocation(result);
  }
}
async function saveAllocation() {
  if (!allocationPayment.value) return;
  const allocations = Object.entries(allocationAmounts).filter(([, amount]) => Number(amount) > 0).map(([supplier_invoice_id, amount]) => ({ supplier_invoice_id, amount: Number(amount) }));
  if (!allocations.length || allocationTotal.value > allocationPayment.value.unallocated_amount) {
    ui.addToast('error', t('admin.purchasing.allocationRequired'));
    return;
  }
  const result = await mutate(() => purchasingService.allocatePayment(allocationPayment.value!.id, allocations), t('admin.purchasing.allocationSaved'));
  if (result) allocationDialogOpen.value = false;
}

async function openEvidence(ownerType: PurchasingAttachmentOwner, ownerID: string, title: string) {
  attachmentOwnerType.value = ownerType;
  attachmentOwnerID.value = ownerID;
  attachmentTitle.value = title;
  attachments.value = [];
  attachmentDialogOpen.value = true;
  attachmentLoading.value = true;
  try {
    const result = await purchasingService.listAttachments(ownerType, ownerID);
    if (attachmentOwnerType.value === ownerType && attachmentOwnerID.value === ownerID) attachments.value = result;
  } catch (error) {
    ui.addToast('error', apiMessage(error));
  } finally {
    if (attachmentOwnerType.value === ownerType && attachmentOwnerID.value === ownerID) attachmentLoading.value = false;
  }
}

function stopCamera() {
  cameraRequest++;
  cameraStream.value?.getTracks().forEach(track => track.stop());
  cameraStream.value = null;
  cameraOpen.value = false;
}

async function startCamera() {
  if (!navigator.mediaDevices?.getUserMedia) {
    ui.addToast('error', t('admin.purchasing.cameraUnavailable'));
    return;
  }
  const request = ++cameraRequest;
  try {
    const stream = await navigator.mediaDevices.getUserMedia({ video: { facingMode: { ideal: 'environment' } }, audio: false });
    if (request !== cameraRequest || !attachmentDialogOpen.value) {
      stream.getTracks().forEach(track => track.stop());
      return;
    }
    cameraStream.value = stream;
    cameraOpen.value = true;
    await nextTick();
    if (request !== cameraRequest || !attachmentDialogOpen.value) {
      stream.getTracks().forEach(track => track.stop());
      return;
    }
    if (cameraVideo.value && cameraStream.value) {
      cameraVideo.value.srcObject = cameraStream.value;
      await cameraVideo.value.play();
    }
  } catch {
    if (request !== cameraRequest) return;
    stopCamera();
    ui.addToast('error', t('admin.purchasing.cameraPermissionDenied'));
  }
}

async function toWebP(source: Blob, fileName: string, alreadyWebP = false): Promise<File> {
  const baseName = fileName.replace(/\.[^.]+$/, '').trim() || 'bukti';
  if (alreadyWebP) return new File([source], `${baseName}.webp`, { type: 'image/webp', lastModified: Date.now() });
  const bitmap = await createImageBitmap(source);
  const canvas = document.createElement('canvas');
  canvas.width = bitmap.width;
  canvas.height = bitmap.height;
  const context = canvas.getContext('2d');
  if (!context) {
    bitmap.close();
    throw new Error(t('admin.purchasing.photoConversionFailed'));
  }
  context.drawImage(bitmap, 0, 0);
  bitmap.close();
  const webp = await new Promise<Blob>((resolve, reject) => {
    canvas.toBlob(blob => blob?.type === 'image/webp' ? resolve(blob) : reject(new Error(t('admin.purchasing.photoConversionFailed'))), 'image/webp', 0.8);
  });
  return new File([webp], `${baseName}.webp`, { type: 'image/webp', lastModified: Date.now() });
}

async function uploadEvidence(source: Blob, fileName: string, alreadyWebP = false) {
  if (!canUploadEvidence.value) return;
  const ownerType = attachmentOwnerType.value;
  const ownerID = attachmentOwnerID.value;
  attachmentUploading.value = true;
  try {
    const file = await toWebP(source, fileName, alreadyWebP);
    if (file.size > 10 * 1024 * 1024) throw new Error(t('admin.purchasing.photoTooLarge'));
    const attachment = await purchasingService.uploadAttachment(ownerType, ownerID, file);
    if (attachmentOwnerType.value === ownerType && attachmentOwnerID.value === ownerID) attachments.value.unshift(attachment);
    ui.addToast('success', t('admin.purchasing.photoUploaded'));
  } catch (error) {
    ui.addToast('error', error instanceof Error ? error.message : apiMessage(error));
  } finally {
    attachmentUploading.value = false;
  }
}

function onPhotoSelected(event: Event) {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  if (file) void uploadEvidence(file, file.name);
  input.value = '';
}

async function capturePhoto() {
  const video = cameraVideo.value;
  if (!video || !video.videoWidth || !video.videoHeight) return;
  const canvas = document.createElement('canvas');
  canvas.width = video.videoWidth;
  canvas.height = video.videoHeight;
  const context = canvas.getContext('2d');
  if (!context) {
    ui.addToast('error', t('admin.purchasing.photoConversionFailed'));
    return;
  }
  context.drawImage(video, 0, 0);
  const photo = await new Promise<Blob | null>(resolve => canvas.toBlob(resolve, 'image/webp', 0.8));
  if (!photo || photo.type !== 'image/webp') {
    ui.addToast('error', t('admin.purchasing.photoConversionFailed'));
    return;
  }
  stopCamera();
  await uploadEvidence(photo, 'bukti-penerimaan.webp', true);
}

watch(attachmentDialogOpen, isOpen => { if (!isOpen) stopCamera(); });
onUnmounted(stopCamera);
</script>

<template>
  <DashboardShell>
    <div v-if="!allowed" class="flex flex-col items-center justify-center rounded-xl border bg-card py-24 text-center">
      <h3 class="text-xl font-semibold">{{ t('admin.shared.accessRestricted') }}</h3>
      <p class="mt-2 max-w-sm text-muted-foreground">{{ t('admin.shared.noPermission', { action: t('admin.purchasing.noPermissionAction') }) }}</p>
    </div>

    <div v-else-if="!isReady" class="py-20 text-center text-muted-foreground">{{ t('admin.shared.loading') }}</div>
    <div v-else class="flex flex-col gap-4">
      <header class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div>
          <h1 class="text-2xl font-bold tracking-tight">{{ t('admin.purchasing.title') }}</h1>
          <p class="mt-1 text-muted-foreground">{{ t('admin.purchasing.description') }}</p>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <Button as="a" href="/panduan-pembelian-supplier/" target="_blank" rel="noopener noreferrer" variant="outline">{{ t('admin.purchasing.tutorial') }}</Button>
          <Button v-if="activeTab === 'suppliers' && canSupplierWrite && hasPermission('suppliers.create')" @click="openSupplier()">{{ t('admin.purchasing.newSupplier') }}</Button>
          <Button v-else-if="activeTab === 'requests' && canRequest" @click="openRequest()">{{ t('admin.purchasing.newRequest') }}</Button>
          <Button v-else-if="activeTab === 'payments' && canPay" @click="openPayment()">{{ t('admin.purchasing.newPayment') }}</Button>
        </div>
      </header>

      <nav class="flex gap-2 overflow-x-auto border-b pb-2" role="group" :aria-label="t('admin.purchasing.sections')">
        <button v-for="tab in tabs" :key="tab.id" type="button" :aria-pressed="activeTab === tab.id" :class="['min-h-10 shrink-0 rounded-md px-3 text-sm font-medium transition-colors', activeTab === tab.id ? 'bg-primary text-primary-foreground' : 'text-muted-foreground hover:bg-muted hover:text-foreground']" @click="activeTab = tab.id">
          {{ tab.label }}
        </button>
      </nav>

      <div v-if="loadError" class="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-destructive/30 bg-destructive/5 p-3 text-sm" role="alert">
        <span>{{ loadError }}</span>
        <Button variant="outline" size="sm" @click="loadActiveTab">{{ t('admin.purchasing.retry') }}</Button>
      </div>

      <section v-if="activeTab === 'overview'" role="tabpanel" class="flex flex-col gap-4">
        <div class="flex flex-wrap items-end gap-3 rounded-lg border bg-card p-4">
          <div class="space-y-2"><Label>{{ t('admin.purchasing.startDate') }}</Label><Input v-model="reportStartDate" type="date" /></div>
          <div class="space-y-2"><Label>{{ t('admin.purchasing.endDate') }}</Label><Input v-model="reportEndDate" type="date" /></div>
          <Button @click="applyReportRange">{{ t('admin.purchasing.applyRange') }}</Button>
        </div>
        <div class="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
          <Card><CardContent class="p-4"><p class="text-sm text-muted-foreground">{{ t('admin.purchasing.orderedValue') }}</p><p class="mt-2 text-xl font-semibold tabular-nums">{{ formatCurrency(summary.ordered_amount) }}</p></CardContent></Card>
          <Card><CardContent class="p-4"><p class="text-sm text-muted-foreground">{{ t('admin.purchasing.orderedUnits') }}</p><p class="mt-2 text-xl font-semibold tabular-nums">{{ summary.ordered_units.toLocaleString() }}</p></CardContent></Card>
          <Card><CardContent class="p-4"><p class="text-sm text-muted-foreground">{{ t('admin.purchasing.receivedUnits') }}</p><p class="mt-2 text-xl font-semibold tabular-nums">{{ summary.received_units.toLocaleString() }}</p></CardContent></Card>
          <Card><CardContent class="p-4"><p class="text-sm text-muted-foreground">{{ t('admin.purchasing.damagedUnits') }}</p><p class="mt-2 text-xl font-semibold tabular-nums">{{ summary.damaged_units.toLocaleString() }}</p></CardContent></Card>
          <Card><CardContent class="p-4"><p class="text-sm text-muted-foreground">{{ t('admin.purchasing.outstandingUnits') }}</p><p class="mt-2 text-xl font-semibold tabular-nums">{{ summary.outstanding_units.toLocaleString() }}</p></CardContent></Card>
          <Card><CardContent class="p-4"><p class="text-sm text-muted-foreground">{{ t('admin.purchasing.invoicedValue') }}</p><p class="mt-2 text-xl font-semibold tabular-nums">{{ formatCurrency(summary.invoiced_amount) }}</p></CardContent></Card>
          <Card><CardContent class="p-4"><p class="text-sm text-muted-foreground">{{ t('admin.purchasing.paidValue') }}</p><p class="mt-2 text-xl font-semibold tabular-nums">{{ formatCurrency(summary.paid_amount) }}</p></CardContent></Card>
        </div>
        <div class="grid gap-4 xl:grid-cols-2">
          <Card>
            <CardHeader><CardTitle class="text-base">{{ t('admin.purchasing.dueInvoices') }}</CardTitle></CardHeader>
            <CardContent class="p-0">
              <div class="overflow-x-auto">
                <Table><TableHeader><TableRow><TableHead>{{ t('admin.purchasing.invoice') }}</TableHead><TableHead>{{ t('admin.purchasing.supplier') }}</TableHead><TableHead>{{ t('admin.purchasing.dueDate') }}</TableHead><TableHead class="text-right">{{ t('admin.purchasing.balance') }}</TableHead></TableRow></TableHeader>
                  <TableBody>
                    <TableRow v-if="loading"><TableCell :colspan="4" class="py-8 text-center text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell></TableRow>
                    <TableRow v-else-if="dueInvoices.length === 0"><TableCell :colspan="4" class="py-8 text-center text-muted-foreground">{{ t('admin.purchasing.noDueInvoices') }}</TableCell></TableRow>
                    <TableRow v-for="invoice in dueInvoices" :key="invoice.invoice_id"><TableCell class="font-medium">{{ invoice.invoice_number }}</TableCell><TableCell>{{ invoice.supplier_name }}</TableCell><TableCell>{{ dateLabel(invoice.due_date) }}</TableCell><TableCell class="text-right font-medium tabular-nums">{{ formatCurrency(invoice.balance) }}</TableCell></TableRow>
                  </TableBody>
                </Table>
              </div>
              <div class="flex justify-center border-t py-3"><PaginationBar :page="reportPage.dueInvoices" :per-page="perPage" :total="reportTotal.dueInvoices" @update:page="setReportPage('dueInvoices', $event)" /></div>
            </CardContent>
          </Card>
          <Card>
            <CardHeader><CardTitle class="text-base">{{ t('admin.purchasing.supplierBalances') }}</CardTitle></CardHeader>
            <CardContent class="p-0">
              <div class="overflow-x-auto">
                <Table><TableHeader><TableRow><TableHead>{{ t('admin.purchasing.supplier') }}</TableHead><TableHead class="text-right">{{ t('admin.purchasing.invoiced') }}</TableHead><TableHead class="text-right">{{ t('admin.purchasing.paid') }}</TableHead><TableHead class="text-right">{{ t('admin.purchasing.balance') }}</TableHead></TableRow></TableHeader>
                  <TableBody>
                    <TableRow v-if="loading"><TableCell :colspan="4" class="py-8 text-center text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell></TableRow>
                    <TableRow v-else-if="balances.length === 0"><TableCell :colspan="4" class="py-8 text-center text-muted-foreground">{{ t('admin.purchasing.noBalances') }}</TableCell></TableRow>
                    <TableRow v-for="balance in balances" :key="balance.supplier_id"><TableCell class="font-medium">{{ balance.supplier_name }}</TableCell><TableCell class="text-right tabular-nums">{{ formatCurrency(balance.invoiced) }}</TableCell><TableCell class="text-right tabular-nums">{{ formatCurrency(balance.paid) }}</TableCell><TableCell class="text-right font-medium tabular-nums">{{ formatCurrency(balance.outstanding) }}</TableCell></TableRow>
                  </TableBody>
                </Table>
              </div>
              <div class="flex justify-center border-t py-3"><PaginationBar :page="reportPage.balances" :per-page="perPage" :total="reportTotal.balances" @update:page="setReportPage('balances', $event)" /></div>
              <div class="flex flex-wrap justify-between gap-2 border-t px-4 py-3 text-sm"><span class="text-muted-foreground">{{ t('admin.purchasing.reconciliation') }}</span><span class="font-semibold tabular-nums">{{ formatCurrency(reconciliationDifference) }} {{ t('admin.purchasing.difference') }}</span></div>
            </CardContent>
          </Card>
        </div>
        <Card>
          <CardHeader><CardTitle class="text-base">{{ t('admin.purchasing.purchaseBySupplier') }}</CardTitle></CardHeader>
          <CardContent class="p-0"><div class="overflow-x-auto"><Table><TableHeader><TableRow><TableHead>{{ t('admin.purchasing.supplier') }}</TableHead><TableHead class="text-right">{{ t('admin.purchasing.orderedUnits') }}</TableHead><TableHead class="text-right">{{ t('admin.purchasing.receivedUnits') }}</TableHead><TableHead class="text-right">{{ t('admin.purchasing.damagedUnits') }}</TableHead><TableHead class="text-right">{{ t('admin.purchasing.outstandingUnits') }}</TableHead><TableHead class="text-right">{{ t('admin.purchasing.orderedValue') }}</TableHead></TableRow></TableHeader><TableBody><TableRow v-if="loading"><TableCell :colspan="6" class="py-8 text-center text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell></TableRow><TableRow v-else-if="supplierPurchases.length === 0"><TableCell :colspan="6" class="py-8 text-center text-muted-foreground">{{ t('admin.purchasing.noSupplierPurchases') }}</TableCell></TableRow><TableRow v-for="supplier in supplierPurchases" :key="supplier.supplier_id"><TableCell class="font-medium">{{ supplier.supplier_name }}</TableCell><TableCell class="text-right tabular-nums">{{ supplier.ordered_units.toLocaleString() }}</TableCell><TableCell class="text-right tabular-nums">{{ supplier.received_units.toLocaleString() }}</TableCell><TableCell class="text-right tabular-nums">{{ supplier.damaged_units.toLocaleString() }}</TableCell><TableCell class="text-right tabular-nums">{{ supplier.outstanding_units.toLocaleString() }}</TableCell><TableCell class="text-right tabular-nums">{{ formatCurrency(supplier.ordered_amount) }}</TableCell></TableRow></TableBody></Table></div><div class="flex justify-center border-t py-3"><PaginationBar :page="reportPage.supplierPurchases" :per-page="perPage" :total="reportTotal.supplierPurchases" @update:page="setReportPage('supplierPurchases', $event)" /></div></CardContent>
        </Card>
      </section>

      <section v-else-if="activeTab === 'suppliers'" role="tabpanel" class="flex flex-col gap-3">
        <Card>
          <CardContent class="p-0">
            <div class="flex flex-wrap items-end gap-3 border-b p-4">
              <div class="space-y-1"><Label for="supplier-search">{{ t('admin.shared.search') }}</Label><Input id="supplier-search" v-model="supplierSearch" class="w-64 max-w-full" :placeholder="t('admin.purchasing.searchSuppliers')" @keyup.enter="page.suppliers = 1; loadActiveTab()" /></div>
              <Button variant="outline" @click="page.suppliers = 1; loadActiveTab()">{{ t('admin.shared.search') }}</Button>
            </div>
            <div class="overflow-x-auto">
              <Table><TableHeader><TableRow><TableHead>{{ t('admin.purchasing.supplier') }}</TableHead><TableHead>{{ t('admin.purchasing.contact') }}</TableHead><TableHead>{{ t('admin.purchasing.taxNumber') }}</TableHead><TableHead>{{ t('admin.shared.status') }}</TableHead><TableHead class="text-right">{{ t('admin.shared.actions') }}</TableHead></TableRow></TableHeader>
                <TableBody>
                  <TableRow v-if="loading"><TableCell :colspan="5" class="py-8 text-center text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell></TableRow>
                  <TableRow v-else-if="suppliers.length === 0"><TableCell :colspan="5" class="py-8 text-center text-muted-foreground">{{ t('admin.purchasing.noSuppliers') }}</TableCell></TableRow>
                  <TableRow v-for="supplier in suppliers" :key="supplier.id">
                    <TableCell><div class="font-medium">{{ supplier.name }}</div><div class="text-xs text-muted-foreground">{{ supplier.code }}</div></TableCell>
                    <TableCell><div>{{ supplier.phone || '—' }}</div><div class="text-xs text-muted-foreground">{{ supplier.email || '—' }}</div></TableCell>
                    <TableCell>{{ supplier.tax_number || '—' }}</TableCell>
                    <TableCell><Badge :class="supplier.is_active ? statusClass('APPROVED') : statusClass('CANCELLED')">{{ supplier.is_active ? t('admin.shared.active') : t('admin.shared.inactive') }}</Badge></TableCell>
                    <TableCell class="text-right"><div class="flex justify-end gap-2"><Button v-if="hasPermission('suppliers.read')" size="sm" variant="outline" @click="openPrices(supplier)">{{ t('admin.purchasing.prices') }}</Button><Button v-if="hasPermission('suppliers.update')" size="sm" variant="outline" @click="openSupplier(supplier)">{{ t('admin.shared.edit') }}</Button></div></TableCell>
                  </TableRow>
                </TableBody>
              </Table>
            </div>
            <div class="flex justify-center py-4"><PaginationBar :page="page.suppliers" :per-page="perPage" :total="totals.suppliers" @update:page="setPage('suppliers', $event)" /></div>
          </CardContent>
        </Card>
      </section>

      <section v-else-if="activeTab === 'requests'" role="tabpanel">
        <Card><CardContent class="p-0"><div class="overflow-x-auto">
          <Table><TableHeader><TableRow><TableHead>{{ t('admin.purchasing.request') }}</TableHead><TableHead>{{ t('admin.purchasing.supplier') }}</TableHead><TableHead>{{ t('admin.purchasing.items') }}</TableHead><TableHead>{{ t('admin.shared.status') }}</TableHead><TableHead>{{ t('admin.purchasing.created') }}</TableHead><TableHead class="text-right">{{ t('admin.shared.actions') }}</TableHead></TableRow></TableHeader>
            <TableBody>
              <TableRow v-if="loading"><TableCell :colspan="6" class="py-8 text-center text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell></TableRow>
              <TableRow v-else-if="requests.length === 0"><TableCell :colspan="6" class="py-8 text-center text-muted-foreground">{{ t('admin.purchasing.noRequests') }}</TableCell></TableRow>
              <TableRow v-for="request in requests" :key="request.id"><TableCell class="font-medium">{{ request.request_number }}</TableCell><TableCell>{{ supplierName(request.supplier_id) }}</TableCell><TableCell class="max-w-80 truncate">{{ requestItemSummary(request) }}</TableCell><TableCell><Badge :class="statusClass(request.status)">{{ statusText(request.status) }}</Badge></TableCell><TableCell>{{ dateLabel(request.created_at) }}</TableCell>
                <TableCell class="text-right"><div class="flex justify-end gap-2">
                  <Button v-if="request.status === 'DRAFT' && canRequest" size="sm" variant="outline" @click="openRequest(request)">{{ t('admin.shared.edit') }}</Button>
                  <Button v-if="request.status === 'DRAFT' && canRequest" size="sm" :disabled="pending" @click="mutate(() => purchasingService.submitRequest(request.id), t('admin.purchasing.requestSubmitted'))">{{ t('admin.purchasing.submit') }}</Button>
                  <template v-if="request.status === 'SUBMITTED' && canApprove"><Button size="sm" :disabled="pending" @click="mutate(() => purchasingService.approveRequest(request.id), t('admin.purchasing.requestApproved'))">{{ t('admin.purchasing.approve') }}</Button><Button size="sm" variant="outline" :disabled="pending" @click="openReject(request)">{{ t('admin.purchasing.reject') }}</Button></template>
                  <Button v-if="request.status === 'APPROVED' && canOrder" size="sm" :disabled="pending" @click="openOrder(request)">{{ t('admin.purchasing.createOrder') }}</Button>
                </div></TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </div><div class="flex justify-center py-4"><PaginationBar :page="page.requests" :per-page="perPage" :total="totals.requests" @update:page="setPage('requests', $event)" /></div></CardContent></Card>
      </section>

      <section v-else-if="activeTab === 'orders'" role="tabpanel">
        <Card><CardContent class="p-0"><div class="overflow-x-auto">
          <Table><TableHeader><TableRow><TableHead>{{ t('admin.purchasing.order') }}</TableHead><TableHead>{{ t('admin.purchasing.supplier') }}</TableHead><TableHead>{{ t('admin.purchasing.items') }}</TableHead><TableHead>{{ t('admin.shared.status') }}</TableHead><TableHead>{{ t('admin.purchasing.orderedAt') }}</TableHead><TableHead class="text-right">{{ t('admin.shared.actions') }}</TableHead></TableRow></TableHeader>
            <TableBody>
              <TableRow v-if="loading"><TableCell :colspan="6" class="py-8 text-center text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell></TableRow>
              <TableRow v-else-if="orders.length === 0"><TableCell :colspan="6" class="py-8 text-center text-muted-foreground">{{ t('admin.purchasing.noOrders') }}</TableCell></TableRow>
              <TableRow v-for="order in orders" :key="order.id"><TableCell class="font-medium">{{ order.po_number }}</TableCell><TableCell>{{ supplierName(order.supplier_id) }}</TableCell><TableCell>{{ order.items.length }} {{ t('admin.purchasing.lines') }}</TableCell><TableCell><Badge :class="statusClass(order.status)">{{ statusText(order.status) }}</Badge></TableCell><TableCell>{{ dateLabel(order.ordered_at) }}</TableCell><TableCell class="text-right"><div class="flex justify-end gap-2"><Button v-if="['ORDERED', 'PARTIALLY_RECEIVED'].includes(order.status) && canReceive" size="sm" @click="openReceipt(order.id)">{{ t('admin.purchasing.receive') }}</Button><Button v-if="order.status === 'ORDERED' && canOrder" size="sm" variant="outline" :disabled="pending" @click="mutate(() => purchasingService.cancelOrder(order.id), t('admin.purchasing.orderCancelled'))">{{ t('admin.purchasing.cancelOrder') }}</Button></div></TableCell></TableRow>
            </TableBody>
          </Table>
        </div><div class="flex justify-center py-4"><PaginationBar :page="page.orders" :per-page="perPage" :total="totals.orders" @update:page="setPage('orders', $event)" /></div></CardContent></Card>
      </section>

      <section v-else-if="activeTab === 'receipts'" role="tabpanel">
        <Card><CardContent class="p-0"><div class="overflow-x-auto">
          <Table><TableHeader><TableRow><TableHead>{{ t('admin.purchasing.receipt') }}</TableHead><TableHead>{{ t('admin.purchasing.order') }}</TableHead><TableHead>{{ t('admin.purchasing.qtyReceived') }}</TableHead><TableHead>{{ t('admin.shared.status') }}</TableHead><TableHead>{{ t('admin.purchasing.receivedAt') }}</TableHead><TableHead class="text-right">{{ t('admin.shared.actions') }}</TableHead></TableRow></TableHeader>
            <TableBody>
              <TableRow v-if="loading"><TableCell :colspan="6" class="py-8 text-center text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell></TableRow>
              <TableRow v-else-if="receipts.length === 0"><TableCell :colspan="6" class="py-8 text-center text-muted-foreground">{{ t('admin.purchasing.noReceipts') }}</TableCell></TableRow>
              <TableRow v-for="receipt in receipts" :key="receipt.id"><TableCell class="font-medium">{{ receipt.receipt_number }}</TableCell><TableCell>{{ orderName(receipt.purchase_order_id) }}</TableCell><TableCell>{{ receivedQty(receipt) }}</TableCell><TableCell><Badge :class="statusClass(receipt.status)">{{ statusText(receipt.status) }}</Badge></TableCell><TableCell>{{ dateLabel(receipt.received_at) }}</TableCell><TableCell class="text-right"><div class="flex justify-end gap-2"><Button size="sm" variant="outline" @click="openEvidence('GOODS_RECEIPT', receipt.id, receipt.receipt_number)">{{ t('admin.purchasing.evidencePhotos') }}</Button><Button v-if="receipt.status === 'DRAFT' && canReceive" size="sm" variant="outline" @click="openReceipt(receipt.purchase_order_id, receipt)">{{ t('admin.shared.edit') }}</Button><Button v-if="receipt.status === 'DRAFT' && canReceive" size="sm" :disabled="pending" @click="mutate(() => purchasingService.postReceipt(receipt.id), t('admin.purchasing.receiptPosted'))">{{ t('admin.purchasing.post') }}</Button><Button v-if="receipt.status === 'POSTED' && canInvoice" size="sm" variant="outline" @click="openInvoice(receipt)">{{ t('admin.purchasing.createInvoice') }}</Button></div></TableCell></TableRow>
            </TableBody>
          </Table>
        </div><div class="flex justify-center py-4"><PaginationBar :page="page.receipts" :per-page="perPage" :total="totals.receipts" @update:page="setPage('receipts', $event)" /></div></CardContent></Card>
      </section>

      <section v-else-if="activeTab === 'invoices'" role="tabpanel">
        <Card><CardContent class="p-0"><div class="overflow-x-auto">
          <Table><TableHeader><TableRow><TableHead>{{ t('admin.purchasing.invoice') }}</TableHead><TableHead>{{ t('admin.purchasing.supplier') }}</TableHead><TableHead>{{ t('admin.purchasing.invoiceDate') }}</TableHead><TableHead>{{ t('admin.purchasing.dueDate') }}</TableHead><TableHead>{{ t('admin.shared.status') }}</TableHead><TableHead class="text-right">{{ t('admin.purchasing.amount') }}</TableHead><TableHead class="text-right">{{ t('admin.shared.actions') }}</TableHead></TableRow></TableHeader>
            <TableBody>
              <TableRow v-if="loading"><TableCell :colspan="7" class="py-8 text-center text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell></TableRow>
              <TableRow v-else-if="invoices.length === 0"><TableCell :colspan="7" class="py-8 text-center text-muted-foreground">{{ t('admin.purchasing.noInvoices') }}</TableCell></TableRow>
              <TableRow v-for="invoice in invoices" :key="invoice.id"><TableCell class="font-medium">{{ invoice.invoice_number }}</TableCell><TableCell>{{ supplierName(invoice.supplier_id) }}</TableCell><TableCell>{{ dateLabel(invoice.invoice_date) }}</TableCell><TableCell>{{ dateLabel(invoice.due_date) }}</TableCell><TableCell><Badge :class="statusClass(invoice.payment_status || invoice.status)">{{ statusText(invoice.payment_status || invoice.status) }}</Badge></TableCell><TableCell class="text-right font-medium tabular-nums">{{ formatCurrency(invoice.total_amount) }}</TableCell><TableCell class="text-right"><div class="flex justify-end gap-2"><Button size="sm" variant="outline" @click="openEvidence('SUPPLIER_INVOICE', invoice.id, invoice.invoice_number)">{{ t('admin.purchasing.evidencePhotos') }}</Button><Button v-if="invoice.status === 'DRAFT' && canInvoice" size="sm" variant="outline" @click="editInvoice(invoice)">{{ t('admin.shared.edit') }}</Button><Button v-if="invoice.status === 'DRAFT' && canInvoice" size="sm" :disabled="pending" @click="mutate(() => purchasingService.postInvoice(invoice.id), t('admin.purchasing.invoicePosted'))">{{ t('admin.purchasing.post') }}</Button></div></TableCell></TableRow>
            </TableBody>
          </Table>
        </div><div class="flex justify-center py-4"><PaginationBar :page="page.invoices" :per-page="perPage" :total="totals.invoices" @update:page="setPage('invoices', $event)" /></div></CardContent></Card>
      </section>

      <section v-else role="tabpanel">
        <Card><CardContent class="p-0"><div class="overflow-x-auto">
          <Table><TableHeader><TableRow><TableHead>{{ t('admin.purchasing.supplier') }}</TableHead><TableHead>{{ t('admin.purchasing.paidAt') }}</TableHead><TableHead>{{ t('admin.purchasing.method') }}</TableHead><TableHead>{{ t('admin.purchasing.reference') }}</TableHead><TableHead class="text-right">{{ t('admin.purchasing.amount') }}</TableHead><TableHead class="text-right">{{ t('admin.purchasing.unallocated') }}</TableHead><TableHead class="text-right">{{ t('admin.shared.actions') }}</TableHead></TableRow></TableHeader>
            <TableBody>
              <TableRow v-if="loading"><TableCell :colspan="7" class="py-8 text-center text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell></TableRow>
              <TableRow v-else-if="payments.length === 0"><TableCell :colspan="7" class="py-8 text-center text-muted-foreground">{{ t('admin.purchasing.noPayments') }}</TableCell></TableRow>
              <TableRow v-for="payment in payments" :key="payment.id"><TableCell class="font-medium">{{ supplierName(payment.supplier_id) }}</TableCell><TableCell>{{ dateLabel(payment.paid_at) }}</TableCell><TableCell>{{ payment.payment_method }}</TableCell><TableCell>{{ payment.reference || '—' }}</TableCell><TableCell class="text-right tabular-nums">{{ formatCurrency(payment.amount) }}</TableCell><TableCell class="text-right tabular-nums">{{ formatCurrency(payment.unallocated_amount) }}</TableCell><TableCell class="text-right"><Button v-if="canPay && payment.unallocated_amount > 0" size="sm" variant="outline" @click="openAllocation(payment)">{{ t('admin.purchasing.allocate') }}</Button></TableCell></TableRow>
            </TableBody>
          </Table>
        </div><div class="flex justify-center py-4"><PaginationBar :page="page.payments" :per-page="perPage" :total="totals.payments" @update:page="setPage('payments', $event)" /></div></CardContent></Card>
      </section>

      <Dialog v-model:open="supplierDialogOpen">
        <DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-xl"><DialogHeader><DialogTitle>{{ supplierForm.id ? t('admin.purchasing.editSupplier') : t('admin.purchasing.newSupplier') }}</DialogTitle><DialogDescription>{{ t('admin.purchasing.supplierFormDescription') }}</DialogDescription></DialogHeader>
          <div class="grid gap-4 sm:grid-cols-2">
            <div class="space-y-2"><Label for="supplier-code">{{ t('admin.purchasing.code') }} <span class="text-destructive" aria-hidden="true">*</span></Label><Input id="supplier-code" v-model="supplierForm.code" autocomplete="off" required /></div>
            <div class="space-y-2"><Label for="supplier-name">{{ t('admin.purchasing.supplierName') }} <span class="text-destructive" aria-hidden="true">*</span></Label><Input id="supplier-name" v-model="supplierForm.name" autocomplete="organization" required /></div>
            <div class="space-y-2"><Label for="supplier-email">{{ t('admin.shared.email') }}</Label><Input id="supplier-email" v-model="supplierForm.email" type="email" autocomplete="email" /></div>
            <div class="space-y-2"><Label for="supplier-phone">{{ t('admin.purchasing.phone') }}</Label><Input id="supplier-phone" v-model="supplierForm.phone" autocomplete="tel" /></div>
            <div class="space-y-2 sm:col-span-2"><Label for="supplier-address">{{ t('admin.purchasing.address') }}</Label><Input id="supplier-address" v-model="supplierForm.address" autocomplete="street-address" /></div>
            <div class="space-y-2"><Label for="supplier-tax">{{ t('admin.purchasing.taxNumber') }}</Label><Input id="supplier-tax" v-model="supplierForm.tax_number" /></div>
            <label class="flex min-h-10 items-center gap-2 self-end text-sm"><input v-model="supplierForm.is_active" type="checkbox" class="size-4 accent-primary" />{{ t('admin.shared.active') }}</label>
          </div>
          <DialogFooter><Button variant="outline" @click="supplierDialogOpen = false">{{ t('admin.shared.cancel') }}</Button><Button :disabled="pending || !supplierFormValid" @click="saveSupplier">{{ pending ? t('admin.shared.saving') : t('admin.shared.save') }}</Button></DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog v-model:open="priceDialogOpen">
        <DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-3xl"><DialogHeader><DialogTitle>{{ t('admin.purchasing.supplierPrices', { name: priceSupplier?.name || '' }) }}</DialogTitle><DialogDescription>{{ t('admin.purchasing.priceDescription') }}</DialogDescription></DialogHeader>
          <div v-if="hasPermission('suppliers.update')" class="grid gap-3 rounded-lg border p-3 sm:grid-cols-2 lg:grid-cols-5">
            <div class="space-y-2 sm:col-span-2 lg:col-span-2"><Label>{{ t('admin.purchasing.productSku') }}</Label><Select :model-value="priceForm.product_sku_id" @update:model-value="selectPriceSku"><SelectTrigger class="w-full"><SelectValue :placeholder="t('admin.purchasing.selectSku')" /></SelectTrigger><SelectContent><SelectItem v-for="option in skuOptions" :key="option.sku.id" :value="option.sku.id">{{ option.product.name }} · {{ option.sku.sku }} ({{ option.sku.unit }})</SelectItem></SelectContent></Select></div>
            <div class="space-y-2"><Label>{{ t('admin.purchasing.purchaseUnit') }}</Label><Input v-model="priceForm.purchase_unit" /></div>
            <div class="space-y-2"><Label>{{ t('admin.purchasing.conversion') }}</Label><Input v-model.number="priceForm.stock_units_per_purchase_unit" type="number" min="1" step="1" /><p class="text-xs text-muted-foreground">{{ t('admin.purchasing.conversionHint') }}</p></div>
            <div class="space-y-2"><Label>{{ t('admin.purchasing.unitPrice') }}</Label><Input v-model.number="priceForm.unit_price" type="number" min="0" step="1" /></div>
            <div class="space-y-2 sm:col-span-2 lg:col-span-4"><Label>{{ t('admin.purchasing.supplierItemCode') }}</Label><Input v-model="priceForm.supplier_item_code" /></div>
            <div class="flex items-end"><Button class="w-full" :disabled="pending || lookupsLoading" @click="savePrice">{{ t('admin.purchasing.savePrice') }}</Button></div>
          </div>
          <div class="overflow-x-auto rounded-lg border"><Table><TableHeader><TableRow><TableHead>{{ t('admin.purchasing.productSku') }}</TableHead><TableHead>{{ t('admin.purchasing.purchaseUnit') }}</TableHead><TableHead>{{ t('admin.purchasing.conversion') }}</TableHead><TableHead>{{ t('admin.purchasing.supplierItemCode') }}</TableHead><TableHead class="text-right">{{ t('admin.purchasing.unitPrice') }}</TableHead></TableRow></TableHeader><TableBody><TableRow v-if="pricesLoading"><TableCell :colspan="5" class="py-6 text-center text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell></TableRow><TableRow v-else-if="prices.length === 0"><TableCell :colspan="5" class="py-6 text-center text-muted-foreground">{{ t('admin.purchasing.noPrices') }}</TableCell></TableRow><TableRow v-for="price in prices" :key="price.id"><TableCell class="font-medium">{{ skuLabel(price.product_sku_id) }}</TableCell><TableCell>{{ price.purchase_unit }}</TableCell><TableCell>{{ price.stock_units_per_purchase_unit }}</TableCell><TableCell>{{ price.supplier_item_code || '—' }}</TableCell><TableCell class="text-right">{{ formatCurrency(price.unit_price) }}</TableCell></TableRow></TableBody></Table></div>
          <DialogFooter><Button variant="outline" @click="priceDialogOpen = false">{{ t('admin.shared.cancel') }}</Button></DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog v-model:open="requestDialogOpen">
        <DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-3xl"><DialogHeader><DialogTitle>{{ t(requestDraftId ? 'admin.purchasing.editRequest' : 'admin.purchasing.newRequest') }}</DialogTitle><DialogDescription>{{ t('admin.purchasing.requestFormDescription') }}</DialogDescription></DialogHeader>
          <div class="space-y-4">
            <div class="space-y-2"><Label>{{ t('admin.purchasing.supplierOptional') }}</Label><Select :model-value="requestDraft.supplier_id || '__none'" @update:model-value="selectRequestSupplier"><SelectTrigger class="w-full"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="__none">{{ t('admin.purchasing.chooseLater') }}</SelectItem><SelectItem v-for="supplier in activeSupplierOptions" :key="supplier.id" :value="supplier.id">{{ supplier.name }} ({{ supplier.code }})</SelectItem></SelectContent></Select></div>
            <div class="space-y-2"><Label>{{ t('admin.purchasing.note') }}</Label><Input v-model="requestDraft.note" /></div>
            <div class="space-y-3"><div class="flex items-center justify-between"><Label>{{ t('admin.purchasing.requestItems') }}</Label><Button size="sm" variant="outline" @click="addRequestItem">{{ t('admin.purchasing.addItem') }}</Button></div>
              <div v-for="(item, index) in requestDraft.items" :key="index" class="grid gap-2 rounded-lg border p-3 sm:grid-cols-[minmax(0,1fr)_8rem_minmax(0,1fr)_auto] sm:items-end">
                <div class="space-y-2"><Label>{{ t('admin.purchasing.productSku') }}</Label><Select v-model="item.product_sku_id"><SelectTrigger class="w-full"><SelectValue :placeholder="t('admin.purchasing.selectSku')" /></SelectTrigger><SelectContent><SelectItem v-for="option in skuOptions" :key="option.sku.id" :value="option.sku.id">{{ option.product.name }} · {{ option.sku.sku }} ({{ option.sku.unit }})</SelectItem></SelectContent></Select></div>
                <div class="space-y-2"><Label>{{ t('admin.purchasing.quantity') }}</Label><Input v-model.number="item.requested_stock_qty" type="number" min="1" step="1" /></div>
                <div class="space-y-2"><Label>{{ t('admin.purchasing.note') }}</Label><Input v-model="item.note" /></div>
                <Button size="icon" variant="outline" :disabled="requestDraft.items.length === 1" :aria-label="t('admin.purchasing.removeItem')" @click="removeRequestItem(index)">×</Button>
              </div>
            </div>
          </div>
          <DialogFooter><Button variant="outline" @click="requestDialogOpen = false">{{ t('admin.shared.cancel') }}</Button><Button :disabled="pending" @click="saveRequest">{{ pending ? t('admin.shared.saving') : t('admin.purchasing.saveDraft') }}</Button></DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog v-model:open="rejectDialogOpen"><DialogContent class="sm:max-w-md"><DialogHeader><DialogTitle>{{ t('admin.purchasing.rejectRequest') }}</DialogTitle><DialogDescription>{{ t('admin.purchasing.rejectionDescription') }}</DialogDescription></DialogHeader><div class="space-y-2"><Label>{{ t('admin.purchasing.rejectionReason') }}</Label><Input v-model="rejectionReason" /></div><DialogFooter><Button variant="outline" @click="rejectDialogOpen = false">{{ t('admin.shared.cancel') }}</Button><Button variant="destructive" :disabled="pending" @click="rejectRequest">{{ t('admin.purchasing.reject') }}</Button></DialogFooter></DialogContent></Dialog>

      <Dialog v-model:open="orderDialogOpen"><DialogContent class="sm:max-w-lg"><DialogHeader><DialogTitle>{{ t('admin.purchasing.createOrder') }}</DialogTitle><DialogDescription>{{ t('admin.purchasing.orderFormDescription', { number: orderRequest?.request_number || '' }) }}</DialogDescription></DialogHeader><div class="space-y-4"><div class="space-y-2"><Label>{{ t('admin.purchasing.supplier') }}</Label><Select v-model="orderSupplierId"><SelectTrigger class="w-full"><SelectValue :placeholder="t('admin.purchasing.selectSupplier')" /></SelectTrigger><SelectContent><SelectItem v-for="supplier in activeSupplierOptions" :key="supplier.id" :value="supplier.id">{{ supplier.name }} ({{ supplier.code }})</SelectItem></SelectContent></Select></div><div class="space-y-2"><Label>{{ t('admin.purchasing.note') }}</Label><Input v-model="orderNote" /></div><p class="text-sm text-muted-foreground">{{ t('admin.purchasing.orderPriceHint') }}</p></div><DialogFooter><Button variant="outline" @click="orderDialogOpen = false">{{ t('admin.shared.cancel') }}</Button><Button :disabled="pending" @click="saveOrder">{{ pending ? t('admin.shared.saving') : t('admin.purchasing.createOrder') }}</Button></DialogFooter></DialogContent></Dialog>

      <Dialog v-model:open="receiptDialogOpen"><DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-4xl"><DialogHeader><DialogTitle>{{ t(receiptDraftId ? 'admin.purchasing.editReceipt' : 'admin.purchasing.newReceipt') }}</DialogTitle><DialogDescription>{{ t('admin.purchasing.receiptFormDescription', { number: receiptOrder?.po_number || '' }) }}</DialogDescription></DialogHeader><div class="space-y-4"><div class="grid gap-4 sm:grid-cols-2"><div class="space-y-2"><Label>{{ t('admin.purchasing.receiptNumber') }}</Label><Input v-model="receiptNumber" /></div><div class="space-y-2"><Label>{{ t('admin.purchasing.note') }}</Label><Input v-model="receiptNote" /></div></div><div class="overflow-x-auto rounded-lg border"><Table><TableHeader><TableRow><TableHead>{{ t('admin.purchasing.productSku') }}</TableHead><TableHead>{{ t('admin.purchasing.ordered') }}</TableHead><TableHead>{{ t('admin.purchasing.received') }}</TableHead><TableHead>{{ t('admin.purchasing.accepted') }}</TableHead><TableHead>{{ t('admin.purchasing.damaged') }}</TableHead><TableHead>{{ t('admin.purchasing.batch') }}</TableHead><TableHead>{{ t('admin.purchasing.expiry') }}</TableHead></TableRow></TableHeader><TableBody><TableRow v-for="item in receiptDraftItems" :key="item.purchase_order_item_id"><TableCell class="min-w-44 font-medium">{{ skuLabel(item.product_sku_id) }}</TableCell><TableCell>{{ item.order_qty }} {{ item.purchase_unit }}</TableCell><TableCell><Input v-model.number="item.received_qty" type="number" min="0" step="1" class="w-24" /></TableCell><TableCell><Input v-model.number="item.accepted_qty" type="number" min="0" step="1" class="w-24" /></TableCell><TableCell><Input v-model.number="item.damaged_qty" type="number" min="0" step="1" class="w-24" /></TableCell><TableCell><Input v-model="item.batch_number" class="w-28" /></TableCell><TableCell><Input v-model="item.expiry_date" type="date" class="w-36" /></TableCell></TableRow></TableBody></Table></div></div><DialogFooter><Button variant="outline" @click="receiptDialogOpen = false">{{ t('admin.shared.cancel') }}</Button><Button :disabled="pending" @click="saveReceipt">{{ pending ? t('admin.shared.saving') : t('admin.purchasing.saveDraft') }}</Button></DialogFooter></DialogContent></Dialog>

      <Dialog v-model:open="invoiceDialogOpen"><DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-3xl"><DialogHeader><DialogTitle>{{ t(invoiceDraftId ? 'admin.purchasing.editInvoice' : 'admin.purchasing.newInvoice') }}</DialogTitle><DialogDescription>{{ invoiceDraftId ? t('admin.purchasing.editInvoiceDescription') : t('admin.purchasing.invoiceFormDescription', { number: invoiceReceipt?.receipt_number || '' }) }}</DialogDescription></DialogHeader><div class="grid gap-4 sm:grid-cols-2"><div class="space-y-2"><Label>{{ t('admin.purchasing.supplier') }}</Label><Input :model-value="supplierName(invoiceDraft.supplier_id)" disabled /></div><div class="space-y-2"><Label>{{ t('admin.purchasing.invoiceNumber') }}</Label><Input v-model="invoiceDraft.invoice_number" /></div><div class="space-y-2"><Label>{{ t('admin.purchasing.invoiceDate') }}</Label><Input v-model="invoiceDraft.invoice_date" type="date" /></div><div class="space-y-2"><Label>{{ t('admin.purchasing.dueDate') }}</Label><Input v-model="invoiceDraft.due_date" type="date" /></div><div class="space-y-2"><Label>{{ t('admin.purchasing.taxAmount') }}</Label><Input v-model.number="invoiceDraft.tax_amount" type="number" min="0" step="1" /></div></div><div class="mt-4 overflow-x-auto rounded-lg border"><Table><TableHeader><TableRow><TableHead>{{ t('admin.purchasing.productSku') }}</TableHead><TableHead>{{ t('admin.purchasing.quantity') }}</TableHead><TableHead>{{ t('admin.purchasing.unitPrice') }}</TableHead><TableHead class="text-right">{{ t('admin.purchasing.subtotal') }}</TableHead></TableRow></TableHeader><TableBody><TableRow v-for="item in invoiceDraftItems" :key="item.goods_receipt_item_id"><TableCell class="min-w-48">{{ item.label }}</TableCell><TableCell><Input v-model.number="item.invoice_qty" type="number" min="1" :max="item.max_qty" step="1" class="w-24" /></TableCell><TableCell><Input v-model.number="item.unit_price" type="number" min="0" step="1" class="w-32" /></TableCell><TableCell class="text-right tabular-nums">{{ formatCurrency(item.invoice_qty * item.unit_price) }}</TableCell></TableRow><TableRow><TableCell :colspan="3" class="text-right font-medium">{{ t('admin.purchasing.subtotal') }}</TableCell><TableCell class="text-right font-semibold">{{ formatCurrency(invoiceSubtotal) }}</TableCell></TableRow></TableBody></Table></div><DialogFooter><Button variant="outline" @click="invoiceDialogOpen = false">{{ t('admin.shared.cancel') }}</Button><Button :disabled="pending" @click="saveInvoice">{{ pending ? t('admin.shared.saving') : t('admin.purchasing.saveDraft') }}</Button></DialogFooter></DialogContent></Dialog>

      <Dialog v-model:open="paymentDialogOpen"><DialogContent class="sm:max-w-xl"><DialogHeader><DialogTitle>{{ t('admin.purchasing.newPayment') }}</DialogTitle><DialogDescription>{{ t('admin.purchasing.paymentFormDescription') }}</DialogDescription></DialogHeader><div class="grid gap-4 sm:grid-cols-2"><div class="space-y-2 sm:col-span-2"><Label>{{ t('admin.purchasing.supplier') }}</Label><Select v-model="paymentDraft.supplier_id"><SelectTrigger class="w-full"><SelectValue :placeholder="t('admin.purchasing.selectSupplier')" /></SelectTrigger><SelectContent><SelectItem v-for="supplier in activeSupplierOptions" :key="supplier.id" :value="supplier.id">{{ supplier.name }} ({{ supplier.code }})</SelectItem></SelectContent></Select></div><div class="space-y-2"><Label>{{ t('admin.purchasing.method') }}</Label><Select v-model="paymentDraft.payment_method"><SelectTrigger class="w-full"><SelectValue /></SelectTrigger><SelectContent><SelectItem value="CASH">{{ t('admin.purchasing.cash') }}</SelectItem><SelectItem value="BANK_TRANSFER">{{ t('admin.purchasing.bankTransfer') }}</SelectItem><SelectItem value="CARD">{{ t('admin.purchasing.card') }}</SelectItem><SelectItem value="EWALLET">{{ t('admin.purchasing.ewallet') }}</SelectItem><SelectItem value="OTHER">{{ t('admin.purchasing.other') }}</SelectItem></SelectContent></Select></div><div class="space-y-2"><Label>{{ t('admin.purchasing.amount') }}</Label><Input v-model.number="paymentDraft.amount" type="number" min="1" step="1" /></div><div class="space-y-2"><Label>{{ t('admin.purchasing.paidAt') }}</Label><Input v-model="paymentDraft.paid_at" type="date" /></div><div class="space-y-2"><Label>{{ t('admin.purchasing.reference') }}</Label><Input v-model="paymentDraft.reference" /></div><div class="space-y-2 sm:col-span-2"><Label>{{ t('admin.purchasing.note') }}</Label><Input v-model="paymentDraft.note" /></div></div><DialogFooter><Button variant="outline" @click="paymentDialogOpen = false">{{ t('admin.shared.cancel') }}</Button><Button :disabled="pending" @click="savePayment">{{ pending ? t('admin.shared.saving') : t('admin.purchasing.savePayment') }}</Button></DialogFooter></DialogContent></Dialog>

      <Dialog v-model:open="attachmentDialogOpen">
        <DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-3xl">
          <DialogHeader><DialogTitle>{{ t('admin.purchasing.evidenceFor', { document: attachmentTitle }) }}</DialogTitle><DialogDescription>{{ t('admin.purchasing.evidenceDescription') }}</DialogDescription></DialogHeader>
          <div v-if="canUploadEvidence" class="flex flex-wrap gap-2">
            <label class="inline-flex min-h-10 cursor-pointer items-center justify-center rounded-md border bg-background px-4 text-sm font-medium hover:bg-muted" :class="attachmentUploading ? 'pointer-events-none opacity-50' : ''">
              {{ attachmentUploading ? t('admin.shared.saving') : t('admin.purchasing.uploadPhoto') }}
              <input class="sr-only" type="file" accept="image/*" :disabled="attachmentUploading" @change="onPhotoSelected">
            </label>
            <Button variant="outline" :disabled="attachmentUploading || cameraOpen" @click="startCamera">{{ t('admin.purchasing.takePhoto') }}</Button>
          </div>
          <div v-if="cameraOpen" class="space-y-3 rounded-lg border p-3">
            <video ref="cameraVideo" class="max-h-[55vh] w-full rounded-md bg-black object-contain" autoplay playsinline muted />
            <div class="flex justify-end gap-2"><Button variant="outline" @click="stopCamera">{{ t('admin.shared.cancel') }}</Button><Button :disabled="attachmentUploading" @click="capturePhoto">{{ t('admin.purchasing.capturePhoto') }}</Button></div>
          </div>
          <div v-if="attachmentLoading" class="py-8 text-center text-sm text-muted-foreground">{{ t('admin.shared.loading') }}</div>
          <p v-else-if="attachments.length === 0" class="rounded-lg border border-dashed p-8 text-center text-sm text-muted-foreground">{{ t('admin.purchasing.noEvidencePhotos') }}</p>
          <div v-else class="grid grid-cols-2 gap-3 sm:grid-cols-3">
            <a v-for="attachment in attachments" :key="attachment.id" class="group overflow-hidden rounded-lg border" :href="attachment.url" target="_blank" rel="noopener noreferrer">
              <img :src="attachment.url" :alt="attachment.file_name" class="aspect-square w-full bg-muted object-cover transition-transform group-hover:scale-[1.02]">
              <span class="block truncate px-2 py-2 text-xs text-muted-foreground">{{ attachment.file_name }}</span>
            </a>
          </div>
          <DialogFooter><Button variant="outline" @click="attachmentDialogOpen = false">{{ t('admin.shared.close') }}</Button></DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog v-model:open="allocationDialogOpen"><DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-2xl"><DialogHeader><DialogTitle>{{ t('admin.purchasing.allocatePayment') }}</DialogTitle><DialogDescription>{{ t('admin.purchasing.allocationDescription', { amount: formatCurrency(allocationPayment?.unallocated_amount || 0) }) }}</DialogDescription></DialogHeader><div class="overflow-x-auto rounded-lg border"><Table><TableHeader><TableRow><TableHead>{{ t('admin.purchasing.invoice') }}</TableHead><TableHead>{{ t('admin.purchasing.dueDate') }}</TableHead><TableHead class="text-right">{{ t('admin.purchasing.balance') }}</TableHead><TableHead class="text-right">{{ t('admin.purchasing.allocateAmount') }}</TableHead></TableRow></TableHeader><TableBody><TableRow v-if="allocationInvoices.length === 0"><TableCell :colspan="4" class="py-8 text-center text-muted-foreground">{{ t('admin.purchasing.noDueInvoices') }}</TableCell></TableRow><TableRow v-for="invoice in allocationInvoices" :key="invoice.invoice_id"><TableCell class="font-medium">{{ invoice.invoice_number }}</TableCell><TableCell>{{ dateLabel(invoice.due_date) }}</TableCell><TableCell class="text-right tabular-nums">{{ formatCurrency(invoice.balance) }}</TableCell><TableCell><Input v-model.number="allocationAmounts[invoice.invoice_id]" type="number" min="0" :max="invoice.balance" step="1" class="ml-auto w-32" /></TableCell></TableRow></TableBody></Table></div><div class="flex justify-end gap-2 text-sm"><span class="text-muted-foreground">{{ t('admin.purchasing.allocatedTotal') }}</span><span class="font-semibold">{{ formatCurrency(allocationTotal) }}</span></div><DialogFooter><Button variant="outline" @click="allocationDialogOpen = false">{{ t('admin.shared.cancel') }}</Button><Button :disabled="pending || allocationInvoices.length === 0" @click="saveAllocation">{{ t('admin.purchasing.saveAllocation') }}</Button></DialogFooter></DialogContent></Dialog>
    </div>
  </DashboardShell>
</template>
