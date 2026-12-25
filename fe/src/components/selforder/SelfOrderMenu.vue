<script setup lang="ts">
/**
 * Public self-order flow (docs/pos-self-order.md §8.1). Runs unauthenticated:
 * resolve table → menu → cart → submit → await cashier confirmation → status.
 */
import { ref, computed, onMounted, onUnmounted } from 'vue';
import { selfOrderService } from '@/services/selforder';
import { loadMidtransSnap, paymentReturnURL } from '@/lib/midtransSnap';
import { useLocaleStore } from '@/stores/locale';
import { formatCurrency } from '@/lib/utils';
import Button from '@/components/ui/button/Button.vue';
import Input from '@/components/ui/input/Input.vue';
import { Card, CardContent } from '@/components/ui/card';
import SelfOrderCartPanel from '@/components/selforder/SelfOrderCartPanel.vue';
import { Sheet, SheetClose, SheetContent, SheetHeader, SheetTitle } from '@/components/ui/sheet';
import type { PublicMenu, PublicProduct, PublicVariant, SelfOrder } from '@/types';
import { Check, PhoneOff, RotateCw, X } from '@lucide/vue';

const props = defineProps<{ tableToken?: string }>();

const t = useLocaleStore().t;
const cashierPaymentTimeoutMs = 5 * 60 * 1000;

// ---- State ---------------------------------------------------------------
type Stage = 'loading' | 'error' | 'menu' | 'status';

const stage = ref<Stage>('loading');
/** In-flight guards (button disabled states + labels). */
const submitting = ref(false);
const gatewayBusy = ref(false);
const cashierPaymentBusy = ref(false);
const gatewayError = ref('');
const gatewayExpiresAt = ref('');
const currentTime = ref(Date.now());
const errorMessage = ref('');
const tableInfo = ref<{ code: string; name: string; store_name: string; qris_available: boolean; cashier_payment_available: boolean } | null>(null);
const menu = ref<PublicMenu | null>(null);
const activeCategory = ref<string>('all');
const searchQuery = ref('');

interface CartLine {
  product_id: string;
  product_name: string;
  sku_id: string;
  sku_code: string;
  variant_label: string;
  unit_price: number;
  quantity: number;
}

const cart = ref<CartLine[]>([]);
const cartOpen = ref(false);
const customerName = ref('');
const notes = ref('');

const order = ref<SelfOrder | null>(null);
const orderError = ref('');

// ---- Computed ------------------------------------------------------------
const subtotal = computed(() => cart.value.reduce((s, i) => s + i.unit_price * i.quantity, 0));
const serviceCharge = computed(() => Math.round(subtotal.value * (menu.value?.service_charge_rate ?? 0)) / 100);
const tax = computed(() => {
  const taxBase = subtotal.value + (menu.value?.service_charge_taxable === false ? 0 : serviceCharge.value);
  return Math.round(taxBase * (menu.value?.tax_rate ?? 11)) / 100;
});
const total = computed(() => subtotal.value + serviceCharge.value + tax.value);
const paymentSecondsRemaining = computed(() => {
  const createdAt = Date.parse(order.value?.created_at ?? '');
  if (!Number.isFinite(createdAt)) return null;
  const expiresAt = Date.parse(gatewayExpiresAt.value) || createdAt + cashierPaymentTimeoutMs;
  return Math.max(0, Math.ceil((expiresAt - currentTime.value) / 1000));
});
const paymentCountdown = computed(() => {
  const seconds = paymentSecondsRemaining.value;
  if (seconds === null) return '';
  return `${String(Math.floor(seconds / 60)).padStart(2, '0')}:${String(seconds % 60).padStart(2, '0')}`;
});
const paymentExpired = computed(() =>
  paymentSecondsRemaining.value === 0 && ['PENDING', 'CANCELLED'].includes(order.value?.status ?? '')
);
const paymentStatusKey = computed(() => {
  const status = order.value?.status ?? '';
  if (status === 'PAID') return 'selfOrder.statusPaid';
  if (status === 'PENDING') return order.value?.cashier_payment_requested ? 'selfOrder.payAtCashier' : 'selfOrder.statusPending';
  if (status === 'CANCELLED' || status === 'REFUNDED') {
    return `admin.sales.status${status.charAt(0)}${status.slice(1).toLowerCase()}`;
  }
  return 'selfOrder.paymentClosed';
});
const paymentTitleKey = computed(() => {
  if (paymentExpired.value) return 'selfOrder.paymentClosed';
  if (order.value?.status === 'PAID') return 'selfOrder.paymentSuccess';
  if (order.value?.status === 'PENDING') {
    return order.value.cashier_payment_requested ? 'selfOrder.payAtCashier' : 'selfOrder.awaitingPayment';
  }
  return 'selfOrder.paymentClosed';
});

const filteredProducts = computed(() => {
  const list = menu.value?.products ?? [];
  const query = searchQuery.value.trim().toLowerCase();
  return list.filter((product) =>
    (activeCategory.value === 'all' || product.category_id === activeCategory.value) &&
    (!query || product.name.toLowerCase().includes(query))
  );
});

/** Variant label (variant / color / size). */
function variantLabel(v: PublicVariant): string {
  return [v.variant, v.color, v.size].filter(Boolean).join(' / ');
}

function addToCart(product: PublicProduct, variant?: PublicVariant) {
  // A product without variants is sold at product level (sku empty).
  const line: CartLine = {
    product_id: product.id,
    product_name: product.name,
    sku_id: variant?.sku_id ?? '',
    sku_code: variant?.sku_code ?? '',
    variant_label: variant ? variantLabel(variant) : '',
    unit_price: variant?.selling_price ?? 0,
    quantity: 1,
  };
  const existing = cart.value.find((i) => i.sku_id === line.sku_id && i.product_id === line.product_id);
  if (existing) {
    existing.quantity++;
  } else {
    cart.value.push(line);
  }
}

function changeQty(line: CartLine, delta: number) {
  const q = line.quantity + delta;
  if (q <= 0) {
    cart.value = cart.value.filter((i) => i !== line);
  } else {
    line.quantity = q;
  }
}

function clearCart() {
  cart.value = [];
  customerName.value = '';
  notes.value = '';
}

function returnToMenu() {
  if (order.value?.status === 'PAID') clearCart();
  void boot();
}

// ---- Flow ----------------------------------------------------------------
/** Resolve the table token from prop → query string → pretty path (/o/TOKEN). */
function resolveToken(): string {
  if (props.tableToken) return props.tableToken;
  if (typeof window !== 'undefined') {
    const q = new URLSearchParams(window.location.search).get('table');
    if (q) return q;
    const m = window.location.pathname.match(/^\/o\/([^/]+)/);
    if (m) return decodeURIComponent(m[1]);
  }
  return '';
}

async function boot() {
  stopStatusPolling();
  cartOpen.value = false;
  order.value = null;
  gatewayExpiresAt.value = '';
  const token = resolveToken();
  if (!token) {
    stage.value = 'error';
    errorMessage.value = t('selfOrder.errorLoading');
    return;
  }
  stage.value = 'loading';
  try {
    const info = await selfOrderService.resolveTable(token);
    if (!info.self_order_enabled) {
      stage.value = 'error';
      errorMessage.value = t('selfOrder.tableDisabled');
      return;
    }
    tableInfo.value = { code: info.code, name: info.name, store_name: info.store_name, qris_available: info.qris_available, cashier_payment_available: info.cashier_payment_available };
    const m = await selfOrderService.getMenu(token);
    menu.value = m;
    stage.value = 'menu';
  } catch {
    stage.value = 'error';
    errorMessage.value = t('selfOrder.errorLoading');
  }
}

async function submitOrder() {
  if (cart.value.length === 0) {
    orderError.value = t('selfOrder.requireItem');
    return;
  }
  orderError.value = '';
  submitting.value = true;
  try {
    order.value = await selfOrderService.createOrder({
      table_token: resolveToken(),
      items: cart.value.map((i) => ({
        product_id: i.product_id,
        product_sku_id: i.sku_id,
        quantity: i.quantity,
      })),
      customer_name: customerName.value.trim() || undefined,
      notes: notes.value.trim() || undefined,
    });
    currentTime.value = Date.now();
    cartOpen.value = false;
    stage.value = 'status';
    startStatusPolling();
  } catch (err: any) {
    const msg = String(err?.response?.data?.message ?? err?.message ?? '');
    orderError.value = /stok|stock/i.test(msg) ? t('selfOrder.orderTooLarge') : msg || t('selfOrder.orderFailed');
  } finally {
    submitting.value = false;
  }
}

async function requestCashierPayment() {
  const token = order.value?.order_token;
  if (!token || cashierPaymentBusy.value || paymentExpired.value) return;
  cashierPaymentBusy.value = true;
  gatewayError.value = '';
  try {
    order.value = await selfOrderService.requestCashierPayment(token);
  } catch (err: any) {
    gatewayError.value = String(err?.response?.data?.message ?? err?.message ?? '') || t('selfOrder.paymentFailed');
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
    if (order.value) order.value.cashier_payment_requested = false;
    gatewayExpiresAt.value = checkout.expires_at ?? '';
    if (checkout.status === 'PAID') {
      window.location.assign(paymentReturnURL('success', { order_token: token }));
      return;
    }
    if (!checkout.snap_token || !checkout.snap_js_url || !checkout.client_key) {
      gatewayError.value = t('selfOrder.paymentPending');
      return;
    }
    await loadMidtransSnap(checkout.snap_js_url, checkout.client_key);
    const snap = (window as any).snap;
    if (!snap?.pay) throw new Error('QRIS checkout is unavailable');
    const returnURL = (result: 'success' | 'failure' | 'pending') => paymentReturnURL(result, { order_token: token });
    snap.pay(checkout.snap_token, {
      onSuccess: () => { window.location.assign(returnURL('success')); },
      onPending: () => { window.location.assign(returnURL('pending')); },
      onError: () => { window.location.assign(returnURL('failure')); },
    });
  } catch (err: any) {
    gatewayError.value = String(err?.response?.data?.message ?? err?.message ?? '') || t('selfOrder.paymentFailed');
  } finally {
    gatewayBusy.value = false;
  }
}

function viewOnlineReceipt() {
  const token = order.value?.order_token;
  if (token) window.location.assign(paymentReturnURL('success', { order_token: token }));
}

// ---- Order status polling -------------------------------------------------
let statusTimer: ReturnType<typeof setInterval> | null = null;
let clockTimer: ReturnType<typeof setInterval> | null = null;

async function refreshOrderStatus() {
  const token = order.value?.order_token;
  if (!token || stage.value !== 'status') return;
  try {
    let latest = await selfOrderService.getOrderStatus(token);
    if (latest.status === 'PENDING') {
      try {
        await selfOrderService.getGatewayCheckoutStatus(token);
      } catch {
        // Keep polling the order if provider reconciliation is unavailable.
      }
      latest = await selfOrderService.getOrderStatus(token);
    }
    if (order.value?.order_token === token && stage.value === 'status') {
      order.value = latest;
      if (latest.status === 'PAID' || latest.status === 'CANCELLED' || latest.status === 'REFUNDED') stopStatusPolling();
    }
  } catch {
    // Keep last known status; polling continues.
  }
}

function startStatusPolling() {
  stopStatusPolling();
  void refreshOrderStatus();
  statusTimer = setInterval(() => { void refreshOrderStatus(); }, 5000);
}

function refreshWhenVisible() {
  if (document.visibilityState === 'visible') void refreshOrderStatus();
}

function stopStatusPolling() {
  if (statusTimer) {
    clearInterval(statusTimer);
    statusTimer = null;
  }
}

const orderStatusKey = computed(() => {
  const s = order.value?.order_status ?? 'ORDERED';
  return `selfOrder.orderStatus${s.charAt(0) + s.slice(1).toLowerCase()}`;
});

onMounted(() => {
  void boot();
  document.addEventListener('visibilitychange', refreshWhenVisible);
  clockTimer = setInterval(() => { currentTime.value = Date.now(); }, 1000);
});
onUnmounted(() => {
  stopStatusPolling();
  document.removeEventListener('visibilitychange', refreshWhenVisible);
  if (clockTimer) clearInterval(clockTimer);
});
</script>

<template>
  <div class="min-h-screen bg-muted/40 lg:pb-24" :class="stage === 'menu' ? 'pb-[calc(6rem+env(safe-area-inset-bottom))]' : 'pb-24'">
    <!-- Header -->
    <header class="sticky top-0 z-10 border-b bg-background/95 backdrop-blur">
      <div class="mx-auto flex max-w-5xl items-center justify-between px-4 py-3">
        <div>
          <p class="text-xs text-muted-foreground">{{ tableInfo?.store_name || '' }}</p>
          <h1 class="text-lg font-bold leading-tight">
            {{ t('selfOrder.tableLabel', { code: tableInfo?.code || '' }) }}
          </h1>
        </div>
        <span v-if="menu?.table_name" class="text-sm text-muted-foreground">{{ menu.table_name }}</span>
      </div>
    </header>

    <!-- Loading -->
    <div v-if="stage === 'loading'" class="flex items-center justify-center py-32">
      <div class="animate-spin rounded-full h-10 w-10 border-b-2 border-primary"></div>
    </div>

    <!-- Error -->
    <div v-else-if="stage === 'error'" class="mx-auto max-w-md px-4 py-24 text-center">
      <PhoneOff class="mx-auto h-10 w-10 text-muted-foreground" aria-hidden="true" />
      <p class="mt-4 font-semibold">{{ errorMessage }}</p>
      <Button class="mt-6" @click="boot"><RotateCw class="mr-2 h-4 w-4" aria-hidden="true" />{{ t('common.loading') }}</Button>
    </div>

    <!-- Menu + cart -->
    <div v-else-if="stage === 'menu'" class="mx-auto grid max-w-5xl grid-cols-1 gap-4 px-4 pt-4 lg:grid-cols-3">
      <div class="lg:col-span-2">
        <Input
          v-model="searchQuery"
          type="search"
          :aria-label="t('selfOrder.searchProducts')"
          :placeholder="t('selfOrder.searchProducts')"
          class="mb-3 h-10 bg-background"
        />

        <!-- Category filter -->
        <div class="mb-3 flex flex-wrap gap-2">
          <Button
            v-for="cat in menu?.categories"
            :key="cat.id"
            size="sm"
            :variant="activeCategory === cat.id ? 'default' : 'outline'"
            @click="activeCategory = cat.id"
          >
            {{ cat.name }}
          </Button>
          <Button
            size="sm"
            :variant="activeCategory === 'all' ? 'default' : 'outline'"
            @click="activeCategory = 'all'"
          >
            {{ t('admin.shared.all') }}
          </Button>
        </div>

        <!-- Products -->
        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div v-for="p in filteredProducts" :key="p.id" class="rounded-xl border bg-card p-3">
            <div class="flex items-start justify-between gap-2">
              <div>
                <h3 class="font-semibold leading-snug">{{ p.name }}</h3>
                <p v-if="p.description" class="mt-1 text-xs text-muted-foreground line-clamp-2">{{ p.description }}</p>
              </div>
              <span class="text-sm font-semibold tabular-nums shrink-0">
                {{ p.variants.length > 0 ? '' : '' }}
              </span>
            </div>
            <!-- Variants -->
            <div v-if="p.variants.length > 0" class="mt-2 space-y-1.5">
              <div
                v-for="v in p.variants"
                :key="v.sku_id"
                class="flex items-center justify-between gap-2 rounded-lg border px-2 py-1.5"
                :class="v.available ? 'border-border' : 'opacity-50'"
              >
                <div class="min-w-0">
                  <p class="truncate text-sm">
                    {{ variantLabel(v) || v.sku_code }}
                  </p>
                  <p class="text-xs font-semibold tabular-nums">{{ formatCurrency(v.selling_price) }}</p>
                </div>
                <Button
                  size="sm"
                  :disabled="!v.available"
                  @click="addToCart(p, v)"
                >
                  {{ v.available ? t('selfOrder.add') : t('selfOrder.soldOut') }}
                </Button>
              </div>
            </div>
            <!-- No variants: product-level sale -->
            <div v-else class="mt-2 flex items-center justify-between">
              <span class="text-sm font-semibold tabular-nums">{{ formatCurrency(p.variants[0]?.selling_price ?? 0) }}</span>
              <Button size="sm" :disabled="!p.available" @click="addToCart(p)">{{ p.available ? t('selfOrder.add') : t('selfOrder.soldOut') }}</Button>
            </div>
          </div>
          <div v-if="filteredProducts.length === 0" class="col-span-full py-10 text-center text-muted-foreground text-sm">
            {{ t('admin.pos.noProducts') }}
          </div>
        </div>
      </div>

      <!-- Cart -->
      <aside class="hidden self-start rounded-xl border bg-card p-4 lg:sticky lg:top-20 lg:block">
        <h2 class="font-bold">{{ t('selfOrder.cart') }}</h2>
        <SelfOrderCartPanel
          class="mt-3"
          :cart="cart"
          :subtotal="subtotal"
          :service-charge="serviceCharge"
          :tax="tax"
          :total="total"
          :submitting="submitting"
          :order-error="orderError"
          v-model:customer-name="customerName"
          v-model:notes="notes"
          @change-qty="changeQty"
          @submit="submitOrder"
        />
      </aside>
    </div>

    <div v-if="stage === 'menu'" class="fixed inset-x-0 bottom-0 z-30 border-t bg-background/95 px-4 pt-3 pb-[calc(0.75rem+env(safe-area-inset-bottom))] backdrop-blur lg:hidden">
      <Button class="h-12 w-full justify-between text-base" @click="cartOpen = true">
        <span>{{ t('selfOrder.cart') }}</span>
        <span class="tabular-nums">{{ formatCurrency(total) }}</span>
      </Button>
    </div>

    <Sheet v-model:open="cartOpen">
      <SheetContent side="bottom" :show-close-button="false" class="max-h-[85dvh] overflow-y-auto rounded-t-2xl px-4 pt-5 pb-[calc(1rem+env(safe-area-inset-bottom))] lg:hidden">
        <SheetHeader class="pr-10">
          <SheetTitle>{{ t('selfOrder.cart') }}</SheetTitle>
        </SheetHeader>
        <SheetClose as-child>
          <Button variant="ghost" size="icon-sm" class="absolute right-3 top-3 h-11 w-11" :aria-label="t('common.close')">
            <X aria-hidden="true" />
          </Button>
        </SheetClose>
        <SelfOrderCartPanel
          :cart="cart"
          :subtotal="subtotal"
          :service-charge="serviceCharge"
          :tax="tax"
          :total="total"
          :submitting="submitting"
          :order-error="orderError"
          v-model:customer-name="customerName"
          v-model:notes="notes"
          @change-qty="changeQty"
          @submit="submitOrder"
        />
      </SheetContent>
    </Sheet>

    <!-- Payment -->
    <Card v-if="stage === 'status' && order !== null" class="mx-auto mt-12 w-[calc(100%-2rem)] max-w-md">
      <CardContent class="space-y-1 text-center">
        <div
          v-if="order.status === 'PAID'"
          class="rounded-full bg-green-100 text-green-700 mx-auto flex h-20 w-20 items-center justify-center dark:bg-green-900/40 dark:text-green-300"
        >
          <Check class="h-10 w-10" aria-hidden="true" />
        </div>
        <h2 class="mt-4 text-2xl font-bold">
          {{ t(paymentTitleKey) }}
        </h2>
        <p v-if="paymentExpired" role="alert" class="mt-1 text-sm text-destructive">{{ t('selfOrder.orderExpired') }}</p>
        <p v-else-if="order.status === 'PENDING' && order.cashier_payment_requested" class="mt-1 text-sm text-muted-foreground">{{ t('selfOrder.cashierPaymentDescription') }}</p>
        <p v-else-if="order.status === 'PENDING'" class="mt-1 text-sm text-muted-foreground">{{ t('selfOrder.awaitingPaymentDesc') }}</p>
        <p v-if="order.status === 'PAID'" class="mt-1 text-sm text-muted-foreground">{{ t('selfOrder.paymentSuccessDesc') }}</p>

        <div class="mt-5 space-y-1 rounded-xl border bg-card p-4 text-sm">
          <div class="flex justify-between">
            <span class="text-muted-foreground">{{ t('selfOrder.queueNumber') }}</span>
            <span class="font-semibold tabular-nums">{{ order.invoice_number }}</span>
          </div>
          <div class="flex justify-between">
            <span class="text-muted-foreground">{{ t('selfOrder.tableLabel', { code: tableInfo?.code || '' }) }}</span>
            <span class="tabular-nums">{{ formatCurrency(order.grand_total) }}</span>
          </div>
          <div class="flex justify-between">
            <span class="text-muted-foreground">{{ t('selfOrder.orderStatus') }}</span>
            <span class="font-medium">{{ t(order.status === 'CANCELLED' || order.status === 'REFUNDED' ? `admin.sales.status${order.status.charAt(0)}${order.status.slice(1).toLowerCase()}` : orderStatusKey) }}</span>
          </div>
          <div class="flex justify-between">
            <span class="text-muted-foreground">{{ t('selfOrder.inboxStatus') }}</span>
            <span class="font-medium">{{ t(paymentStatusKey) }}</span>
          </div>
        </div>

        <div v-if="cart.length" class="mt-4 rounded-xl border bg-card p-4 text-left">
          <h3 class="mb-2 font-semibold">{{ t('selfOrder.orderDetails') }}</h3>
          <div v-for="item in cart" :key="`${item.product_id}:${item.sku_id}`" class="flex items-start justify-between gap-3 border-t py-2 first:border-0 first:pt-0 last:pb-0">
            <div class="min-w-0">
              <p class="font-medium">{{ item.product_name }}</p>
              <p v-if="item.variant_label || item.sku_code" class="text-xs text-muted-foreground">
                {{ [item.variant_label, item.sku_code].filter(Boolean).join(' · ') }}
              </p>
            </div>
            <span class="shrink-0 tabular-nums">{{ item.quantity }} ×</span>
          </div>
        </div>

        <div v-if="order.status === 'PENDING' && !paymentExpired" class="mt-4 space-y-3">
          <p class="text-sm font-medium">{{ t('selfOrder.choosePaymentMethod') }}</p>
          <p class="text-sm text-muted-foreground">{{ t('selfOrder.paymentTimeRemaining', { time: paymentCountdown }) }}</p>
          <Button v-if="tableInfo?.cashier_payment_available" :variant="order.cashier_payment_requested ? 'default' : 'outline'" :aria-pressed="order.cashier_payment_requested" :disabled="cashierPaymentBusy || gatewayBusy || order.cashier_payment_requested" class="w-full" @click="requestCashierPayment">
            {{ cashierPaymentBusy ? t('common.loading') : t('selfOrder.payAtCashier') }}
          </Button>
          <Button v-if="tableInfo?.qris_available" variant="outline" class="w-full" :disabled="gatewayBusy || cashierPaymentBusy || order.cashier_payment_requested" @click="payOnline">
            {{ gatewayBusy ? t('selfOrder.startingPayment') : t('selfOrder.payOnline') }}
          </Button>
        </div>
        <Button v-else-if="order.status === 'PAID'" class="mt-4 w-full" @click="viewOnlineReceipt">
          {{ t('paymentReturn.downloadReceipt') }}
        </Button>
        <p v-if="gatewayError && !paymentExpired" class="mt-2 text-sm text-destructive">{{ gatewayError }}</p>

        <Button class="mt-6 w-full" variant="outline" @click="returnToMenu">{{ t('selfOrder.backToMenu') }}</Button>
      </CardContent>
    </Card>
  </div>
</template>
