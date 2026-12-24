<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue';
import { useAuthStore } from '@/stores/auth';
import { useLocaleStore } from '@/stores/locale';
import { paymentService, type GatewayCheckout } from '@/services/payment';
import { selfOrderService, type PublicGatewayCheckout } from '@/services/selforder';
import { saleService } from '@/services/sale';
import { settingsService } from '@/services/settings';
import PosReceiptPaper, { type ReceiptData } from '@/components/pos/PosReceiptPaper.vue';
import type { StoreSettings } from '@/types';
import Button from '@/components/ui/button/Button.vue';

defineProps<{ result: 'success' | 'failure' | 'pending' }>();

type ViewState = 'loading' | 'pending' | 'paid' | 'failed' | 'error';
type CheckoutResult = GatewayCheckout | PublicGatewayCheckout;

const authStore = useAuthStore();
const t = useLocaleStore().t;
const view = ref<ViewState>('loading');
const busy = ref(false);
const message = ref('');
const checkout = ref<CheckoutResult | null>(null);
const receipt = ref<ReceiptData | null>(null);
const settings = ref<Partial<StoreSettings> | null>(null);
let pollTimer: ReturnType<typeof setInterval> | null = null;

const params = new URLSearchParams(window.location.search);
const attemptId = params.get('attempt_id') ?? '';
const orderToken = params.get('order_token') ?? '';

function paymentMethodLabel(method: string): string {
  const labels: Record<string, string> = {
    CASH: 'admin.payments.cash',
    CARD: 'admin.payments.card',
    BANK_TRANSFER: 'admin.payments.bankTransfer',
    QRIS: 'admin.payments.qris',
    EWALLET: 'admin.payments.ewallet',
    OTHER: 'admin.payments.other',
  };
  return t(labels[method] ?? 'admin.payments.other');
}

async function loadPOSReceipt(result: GatewayCheckout) {
  if (!result.sale_id) throw new Error('Sale ID is missing from payment status');
  const [detail, storeSettings] = await Promise.all([saleService.get(result.sale_id), settingsService.get()]);
  settings.value = storeSettings.settings;
  receipt.value = {
    store_name: detail.sale.store_name || storeSettings.store_info.name,
    store_address: storeSettings.store_info.address,
    store_phone: storeSettings.store_info.phone,
    invoice_number: detail.sale.invoice_number,
    created_at: detail.sale.created_at,
    cashier_name: detail.sale.cashier_name,
    customer_name: detail.sale.customer_name,
    tax_rate: detail.sale.tax_rate ?? storeSettings.settings.tax_rate,
    payment_method_label: t('admin.payments.qris'),
    items: detail.items.map((item) => ({
      name: item.product_name || t('posReceipt.item'),
      sku_code: item.sku_code,
      quantity: item.quantity,
      unit_price: item.unit_price,
    })),
    subtotal: detail.sale.subtotal,
    discount: detail.sale.discount,
    service_charge: detail.sale.service_charge ?? 0,
    service_charge_rate: detail.sale.service_charge_rate ?? 0,
    tax: detail.sale.tax,
    total: detail.sale.grand_total,
    paid: result.amount || detail.amount_paid,
    change: 0,
  };
}

async function loadPublicReceipt() {
  const onlineReceipt = await selfOrderService.getPublicOrderReceipt(orderToken);
  settings.value = {
    receipt_header: onlineReceipt.receipt_header,
    receipt_footer: onlineReceipt.receipt_footer,
    receipt_footer_align: onlineReceipt.receipt_footer_align,
  };
  receipt.value = {
    store_name: onlineReceipt.store_name,
    store_address: onlineReceipt.store_address,
    store_phone: onlineReceipt.store_phone,
    invoice_number: onlineReceipt.invoice_number,
    created_at: onlineReceipt.created_at,
    customer_name: onlineReceipt.customer_name,
    payment_method_label: paymentMethodLabel(onlineReceipt.payment_method),
    items: onlineReceipt.items.map((item) => ({
      name: item.product_name || t('posReceipt.item'),
      sku_code: item.sku_code,
      quantity: item.quantity,
      unit_price: item.unit_price,
    })),
    subtotal: onlineReceipt.subtotal,
    discount: onlineReceipt.discount,
    service_charge: onlineReceipt.service_charge,
    service_charge_rate: onlineReceipt.service_charge_rate,
    tax: onlineReceipt.tax,
    total: onlineReceipt.grand_total,
    paid: onlineReceipt.paid_amount,
    change: Math.max(0, onlineReceipt.paid_amount - onlineReceipt.grand_total),
  };
}

async function refreshStatus() {
  if (busy.value) return;
  busy.value = true;
  message.value = '';
  try {
    let status: string;
    if (orderToken) {
      const order = await selfOrderService.getOrderStatus(orderToken);
      status = order.status;
      if (status === 'PAID') {
        await loadPublicReceipt();
      } else {
        try {
          const result = await selfOrderService.getGatewayCheckoutStatus(orderToken);
          checkout.value = result;
          status = result.status;
          if (status === 'PAID') await loadPublicReceipt();
        } catch (err) {
          if ((err as { response?: { status?: number } }).response?.status !== 404) throw err;
        }
      }
    } else if (attemptId) {
      if (!await authStore.restoreSession()) throw new Error(t('paymentReturn.loginRequired'));
      const result = await paymentService.getGatewayCheckoutStatus(attemptId);
      checkout.value = result;
      status = result.status;
      if (status === 'PAID') await loadPOSReceipt(result);
    } else {
      throw new Error(t('paymentReturn.missingReference'));
    }

    if (status === 'PAID' && receipt.value) view.value = 'paid';
    else if (['FAILED', 'EXPIRED', 'CANCELLED', 'REFUNDED'].includes(status)) view.value = 'failed';
    else view.value = 'pending';
  } catch (err) {
    view.value = 'error';
    message.value = err instanceof Error ? err.message : t('paymentReturn.checkFailed');
  } finally {
    busy.value = false;
  }
}

async function continuePayment() {
  if (busy.value) return;
  busy.value = true;
  message.value = '';
  try {
    const next = orderToken
      ? await selfOrderService.initiateGatewayCheckout(orderToken)
      : await paymentService.createGatewayCheckout({ sale_id: checkout.value?.sale_id ?? '' });
    checkout.value = next;
    if (next.status === 'PAID') {
      if (orderToken) await loadPublicReceipt();
      else await loadPOSReceipt(next as GatewayCheckout);
      view.value = 'paid';
    } else if (next.redirect_url) {
      window.location.assign(next.redirect_url);
    } else {
      view.value = 'pending';
    }
  } catch (err) {
    view.value = 'error';
    message.value = err instanceof Error ? err.message : t('paymentReturn.checkFailed');
  } finally {
    busy.value = false;
  }
}

function downloadReceipt() {
  window.print();
}

onMounted(() => {
  void refreshStatus();
  pollTimer = setInterval(() => {
    if (view.value === 'pending' || view.value === 'loading' || view.value === 'error') void refreshStatus();
  }, 4000);
});

onUnmounted(() => {
  if (pollTimer) clearInterval(pollTimer);
});
</script>

<template>
  <main class="mx-auto flex min-h-screen max-w-2xl flex-col items-center gap-5 px-4 py-10">
    <section class="no-print w-full rounded-xl border bg-card p-6 text-center shadow-sm">
      <p class="text-sm font-medium text-muted-foreground">{{ t('paymentReturn.title') }}</p>
      <h1 class="mt-2 text-2xl font-bold">
        {{ t(`paymentReturn.${view}Title`) }}
      </h1>
      <p class="mt-2 text-sm text-muted-foreground">
        {{ message || t(`paymentReturn.${view}Description`) }}
      </p>
      <div class="mt-5 flex flex-wrap justify-center gap-2">
        <Button v-if="view === 'paid' && receipt" @click="downloadReceipt">{{ t('paymentReturn.downloadReceipt') }}</Button>
        <Button v-else-if="(view === 'pending' || view === 'failed') && (checkout?.sale_id || orderToken)" :disabled="busy" @click="continuePayment">{{ t('paymentReturn.continuePayment') }}</Button>
        <Button v-if="view !== 'paid'" variant="outline" :disabled="busy" @click="refreshStatus">{{ t('paymentReturn.checkAgain') }}</Button>
      </div>
    </section>

    <section v-if="view === 'paid' && receipt" id="online-receipt" class="w-full">
      <PosReceiptPaper :settings="settings" :data="receipt" />
    </section>
  </main>
</template>

<style>
@media print {
  @page { size: auto; margin: 8mm; }
  body { background: white !important; }
  body * { visibility: hidden !important; }
  #online-receipt, #online-receipt * { visibility: visible !important; }
  #online-receipt { position: absolute; inset: 0 auto auto 0; width: 80mm; }
  #online-receipt > div { box-shadow: none !important; width: 100% !important; }
}
</style>
