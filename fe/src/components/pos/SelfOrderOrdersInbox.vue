<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import { ClipboardList, ChevronLeft, ChevronRight, Printer, RefreshCw } from '@lucide/vue';
import { saleService, type ActiveSelfOrderSale } from '@/services/sale';
import { paymentService } from '@/services/payment';
import { realtime, RealtimeEventType, type RealtimeEvent } from '@/lib/realtime';
import { printKitchenTicket } from '@/lib/kitchenTicket';
import { formatCurrency, formatReceiptDateTime } from '@/lib/utils';
import { apiMessage } from '@/lib/apiError';
import { useLocaleStore } from '@/stores/locale';
import { useUiStore } from '@/stores/ui';
import { useAuthStore } from '@/stores/auth';
import { can } from '@/lib/rbac';
import Button from '@/components/ui/button/Button.vue';
import Badge from '@/components/ui/badge/Badge.vue';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import {
  Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle,
} from '@/components/ui/sheet';
import {
  Table, TableBody, TableCell, TableHead, TableHeader, TableRow,
} from '@/components/ui/table';

const props = defineProps<{ showKitchenPrint: boolean }>();
const t = useLocaleStore().t;
const ui = useUiStore();
const authStore = useAuthStore();
const canProcessPayment = computed(() => can(authStore.currentUser, 'payments.create'));
const open = ref(false);
const loading = ref(false);
const failed = ref(false);
const page = ref(1);
const perPage = 20;
const total = ref(0);
const sales = ref<ActiveSelfOrderSale[]>([]);
const printingID = ref('');
const paymentOrder = ref<ActiveSelfOrderSale | null>(null);
const paymentAmount = ref(0);
const paymentMethod = ref('CASH');
const paymentOpen = ref(false);
const paymentBusy = ref(false);
const paymentMethods = ['CASH', 'CARD', 'BANK_TRANSFER', 'EWALLET', 'OTHER'];
let loadVersion = 0;
let refreshTimer: ReturnType<typeof setInterval> | null = null;
const pageCount = computed(() => Math.max(1, Math.ceil(total.value / perPage)));

async function load(): Promise<void> {
  const version = ++loadVersion;
  loading.value = true;
  failed.value = false;
  try {
    const result = await saleService.listActiveSelfOrders({ page: page.value, per_page: perPage });
    if (version !== loadVersion) return;
    sales.value = result.sales;
    total.value = result.total_count;
    if (page.value > pageCount.value) {
      page.value = pageCount.value;
    }
  } catch {
    if (version === loadVersion) failed.value = true;
  } finally {
    if (version === loadVersion) loading.value = false;
  }
}

watch(open, (isOpen) => {
  if (isOpen) {
    void load();
    refreshTimer = setInterval(() => { void load(); }, 5000);
  } else if (refreshTimer) {
    clearInterval(refreshTimer);
    refreshTimer = null;
  }
});
watch(page, () => { if (open.value) void load(); });

function onSaleEvent(event: RealtimeEvent): void {
  if (
    event.event === RealtimeEventType.selfOrderCreated ||
    (event.event === RealtimeEventType.saleCreated && event.data?.order_source === 'SELF_ORDER') ||
    event.event === RealtimeEventType.saleCancelled ||
    event.event === RealtimeEventType.saleRefunded
  ) void load();
}

async function openPayment(order: ActiveSelfOrderSale): Promise<void> {
  if (!canProcessPayment.value || order.status !== 'PENDING' || !order.cashier_payment_requested) return;
  paymentBusy.value = true;
  try {
    const detail = await saleService.get(order.id);
    if (detail.sale.status !== 'PENDING') {
      void load();
      return;
    }
    paymentOrder.value = order;
    paymentAmount.value = Math.max(0, detail.sale.grand_total - detail.amount_paid);
    paymentMethod.value = 'CASH';
    paymentOpen.value = true;
  } catch (error) {
    ui.addToast('error', apiMessage(error));
  } finally {
    paymentBusy.value = false;
  }
}

async function confirmPayment(): Promise<void> {
  const order = paymentOrder.value;
  if (!order || paymentBusy.value || !paymentMethod.value || paymentAmount.value <= 0) return;
  paymentBusy.value = true;
  try {
    await paymentService.create({ sale_id: order.id, payment_method: paymentMethod.value, amount: paymentAmount.value });
    ui.addToast('success', t('admin.sales.paymentConfirmed'));
    paymentOpen.value = false;
    await load();
  } catch (error) {
    ui.addToast('error', apiMessage(error));
  } finally {
    paymentBusy.value = false;
  }
}

async function printOrder(order: ActiveSelfOrderSale): Promise<void> {
  if (order.status !== 'PAID' || !props.showKitchenPrint) return;
  const target = window.open('', '_blank', 'width=400,height=600');
  if (!target) {
    ui.addToast('error', t('selfOrder.inboxPrintFailed'));
    return;
  }
  printingID.value = order.id;
  try {
    const detail = await saleService.get(order.id);
    if (detail.sale.status !== 'PAID') {
      target.close();
      void load();
      return;
    }
    printKitchenTicket(target, {
      title: t('posReceipt.kitchenTitle'),
      invoiceLabel: t('posReceipt.invoice'),
      tableLabel: t('selfOrder.inboxTable'),
      notesLabel: t('posReceipt.kitchenNotes'),
      invoiceNumber: detail.sale.invoice_number || order.invoice_number,
      tableNo: detail.sale.table_no || order.table_no,
      createdAt: detail.sale.created_at ? formatReceiptDateTime(detail.sale.created_at) : undefined,
      notes: detail.sale.notes,
      items: detail.items.map((item) => ({
        name: item.product_name || t('posReceipt.item'),
        quantity: item.quantity,
        variant: [item.variant, item.sku_code].filter(Boolean).join(' · ') || undefined,
      })),
    });
  } catch (error) {
    target.close();
    ui.addToast('error', apiMessage(error) || t('selfOrder.inboxPrintFailed'));
  } finally {
    printingID.value = '';
  }
}

const unsubs: Array<() => void> = [];
onMounted(() => {
  void load();
  unsubs.push(
    realtime.on(RealtimeEventType.selfOrderCreated, onSaleEvent),
    realtime.on(RealtimeEventType.saleCreated, onSaleEvent),
    realtime.on(RealtimeEventType.saleCancelled, onSaleEvent),
    realtime.on(RealtimeEventType.saleRefunded, onSaleEvent),
  );
});
onUnmounted(() => {
  if (refreshTimer) clearInterval(refreshTimer);
  unsubs.forEach((unsubscribe) => unsubscribe());
});
</script>

<template>
  <Button
      variant="outline"
      class="h-9 shrink-0 gap-1.5 px-2.5 sm:px-3"
      :aria-label="t('selfOrder.inboxButton')"
      :title="t('selfOrder.inboxButton')"
      @click="open = true"
    >
      <ClipboardList class="h-4 w-4" aria-hidden="true" />
      <span class="sm:hidden">{{ t('selfOrder.inboxShortButton') }}</span>
      <span class="hidden sm:inline">{{ t('selfOrder.inboxButton') }}</span>
      <Badge variant="secondary" class="tabular-nums">{{ total > 99 ? '99+' : total }}</Badge>
    </Button>

    <Sheet v-model:open="open">
      <SheetContent side="right" class="w-full max-w-none sm:w-[min(640px,85vw)]">
        <SheetHeader class="pr-12">
          <SheetTitle>{{ t('selfOrder.inboxTitle') }}</SheetTitle>
          <SheetDescription>{{ t('selfOrder.inboxDescription') }}</SheetDescription>
        </SheetHeader>

        <div class="min-h-0 flex-1 overflow-auto px-4 pb-2">
          <div v-if="failed" class="flex flex-col items-center gap-3 py-12 text-center">
            <p class="text-sm text-destructive">{{ t('selfOrder.inboxError') }}</p>
            <Button variant="outline" size="sm" @click="load">{{ t('selfOrder.inboxRetry') }}</Button>
          </div>
          <div v-else-if="loading && !sales.length" class="py-12 text-center text-sm text-muted-foreground">
            {{ t('common.loading') }}
          </div>
          <div v-else-if="!sales.length" class="py-12 text-center text-sm text-muted-foreground">
            {{ t('selfOrder.inboxEmpty') }}
          </div>
          <Table v-else>
            <TableHeader>
              <TableRow>
                <TableHead>{{ t('selfOrder.inboxTable') }}</TableHead>
                <TableHead>{{ t('selfOrder.inboxCustomer') }}</TableHead>
                <TableHead class="text-right">{{ t('selfOrder.inboxQuantity') }}</TableHead>
                <TableHead>{{ t('selfOrder.inboxStatus') }}</TableHead>
                <TableHead class="text-right">{{ t('selfOrder.inboxActions') }}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-for="order in sales" :key="order.id">
                <TableCell class="font-medium">{{ order.table_no || '—' }}</TableCell>
                <TableCell>{{ order.customer_name || '—' }}</TableCell>
                <TableCell class="text-right tabular-nums">{{ order.total_quantity }}</TableCell>
                <TableCell>
                  <Badge :variant="order.status === 'PAID' ? 'default' : 'secondary'">
                    {{ t(order.status === 'PAID' ? 'selfOrder.statusPaid' : order.cashier_payment_requested ? 'selfOrder.payAtCashier' : 'selfOrder.statusPending') }}
                  </Badge>
                </TableCell>
                <TableCell class="text-right">
                  <div class="flex justify-end gap-2">
                    <Button
                      v-if="canProcessPayment && order.status === 'PENDING' && order.cashier_payment_requested"
                      size="sm"
                      :disabled="paymentBusy"
                      @click="openPayment(order)"
                    >{{ t('admin.sales.confirmPayment') }}</Button>
                    <Button
                      variant="outline"
                      size="icon"
                      class="h-8 w-8"
                      :disabled="order.status !== 'PAID' || !showKitchenPrint || printingID === order.id"
                      :title="t('selfOrder.inboxPrint')"
                      :aria-label="t('selfOrder.inboxPrint')"
                      @click="printOrder(order)"
                    >
                      <RefreshCw v-if="printingID === order.id" class="h-4 w-4 animate-spin" aria-hidden="true" />
                      <Printer v-else class="h-4 w-4" aria-hidden="true" />
                    </Button>
                  </div>
                </TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </div>

        <div v-if="pageCount > 1" class="flex items-center justify-between border-t px-4 pt-3">
          <Button variant="outline" size="sm" :disabled="page <= 1 || loading" @click="page--">
            <ChevronLeft class="mr-1 h-4 w-4" aria-hidden="true" />{{ t('selfOrder.inboxPrevious') }}
          </Button>
          <span class="text-xs text-muted-foreground">{{ t('selfOrder.inboxPage', { page, pages: pageCount }) }}</span>
          <Button variant="outline" size="sm" :disabled="page >= pageCount || loading" @click="page++">
            {{ t('selfOrder.inboxNext') }}<ChevronRight class="ml-1 h-4 w-4" aria-hidden="true" />
          </Button>
        </div>
      </SheetContent>
    </Sheet>

    <Dialog v-model:open="paymentOpen">
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{{ t('admin.sales.confirmPayment') }}</DialogTitle>
          <DialogDescription>{{ paymentOrder?.invoice_number }} · {{ formatCurrency(paymentAmount) }}</DialogDescription>
        </DialogHeader>
        <Select v-model="paymentMethod">
          <SelectTrigger :aria-label="t('admin.sales.paymentMethod')">
            <SelectValue :placeholder="t('admin.sales.paymentMethod')" />
          </SelectTrigger>
          <SelectContent>
            <SelectItem v-for="method in paymentMethods" :key="method" :value="method">{{ method }}</SelectItem>
          </SelectContent>
        </Select>
        <DialogFooter>
          <Button variant="outline" :disabled="paymentBusy" @click="paymentOpen = false">{{ t('admin.shared.cancel') }}</Button>
          <Button :disabled="paymentBusy || !paymentMethod || paymentAmount <= 0" @click="confirmPayment">
            {{ t('admin.sales.confirmPayment') }}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
</template>
