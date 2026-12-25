<script setup lang="ts">
import { computed, reactive, ref, watch, onMounted, onUnmounted } from 'vue';
import axios from 'axios';
import { inventoryService, type LowStockProduct, type StocktakeItem } from '@/services/inventory';
import { productService } from '@/services/product';
import { useUiStore } from '@/stores/ui';
import { useLocaleStore } from '@/stores/locale';
import { usePageGuard } from '@/composables/usePageGuard';
import { can } from '@/lib/rbac';
import { apiMessage } from '@/lib/apiError';
import { debounce } from '@/lib/utils';
import { realtime, RealtimeEventType } from '@/lib/realtime';
import type { InventoryTransaction, Product } from '@/types';
import DashboardShell from '@/components/layout/DashboardShell.vue';
import Button from '@/components/ui/button/Button.vue';
import Input from '@/components/ui/input/Input.vue';
import Label from '@/components/ui/label/Label.vue';
import Badge from '@/components/ui/badge/Badge.vue';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter } from '@/components/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import PaginationBar from '@/components/ui/PaginationBar.vue';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';

const { isReady, allowed, authStore } = usePageGuard('inventory.read');
const ui = useUiStore();
const t = useLocaleStore().t;

const canAdjust = ref(false);

const transactions = ref<InventoryTransaction[]>([]);
const loading = ref(false);
const page = ref(1);
const perPage = 20;
const total = ref(0);
const typeFilter = ref('');

const lowStock = ref<LowStockProduct[]>([]);
const lowStockLoading = ref(false);

const adjustOpen = ref(false);
const saving = ref(false);
const products = ref<Product[]>([]);
const productsLoading = ref(false);
const stocktakeOpen = ref(false);
const stocktakes = ref<StocktakeItem[]>([]);
const stocktakesLoading = ref(false);
const stocktakeSaving = ref(false);
const stocktakeForm = reactive({ product_sku_id: '', counted_stock: 0, note: '' });

const adjustForm = reactive({
  product_id: '',
  product_sku_id: '',
  direction: 'INCREASE' as 'INCREASE' | 'DECREASE',
  quantity: 1,
  reason: 'ADJUSTMENT',
  description: '',
});

const skuOptions = computed(() => products.value.flatMap((product) =>
  (product.skus ?? [])
    .filter((sku) => sku.is_active && sku.stock_tracking_mode === 'DIRECT')
    .map((sku) => ({ product, sku })),
));
const adjustSelection = computed({
  get: () => adjustForm.product_sku_id ? `sku:${adjustForm.product_sku_id}` : adjustForm.product_id ? `product:${adjustForm.product_id}` : '',
  set: (value: string) => {
    if (value.startsWith('sku:')) {
      const sku = skuOptions.value.find((option) => option.sku.id === value.slice(4));
      adjustForm.product_sku_id = value.slice(4);
      adjustForm.product_id = sku?.product.id ?? '';
    } else {
      adjustForm.product_sku_id = '';
      adjustForm.product_id = value.startsWith('product:') ? value.slice(8) : '';
    }
  },
});
const selectedUnit = computed(() => skuOptions.value.find((option) => option.sku.id === adjustForm.product_sku_id)?.sku.unit ?? '');
const stocktakeSelection = computed({
  get: () => stocktakeForm.product_sku_id ? `sku:${stocktakeForm.product_sku_id}` : '',
  set: (value: string) => { stocktakeForm.product_sku_id = value.startsWith('sku:') ? value.slice(4) : ''; },
});
const selectedStocktakeSKU = computed(() => skuOptions.value.find((option) => option.sku.id === stocktakeForm.product_sku_id));
const stocktakeValid = computed(() => Boolean(selectedStocktakeSKU.value)
  && Number.isInteger(stocktakeForm.counted_stock) && stocktakeForm.counted_stock >= 0);

const typeLabels: Record<string, string> = {
  PURCHASE: 'admin.inventory.typePurchase',
  SALE: 'admin.inventory.typeSale',
  RETURN: 'admin.inventory.typeReturn',
  ADJUSTMENT: 'admin.inventory.typeAdjustment',
  DAMAGE: 'admin.inventory.typeDamage',
  TRANSFER: 'admin.inventory.typeTransfer',
};
function typeLabel(key: string): string {
  return typeLabels[key] ? t(typeLabels[key]) : key;
}

const REASON_OPTIONS = [
  'ADJUSTMENT',
  'DAMAGE',
  'RETURN',
  'TRANSFER',
];

function typeBadgeClass(t: string): string {
  switch (t) {
    case 'PURCHASE':
      return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-900/40 dark:text-emerald-300';
    case 'SALE':
      return 'bg-blue-100 text-blue-700 dark:bg-blue-900/40 dark:text-blue-300';
    case 'RETURN':
      return 'bg-amber-100 text-amber-700 dark:bg-amber-900/40 dark:text-amber-300';
    case 'ADJUSTMENT':
      return 'bg-violet-100 text-violet-700 dark:bg-violet-900/40 dark:text-violet-300';
    case 'DAMAGE':
      return 'bg-rose-100 text-rose-700 dark:bg-rose-900/40 dark:text-rose-300';
    case 'TRANSFER':
      return 'bg-slate-100 text-slate-700 dark:bg-slate-800 dark:text-slate-300';
    default:
      return 'bg-muted text-muted-foreground';
  }
}

function formatDate(v: string | undefined): string {
  if (!v) return '—';
  const d = new Date(v);
  return isNaN(d.getTime()) ? v : d.toLocaleString('en-GB', { day: '2-digit', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit' });
}

function signedQty(t: InventoryTransaction): string {
  const neg = ['SALE', 'DAMAGE', 'TRANSFER'].includes(t.type);
  const sign = neg ? '−' : '+';
  return `${sign}${t.quantity}`;
}

let transactionsController: AbortController | null = null;
let lowStockController: AbortController | null = null;

async function load() {
  transactionsController?.abort();
  const controller = new AbortController();
  transactionsController = controller;
  loading.value = true;
  try {
    const type = typeFilter.value !== 'all' && typeFilter.value ? typeFilter.value : undefined;
    const res = await inventoryService.listTransactions({
      type,
      page: page.value,
      per_page: perPage,
    }, controller.signal);
    if (!controller.signal.aborted) {
      transactions.value = res.transactions ?? [];
      total.value = res.total_count ?? 0;
    }
  } catch (err) {
    if (!controller.signal.aborted && !axios.isCancel(err)) {
      ui.addToast('error', apiMessage(err));
    }
  } finally {
    if (transactionsController === controller) {
      transactionsController = null;
      loading.value = false;
    }
  }
}

function applyFilter() {
  page.value = 1;
  load();
}

async function loadStocktakes() {
  stocktakesLoading.value = true;
  try {
    const result = await inventoryService.listStocktakes({ page: 1, per_page: 10 });
    stocktakes.value = result.items;
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    stocktakesLoading.value = false;
  }
}

async function loadLowStock() {
  lowStockController?.abort();
  const controller = new AbortController();
  lowStockController = controller;
  lowStockLoading.value = true;
  try {
    const res = await inventoryService.getLowStockAlert(
      { page: 1, per_page: 10 },
      controller.signal,
    );
    if (!controller.signal.aborted) {
      lowStock.value = res.products ?? [];
    }
  } catch {
    if (!controller.signal.aborted) {
      lowStock.value = [];
    }
  } finally {
    if (lowStockController === controller) {
      lowStockController = null;
      lowStockLoading.value = false;
    }
  }
}

async function openAdjust() {
  adjustForm.product_id = '';
  adjustForm.product_sku_id = '';
  adjustForm.direction = 'INCREASE';
  adjustForm.quantity = 1;
  adjustForm.reason = 'ADJUSTMENT';
  adjustForm.description = '';
  adjustOpen.value = true;
  await loadProducts();
}

async function loadProducts() {
  if (products.value.length === 0) {
    productsLoading.value = true;
    try {
      const res = await productService.list({ is_active: 'true', get_sku: true, page: 1, per_page: 100 });
      products.value = res.products ?? [];
    } catch {
      products.value = [];
    } finally {
      productsLoading.value = false;
    }
  }
}

async function openStocktake() {
  stocktakeForm.product_sku_id = '';
  stocktakeForm.counted_stock = 0;
  stocktakeForm.note = '';
  stocktakeOpen.value = true;
  await loadProducts();
}

async function saveStocktake() {
  const selected = selectedStocktakeSKU.value;
  const storeId = authStore.user?.store_id ?? '';
  if (!selected || !storeId || !stocktakeValid.value) {
    ui.addToast('error', t('admin.inventory.stocktakeInvalid'));
    return;
  }
  stocktakeSaving.value = true;
  try {
    await inventoryService.recordStocktake({
      store_id: storeId,
      product_id: selected.product.id,
      product_sku_id: selected.sku.id,
      counted_stock: stocktakeForm.counted_stock,
      note: stocktakeForm.note || undefined,
    });
    ui.addToast('success', t('admin.inventory.stocktakeSaved'));
    stocktakeOpen.value = false;
    await Promise.all([loadStocktakes(), load(), loadLowStock()]);
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    stocktakeSaving.value = false;
  }
}

async function saveAdjust() {
  if (!adjustForm.product_id) {
    ui.addToast('error', t('admin.inventory.toastSelectProduct'));
    return;
  }
  const storeId = authStore.user?.store_id ?? '';
  if (!storeId) {
    ui.addToast('error', t('admin.inventory.toastNoStore'));
    return;
  }
  if (adjustForm.quantity <= 0) {
    ui.addToast('error', t('admin.inventory.toastQty'));
    return;
  }
  saving.value = true;
  try {
    await inventoryService.adjustStock({
      product_id: adjustForm.product_id,
      product_sku_id: adjustForm.product_sku_id || undefined,
      store_id: storeId,
      direction: adjustForm.direction,
      quantity: adjustForm.quantity,
      reason: adjustForm.reason,
      description: adjustForm.description || undefined,
    });
    ui.addToast('success', t('admin.inventory.toastAdjusted'));
    adjustOpen.value = false;
    applyFilter();
    loadLowStock();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    saving.value = false;
  }
}

watch(isReady, (r) => {
  if (r) {
    canAdjust.value = can(authStore.currentUser, 'inventory.adjust');
    loadLowStock();
    load();
    loadStocktakes();
  }
}, { immediate: true });

// ---- Realtime: keep low-stock panel & transaction ledger in sync ---------
// A sale, adjustment or SKU stock change (from any device in the store)
// refreshes the alert list and the transaction history live.
const realtimeUnsubs: Array<() => void> = [];
const refreshFromRealtime = debounce(() => {
  if (!isReady.value || !allowed.value) return;
  loadLowStock();
  load();
}, 400);

onMounted(() => {
  realtime.connect();
  realtimeUnsubs.push(
    realtime.on(RealtimeEventType.inventoryAdjusted, refreshFromRealtime),
    realtime.on(RealtimeEventType.saleCreated, refreshFromRealtime),
    realtime.on(RealtimeEventType.saleCancelled, refreshFromRealtime),
    realtime.on(RealtimeEventType.saleRefunded, refreshFromRealtime),
    realtime.on(RealtimeEventType.productUpdated, refreshFromRealtime),
    realtime.on(RealtimeEventType.productSKUUpdated, refreshFromRealtime),
  );
});

onUnmounted(() => {
  transactionsController?.abort();
  lowStockController?.abort();
  for (const unsub of realtimeUnsubs) unsub();
  realtimeUnsubs.length = 0;
});
</script>

<template>
  <DashboardShell>
  <div v-if="!allowed" class="flex flex-col items-center justify-center py-24 text-center bg-card rounded-xl border">
    <h3 class="text-xl font-semibold">{{ t('admin.shared.accessRestricted') }}</h3>
    <p class="text-muted-foreground mt-2 max-w-sm">{{ t('admin.shared.noPermission', { action: t('admin.inventory.noPermissionAction') }) }}</p>
  </div>

  <div v-else class="flex flex-col gap-4">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between sm:gap-4">
      <div>
        <h2 class="text-2xl font-bold">{{ t('admin.inventory.title') }}</h2>
        <p class="text-muted-foreground mt-1">{{ t('admin.inventory.description') }}</p>
      </div>
      <div v-if="canAdjust" class="flex gap-2">
        <Button variant="outline" @click="openStocktake">{{ t('admin.inventory.stocktake') }}</Button>
        <Button @click="openAdjust">{{ t('admin.inventory.adjustStock') }}</Button>
      </div>
    </div>

    <Card>
      <CardHeader>
        <CardTitle class="text-base flex items-center gap-2">
          {{ t('admin.inventory.lowStock') }}
          <span v-if="lowStock.length" class="rounded-full bg-rose-100 text-rose-700 dark:bg-rose-900/40 dark:text-rose-300 text-xs px-2 py-0.5">
            {{ lowStock.length }}
          </span>
        </CardTitle>
      </CardHeader>
      <CardContent>
        <div v-if="lowStockLoading" class="text-center py-6 text-muted-foreground">{{ t('admin.inventory.loadingAlerts') }}</div>
        <div v-else-if="lowStock.length === 0" class="text-center py-6 text-muted-foreground">
          {{ t('admin.inventory.allStocked') }}
        </div>
        <div v-else class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          <div v-for="p in lowStock" :key="p.product_id" class="rounded-lg border p-3 space-y-1">
            <div class="font-medium text-sm truncate">{{ p.product_name }}</div>
            <div class="text-xs text-muted-foreground truncate">{{ p.category_name || '—' }}</div>
            <div class="flex items-center justify-between text-sm">
              <span class="text-muted-foreground">{{ t('admin.inventory.stock') }}</span>
              <span class="font-semibold tabular-nums text-rose-600 dark:text-rose-400">{{ p.total_stock }}</span>
            </div>
            <div class="flex items-center justify-between text-sm">
              <span class="text-muted-foreground">{{ t('admin.inventory.min') }}</span>
              <span class="tabular-nums">{{ p.minimum_stock }}</span>
            </div>
            <div class="text-xs text-rose-600 dark:text-rose-400 font-medium">
              {{ t('admin.inventory.shortBy', { count: p.deficit }) }}
            </div>
          </div>
        </div>
      </CardContent>
    </Card>

    <Card>
      <CardHeader><CardTitle class="text-base">{{ t('admin.inventory.stocktakeHistory') }}</CardTitle></CardHeader>
      <CardContent class="p-0">
        <Table>
          <TableHeader><TableRow>
            <TableHead>{{ t('admin.inventory.date') }}</TableHead><TableHead>{{ t('admin.inventory.product') }}</TableHead>
            <TableHead class="text-right">{{ t('admin.inventory.before') }}</TableHead><TableHead class="text-right">{{ t('admin.inventory.counted') }}</TableHead>
            <TableHead class="text-right">{{ t('admin.inventory.variance') }}</TableHead><TableHead>{{ t('admin.inventory.by') }}</TableHead><TableHead>{{ t('admin.inventory.description') }}</TableHead>
          </TableRow></TableHeader>
          <TableBody>
            <TableRow v-if="stocktakesLoading"><TableCell :colspan="7" class="py-6 text-center text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell></TableRow>
            <TableRow v-else-if="stocktakes.length === 0"><TableCell :colspan="7" class="py-6 text-center text-muted-foreground">{{ t('admin.inventory.noStocktakes') }}</TableCell></TableRow>
            <TableRow v-for="item in stocktakes" :key="item.id">
              <TableCell class="whitespace-nowrap">{{ formatDate(item.counted_at) }}</TableCell>
              <TableCell class="font-medium">{{ item.product_name }} · {{ item.sku_code }}</TableCell>
              <TableCell class="text-right tabular-nums">{{ item.expected_stock }} {{ item.unit }}</TableCell>
              <TableCell class="text-right tabular-nums">{{ item.counted_stock }} {{ item.unit }}</TableCell>
              <TableCell class="text-right tabular-nums" :class="item.variance < 0 ? 'text-rose-600' : item.variance > 0 ? 'text-emerald-600' : ''">{{ item.variance > 0 ? '+' : '' }}{{ item.variance }} {{ item.unit }}</TableCell>
              <TableCell>{{ item.counted_by.slice(0, 8) }}</TableCell>
              <TableCell class="max-w-56 truncate">{{ item.note || '—' }}</TableCell>
            </TableRow>
          </TableBody>
        </Table>
      </CardContent>
    </Card>

    <Card>
      <CardContent class="p-0">
        <div class="flex flex-wrap items-end gap-3 p-4 border-b">
          <div class="space-y-1">
            <Label>{{ t('admin.inventory.transactionType') }}</Label>
            <Select v-model="typeFilter" @update:model-value="applyFilter">
              <SelectTrigger class="w-48"><SelectValue :placeholder="t('admin.inventory.allTypes')" /></SelectTrigger>
              <SelectContent>
                <SelectItem value="all">{{ t('admin.inventory.allTypes') }}</SelectItem>
                <SelectItem v-for="(labelKey, key) in typeLabels" :key="key" :value="key">{{ t(labelKey) }}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <Button @click="applyFilter">{{ t('admin.shared.filter') }}</Button>
        </div>

        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{{ t('admin.inventory.type') }}</TableHead>
              <TableHead>{{ t('admin.inventory.product') }}</TableHead>
              <TableHead class="text-right">{{ t('admin.inventory.qty') }}</TableHead>
              <TableHead class="text-right">{{ t('admin.inventory.before') }}</TableHead>
              <TableHead class="text-right">{{ t('admin.inventory.after') }}</TableHead>
              <TableHead>{{ t('admin.inventory.reference') }}</TableHead>
              <TableHead>{{ t('admin.shared.description') }}</TableHead>
              <TableHead>{{ t('admin.inventory.by') }}</TableHead>
              <TableHead>{{ t('admin.inventory.date') }}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-if="loading">
              <TableCell :colspan="9" class="text-center py-8 text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell>
            </TableRow>
            <template v-else>
              <TableRow v-if="transactions.length === 0">
                <TableCell :colspan="9" class="text-center py-8 text-muted-foreground">{{ t('admin.inventory.noData') }}</TableCell>
              </TableRow>
              <TableRow v-for="t in transactions" :key="t.id">
                <TableCell>
                  <Badge :class="typeBadgeClass(t.type)">{{ typeLabel(t.type) }}</Badge>
                </TableCell>
                <TableCell class="font-medium">{{ t.product_name || t.product_id.slice(0, 8) }}</TableCell>
                <TableCell class="text-right font-semibold tabular-nums">
                  <span :class="t.type === 'SALE' || t.type === 'DAMAGE' ? 'text-rose-600 dark:text-rose-400' : 'text-emerald-600 dark:text-emerald-400'">
                    {{ signedQty(t) }}
                  </span>
                </TableCell>
                <TableCell class="text-right tabular-nums text-muted-foreground">{{ t.before_stock }}</TableCell>
                <TableCell class="text-right tabular-nums font-medium">{{ t.after_stock }}</TableCell>
                <TableCell class="text-muted-foreground">{{ t.reference_type || 'MANUAL' }}</TableCell>
                <TableCell class="text-muted-foreground max-w-56 truncate">{{ t.description || '—' }}</TableCell>
                <TableCell class="text-muted-foreground">{{ t.creator_name || '—' }}</TableCell>
                <TableCell class="text-muted-foreground whitespace-nowrap">{{ formatDate(t.created_at) }}</TableCell>
              </TableRow>
            </template>
          </TableBody>
        </Table>
        <div class="flex justify-center py-4">
          <PaginationBar :page="page" :per-page="perPage" :total="total" @update:page="page = $event; load()" />
        </div>
      </CardContent>
    </Card>

    <Dialog v-model:open="adjustOpen">
      <DialogContent class="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{{ t('admin.inventory.adjustTitle') }}</DialogTitle>
          <DialogDescription>{{ t('admin.inventory.adjustDescription') }}</DialogDescription>
        </DialogHeader>

        <div class="grid gap-4">
          <div class="space-y-2">
            <Label>{{ t('admin.inventory.adjustStockItem') }}</Label>
            <Select v-model="adjustSelection">
              <SelectTrigger class="w-full"><SelectValue :placeholder="t('admin.inventory.selectProduct')" /></SelectTrigger>
              <SelectContent>
                <SelectItem v-if="productsLoading" value="__loading" disabled>{{ t('admin.inventory.loadingProducts') }}</SelectItem>
                <SelectItem v-for="p in products.filter((item) => !item.skus?.length)" :key="`product:${p.id}`" :value="`product:${p.id}`">
                  {{ p.name }} (stock: {{ p.stock }})
                </SelectItem>
                <SelectItem v-for="option in skuOptions" :key="`sku:${option.sku.id}`" :value="`sku:${option.sku.id}`">
                  {{ option.product.name }} · {{ option.sku.sku }}<span v-if="option.sku.variant"> / {{ option.sku.variant }}</span> ({{ option.sku.stock }} {{ option.sku.unit }})
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="space-y-2">
            <Label>{{ t('admin.inventory.direction') }}</Label>
            <Select v-model="adjustForm.direction">
              <SelectTrigger class="w-full"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="INCREASE">{{ t('admin.inventory.increase') }}</SelectItem>
                <SelectItem value="DECREASE">{{ t('admin.inventory.decrease') }}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="space-y-2">
            <Label>{{ t('admin.inventory.quantity') }}<span v-if="selectedUnit"> ({{ selectedUnit }})</span></Label>
            <Input v-model.number="adjustForm.quantity" type="number" min="0" :step="1" />
          </div>
          <div class="space-y-2">
            <Label>{{ t('admin.inventory.reason') }}</Label>
            <Select v-model="adjustForm.reason">
              <SelectTrigger class="w-full"><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem v-for="r in REASON_OPTIONS" :key="r" :value="r">{{ r.charAt(0) + r.slice(1).toLowerCase() }}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="space-y-2">
            <Label>{{ t('admin.shared.description') }}</Label>
            <Input v-model="adjustForm.description" :placeholder="t('admin.inventory.descriptionPlaceholder')" autocomplete="off" />
          </div>
        </div>

        <DialogFooter>
          <Button variant="outline" @click="adjustOpen = false">{{ t('admin.shared.cancel') }}</Button>
          <Button :disabled="saving" @click="saveAdjust">{{ saving ? t('admin.shared.saving') : t('admin.inventory.adjustTitle') }}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <Dialog v-model:open="stocktakeOpen">
      <DialogContent class="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{{ t('admin.inventory.stocktake') }}</DialogTitle>
          <DialogDescription>{{ t('admin.inventory.stocktakeDescription') }}</DialogDescription>
        </DialogHeader>
        <div class="grid gap-4">
          <div class="space-y-2">
            <Label>{{ t('admin.inventory.adjustStockItem') }}</Label>
            <Select v-model="stocktakeSelection">
              <SelectTrigger class="w-full"><SelectValue :placeholder="t('admin.inventory.selectProduct')" /></SelectTrigger>
              <SelectContent>
                <SelectItem v-for="option in skuOptions" :key="option.sku.id" :value="`sku:${option.sku.id}`">
                  {{ option.product.name }} · {{ option.sku.sku }} ({{ option.sku.stock }} {{ option.sku.unit }})
                </SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div v-if="selectedStocktakeSKU" class="text-sm text-muted-foreground">{{ t('admin.inventory.systemStock') }}: {{ selectedStocktakeSKU.sku.stock }} {{ selectedStocktakeSKU.sku.unit }}</div>
          <div class="space-y-2">
            <Label>{{ t('admin.inventory.counted') }}<span v-if="selectedStocktakeSKU"> ({{ selectedStocktakeSKU.sku.unit }})</span></Label>
            <Input v-model.number="stocktakeForm.counted_stock" type="number" min="0" step="1" required />
          </div>
          <div class="space-y-2"><Label>{{ t('admin.shared.description') }}</Label><Input v-model="stocktakeForm.note" :placeholder="t('admin.inventory.descriptionPlaceholder')" /></div>
        </div>
        <DialogFooter>
          <Button variant="outline" @click="stocktakeOpen = false">{{ t('admin.shared.cancel') }}</Button>
          <Button :disabled="stocktakeSaving || !stocktakeValid" @click="saveStocktake">{{ stocktakeSaving ? t('admin.shared.saving') : t('admin.inventory.stocktake') }}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </div>
  </DashboardShell>
</template>
