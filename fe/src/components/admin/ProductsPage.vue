<script setup lang="ts">
import { reactive, ref, computed, watch, onMounted, onUnmounted } from 'vue';
import { productService } from '@/services/product';
import { categoryService } from '@/services/category';
import { useUiStore } from '@/stores/ui';
import { useLocaleStore } from '@/stores/locale';
import { usePageGuard } from '@/composables/usePageGuard';
import { apiMessage } from '@/lib/apiError';
import { can } from '@/lib/rbac';
import { debounce } from '@/lib/utils';
import { realtime, RealtimeEventType } from '@/lib/realtime';
import type { Product, ProductSKU, Category } from '@/types';
import DashboardShell from '@/components/layout/DashboardShell.vue';
import Button from '@/components/ui/button/Button.vue';
import Input from '@/components/ui/input/Input.vue';
import Label from '@/components/ui/label/Label.vue';
import Textarea from '@/components/ui/textarea/Textarea.vue';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter } from '@/components/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger } from '@/components/ui/alert-dialog';
import PaginationBar from '@/components/ui/PaginationBar.vue';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Card, CardContent } from '@/components/ui/card';
import ProductImportDialog from '@/components/admin/ProductImportDialog.vue';

const { isReady, allowed, authStore } = usePageGuard('products.read');
const ui = useUiStore();
const t = useLocaleStore().t;

const products = ref<Product[]>([]);
const activeTab = ref<'products' | 'ingredients'>('products');
const loading = ref(false);
const page = ref(1);
const perPage = 20;
const total = ref(0);
const search = ref('');
const categoryFilter = ref('');
const activeFilter = ref('');

const categories = ref<Category[]>([]);

const formOpen = ref(false);
const editing = ref<Product | null>(null);
const saving = ref(false);

const baseForm = reactive({
  name: '',
  kds_station: 'KITCHEN' as 'BAR' | 'KITCHEN',
  description: '',
  category_id: '',
  minimum_stock: 0,
});

type SKUFormRow = ProductSKU & {
  _deleted?: boolean;
  _isNew?: boolean;
  recipe_ingredients: Array<{ ingredient_sku_id: string; quantity: number }>;
};
const skuRows = ref<SKUFormRow[]>([]);

const initialSKUsLoading = ref(false);
const ingredientOptions = ref<Array<ProductSKU & { product_name: string }>>([]);

async function loadIngredientOptions() {
  try {
    const first = await productService.list({ is_active: 'true', ingredients_only: 'true', get_sku: true, page: 1, per_page: 100 });
    const all = [...first.products];
    for (let pageIndex = 2; pageIndex <= Math.ceil(first.total_count / 100); pageIndex += 1) {
      const next = await productService.list({ is_active: 'true', ingredients_only: 'true', get_sku: true, page: pageIndex, per_page: 100 });
      all.push(...next.products);
    }
    ingredientOptions.value = all.flatMap((product) =>
      (product.skus ?? [])
        .filter((sku) => sku.is_ingredient && sku.stock_tracking_mode === 'DIRECT' && ['g', 'ml', 'pcs'].includes(sku.unit))
        .map((sku) => ({ ...sku, product_name: product.name })),
    );
  } catch (err) {
    ui.addToast('error', apiMessage(err));
    ingredientOptions.value = [];
  }
}

function addRecipeRow(sku: SKUFormRow) {
  sku.recipe_ingredients.push({ ingredient_sku_id: '', quantity: 1 });
}

function setRecipeMode(sku: SKUFormRow, event: Event) {
  const checked = (event.target as HTMLInputElement).checked;
  sku.stock_tracking_mode = checked ? 'RECIPE' : 'DIRECT';
  if (checked) {
    sku.is_ingredient = false;
    if (sku.recipe_ingredients.length === 0) addRecipeRow(sku);
  }
}

async function loadCategories() {
  try {
    const res = await categoryService.list({ is_active: 'true', page: 1, per_page: 100 });
    categories.value = res.categories;
  } catch {
    categories.value = [];
  }
}

async function load() {
  loading.value = true;
  try {
    const active = ['true', 'false'].includes(activeFilter.value) ? activeFilter.value : undefined;
    const category = categoryFilter.value !== 'all' && categoryFilter.value ? categoryFilter.value : undefined;
    const res = search.value
      ? await productService.search({ name: search.value, is_active: active, ingredients_only: activeTab.value === 'ingredients' ? 'true' : undefined, get_sku: true, page: page.value, per_page: perPage })
      : await productService.list({ is_active: active, category_id: category, ingredients_only: activeTab.value === 'ingredients' ? 'true' : undefined, get_sku: true, page: page.value, per_page: perPage });
    let list = res.products ?? [];
    // Search endpoint doesn't accept category_id; apply it client-side so the
    // category filter still works when a name search is active.
    if (search.value && category) {
      list = list.filter((p) => p.category_id === category);
    }
    products.value = list;
    total.value = search.value && category ? list.length : (res.total_count ?? 0);
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    loading.value = false;
  }
}

function applyFilter() {
  page.value = 1;
  load();
}

function searchSubmit() {
  page.value = 1;
  load();
}

function resetForm() {
  baseForm.name = '';
  baseForm.kds_station = 'KITCHEN';
  baseForm.description = '';
  baseForm.category_id = categories.value[0]?.id ?? '';
  baseForm.minimum_stock = 0;
}

function newSkuRow(partial: Partial<ProductSKU> = {}): SKUFormRow {
  return {
    id: '',
    product_id: '',
    sku: '',
    barcode: '',
    variant: '',
    color: '',
    size: '',
    unit: '',
    cost_price: partial.cost_price ?? 0,
    selling_price: partial.selling_price ?? 0,
    stock: 0,
    stock_tracking_mode: 'DIRECT',
    is_ingredient: false,
    minimum_stock: 0,
    weight: 0,
    volume: 0,
    expiry_date: '',
    batch_number: '',
    location: '',
    image_url: '',
    is_active: true,
    created_at: '',
    updated_at: '',
    recipe_ingredients: [],
    _isNew: true,
  };
}

async function openCreate() {
  editing.value = null;
  resetForm();
  skuRows.value = [newSkuRow()];
  formOpen.value = true;
  void loadIngredientOptions();
}

function matchesSku(sku: ProductSKU, q: string): boolean {
  const s = q.toLowerCase();
  return (
    sku.sku.toLowerCase().includes(s) ||
    sku.barcode.toLowerCase().includes(s) ||
    sku.variant.toLowerCase().includes(s) ||
    sku.color.toLowerCase().includes(s) ||
    sku.size.toLowerCase().includes(s)
  );
}

async function openEdit(p: Product) {
  editing.value = p;
  baseForm.name = p.name;
  baseForm.kds_station = p.kds_station || 'KITCHEN';
  baseForm.description = p.description || '';
  baseForm.category_id = p.category_id;
  baseForm.minimum_stock = p.minimum_stock;
  initialSKUsLoading.value = true;
  try {
    const res = await productService.listSKUs(p.id, { page: 1, per_page: 100 });
    skuRows.value = res.product_skus.map((s) => ({ ...s, recipe_ingredients: [] }));
    await Promise.all(skuRows.value.filter((sku) => sku.stock_tracking_mode === 'RECIPE').map(async (sku) => {
      const recipe = await productService.getRecipe(sku.id);
      sku.recipe_ingredients = recipe.ingredients.map((item) => ({
        ingredient_sku_id: item.ingredient_sku_id,
        quantity: item.quantity,
      }));
    }));
  } catch (err) {
    skuRows.value = [];
    ui.addToast('error', apiMessage(err));
    return;
  } finally {
    initialSKUsLoading.value = false;
  }
  formOpen.value = true;
  void loadIngredientOptions();
}

function addSkuRow() {
  const first = skuRows.value[0];
  skuRows.value.push(
    newSkuRow({
      cost_price: first?.cost_price ?? 0,
      selling_price: first?.selling_price ?? 0,
    })
  );
}

function removeSkuRow(index: number) {
  const row = skuRows.value[index];
  if (row.id && !row._isNew) {
    row._deleted = true;
  } else {
    skuRows.value.splice(index, 1);
  }
}

function undoDelete(row: ProductSKU & { _deleted?: boolean }) {
  row._deleted = false;
}

async function save() {
  saving.value = true;
  try {
    const skuUpdates = skuRows.value
      .filter((r) => !r._deleted)
      .map((r) => ({
        id: r._isNew ? undefined : r.id,
        sku: r.sku,
        barcode: r.barcode || undefined,
        variant: r.variant || undefined,
        color: r.color || undefined,
        size: r.size || undefined,
        unit: r.unit || undefined,
        cost_price: r.cost_price,
        selling_price: r.selling_price,
        stock: r.stock,
        minimum_stock: r.minimum_stock,
        weight: r.weight || undefined,
        volume: r.volume || undefined,
        expiry_date: r.expiry_date || undefined,
        batch_number: r.batch_number || undefined,
        location: r.location || undefined,
        image_url: r.image_url || undefined,
        is_active: r.is_active,
        stock_tracking_mode: r.stock_tracking_mode,
        is_ingredient: r.stock_tracking_mode === 'DIRECT' && r.is_ingredient,
        recipe_ingredients: r.stock_tracking_mode === 'RECIPE' ? r.recipe_ingredients : [],
      }));
    if (skuUpdates.length === 0) {
      ui.addToast('error', t('admin.products.skuRequired'));
      return;
    }
    if (skuUpdates.some((sku) => sku.stock_tracking_mode === 'RECIPE' && (!sku.recipe_ingredients?.length || sku.recipe_ingredients.some((item) => !item.ingredient_sku_id || !Number.isInteger(item.quantity) || item.quantity <= 0)))) {
      ui.addToast('error', t('admin.products.recipeInvalid'));
      return;
    }
    const skuIdsToDelete = skuRows.value.filter((r) => r._deleted).map((r) => r.id);
    const firstSku = skuRows.value.find((r) => !r._deleted) ?? skuRows.value[0];

    if (editing.value) {
      await productService.update(editing.value.id, {
        name: baseForm.name,
        kds_station: baseForm.kds_station,
        description: baseForm.description || undefined,
        category_id: baseForm.category_id,
        cost_price: firstSku?.cost_price ?? 0,
        selling_price: firstSku?.selling_price ?? 0,
        minimum_stock: baseForm.minimum_stock,
        is_active: editing.value.is_active,
        sku_updates: skuUpdates,
        sku_ids_to_delete: skuIdsToDelete,
      });
      ui.addToast('success', t('admin.products.toastUpdated'));
    } else {
      const first = skuRows.value.find((r) => !r._deleted) ?? skuRows.value[0];
      await productService.create({
        name: baseForm.name,
        kds_station: baseForm.kds_station,
        description: baseForm.description || undefined,
        category_id: baseForm.category_id,
        cost_price: first?.cost_price ?? 0,
        selling_price: first?.selling_price ?? 0,
        stock: first?.stock ?? 0,
        minimum_stock: baseForm.minimum_stock,
        sku_updates: skuUpdates,
      });
      ui.addToast('success', t('admin.products.toastCreated'));
    }
    formOpen.value = false;
    load();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    saving.value = false;
  }
}

const statusTarget = ref<Product | null>(null);
const statusAction = ref<'activate' | 'deactivate'>('deactivate');
const toggling = ref(false);

function openStatusDialog(p: Product) {
  statusAction.value = p.is_active ? 'deactivate' : 'activate';
  statusTarget.value = p;
}

async function confirmStatusToggle() {
  const p = statusTarget.value;
  if (!p) return;
  toggling.value = true;
  try {
    if (statusAction.value === 'deactivate') {
      await productService.deactivate(p.id);
      ui.addToast('success', t('admin.products.toastDeactivated'));
    } else {
      await productService.activate(p.id);
      ui.addToast('success', t('admin.products.toastActivated'));
    }
    load();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    toggling.value = false;
    statusTarget.value = null;
  }
}

async function removeProduct(p: Product) {
  try {
    await productService.delete(p.id);
    ui.addToast('success', t('admin.products.toastDeleted'));
    load();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  }
}

function formatCurrency(v: number | undefined | null): string {
  return (v ?? 0).toLocaleString('id-ID', { style: 'currency', currency: 'IDR', minimumFractionDigits: 0 });
}

function formatPriceRange(p: Product): string {
  const prices = (p.skus ?? [])
    .map((s) => s.selling_price)
    .filter((v) => v > 0);
  if (prices.length === 0) return formatCurrency(p.selling_price);
  if (prices.length === 1) return formatCurrency(prices[0]);
  const min = Math.min(...prices);
  const max = Math.max(...prices);
  return `${formatCurrency(min)} – ${formatCurrency(max)}`;
}

const importOpen = ref(false);

const canCreate = computed(() => can(authStore.currentUser, 'products.create'));
const canUpdate = computed(() => can(authStore.currentUser, 'products.update'));
const canDelete = computed(() => can(authStore.currentUser, 'products.delete'));
const ingredientRows = computed(() => products.value.flatMap((product) =>
  (product.skus ?? [])
    .filter((sku) => sku.is_ingredient)
    .map((sku) => ({ product, sku })),
));
// Hide the Actions column entirely when the user has no mutating permissions.
const showActions = computed(() => canCreate.value || canUpdate.value || canDelete.value);

watch(isReady, (r) => {
  if (r) {
    loadCategories();
    load();
  }
}, { immediate: true });

// Reload after import dialog closes (import done)
watch(importOpen, (v, old) => {
  if (old && !v) load();
});

// ---- Realtime: keep product list & SKU stock in sync ---------------------
// When a sale, inventory adjustment or SKU edit happens (from any device in
// the store), reload the list so stock/SKU data shown here stays current.
const realtimeUnsubs: Array<() => void> = [];
const reloadFromRealtime = debounce(() => {
  if (isReady.value && allowed.value) load();
}, 400);

onMounted(() => {
  realtime.connect();
  realtimeUnsubs.push(
    realtime.on(RealtimeEventType.productUpdated, reloadFromRealtime),
    realtime.on(RealtimeEventType.productSKUCreated, reloadFromRealtime),
    realtime.on(RealtimeEventType.productSKUUpdated, reloadFromRealtime),
    realtime.on(RealtimeEventType.productSKUDeleted, reloadFromRealtime),
    realtime.on(RealtimeEventType.inventoryAdjusted, reloadFromRealtime),
    realtime.on(RealtimeEventType.saleCreated, reloadFromRealtime),
    realtime.on(RealtimeEventType.saleCancelled, reloadFromRealtime),
    realtime.on(RealtimeEventType.saleRefunded, reloadFromRealtime),
  );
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
    <p class="text-muted-foreground mt-2 max-w-sm">{{ t('admin.shared.noPermission', { action: t('admin.products.noPermissionAction') }) }}</p>
  </div>

  <div v-else class="flex flex-col gap-4">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between sm:gap-4">
      <div>
        <h2 class="text-2xl font-bold">{{ t('admin.products.title') }}</h2>
      </div>
      <div class="flex gap-2">
        <Button v-if="canCreate" variant="outline" @click="importOpen = true">{{ t('admin.products.importProducts') }}</Button>
        <Button v-if="canCreate" @click="openCreate">{{ t('admin.products.newProduct') }}</Button>
      </div>
    </div>

    <div role="tablist" class="flex gap-1 border-b">
      <button type="button" role="tab" :aria-selected="activeTab === 'products'" :class="['px-4 py-2 text-sm border-b-2', activeTab === 'products' ? 'border-primary text-foreground' : 'border-transparent text-muted-foreground']" @click="activeTab = 'products'; applyFilter()">{{ t('admin.products.productsTab') }}</button>
      <button type="button" role="tab" :aria-selected="activeTab === 'ingredients'" :class="['px-4 py-2 text-sm border-b-2', activeTab === 'ingredients' ? 'border-primary text-foreground' : 'border-transparent text-muted-foreground']" @click="activeTab = 'ingredients'; applyFilter()">{{ t('admin.products.ingredientsTab') }}</button>
    </div>

    <Card>
      <CardContent class="flex flex-wrap items-end gap-3 pt-4">
        <div class="min-w-0 flex-1 space-y-1 sm:min-w-56">
          <Label>{{ t('admin.products.searchByName') }}</Label>
          <Input v-model="search" :placeholder="t('admin.products.searchPlaceholder')" @keyup.enter="searchSubmit" autocomplete="off" />
        </div>
        <div class="space-y-1">
          <Label>{{ t('admin.products.category') }}</Label>
          <Select v-model="categoryFilter">
            <SelectTrigger class="w-48"><SelectValue :placeholder="t('admin.products.allCategories')" /></SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{{ t('admin.products.allCategories') }}</SelectItem>
              <SelectItem v-for="c in categories" :key="c.id" :value="c.id">{{ c.name }}</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <div class="space-y-1">
          <Label>{{ t('admin.shared.status') }}</Label>
          <Select v-model="activeFilter">
            <SelectTrigger class="w-36"><SelectValue :placeholder="t('admin.shared.all')" /></SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{{ t('admin.shared.all') }}</SelectItem>
              <SelectItem value="true">{{ t('admin.shared.active') }}</SelectItem>
              <SelectItem value="false">{{ t('admin.shared.inactive') }}</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <Button @click="applyFilter">{{ t('admin.shared.filter') }}</Button>
      </CardContent>
    </Card>

    <Card>
      <CardContent class="p-0">
        <div v-if="activeTab === 'ingredients'">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{{ t('admin.products.recipeIngredient') }}</TableHead>
                <TableHead>{{ t('admin.shared.name') }}</TableHead>
                <TableHead>{{ t('admin.products.unit') }}</TableHead>
                <TableHead class="text-right">{{ t('admin.products.stock') }}</TableHead>
                <TableHead>{{ t('admin.shared.status') }}</TableHead>
                <TableHead v-if="canUpdate" class="text-right">{{ t('admin.shared.actions') }}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-if="loading"><TableCell :colspan="canUpdate ? 6 : 5" class="text-center py-8 text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell></TableRow>
              <TableRow v-else-if="ingredientRows.length === 0"><TableCell :colspan="canUpdate ? 6 : 5" class="text-center py-8 text-muted-foreground">{{ t('admin.products.noIngredients') }}</TableCell></TableRow>
              <TableRow v-for="{ product, sku } in ingredientRows" :key="sku.id">
                <TableCell class="font-medium">{{ sku.sku }}<span v-if="sku.variant" class="text-muted-foreground"> · {{ sku.variant }}</span></TableCell>
                <TableCell>{{ product.name }}</TableCell>
                <TableCell>{{ sku.unit }}</TableCell>
                <TableCell class="text-right tabular-nums">{{ sku.stock }}</TableCell>
                <TableCell>{{ sku.is_active ? t('admin.shared.active') : t('admin.shared.inactive') }}</TableCell>
                <TableCell v-if="canUpdate" class="text-right"><Button variant="outline" size="sm" @click="openEdit(product)">{{ t('admin.shared.edit') }}</Button></TableCell>
              </TableRow>
            </TableBody>
          </Table>
        </div>
        <div v-else>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{{ t('admin.shared.name') }}</TableHead>
              <TableHead>{{ t('admin.products.category') }}</TableHead>
              <TableHead class="text-right">{{ t('admin.products.sellingPrice') }}</TableHead>
              <!-- <TableHead class="text-right">{{ t('admin.products.stock') }}</TableHead> -->
              <TableHead class="text-center">{{ t('admin.products.skus') }}</TableHead>
              <TableHead>{{ t('admin.shared.status') }}</TableHead>
              <TableHead v-if="showActions" class="text-right">{{ t('admin.shared.actions') }}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-if="loading">
              <TableCell :colspan="showActions ? 7 : 6" class="text-center py-8 text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell>
            </TableRow>
            <template v-else>
              <TableRow v-if="products.length === 0">
                <TableCell :colspan="showActions ? 7 : 6" class="text-center py-8 text-muted-foreground">{{ t('admin.products.noData') }}</TableCell>
              </TableRow>
              <TableRow v-for="p in products" :key="p.id">
                <TableCell class="font-medium">{{ p.name }}</TableCell>
                <TableCell class="text-muted-foreground">{{ p.category_name || '—' }}</TableCell>
                <TableCell class="text-right font-medium tabular-nums">{{ formatPriceRange(p) }}</TableCell>
                <!-- <TableCell class="text-right tabular-nums">{{ p.stock }}</TableCell> -->
                <TableCell class="text-center tabular-nums">{{ p.sku_count ?? 0 }}</TableCell>
                <TableCell>
                  <button
                    v-if="canUpdate"
                    type="button"
                    class="inline-flex items-center gap-1.5 rounded px-2 py-1 text-xs font-medium transition-colors hover:opacity-80"
                    :class="p.is_active ? 'bg-primary/10 text-primary' : 'bg-muted text-muted-foreground'"
                    @click="openStatusDialog(p)"
                    :title="p.is_active ? t('admin.products.clickToDeactivate') : t('admin.products.clickToActivate')"
                  >
                    <span class="size-1.5 rounded-full" :class="p.is_active ? 'bg-primary' : 'bg-muted-foreground'"></span>
                    {{ p.is_active ? t('admin.shared.active') : t('admin.shared.inactive') }}
                  </button>
                  <span
                    v-else
                    class="inline-flex items-center gap-1.5 rounded px-2 py-1 text-xs font-medium"
                    :class="p.is_active ? 'bg-primary/10 text-primary' : 'bg-muted text-muted-foreground'"
                  >
                    <span class="size-1.5 rounded-full" :class="p.is_active ? 'bg-primary' : 'bg-muted-foreground'"></span>
                    {{ p.is_active ? t('admin.shared.active') : t('admin.shared.inactive') }}
                  </span>
                </TableCell>
                <TableCell v-if="showActions" class="text-right">
                  <div class="flex justify-end items-center gap-2">
                    <Button v-if="canUpdate" variant="outline" size="sm" @click="openEdit(p)">{{ t('admin.shared.edit') }}</Button>
                    <AlertDialog v-if="canDelete">
                      <AlertDialogTrigger as-child>
                        <Button variant="destructive" size="sm">{{ t('admin.shared.delete') }}</Button>
                      </AlertDialogTrigger>
                      <AlertDialogContent>
                        <AlertDialogHeader>
                          <AlertDialogTitle>{{ t('admin.products.deleteTitle') }}</AlertDialogTitle>
                          <AlertDialogDescription>
                            {{ t('admin.products.deleteDescription', { name: p.name }) }}
                          </AlertDialogDescription>
                        </AlertDialogHeader>
                        <AlertDialogFooter>
                          <AlertDialogCancel>{{ t('admin.shared.cancel') }}</AlertDialogCancel>
                          <AlertDialogAction @click="removeProduct(p)">{{ t('admin.shared.delete') }}</AlertDialogAction>
                        </AlertDialogFooter>
                      </AlertDialogContent>
                    </AlertDialog>
                  </div>
                </TableCell>
              </TableRow>
            </template>
          </TableBody>
        </Table>
        </div>
        <div class="flex justify-center py-4">
          <PaginationBar :page="page" :per-page="perPage" :total="total" @update:page="page = $event; load()" />
        </div>
      </CardContent>
    </Card>

    <AlertDialog
      :open="!!statusTarget"
      @update:open="(v) => { if (!v) statusTarget = null }"
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{{ statusAction === 'deactivate' ? t('admin.products.deactivateTitle') : t('admin.products.activateTitle') }}</AlertDialogTitle>
          <AlertDialogDescription>
            {{ statusAction === 'deactivate' ? t('admin.products.deactivateDescription', { name: statusTarget?.name ?? '' }) : t('admin.products.activateDescription', { name: statusTarget?.name ?? '' }) }}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel :disabled="toggling">{{ t('admin.shared.cancel') }}</AlertDialogCancel>
          <Button
            type="button"
            variant="default"
            :disabled="toggling"
            @click="confirmStatusToggle"
          >
            {{ toggling ? t('admin.shared.saving') : statusAction === 'deactivate' ? t('admin.products.deactivate') : t('admin.products.activate') }}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>

    <ProductImportDialog :open="importOpen" @update:open="importOpen = $event" />

    <Dialog v-model:open="formOpen">
      <DialogContent class="sm:max-w-3xl max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{{ editing ? t('admin.products.editTitle') : t('admin.products.createTitle') }}</DialogTitle>
          <DialogDescription>{{ t('admin.products.dialogDescription') }}</DialogDescription>
        </DialogHeader>

        <div class="grid gap-4">
          <div class="space-y-2">
            <Label>{{ t('admin.shared.name') }}</Label>
            <Input v-model="baseForm.name" :placeholder="t('admin.products.namePlaceholder')" autocomplete="off" />
          </div>
          <div class="space-y-2">
            <Label>{{ t('admin.shared.description') }}</Label>
            <Textarea v-model="baseForm.description" :placeholder="t('admin.products.descriptionPlaceholder')" :rows="2" />
          </div>
          <div class="grid gap-4">
            <div class="space-y-2">
              <Label>{{ t('admin.products.category') }}</Label>
              <Select v-model="baseForm.category_id">
                <SelectTrigger class="w-full"><SelectValue :placeholder="t('admin.products.selectCategory')" /></SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="c in categories" :key="c.id" :value="c.id">{{ c.name }}</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div class="space-y-2">
              <Label>{{ t('admin.products.kdsStation') }}</Label>
              <Select v-model="baseForm.kds_station">
                <SelectTrigger class="w-full"><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value="BAR">{{ t('admin.products.kdsBar') }}</SelectItem>
                  <SelectItem value="KITCHEN">{{ t('admin.products.kdsKitchen') }}</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>
        </div>

        <div class="border-t pt-4">
          <div class="flex items-center justify-between mb-3">
            <div>
              <h3 class="font-semibold">{{ t('admin.products.skuSection') }}</h3>
              <p class="text-xs text-muted-foreground">
                {{ editing ? t('admin.products.editSkuHint') : t('admin.products.createSkuHint') }}
              </p>
            </div>
            <Button variant="outline" size="sm" @click="addSkuRow">{{ t('admin.products.addSku') }}</Button>
          </div>

          <div v-if="initialSKUsLoading" class="text-center py-6 text-muted-foreground">{{ t('admin.products.loadingSkus') }}</div>

          <div v-for="(sku, idx) in skuRows" v-else :key="idx" :class="['border rounded-lg p-4 space-y-3', sku._deleted && 'opacity-50']">
            <div class="flex items-center justify-between">
              <span class="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
                SKU #{{ idx + 1 }}<span v-if="sku._deleted">{{ t('admin.products.toBeDeleted') }}</span>
              </span>
              <div>
                <Button v-if="sku._deleted" variant="outline" size="sm" @click="undoDelete(sku)">{{ t('admin.products.undo') }}</Button>
                <div v-else class="flex items-center gap-2">
                  <Button variant="ghost" size="sm" @click="removeSkuRow(idx)">{{ t('admin.products.remove') }}</Button>
                </div>
              </div>
            </div>
            <div class="flex flex-wrap gap-x-6 gap-y-2 text-sm">
              <label class="inline-flex items-center gap-2">
                <input type="checkbox" :checked="sku.stock_tracking_mode === 'RECIPE'" @change="setRecipeMode(sku, $event)" />
                <span>{{ t('admin.products.useRecipe') }}</span>
              </label>
              <label class="inline-flex items-center gap-2" :class="sku.stock_tracking_mode === 'RECIPE' && 'text-muted-foreground'">
                <input v-model="sku.is_ingredient" type="checkbox" :disabled="sku.stock_tracking_mode === 'RECIPE'" />
                <span>{{ t('admin.products.markIngredient') }}</span>
              </label>
            </div>
            <div class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
              <div class="space-y-1">
                <Label class="text-xs">{{ t('admin.products.skuCode') }}</Label>
                <Input v-model="sku.sku" :placeholder="t('admin.products.skuCodePlaceholder')" autocomplete="off" />
              </div>
              <div class="space-y-1">
                <Label class="text-xs">{{ t('admin.products.barcode') }}</Label>
                <Input v-model="sku.barcode" :placeholder="t('admin.products.scanBarcode')" autocomplete="off" />
              </div>
              <div class="space-y-1">
                <Label class="text-xs">{{ t('admin.products.variant') }}</Label>
                <Input v-model="sku.variant" :placeholder="t('admin.products.variantPlaceholder')" autocomplete="off" />
              </div>
              <div class="space-y-1">
                <Label class="text-xs">{{ t('admin.products.color') }}</Label>
                <Input v-model="sku.color" :placeholder="t('admin.products.colorPlaceholder')" autocomplete="off" />
              </div>
              <div class="space-y-1">
                <Label class="text-xs">{{ t('admin.products.size') }}</Label>
                <Input v-model="sku.size" :placeholder="t('admin.products.sizePlaceholder')" autocomplete="off" />
              </div>
              <div class="space-y-1">
                <Label class="text-xs">{{ t('admin.products.unit') }}</Label>
                <Input v-model="sku.unit" :placeholder="t('admin.products.unitPlaceholder')" autocomplete="off" />
              </div>
              <div class="space-y-1">
                <Label class="text-xs">{{ t('admin.products.costPrice') }}</Label>
                <Input v-model.number="sku.cost_price" type="number" min="0" step="any" />
              </div>
              <div class="space-y-1">
                <Label class="text-xs">{{ t('admin.products.sellingPriceShort') }}</Label>
                <Input v-model.number="sku.selling_price" type="number" min="0" step="any" />
              </div>
              <div class="space-y-1">
                <Label class="text-xs">{{ t('admin.products.stock') }}</Label>
                <Input v-model.number="sku.stock" type="number" min="0" :disabled="sku.stock_tracking_mode === 'RECIPE'" />
                <p v-if="sku.stock_tracking_mode === 'RECIPE'" class="text-xs text-muted-foreground">{{ t('admin.products.recipeStockHint') }}</p>
              </div>
              <div class="space-y-1">
                <Label class="text-xs">{{ t('admin.products.minStock') }}</Label>
                <Input v-model.number="sku.minimum_stock" type="number" min="0" />
              </div>
              <div class="space-y-1">
                <Label class="text-xs">{{ t('admin.products.expiryDate') }}</Label>
                <Input v-model="sku.expiry_date" type="date" />
              </div>
              <div class="space-y-1">
                <Label class="text-xs">{{ t('admin.products.batchNumber') }}</Label>
                <Input v-model="sku.batch_number" :placeholder="t('admin.products.batchPlaceholder')" autocomplete="off" />
              </div>
              <div class="space-y-1">
                <Label class="text-xs">{{ t('admin.products.location') }}</Label>
                <Input v-model="sku.location" :placeholder="t('admin.products.locationPlaceholder')" autocomplete="off" />
              </div>
              <div class="space-y-1">
                <Label class="text-xs">{{ t('admin.products.weight') }}</Label>
                <Input v-model.number="sku.weight" type="number" min="0" step="any" />
              </div>
              <div class="space-y-1">
                <Label class="text-xs">{{ t('admin.products.volume') }}</Label>
                <Input v-model.number="sku.volume" type="number" min="0" step="any" />
              </div>
            </div>
            <div v-if="sku.stock_tracking_mode === 'RECIPE'" class="space-y-3 border-t pt-3">
              <div>
                <h4 class="text-sm font-medium">{{ t('admin.products.recipeTitle') }}</h4>
                <p class="text-xs text-muted-foreground">{{ t('admin.products.recipeDescription') }}</p>
              </div>
              <div v-for="(ingredient, ingredientIndex) in sku.recipe_ingredients" :key="ingredientIndex" class="grid grid-cols-[minmax(0,1fr)_7rem_auto] items-end gap-2">
                <div class="space-y-1">
                  <Label class="text-xs">{{ t('admin.products.recipeIngredient') }}</Label>
                  <Select v-model="ingredient.ingredient_sku_id">
                    <SelectTrigger class="w-full"><SelectValue :placeholder="t('admin.products.recipeSelectIngredient')" /></SelectTrigger>
                    <SelectContent>
                      <SelectItem v-for="item in ingredientOptions.filter((option) => option.id !== sku.id)" :key="item.id" :value="item.id">
                        {{ item.product_name }} · {{ item.sku }}<span v-if="item.variant"> / {{ item.variant }}</span> ({{ item.unit }})
                      </SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div class="space-y-1">
                  <Label class="text-xs">{{ t('admin.products.recipeQuantity') }}</Label>
                  <Input v-model.number="ingredient.quantity" type="number" min="1" step="1" />
                </div>
                <Button variant="ghost" size="sm" :aria-label="t('admin.products.remove')" @click="sku.recipe_ingredients.splice(ingredientIndex, 1)">×</Button>
              </div>
              <p v-if="ingredientOptions.length === 0" class="text-sm text-muted-foreground">{{ t('admin.products.recipeUnitHint') }}</p>
              <Button variant="outline" size="sm" @click="addRecipeRow(sku)">{{ t('admin.products.addIngredient') }}</Button>
            </div>
          </div>
        </div>

        <DialogFooter>
          <Button variant="outline" @click="formOpen = false">{{ t('admin.shared.cancel') }}</Button>
          <Button :disabled="saving" @click="save">{{ saving ? t('admin.shared.saving') : t('admin.shared.save') }}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

  </div>
  </DashboardShell>
</template>
