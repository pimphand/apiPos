<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
import { selfOrderService } from '@/services/selforder';
import { loadMidtransSnap, paymentReturnURL } from '@/lib/midtransSnap';
import { useLocaleStore } from '@/stores/locale';
import { formatCurrency } from '@/lib/utils';
import Button from '@/components/ui/button/Button.vue';
import Input from '@/components/ui/input/Input.vue';
import { Sheet, SheetContent, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import type { PublicMenu, PublicProduct, PublicTableInfo, PublicVariant, SelfOrder } from '@/types';
import {
  ArrowLeft, ArrowRight, Banknote, Check, ChevronDown, Clock3, CreditCard, Languages,
  MapPin, Menu as MenuIcon, Minus, Plus, Search, ShoppingBag, Store, UserRound, X,
} from '@lucide/vue';

const props = defineProps<{ tableToken?: string }>();
const locale = useLocaleStore();
const stage = ref<'loading' | 'error' | 'menu' | 'search' | 'product' | 'cart' | 'checkout' | 'status' | 'history' | 'profile'>('loading');
const tableInfo = ref<PublicTableInfo | null>(null);
const menu = ref<PublicMenu | null>(null);
const errorMessage = ref('');
const searchQuery = ref('');
const activeCategory = ref('all');
const selectedProduct = ref<PublicProduct | null>(null);
const selectedSkuID = ref('');
const detailQuantity = ref(1);
const detailNotes = ref('');
const editingLineID = ref('');
const returnFromProduct = ref<'menu' | 'cart'>('menu');
const cart = ref<CartLine[]>([]);
const order = ref<SelfOrder | null>(null);
const orderHistory = ref<StoredSelfOrder[]>([]);
const submitting = ref(false);
const gatewayBusy = ref(false);
const cashierPaymentBusy = ref(false);
const gatewayError = ref('');
const gatewayExpiresAt = ref('');
const now = ref(Date.now());
const orderError = ref('');
const storeSheetOpen = ref(false);
const orderTypeSheetOpen = ref(false);
const upsellSheetOpen = ref(false);
const promoSheetOpen = ref(false);
const paymentSheetOpen = ref(false);
const upsellSeen = ref(false);
const checkoutIntent = ref(false);
const selectedPayment = ref<'QRIS' | 'CASHIER'>('QRIS');
const customerName = ref('');
const customerPhone = ref('');
const menuScrolled = ref(false);
const searchInput = ref<HTMLInputElement | null>(null);
let lineSequence = 0;
let statusTimer: ReturnType<typeof setInterval> | null = null;
let clockTimer: ReturnType<typeof setInterval> | null = null;
let sectionsObserver: IntersectionObserver | null = null;

interface CartLine {
  line_id: string;
  product_id: string;
  product_name: string;
  sku_id: string;
  sku_code: string;
  variant_label: string;
  image_url: string;
  unit_price: number;
  quantity: number;
  notes: string;
}

interface StoredSelfOrder {
  order: SelfOrder;
  cart: CartLine[];
  saved_at: number;
}

const ORDER_HISTORY_TTL = 24 * 60 * 60 * 1000;

function tx(id: string, en: string): string {
  return locale.locale === 'en' ? en : id;
}

const tableLabel = computed(() => tableInfo.value?.code || tableInfo.value?.name || menu.value?.table_code || '');
const itemCount = computed(() => cart.value.reduce((sum, line) => sum + line.quantity, 0));
const subtotal = computed(() => cart.value.reduce((sum, line) => sum + line.unit_price * line.quantity, 0));
const serviceCharge = computed(() => Math.round(subtotal.value * (menu.value?.service_charge_rate ?? 0)) / 100);
const tax = computed(() => {
  const base = subtotal.value + (menu.value?.service_charge_taxable === false ? 0 : serviceCharge.value);
  return Math.round(base * (menu.value?.tax_rate ?? 11)) / 100;
});
const total = computed(() => subtotal.value + serviceCharge.value + tax.value);
const paymentSecondsRemaining = computed(() => {
  const createdAt = Date.parse(order.value?.created_at ?? '');
  if (!Number.isFinite(createdAt)) return null;
  const expiresAt = Date.parse(gatewayExpiresAt.value) || createdAt + 5 * 60 * 1000;
  return Math.max(0, Math.ceil((expiresAt - now.value) / 1000));
});
const paymentCountdown = computed(() => {
  const seconds = paymentSecondsRemaining.value;
  if (seconds === null) return '';
  return String(Math.floor(seconds / 60)).padStart(2, '0') + ':' + String(seconds % 60).padStart(2, '0');
});
const paymentExpired = computed(() => paymentSecondsRemaining.value === 0 && order.value?.status === 'PENDING');
const sections = computed(() => {
  const categories = menu.value?.categories ?? [];
  const products = menu.value?.products ?? [];
  const result = categories.map((category) => ({
    id: category.id,
    name: category.name,
    products: products.filter((product) => product.category_id === category.id),
  })).filter((section) => section.products.length > 0);
  const uncategorized = products.filter((product) => !categories.some((category) => category.id === product.category_id));
  if (uncategorized.length) result.push({ id: '__uncategorized', name: tx('Lainnya', 'Other'), products: uncategorized });
  return result;
});
const searchableProducts = computed(() => {
  const query = searchQuery.value.trim().toLocaleLowerCase();
  if (!query) return menu.value?.products ?? [];
  return (menu.value?.products ?? []).filter((product) => product.name.toLocaleLowerCase().includes(query));
});
const availableUpsells = computed(() => (menu.value?.products ?? []).filter(isAvailable).slice(0, 8));
const productHasVariants = computed(() => (selectedProduct.value?.variants.length ?? 0) > 0);
const selectedVariant = computed(() =>
  selectedProduct.value?.variants.find((variant) => variant.sku_id === selectedSkuID.value) ?? null
);
const detailUnitPrice = computed(() => selectedVariant.value?.selling_price ?? selectedProduct.value?.selling_price ?? 0);
const detailTotal = computed(() => detailUnitPrice.value * detailQuantity.value);
const detailCanAdd = computed(() => !!selectedProduct.value && (!productHasVariants.value || !!selectedVariant.value?.available));
const detailsMapURL = computed(() => {
  const address = tableInfo.value?.store_address?.trim();
  return address ? 'https://maps.google.com/maps?q=' + encodeURIComponent(address) + '&output=embed' : '';
});
const statusProgress = computed(() => {
  const status = (order.value?.order_status || 'ORDERED').toUpperCase();
  return Math.max(0, ['ORDERED', 'PREPARING', 'READY', 'COMPLETED'].indexOf(status));
});

function variantLabel(variant: PublicVariant): string {
  return [variant.variant, variant.color, variant.size].filter(Boolean).join(' / ') || variant.sku_code;
}

function isAvailable(product: PublicProduct): boolean {
  return product.variants.length ? product.variants.some((variant) => variant.available) : product.available;
}

function productPrice(product: PublicProduct): number {
  return product.variants.length
    ? Math.min(...product.variants.map((variant) => variant.selling_price))
    : product.selling_price;
}

function productQuantity(productID: string): number {
  return cart.value.filter((line) => line.product_id === productID).reduce((sum, line) => sum + line.quantity, 0);
}

function linesForProduct(productID: string): CartLine[] {
  return cart.value.filter((line) => line.product_id === productID);
}

function resolveToken(): string {
  if (props.tableToken) return props.tableToken;
  if (typeof window === 'undefined') return '';
  const queryToken = new URLSearchParams(window.location.search).get('table');
  if (queryToken) return queryToken;
  const pathToken = window.location.pathname.match(/^\/o\/([^/]+)/)?.[1];
  return pathToken ? decodeURIComponent(pathToken) : '';
}

function orderHistoryKey(token: string): string {
  return 'posmoo.self-order.history:' + token;
}

function readOrderHistory(token: string): StoredSelfOrder[] {
  try {
    const entries = JSON.parse(window.localStorage.getItem(orderHistoryKey(token)) || '[]');
    if (!Array.isArray(entries)) return [];
    const now = Date.now();
    const valid = entries.filter((entry): entry is StoredSelfOrder =>
      !!entry?.order && typeof entry.order.order_token === 'string' && !!entry.order.order_token &&
      entry.order.table_id === tableInfo.value?.id && typeof entry.order.invoice_number === 'string' &&
      typeof entry.order.status === 'string' && typeof entry.order.order_status === 'string' &&
      typeof entry.order.created_at === 'string' && Number.isFinite(entry.order.grand_total) &&
      Array.isArray(entry.cart) && entry.cart.every((line: CartLine) =>
        !!line && typeof line.line_id === 'string' && typeof line.product_name === 'string' &&
        Number.isFinite(line.unit_price) && Number.isFinite(line.quantity)
      ) && Number.isFinite(entry.saved_at) && now >= entry.saved_at && now - entry.saved_at < ORDER_HISTORY_TTL
    ).sort((a, b) => b.saved_at - a.saved_at);
    try { window.localStorage.setItem(orderHistoryKey(token), JSON.stringify(valid)); } catch { /* storage can be unavailable */ }
    return valid;
  } catch {
    return [];
  }
}

function saveOrderHistory(currentOrder: SelfOrder, lines: CartLine[]) {
  const token = resolveToken();
  if (!token) return;
  const entries = readOrderHistory(token);
  const previous = entries.find((entry) => entry.order.order_token === currentOrder.order_token);
  const next = [
    { order: currentOrder, cart: lines.map((line) => ({ ...line })), saved_at: previous?.saved_at ?? Date.now() },
    ...entries.filter((entry) => entry.order.order_token !== currentOrder.order_token),
  ].sort((a, b) => b.saved_at - a.saved_at);
  orderHistory.value = next;
  try {
    window.localStorage.setItem(orderHistoryKey(token), JSON.stringify(next));
  } catch { /* order status remains usable for this visit if storage is unavailable */ }
}

function openStoredOrder(entry: StoredSelfOrder) {
  cart.value = entry.cart.map((line) => ({ ...line }));
  gatewayExpiresAt.value = '';
  gatewayError.value = '';
  order.value = entry.order;
  stage.value = 'status';
  startStatusPolling();
}

async function boot() {
  stopStatusPolling();
  const token = resolveToken();
  if (!token) {
    stage.value = 'error';
    errorMessage.value = tx('QR meja tidak valid.', 'This table QR code is not valid.');
    return;
  }
  stage.value = 'loading';
  try {
    const info = await selfOrderService.resolveTable(token);
    if (!info.self_order_enabled) throw new Error(tx('Pemesanan mandiri sedang tidak aktif.', 'Self ordering is currently unavailable.'));
    tableInfo.value = info;
    menu.value = await selfOrderService.getMenu(token);
    orderHistory.value = readOrderHistory(token);
    selectedPayment.value = info.qris_available ? 'QRIS' : 'CASHIER';
    stage.value = 'menu';
    await nextTick();
    observeSections();
  } catch (error: any) {
    stage.value = 'error';
    errorMessage.value = String(error?.response?.data?.message ?? error?.message ?? tx('Menu belum bisa dimuat. Coba lagi.', 'The menu could not be loaded. Please try again.'));
  }
}

function openProduct(product: PublicProduct, editing?: CartLine) {
  selectedProduct.value = product;
  editingLineID.value = editing?.line_id ?? '';
  selectedSkuID.value = editing?.sku_id ?? '';
  detailQuantity.value = editing?.quantity ?? 1;
  detailNotes.value = editing?.notes ?? '';
  returnFromProduct.value = stage.value === 'cart' ? 'cart' : 'menu';
  stage.value = 'product';
  window.scrollTo({ top: 0, behavior: 'smooth' });
}

function addLine(product: PublicProduct, variant: PublicVariant | null, quantity = 1, notes = '') {
  const skuID = variant?.sku_id ?? '';
  const label = variant ? variantLabel(variant) : '';
  const existing = cart.value.find((line) =>
    line.product_id === product.id && line.sku_id === skuID && line.notes === notes
  );
  if (existing) existing.quantity += quantity;
  else {
    lineSequence += 1;
    cart.value.push({
      line_id: String(Date.now()) + '-' + String(lineSequence),
      product_id: product.id,
      product_name: product.name,
      sku_id: skuID,
      sku_code: variant?.sku_code ?? '',
      variant_label: label,
      image_url: variant?.image_url || product.image_url,
      unit_price: variant?.selling_price ?? product.selling_price,
      quantity,
      notes,
    });
  }
}

function addProductDetail() {
  if (!selectedProduct.value || !detailCanAdd.value) return;
  if (editingLineID.value) cart.value = cart.value.filter((line) => line.line_id !== editingLineID.value);
  addLine(selectedProduct.value, selectedVariant.value, detailQuantity.value, detailNotes.value.trim());
  stage.value = returnFromProduct.value;
  selectedProduct.value = null;
}

function quickAdd(product: PublicProduct) {
  if (!isAvailable(product)) return;
  const existing = linesForProduct(product.id)[0];
  if (existing) {
    addLine(product, product.variants.find((variant) => variant.sku_id === existing.sku_id) ?? null);
    return;
  }
  if (product.variants.length) {
    openProduct(product);
    return;
  }
  addLine(product, null);
}

function editLine(line: CartLine) {
  const product = menu.value?.products.find((item) => item.id === line.product_id);
  if (product) openProduct(product, line);
}

function addUpsell(product: PublicProduct) {
  if (product.variants.length) {
    upsellSheetOpen.value = false;
    openProduct(product);
  } else quickAdd(product);
}

function changeLineQty(line: CartLine, delta: number) {
  line.quantity += delta;
  if (line.quantity <= 0) cart.value = cart.value.filter((item) => item.line_id !== line.line_id);
}

function changeProductQty(product: PublicProduct, delta: number) {
  const line = linesForProduct(product.id)[0];
  if (delta > 0) quickAdd(product);
  else if (line) changeLineQty(line, -1);
}

function goBack() {
  if (stage.value === 'product') {
    stage.value = returnFromProduct.value;
    selectedProduct.value = null;
  } else if (stage.value === 'search' || stage.value === 'history' || stage.value === 'profile') stage.value = 'menu';
  else if (stage.value === 'checkout') stage.value = 'cart';
  else if (stage.value === 'cart') stage.value = 'menu';
}

function openSearch() {
  searchQuery.value = '';
  stage.value = 'search';
  void nextTick(() => searchInput.value?.focus());
}

function showAllMenu() {
  activeCategory.value = 'all';
  window.scrollTo({ top: 0, behavior: 'smooth' });
}

function retryCancelledOrder() {
  order.value = null;
  gatewayExpiresAt.value = '';
  gatewayError.value = '';
  selectedPayment.value = tableInfo.value?.qris_available ? 'QRIS' : 'CASHIER';
  stage.value = 'checkout';
}

function scrollToSection(id: string) {
  activeCategory.value = id;
  document.getElementById('menu-section-' + id)?.scrollIntoView({ behavior: 'smooth', block: 'start' });
}

function observeSections() {
  sectionsObserver?.disconnect();
  if (!('IntersectionObserver' in window)) return;
  sectionsObserver = new IntersectionObserver((entries) => {
    const visible = entries.filter((entry) => entry.isIntersecting).sort((a, b) => b.intersectionRatio - a.intersectionRatio)[0];
    if (visible) activeCategory.value = visible.target.id.replace('menu-section-', '');
  }, { rootMargin: '-140px 0px -62% 0px', threshold: [0.05, 0.25, 0.5] });
  sections.value.forEach((section) => {
    const element = document.getElementById('menu-section-' + section.id);
    if (element) sectionsObserver?.observe(element);
  });
}

function handleScroll() {
  menuScrolled.value = window.scrollY > 180;
}

function openCheckout() {
  if (!cart.value.length) return;
  checkoutIntent.value = true;
  if (!upsellSeen.value) {
    upsellSeen.value = true;
    upsellSheetOpen.value = true;
    return;
  }
  stage.value = 'checkout';
}

function continueFromUpsell() {
  upsellSheetOpen.value = false;
  if (checkoutIntent.value) stage.value = 'checkout';
  checkoutIntent.value = false;
}

function orderNotes(): string {
  return cart.value.filter((line) => line.notes)
    .map((line) => line.product_name + ': ' + line.notes).join(' | ');
}

async function proceedToPay() {
  if (submitting.value || !cart.value.length) return;
  const name = customerName.value.trim();
  const phone = customerPhone.value.trim();
  if (!name) {
    orderError.value = tx('Nama pemesan wajib diisi.', 'Enter your name.');
    return;
  }
  if (!phone) {
    orderError.value = tx('Nomor HP wajib diisi.', 'Enter your phone number.');
    return;
  }
  if (name.length > 100 || phone.length > 20) {
    orderError.value = tx('Nama maksimal 100 karakter dan nomor HP maksimal 20 karakter.', 'Name must be 100 characters or less and phone must be 20 characters or less.');
    return;
  }
  submitting.value = true;
  orderError.value = '';
  try {
    const items = new Map<string, { product_id: string; product_sku_id: string; quantity: number }>();
    for (const line of cart.value) {
      const key = line.product_id + ':' + line.sku_id;
      const current = items.get(key);
      if (current) current.quantity += line.quantity;
      else items.set(key, { product_id: line.product_id, product_sku_id: line.sku_id, quantity: line.quantity });
    }
    order.value = await selfOrderService.createOrder({
      table_token: resolveToken(),
      items: [...items.values()],
      customer_name: name,
      customer_phone: phone,
      notes: orderNotes() || undefined,
    });
    stage.value = 'status';
    startStatusPolling();
    if (selectedPayment.value === 'CASHIER') await requestCashierPayment();
    else await payOnline();
  } catch (error: any) {
    orderError.value = String(error?.response?.data?.message ?? error?.message ?? tx('Pesanan belum terkirim. Coba lagi.', 'Your order was not submitted. Please try again.'));
    if (order.value) stage.value = 'status';
  } finally {
    submitting.value = false;
  }
}

async function requestCashierPayment() {
  const token = order.value?.order_token;
  if (!token || cashierPaymentBusy.value) return;
  cashierPaymentBusy.value = true;
  gatewayError.value = '';
  try {
    order.value = await selfOrderService.requestCashierPayment(token);
  } catch (error: any) {
    gatewayError.value = String(error?.response?.data?.message ?? error?.message ?? tx('Tidak dapat memilih bayar di kasir.', 'Could not select pay at cashier.'));
  } finally {
    cashierPaymentBusy.value = false;
  }
}

async function payOnline() {
  const token = order.value?.order_token;
  if (!token || gatewayBusy.value || paymentExpired.value) return;
  gatewayError.value = '';
  gatewayBusy.value = true;
  try {
    const checkout = await selfOrderService.initiateGatewayCheckout(token);
    gatewayExpiresAt.value = checkout.expires_at ?? '';
    if (checkout.status === 'PAID') {
      await refreshOrderStatus();
      return;
    }
    if (!checkout.snap_token || !checkout.snap_js_url || !checkout.client_key) {
      gatewayError.value = tx('Sesi QRIS belum siap. Coba lagi.', 'The QRIS session is not ready. Please retry.');
      return;
    }
    await loadMidtransSnap(checkout.snap_js_url, checkout.client_key);
    const snap = (window as any).snap;
    if (!snap?.pay) throw new Error(tx('QRIS tidak dapat dibuka.', 'QRIS could not be opened.'));
    snap.pay(checkout.snap_token, {
      onSuccess: () => { void refreshOrderStatus(); },
      onPending: () => { void refreshOrderStatus(); },
      onError: () => { gatewayError.value = tx('Pembayaran gagal. Kamu bisa mencoba QRIS lagi.', 'Payment failed. You can retry QRIS.'); },
      onClose: () => { void refreshOrderStatus(); },
    });
  } catch (error: any) {
    gatewayError.value = String(error?.response?.data?.message ?? error?.message ?? tx('Pembayaran belum dapat dimulai.', 'Payment could not be started.'));
  } finally {
    gatewayBusy.value = false;
  }
}

function viewReceipt() {
  const token = order.value?.order_token;
  if (token) window.location.assign(paymentReturnURL('success', { order_token: token }));
}

async function refreshOrderStatus() {
  const token = order.value?.order_token;
  if (!token || stage.value !== 'status') return;
  try {
    let latest = await selfOrderService.getOrderStatus(token);
    if (latest.status === 'PENDING') {
      try { await selfOrderService.getGatewayCheckoutStatus(token); } catch { /* order status remains authoritative */ }
      latest = await selfOrderService.getOrderStatus(token);
    }
    if (order.value?.order_token === token && stage.value === 'status') {
      order.value = latest;
      if (['CANCELLED', 'REFUNDED'].includes(latest.status) ||
        (latest.status === 'PAID' && ['COMPLETED', 'SERVED'].includes(latest.order_status.toUpperCase()))) stopStatusPolling();
    }
  } catch { /* keep the last confirmed order state */ }
}

function startStatusPolling() {
  stopStatusPolling();
  void refreshOrderStatus();
  statusTimer = setInterval(() => { void refreshOrderStatus(); }, 4000);
}

function stopStatusPolling() {
  if (statusTimer) clearInterval(statusTimer);
  statusTimer = null;
}

function refreshWhenVisible() {
  if (document.visibilityState === 'visible') void refreshOrderStatus();
}

watch(stage, async (value) => {
  if (value === 'menu') {
    await nextTick();
    observeSections();
  } else sectionsObserver?.disconnect();
});

watch(order, (value) => {
  if (value) saveOrderHistory(value, cart.value);
}, { deep: true, flush: 'sync' });

onMounted(() => {
  if (window.localStorage.getItem('locale') == null) locale.setLocale('id');
  void boot();
  window.addEventListener('scroll', handleScroll, { passive: true });
  document.addEventListener('visibilitychange', refreshWhenVisible);
  clockTimer = setInterval(() => { now.value = Date.now(); }, 1000);
});
onUnmounted(() => {
  stopStatusPolling();
  sectionsObserver?.disconnect();
  window.removeEventListener('scroll', handleScroll);
  document.removeEventListener('visibilitychange', refreshWhenVisible);
  if (clockTimer) clearInterval(clockTimer);
});
</script>

<template>
  <main class="self-order-page min-h-screen bg-muted/40 text-foreground">
    <div v-if="stage === 'loading'" class="mx-auto min-h-screen w-full max-w-[530px] bg-background p-4">
      <div class="h-44 animate-pulse rounded-b-3xl bg-muted"></div>
      <div class="-mt-8 rounded-2xl bg-card p-5 shadow-sm">
        <div class="h-5 w-2/3 animate-pulse rounded bg-muted"></div>
        <div class="mt-3 h-4 w-1/3 animate-pulse rounded bg-muted"></div>
      </div>
      <div class="mt-5 grid grid-cols-2 gap-3">
        <div v-for="n in 6" :key="n" class="animate-pulse rounded-2xl bg-card p-2">
          <div class="aspect-square rounded-xl bg-muted"></div>
          <div class="mt-3 h-4 rounded bg-muted"></div>
          <div class="mt-2 h-4 w-1/2 rounded bg-muted"></div>
        </div>
      </div>
    </div>

    <div v-else-if="stage === 'error'" class="mx-auto flex min-h-screen w-full max-w-[530px] flex-col items-center justify-center bg-background px-7 text-center">
      <Store class="h-12 w-12 text-muted-foreground" aria-hidden="true" />
      <h1 class="mt-4 text-lg font-bold">{{ tx('Menu belum tersedia', 'Menu unavailable') }}</h1>
      <p class="mt-2 text-sm text-muted-foreground">{{ errorMessage }}</p>
      <Button class="mt-5" @click="boot">{{ tx('Coba lagi', 'Try again') }}</Button>
    </div>

    <div v-else class="mx-auto min-h-screen w-full max-w-[530px] overflow-x-hidden bg-background shadow-xl">
      <template v-if="stage === 'menu'">
        <section class="relative h-[220px] bg-primary px-4 pt-3 text-primary-foreground">
          <div class="flex items-center justify-between">
            <Button variant="ghost" size="icon" class="h-11 w-11 text-primary-foreground hover:bg-white/15 hover:text-primary-foreground" :aria-label="tx('Buka profil', 'Open profile')" @click="stage = 'profile'"><MenuIcon class="h-5 w-5" /></Button>
            <span class="text-sm font-semibold tracking-wide">{{ tableInfo?.store_name }}</span>
            <Button variant="ghost" size="icon" class="h-11 w-11 text-primary-foreground hover:bg-white/15 hover:text-primary-foreground" :aria-label="tx('Cari menu', 'Search menu')" @click="openSearch"><Search class="h-5 w-5" /></Button>
          </div>
          <div class="absolute inset-x-0 bottom-[-34px] flex justify-center">
            <div class="flex h-[76px] w-[76px] items-center justify-center overflow-hidden rounded-full border-4 border-background bg-background text-primary shadow-md">
              <Store class="h-8 w-8" aria-hidden="true" />
            </div>
          </div>
        </section>

        <button class="relative z-10 mx-4 mt-[-1px] block w-[calc(100%-2rem)] rounded-2xl bg-card px-4 py-4 text-left shadow-md" @click="storeSheetOpen = true">
          <div class="flex items-start gap-3">
            <div class="mt-0.5 rounded-full bg-primary/10 p-2 text-primary"><MapPin class="h-5 w-5" aria-hidden="true" /></div>
            <div class="min-w-0 flex-1">
              <div class="flex items-center gap-2"><h1 class="truncate text-lg font-bold">{{ tableInfo?.store_name }}</h1><ChevronDown class="h-4 w-4 shrink-0 text-muted-foreground" aria-hidden="true" /></div>
              <p class="mt-0.5 text-sm text-muted-foreground">{{ tableInfo?.store_address || tx('Alamat belum tersedia', 'Address unavailable') }}</p>
              <div class="mt-3 flex items-center gap-2">
                <span class="rounded-full bg-primary/10 px-3 py-1 text-xs font-semibold text-primary">{{ tx('Dine-in', 'Dine-in') }}</span>
                <span class="rounded-full bg-muted px-3 py-1 text-xs font-semibold">{{ tx('Meja', 'Table') }} {{ tableLabel }}</span>
              </div>
            </div>
          </div>
        </button>

        <Button v-if="orderHistory.length" variant="outline" class="mx-4 mt-3 w-[calc(100%-2rem)]" @click="stage = 'history'">
          {{ tx('Cek riwayat pesanan', 'Check order history') }} · {{ orderHistory.length }}
        </Button>

        <div class="sticky top-0 z-30 mt-4 border-b bg-background/95 shadow-sm backdrop-blur">
          <div class="flex h-11 items-center justify-between px-3" :class="menuScrolled ? 'opacity-100' : 'pointer-events-none opacity-0'">
            <Button variant="ghost" size="icon" class="h-10 w-10" :aria-label="tx('Buka profil', 'Open profile')" @click="stage = 'profile'"><MenuIcon class="h-5 w-5" /></Button>
            <span class="max-w-[65%] truncate text-sm font-semibold">{{ tableInfo?.store_name }}</span>
            <Button variant="ghost" size="icon" class="h-10 w-10" :aria-label="tx('Cari menu', 'Search menu')" @click="openSearch"><Search class="h-5 w-5" /></Button>
          </div>
          <nav class="hide-scrollbar flex gap-2 overflow-x-auto px-4 pb-3" :aria-label="tx('Kategori menu', 'Menu categories')">
            <button class="shrink-0 rounded-full border px-4 py-2 text-sm font-medium transition" :class="activeCategory === 'all' ? 'border-primary bg-primary/10 text-primary' : 'border-border text-muted-foreground'" @click="showAllMenu">{{ tx('Semua', 'All') }}</button>
            <button v-for="section in sections" :key="section.id" class="shrink-0 rounded-full border px-4 py-2 text-sm font-medium transition" :class="activeCategory === section.id ? 'border-primary bg-primary/10 text-primary' : 'border-border text-muted-foreground'" @click="scrollToSection(section.id)">{{ section.name }}</button>
          </nav>
        </div>

        <div class="space-y-7 px-4 pb-28 pt-5">
          <section v-if="sections.length === 0" class="py-16 text-center text-sm text-muted-foreground">{{ tx('Belum ada menu tersedia.', 'No menu items are available yet.') }}</section>
          <section v-for="section in sections" :id="'menu-section-' + section.id" :key="section.id" class="scroll-mt-28">
            <h2 class="mb-3 text-lg font-bold text-primary">{{ section.name }}</h2>
            <div class="grid grid-cols-2 gap-3">
              <article v-for="product in section.products" :key="product.id" class="min-w-0 rounded-2xl border border-border/70 bg-card p-2.5 shadow-sm">
                <button class="relative block w-full overflow-hidden rounded-xl bg-muted" :aria-label="tx('Lihat detail ', 'View details for ') + product.name" @click="openProduct(product)">
                  <img v-if="product.image_url" :src="product.image_url" :alt="product.name" loading="lazy" class="aspect-square w-full object-cover" :class="isAvailable(product) ? '' : 'grayscale opacity-60'" />
                  <div v-else class="flex aspect-square items-center justify-center text-muted-foreground"><ShoppingBag class="h-9 w-9" aria-hidden="true" /></div>
                  <span v-if="!isAvailable(product)" class="absolute left-2 top-2 rounded-full bg-destructive px-2.5 py-1 text-[10px] font-bold text-destructive-foreground">{{ tx('Habis', 'Out of Stock') }}</span>
                </button>
                <div class="px-0.5 pb-0.5 pt-2">
                  <button class="block min-h-10 w-full text-left text-sm font-bold leading-5 line-clamp-2" :class="isAvailable(product) ? '' : 'text-muted-foreground'" @click="openProduct(product)">{{ product.name }}</button>
                  <p class="mt-1 truncate text-sm font-bold tabular-nums" :class="isAvailable(product) ? '' : 'text-muted-foreground grayscale'"><span v-if="product.variants.length">{{ tx('Mulai ', 'From ') }}</span>{{ formatCurrency(productPrice(product)) }}</p>
                  <div class="mt-2 flex min-h-9 items-center justify-between">
                    <span v-if="productQuantity(product.id)" class="text-xs text-muted-foreground">{{ productQuantity(product.id) }} {{ tx('di keranjang', 'in cart') }}</span>
                    <span v-else class="text-xs text-muted-foreground">{{ product.variants.length ? tx('Pilih varian', 'Choose variant') : '' }}</span>
                    <div v-if="productQuantity(product.id) && isAvailable(product)" class="ml-auto flex items-center gap-2">
                      <button class="flex h-8 w-8 items-center justify-center rounded-full border" :aria-label="tx('Kurangi ', 'Remove one ') + product.name" @click="changeProductQty(product, -1)"><Minus class="h-4 w-4" /></button>
                      <span class="min-w-4 text-center text-sm font-semibold tabular-nums">{{ productQuantity(product.id) }}</span>
                      <button class="flex h-8 w-8 items-center justify-center rounded-full bg-primary text-primary-foreground" :aria-label="tx('Tambah ', 'Add ') + product.name" @click="quickAdd(product)"><Plus class="h-4 w-4" /></button>
                    </div>
                    <button v-else-if="isAvailable(product)" class="ml-auto flex h-9 w-9 items-center justify-center rounded-full bg-primary text-primary-foreground shadow-sm" :aria-label="tx('Tambah ', 'Add ') + product.name" @click="quickAdd(product)"><Plus class="h-5 w-5" /></button>
                  </div>
                </div>
              </article>
            </div>
          </section>
        </div>

        <div v-if="itemCount" class="fixed inset-x-0 bottom-0 z-40 mx-auto max-w-[530px] px-3 pb-[calc(0.75rem+env(safe-area-inset-bottom))]">
          <button class="flex min-h-14 w-full items-center justify-between rounded-2xl bg-primary px-4 text-primary-foreground shadow-lg" @click="stage = 'cart'; openCheckout()">
            <span class="text-left"><strong class="block text-base">{{ formatCurrency(total) }}</strong><span class="text-xs opacity-90">{{ itemCount }} {{ tx('item', 'items') }}</span></span>
            <span class="flex items-center gap-2 font-bold">{{ tx('Checkout', 'Checkout') }}<ArrowRight class="h-5 w-5" /></span>
          </button>
        </div>
      </template>

      <template v-else-if="stage === 'search'">
        <header class="sticky top-0 z-20 flex items-center gap-2 border-b bg-background px-3 py-2">
          <Button variant="ghost" size="icon" class="h-11 w-11 shrink-0" :aria-label="tx('Kembali', 'Back')" @click="goBack"><ArrowLeft class="h-5 w-5" /></Button>
          <Input ref="searchInput" v-model="searchQuery" autofocus type="search" class="h-11" :placeholder="tx('Cari menu', 'Search menu')" />
          <Button v-if="searchQuery" variant="ghost" size="icon" class="h-11 w-11 shrink-0" :aria-label="tx('Hapus pencarian', 'Clear search')" @click="searchQuery = ''"><X class="h-5 w-5" /></Button>
        </header>
        <div class="px-4 py-5">
          <p class="mb-3 text-sm text-muted-foreground">{{ searchableProducts.length }} {{ tx('menu ditemukan', 'items found') }}</p>
          <div v-if="searchableProducts.length" class="grid grid-cols-2 gap-3">
            <article v-for="product in searchableProducts" :key="product.id" class="rounded-2xl border bg-card p-2.5">
              <button class="relative block w-full overflow-hidden rounded-xl bg-muted" @click="openProduct(product)">
                <img v-if="product.image_url" :src="product.image_url" :alt="product.name" loading="lazy" class="aspect-square w-full object-cover" :class="isAvailable(product) ? '' : 'grayscale opacity-60'" />
                <div v-else class="flex aspect-square items-center justify-center text-muted-foreground"><ShoppingBag class="h-9 w-9" /></div>
                <span v-if="!isAvailable(product)" class="absolute left-2 top-2 rounded-full bg-destructive px-2 py-1 text-[10px] font-bold text-white">{{ tx('Habis', 'Out of Stock') }}</span>
              </button>
              <button class="mt-2 block w-full truncate text-left text-sm font-bold" :class="isAvailable(product) ? '' : 'text-muted-foreground'" @click="openProduct(product)">{{ product.name }}</button>
              <div class="mt-2 flex items-center justify-between"><span class="text-sm font-bold">{{ product.variants.length ? tx('Mulai ', 'From ') : '' }}{{ formatCurrency(productPrice(product)) }}</span><button v-if="isAvailable(product)" class="flex h-8 w-8 items-center justify-center rounded-full bg-primary text-primary-foreground" :aria-label="tx('Tambah ', 'Add ') + product.name" @click="quickAdd(product)"><Plus class="h-4 w-4" /></button></div>
            </article>
          </div>
          <div v-else class="flex min-h-[55vh] flex-col items-center justify-center px-8 text-center">
            <div class="flex h-24 w-24 items-center justify-center rounded-full bg-muted text-muted-foreground"><Search class="h-10 w-10" /></div>
            <h2 class="mt-5 font-bold">{{ tx('Menu tidak ditemukan', 'No menu found') }}</h2>
            <p class="mt-1 text-sm text-muted-foreground">{{ tx('Coba kata kunci lain.', 'Try another search term.') }}</p>
          </div>
        </div>
      </template>

      <template v-else-if="stage === 'product' && selectedProduct">
        <div class="relative">
          <img v-if="selectedVariant?.image_url || selectedProduct.image_url" :src="selectedVariant?.image_url || selectedProduct.image_url" :alt="selectedProduct.name" class="aspect-square w-full bg-muted object-cover" />
          <div v-else class="flex aspect-square w-full items-center justify-center bg-muted text-muted-foreground"><ShoppingBag class="h-14 w-14" /></div>
          <Button variant="secondary" size="icon" class="absolute left-4 top-4 h-11 w-11 rounded-full shadow" :aria-label="tx('Kembali', 'Back')" @click="goBack"><ArrowLeft class="h-5 w-5" /></Button>
        </div>
        <div class="space-y-5 px-4 pb-28 pt-4">
          <div>
            <h1 class="text-2xl font-extrabold">{{ selectedProduct.name }}</h1>
            <p class="mt-1 text-xl font-bold text-primary"><span v-if="productHasVariants && !selectedVariant">{{ tx('Mulai ', 'From ') }}</span>{{ formatCurrency(detailUnitPrice) }}</p>
            <p v-if="selectedProduct.description" class="mt-3 whitespace-pre-line text-sm leading-6 text-muted-foreground">{{ selectedProduct.description }}</p>
          </div>
          <section v-if="productHasVariants" class="space-y-3">
            <div class="flex items-center justify-between"><h2 class="font-bold">{{ tx('Pilih varian', 'Choose a variant') }}</h2><span class="rounded-full bg-primary/10 px-2.5 py-1 text-xs font-semibold text-primary">{{ tx('Wajib dipilih', 'Required') }}</span></div>
            <button v-for="variant in selectedProduct.variants" :key="variant.sku_id" class="flex w-full items-center gap-3 rounded-xl border p-2.5 text-left disabled:opacity-50" :class="selectedSkuID === variant.sku_id ? 'border-primary bg-primary/5 ring-1 ring-primary' : 'border-border'" :disabled="!variant.available" @click="selectedSkuID = variant.sku_id">
              <img v-if="variant.image_url || selectedProduct.image_url" :src="variant.image_url || selectedProduct.image_url" :alt="variantLabel(variant)" loading="lazy" class="h-12 w-12 rounded-lg object-cover" />
              <div v-else class="flex h-12 w-12 items-center justify-center rounded-lg bg-muted"><ShoppingBag class="h-5 w-5 text-muted-foreground" /></div>
              <span class="min-w-0 flex-1"><span class="block truncate text-sm font-semibold">{{ variantLabel(variant) }}</span><span class="text-xs font-semibold tabular-nums">{{ formatCurrency(variant.selling_price) }}</span></span>
              <span v-if="!variant.available" class="text-xs font-semibold text-destructive">{{ tx('Habis', 'Out of Stock') }}</span>
              <span v-else class="h-5 w-5 rounded-full border" :class="selectedSkuID === variant.sku_id ? 'border-[6px] border-primary' : 'border-muted-foreground/50'"></span>
            </button>
          </section>
          <label class="block">
            <span class="mb-2 block font-bold">{{ tx('Catatan', 'Notes') }} <span class="font-normal text-muted-foreground">({{ tx('opsional', 'optional') }})</span></span>
            <textarea v-model="detailNotes" rows="3" class="w-full resize-none rounded-xl border border-input bg-background px-3 py-2.5 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring" :placeholder="tx('cth. tidak pedas, gula sedikit', 'e.g. no chili, less sugar')"></textarea>
          </label>
        </div>
        <div class="fixed inset-x-0 bottom-0 z-40 mx-auto flex max-w-[530px] items-center gap-3 border-t bg-background px-4 pt-3 pb-[calc(0.75rem+env(safe-area-inset-bottom))]">
          <div class="flex h-12 items-center rounded-xl border"><button class="h-11 w-10" :aria-label="tx('Kurangi jumlah', 'Decrease quantity')" @click="detailQuantity = Math.max(1, detailQuantity - 1)"><Minus class="mx-auto h-4 w-4" /></button><span class="w-7 text-center font-bold tabular-nums">{{ detailQuantity }}</span><button class="h-11 w-10" :aria-label="tx('Tambah jumlah', 'Increase quantity')" @click="detailQuantity++"><Plus class="mx-auto h-4 w-4" /></button></div>
          <Button class="h-12 flex-1 text-base font-bold" :disabled="!detailCanAdd" @click="addProductDetail">{{ editingLineID ? tx('Update Keranjang', 'Update Cart') : tx('Tambah ke Keranjang', 'Add to Cart') }} · {{ formatCurrency(detailTotal) }}</Button>
        </div>
      </template>

      <template v-else-if="stage === 'cart' || stage === 'checkout'">
        <header class="sticky top-0 z-20 flex items-center gap-3 border-b bg-background px-3 py-3">
          <Button variant="ghost" size="icon" class="h-11 w-11" :aria-label="tx('Kembali', 'Back')" @click="goBack"><ArrowLeft class="h-5 w-5" /></Button>
          <div class="min-w-0"><h1 class="text-lg font-bold">{{ stage === 'cart' ? tx('Keranjang', 'Cart') : tx('Checkout', 'Checkout') }}</h1><p class="truncate text-xs text-muted-foreground">{{ tx('Dine-in', 'Dine-in') }} · {{ tx('Meja', 'Table') }}: {{ tableLabel }}</p></div>
        </header>
        <div class="space-y-5 px-4 pb-28 pt-4">
          <div v-if="cart.length === 0" class="flex min-h-[55vh] flex-col items-center justify-center text-center">
            <div class="flex h-24 w-24 items-center justify-center rounded-full bg-muted text-muted-foreground"><ShoppingBag class="h-10 w-10" /></div>
            <h2 class="mt-5 font-bold">{{ tx('Keranjangmu kosong', 'Your cart is empty') }}</h2>
            <p class="mt-1 text-sm text-muted-foreground">{{ tx('Pilih menu favoritmu untuk mulai.', 'Pick something from the menu to get started.') }}</p>
            <Button class="mt-5" @click="stage = 'menu'">{{ tx('Lihat menu', 'Browse menu') }}</Button>
          </div>
          <template v-else>
            <section class="space-y-3">
              <div v-for="line in cart" :key="line.line_id" class="rounded-2xl border bg-card p-3">
                <div class="flex items-start gap-3">
                  <img v-if="line.image_url" :src="line.image_url" :alt="line.product_name" loading="lazy" class="h-16 w-16 shrink-0 rounded-xl object-cover" />
                  <div v-else class="flex h-16 w-16 shrink-0 items-center justify-center rounded-xl bg-muted"><ShoppingBag class="h-6 w-6 text-muted-foreground" /></div>
                  <div class="min-w-0 flex-1">
                    <div class="flex items-start justify-between gap-2"><h2 class="font-bold leading-5">{{ line.product_name }}</h2><button class="shrink-0 text-xs font-semibold text-primary underline" @click="editLine(line)">{{ tx('Edit', 'Edit') }}</button></div>
                    <p v-if="line.variant_label" class="mt-0.5 text-xs text-muted-foreground">{{ line.variant_label }}</p>
                    <p v-if="line.notes" class="mt-1 text-xs text-muted-foreground">{{ tx('Catatan', 'Note') }}: {{ line.notes }}</p>
                    <p class="mt-2 text-xs text-muted-foreground">{{ tx('Harga satuan', 'Unit price') }} {{ formatCurrency(line.unit_price) }}</p>
                  </div>
                </div>
                <div class="mt-3 flex items-center justify-between border-t pt-3">
                  <div class="flex items-center gap-2"><button class="flex h-9 w-9 items-center justify-center rounded-full border" :aria-label="tx('Kurangi jumlah ', 'Decrease quantity for ') + line.product_name" @click="changeLineQty(line, -1)"><Minus class="h-4 w-4" /></button><span class="w-6 text-center text-sm font-bold tabular-nums">{{ line.quantity }}</span><button class="flex h-9 w-9 items-center justify-center rounded-full bg-primary text-primary-foreground" :aria-label="tx('Tambah jumlah ', 'Increase quantity for ') + line.product_name" @click="changeLineQty(line, 1)"><Plus class="h-4 w-4" /></button></div>
                  <span class="font-bold tabular-nums">{{ formatCurrency(line.unit_price * line.quantity) }}</span>
                </div>
              </div>
            </section>
            <Button variant="outline" class="w-full" @click="stage = 'menu'"><Plus class="mr-2 h-4 w-4" />{{ tx('Tambah menu lainnya', 'Add more items') }}</Button>
            <section class="space-y-2 rounded-2xl border bg-card p-4 text-sm">
              <div class="flex justify-between"><span class="text-muted-foreground">{{ tx('Subtotal', 'Subtotal') }}</span><span class="tabular-nums">{{ formatCurrency(subtotal) }}</span></div>
              <div v-if="serviceCharge > 0" class="flex justify-between"><span class="text-muted-foreground">{{ tx('Biaya layanan', 'Service charge') }}</span><span class="tabular-nums">{{ formatCurrency(serviceCharge) }}</span></div>
              <p v-if="serviceCharge > 0" class="-mt-1 text-xs text-muted-foreground">{{ tx('Biaya layanan mengikuti pengaturan toko.', 'Service charge is set by the store.') }}</p>
              <div class="flex justify-between"><span class="text-muted-foreground">{{ tx('Pajak', 'Tax') }} ({{ menu?.tax_rate ?? 11 }}%)</span><span class="tabular-nums">{{ formatCurrency(tax) }}</span></div>
              <p class="-mt-1 text-xs text-muted-foreground">{{ tx('Pajak ditambahkan ke subtotal', 'Tax is added to the subtotal') }}<span v-if="serviceCharge > 0 && menu?.service_charge_taxable"> {{ tx('dan biaya layanan', 'and service charge') }}</span>.</p>
              <button class="flex w-full items-center justify-between border-t pt-3 text-left font-semibold text-primary" @click="promoSheetOpen = true"><span>{{ tx('Terapkan promo', 'Apply promo') }}</span><ArrowRight class="h-4 w-4" /></button>
              <div class="flex justify-between border-t pt-3 text-base font-extrabold"><span>{{ tx('Total', 'Total') }}</span><span class="tabular-nums">{{ formatCurrency(total) }}</span></div>
            </section>
            <template v-if="stage === 'checkout'">
              <section class="space-y-3 rounded-2xl border bg-card p-4">
                <h2 class="font-bold">{{ tx('Data pemesan', 'Your details') }}</h2>
                <label for="self-order-customer-name" class="block space-y-1.5 text-sm font-medium">
                  <span>{{ tx('Nama pemesan', 'Name') }} <span class="text-destructive">*</span></span>
                  <Input id="self-order-customer-name" v-model="customerName" autocomplete="name" maxlength="100" required :placeholder="tx('Masukkan nama kamu', 'Enter your name')" />
                </label>
                <label for="self-order-customer-phone" class="block space-y-1.5 text-sm font-medium">
                  <span>{{ tx('Nomor HP', 'Phone number') }} <span class="text-destructive">*</span></span>
                  <Input id="self-order-customer-phone" v-model="customerPhone" type="tel" inputmode="tel" autocomplete="tel" maxlength="20" required :placeholder="tx('Contoh: 081234567890', 'Example: +6281234567890')" />
                </label>
              </section>
              <section class="rounded-2xl border bg-card p-4">
                <h2 class="font-bold">{{ tx('Metode pembayaran', 'Payment method') }}</h2>
                <button class="mt-3 flex w-full items-center justify-between border-t pt-3 text-left" @click="paymentSheetOpen = true">
                  <span class="flex items-center gap-2"><CreditCard v-if="selectedPayment === 'QRIS'" class="h-5 w-5 text-primary" /><Banknote v-else class="h-5 w-5 text-primary" /><span><strong class="block">{{ selectedPayment === 'QRIS' ? 'QRIS' : tx('Bayar di kasir', 'Pay at cashier') }}</strong><small class="text-muted-foreground">{{ formatCurrency(total) }}</small></span></span><ChevronDown class="h-4 w-4" />
                </button>
              </section>
            </template>
          </template>
        </div>
        <div v-if="cart.length && stage === 'cart'" class="fixed inset-x-0 bottom-0 z-40 mx-auto max-w-[530px] px-3 pb-[calc(0.75rem+env(safe-area-inset-bottom))]">
          <Button class="h-14 w-full justify-between text-base font-bold" @click="openCheckout"><span>{{ formatCurrency(total) }} · {{ itemCount }} {{ tx('item', 'item') }}</span><span class="flex items-center gap-2">{{ tx('Checkout', 'Checkout') }}<ArrowRight class="h-5 w-5" /></span></Button>
        </div>
        <div v-else-if="cart.length && stage === 'checkout'" class="fixed inset-x-0 bottom-0 z-40 mx-auto max-w-[530px] border-t bg-background px-4 pt-3 pb-[calc(0.75rem+env(safe-area-inset-bottom))]">
          <Button class="h-14 w-full text-base font-bold" :disabled="submitting" @click="proceedToPay">{{ submitting ? tx('Mengirim pesanan…', 'Sending order…') : tx('Lanjutkan Pembayaran', 'Proceed to Pay') }} · {{ formatCurrency(total) }}</Button>
          <p v-if="orderError" role="alert" class="mt-2 text-center text-xs text-destructive">{{ orderError }}</p>
        </div>
      </template>

      <template v-else-if="stage === 'status' && order">
        <header class="flex items-center gap-3 border-b px-3 py-3">
          <Button variant="ghost" size="icon" class="h-11 w-11" :aria-label="tx('Kembali ke menu', 'Back to menu')" @click="stage = 'menu'"><ArrowLeft class="h-5 w-5" /></Button>
          <div><h1 class="text-lg font-bold">{{ tx('Pesanan kamu', 'Your order') }}</h1><p class="text-xs text-muted-foreground">{{ tx('Dine-in', 'Dine-in') }} · {{ tx('Meja', 'Table') }}: {{ tableLabel }}</p></div>
        </header>
        <div class="space-y-5 px-4 py-5">
          <section class="rounded-2xl border bg-card p-5 text-center">
            <div class="mx-auto flex h-16 w-16 items-center justify-center rounded-full bg-primary/10 text-primary"><Check class="h-8 w-8" /></div>
            <h2 class="mt-3 text-xl font-extrabold">{{ order.status === 'PAID' ? tx('Pesanan diterima', 'Order received') : order.cashier_payment_requested ? tx('Bayar di kasir', 'Pay at cashier') : tx('Menunggu pembayaran', 'Awaiting payment') }}</h2>
            <p class="mt-1 text-sm text-muted-foreground">{{ tx('Nomor pesanan', 'Order number') }} · <strong class="text-foreground">{{ order.invoice_number }}</strong></p>
            <p class="mt-1 text-sm text-muted-foreground">{{ tx('Meja', 'Table') }} {{ tableLabel }} · {{ formatCurrency(order.grand_total) }}</p>
          </section>
          <section class="rounded-2xl border bg-card p-4">
            <div class="mb-4 flex items-center justify-between"><h2 class="font-bold">{{ tx('Status pesanan', 'Order status') }}</h2><span class="text-xs text-muted-foreground">{{ tx('diperbarui otomatis', 'updates automatically') }}</span></div>
            <div class="grid grid-cols-4 gap-1">
              <div v-for="(step, index) in [{ id: 'ORDERED', idLabel: 'Baru', enLabel: 'New' }, { id: 'PREPARING', idLabel: 'Diproses', enLabel: 'Preparing' }, { id: 'READY', idLabel: 'Siap', enLabel: 'Ready' }, { id: 'COMPLETED', idLabel: 'Disajikan', enLabel: 'Served' }]" :key="step.id" class="text-center">
                <div class="mx-auto h-3 w-3 rounded-full" :class="index <= statusProgress ? 'bg-primary' : 'bg-muted'"></div>
                <p class="mt-2 text-[10px] leading-4" :class="index <= statusProgress ? 'font-semibold text-primary' : 'text-muted-foreground'">{{ tx(step.idLabel, step.enLabel) }}</p>
              </div>
            </div>
          </section>
          <section class="space-y-3 rounded-2xl border bg-card p-4">
            <h2 class="font-bold">{{ tx('Ringkasan pesanan', 'Order summary') }}</h2>
            <div v-for="line in cart" :key="line.line_id" class="flex justify-between gap-3 border-t pt-3 text-sm">
              <div class="min-w-0"><p class="font-semibold">{{ line.quantity }}× {{ line.product_name }}</p><p v-if="line.variant_label" class="text-xs text-muted-foreground">{{ line.variant_label }}</p></div>
              <span class="shrink-0 font-semibold">{{ formatCurrency(line.unit_price * line.quantity) }}</span>
            </div>
            <div class="flex justify-between border-t pt-3 text-sm"><span>{{ tx('Pajak', 'Tax') }}</span><span>{{ formatCurrency(order.tax) }}</span></div>
            <div class="flex justify-between border-t pt-3 font-bold"><span>{{ tx('Total', 'Total') }}</span><span>{{ formatCurrency(order.grand_total) }}</span></div>
          </section>
          <section v-if="order.status === 'PENDING'" class="space-y-3 rounded-2xl border bg-card p-4">
            <h2 class="font-bold">{{ tx('Pembayaran', 'Payment') }}</h2>
            <p v-if="paymentExpired" role="alert" class="text-sm text-destructive">{{ tx('Sesi pembayaran berakhir. Coba QRIS lagi atau bayar di kasir.', 'Payment session expired. Retry QRIS or pay at the cashier.') }}</p>
            <p v-else class="text-sm text-muted-foreground">{{ tx('Selesaikan dalam', 'Complete within') }} {{ paymentCountdown }}</p>
            <p v-if="order.cashier_payment_requested" class="rounded-lg bg-muted p-3 text-sm">{{ tx('Pesanan masuk ke kasir. Tunjukkan nomor pesanan saat membayar.', 'Your order is with the cashier. Show the order number when you pay.') }}</p>
            <Button v-if="tableInfo?.qris_available && !order.cashier_payment_requested" variant="outline" class="w-full justify-between" :disabled="gatewayBusy || paymentExpired" @click="payOnline"><span class="flex items-center gap-2"><CreditCard class="h-4 w-4" />{{ tx('Coba QRIS', 'Retry QRIS') }}</span><span>{{ formatCurrency(order.grand_total) }}</span></Button>
            <Button v-if="tableInfo?.cashier_payment_available" variant="outline" class="w-full justify-between" :disabled="cashierPaymentBusy || gatewayBusy" @click="requestCashierPayment"><span class="flex items-center gap-2"><Banknote class="h-4 w-4" />{{ tx('Bayar di kasir', 'Pay at cashier') }}</span><span>{{ formatCurrency(order.grand_total) }}</span></Button>
          </section>
          <section v-else-if="order.status === 'CANCELLED'" class="space-y-3 rounded-2xl border bg-card p-4 text-center">
            <p class="text-sm text-muted-foreground">{{ tx('Pesanan ini sudah ditutup. Kamu bisa mengirim keranjang ini sebagai pesanan baru.', 'This order is closed. You can submit this cart as a new order.') }}</p>
            <Button class="w-full" @click="retryCancelledOrder">{{ tx('Coba pesanan baru', 'Try a new order') }}</Button>
          </section>
          <p v-if="gatewayError" role="alert" class="text-sm text-destructive">{{ gatewayError }}</p>
          <Button v-if="order.status === 'PAID'" class="w-full" variant="outline" @click="viewReceipt">{{ tx('Lihat struk', 'View receipt') }}</Button>
          <Button v-if="orderHistory.length" class="w-full" variant="outline" @click="stage = 'history'">{{ tx('Cek riwayat pesanan', 'Check order history') }}</Button>
          <Button class="w-full" variant="ghost" @click="stage = 'menu'">{{ tx('Kembali ke menu', 'Back to menu') }}</Button>
        </div>
      </template>

      <template v-else-if="stage === 'history'">
        <header class="flex items-center gap-3 border-b px-3 py-3">
          <Button variant="ghost" size="icon" class="h-11 w-11" :aria-label="tx('Kembali ke menu', 'Back to menu')" @click="stage = 'menu'"><ArrowLeft class="h-5 w-5" /></Button>
          <h1 class="text-lg font-bold">{{ tx('Riwayat pesanan', 'Order history') }}</h1>
        </header>
        <div class="space-y-3 px-4 py-5">
          <button v-for="entry in orderHistory" :key="entry.order.order_token" class="w-full rounded-2xl border bg-card p-4 text-left" @click="openStoredOrder(entry)">
            <div class="flex items-start justify-between gap-3">
              <div class="min-w-0"><p class="font-bold">{{ entry.order.invoice_number }}</p><p class="mt-1 text-xs text-muted-foreground">{{ tx('Meja', 'Table') }} {{ tableLabel }} · {{ entry.order.customer_name }}</p></div>
              <span class="shrink-0 rounded-full bg-primary/10 px-2.5 py-1 text-xs font-semibold text-primary">{{ entry.order.status }}</span>
            </div>
            <div class="mt-3 flex items-center justify-between border-t pt-3 text-sm"><span class="text-muted-foreground">{{ entry.cart.reduce((sum, line) => sum + line.quantity, 0) }} {{ tx('item', 'items') }}</span><strong>{{ formatCurrency(entry.order.grand_total) }}</strong></div>
            <span class="mt-3 block text-sm font-semibold text-primary">{{ tx('Lihat pesanan', 'View order') }} →</span>
          </button>
        </div>
      </template>

      <template v-else-if="stage === 'profile'">
        <header class="flex items-center gap-3 border-b px-3 py-3">
          <Button variant="ghost" size="icon" class="h-11 w-11" :aria-label="tx('Kembali', 'Back')" @click="goBack"><ArrowLeft class="h-5 w-5" /></Button><h1 class="text-lg font-bold">{{ tx('Profil', 'Profile') }}</h1>
        </header>
        <div class="space-y-5 px-4 py-5">
          <div class="flex items-center gap-3 rounded-2xl border bg-card p-4"><div class="flex h-12 w-12 items-center justify-center rounded-full bg-muted"><UserRound class="h-6 w-6 text-muted-foreground" /></div><div><p class="font-bold">Guest</p><p class="text-xs text-muted-foreground">{{ tx('Pesan tanpa login', 'Order without signing in') }}</p></div></div>
          <section class="rounded-2xl border bg-card p-4"><h2 class="font-bold">{{ tx('Pesanan kamu saat ini', 'Your current order') }}</h2><button class="mt-3 flex w-full items-center justify-between border-t pt-3 text-left" @click="orderTypeSheetOpen = true"><span class="flex items-center gap-2"><Store class="h-4 w-4 text-primary" />{{ tx('Dine-in', 'Dine-in') }} · {{ tx('Meja', 'Table') }} {{ tableLabel }}</span><ChevronDown class="h-4 w-4" /></button></section>
          <section class="rounded-2xl border bg-card p-4"><h2 class="font-bold">{{ tx('Bahasa', 'Language') }}</h2><button class="mt-3 flex w-full items-center justify-between border-t pt-3" @click="locale.setLocale(locale.locale === 'id' ? 'en' : 'id')"><span class="flex items-center gap-2"><Languages class="h-4 w-4 text-primary" />{{ locale.locale === 'id' ? 'Bahasa Indonesia' : 'English' }}</span><span class="text-xs font-semibold text-primary">{{ tx('Ganti', 'Change') }}</span></button></section>
          <p class="text-xs leading-5 text-muted-foreground">{{ tx('Login WhatsApp/OTP dan riwayat member belum tersedia untuk pemesanan meja.', 'WhatsApp/OTP sign-in and member order history are not available for table orders yet.') }}</p>
        </div>
      </template>
    </div>

    <Sheet v-model:open="storeSheetOpen">
      <SheetContent side="bottom" class="mx-auto max-h-[85dvh] max-w-[530px] overflow-y-auto rounded-t-3xl px-5 pb-[calc(1.25rem+env(safe-area-inset-bottom))]">
        <SheetHeader><SheetTitle>{{ tx('Detail Pesanan & Toko', 'Order & Store Details') }}</SheetTitle></SheetHeader>
        <div class="mt-4 space-y-4">
          <div class="flex items-center justify-between rounded-xl bg-muted/70 p-3 text-sm"><span>{{ tx('Tipe pesanan', 'Order type') }}</span><strong>{{ tx('Dine-in', 'Dine-in') }}</strong></div>
          <div><p class="font-bold">{{ tableInfo?.store_name }}</p><p class="mt-1 text-sm text-muted-foreground">{{ tableInfo?.store_address || tx('Alamat belum tersedia', 'Address unavailable') }}</p></div>
          <iframe v-if="detailsMapURL" :src="detailsMapURL" :title="tx('Peta lokasi toko', 'Store location map')" loading="lazy" class="h-40 w-full rounded-xl border-0"></iframe>
          <div v-else class="flex h-32 items-center justify-center rounded-xl bg-muted text-sm text-muted-foreground">{{ tx('Peta lokasi belum tersedia', 'Map is unavailable') }}</div>
          <div class="flex items-center gap-2 rounded-xl border p-3 text-sm"><Clock3 class="h-4 w-4 text-primary" /><span>{{ tx('Jam buka belum tersedia', 'Opening hours unavailable') }}</span></div>
          <div class="flex items-center justify-between rounded-xl border p-3 text-sm"><span>{{ tx('Meja terikat dari QR', 'Table is set by the QR code') }}</span><strong>{{ tableLabel }}</strong></div>
        </div>
      </SheetContent>
    </Sheet>

    <Sheet v-model:open="orderTypeSheetOpen">
      <SheetContent side="bottom" class="mx-auto max-w-[530px] rounded-t-3xl px-5 pb-[calc(1.25rem+env(safe-area-inset-bottom))]">
        <SheetHeader><SheetTitle>{{ tx('Pilih tipe pesanan', 'Choose order type') }}</SheetTitle></SheetHeader>
        <div class="mt-4 space-y-2">
          <div class="rounded-xl border border-primary bg-primary/5 p-4"><p class="font-bold">{{ tx('Dine-in · Meja ', 'Dine-in · Table ') }}{{ tableLabel }}</p><p class="mt-1 text-xs text-muted-foreground">{{ tx('Meja mengikuti QR ini dan tidak dapat diubah.', 'This table is linked to the QR code and cannot be changed.') }}</p></div>
          <div class="rounded-xl border border-dashed p-4 text-muted-foreground"><p class="font-semibold">{{ tx('Takeaway belum tersedia', 'Takeaway is unavailable') }}</p><p class="mt-1 text-xs">{{ tx('QR meja hanya membuat pesanan dine-in.', 'A table QR can only create dine-in orders.') }}</p></div>
        </div>
      </SheetContent>
    </Sheet>

    <Sheet v-model:open="upsellSheetOpen">
      <SheetContent side="bottom" class="mx-auto max-h-[78dvh] max-w-[530px] overflow-y-auto rounded-t-3xl px-4 pb-[calc(1rem+env(safe-area-inset-bottom))]">
        <SheetHeader><SheetTitle>{{ tx('Tambahkan ke keranjangmu', 'Add to your cart') }}</SheetTitle></SheetHeader>
        <div class="hide-scrollbar mt-4 flex gap-3 overflow-x-auto pb-2">
          <article v-for="product in availableUpsells" :key="product.id" class="w-36 shrink-0 rounded-xl border bg-card p-2">
            <img v-if="product.image_url" :src="product.image_url" :alt="product.name" loading="lazy" class="aspect-square w-full rounded-lg object-cover" />
            <div v-else class="flex aspect-square items-center justify-center rounded-lg bg-muted"><ShoppingBag class="h-7 w-7 text-muted-foreground" /></div>
            <p class="mt-2 line-clamp-2 min-h-9 text-xs font-bold">{{ product.name }}</p>
            <div class="mt-2 flex items-center justify-between gap-1"><span class="text-xs font-semibold">{{ formatCurrency(productPrice(product)) }}</span><button class="flex h-8 w-8 items-center justify-center rounded-full bg-primary text-primary-foreground" :aria-label="tx('Tambah ', 'Add ') + product.name" @click="addUpsell(product)"><Plus class="h-4 w-4" /></button></div>
          </article>
        </div>
        <Button class="mt-4 h-12 w-full" @click="continueFromUpsell">{{ tx('Lanjutkan', 'Continue') }} · {{ formatCurrency(total) }}</Button>
        <button class="mt-3 w-full text-center text-sm text-muted-foreground" @click="continueFromUpsell">{{ tx('Lewati', 'Skip') }}</button>
      </SheetContent>
    </Sheet>

    <Sheet v-model:open="promoSheetOpen">
      <SheetContent side="bottom" class="mx-auto max-w-[530px] rounded-t-3xl px-5 pb-[calc(1.25rem+env(safe-area-inset-bottom))]">
        <SheetHeader><SheetTitle>{{ tx('Promo', 'Promotions') }}</SheetTitle></SheetHeader>
        <div class="mt-5 rounded-xl bg-muted/70 p-4 text-sm leading-6 text-muted-foreground">{{ tx('Kode promo dan voucher belum tersedia untuk pesanan mandiri. Tidak ada promo yang bisa diterapkan pada pesanan ini.', 'Promo codes and vouchers are not available for self-ordering yet. No promotion can be applied to this order.') }}</div>
        <Button variant="outline" class="mt-4 w-full" @click="promoSheetOpen = false">{{ tx('Tutup', 'Close') }}</Button>
      </SheetContent>
    </Sheet>

    <Sheet v-model:open="paymentSheetOpen">
      <SheetContent side="bottom" class="mx-auto max-w-[530px] rounded-t-3xl px-5 pb-[calc(1.25rem+env(safe-area-inset-bottom))]">
        <SheetHeader><SheetTitle>{{ tx('Metode pembayaran', 'Payment method') }}</SheetTitle></SheetHeader>
        <div class="mt-4 space-y-2">
          <button v-if="tableInfo?.qris_available" class="flex w-full items-center gap-3 rounded-xl border p-4 text-left" :class="selectedPayment === 'QRIS' ? 'border-primary bg-primary/5' : ''" @click="selectedPayment = 'QRIS'; paymentSheetOpen = false"><CreditCard class="h-5 w-5 text-primary" /><span class="flex-1"><strong class="block">QRIS</strong><small class="text-muted-foreground">{{ formatCurrency(total) }}</small></span><Check v-if="selectedPayment === 'QRIS'" class="h-5 w-5 text-primary" /></button>
          <button v-if="tableInfo?.cashier_payment_available" class="flex w-full items-center gap-3 rounded-xl border p-4 text-left" :class="selectedPayment === 'CASHIER' ? 'border-primary bg-primary/5' : ''" @click="selectedPayment = 'CASHIER'; paymentSheetOpen = false"><Banknote class="h-5 w-5 text-primary" /><span class="flex-1"><strong class="block">{{ tx('Bayar di kasir', 'Pay at cashier') }}</strong><small class="text-muted-foreground">{{ formatCurrency(total) }}</small></span><Check v-if="selectedPayment === 'CASHIER'" class="h-5 w-5 text-primary" /></button>
        </div>
      </SheetContent>
    </Sheet>
  </main>
</template>

<style scoped>
.hide-scrollbar { scrollbar-width: none; }
.hide-scrollbar::-webkit-scrollbar { display: none; }
</style>
