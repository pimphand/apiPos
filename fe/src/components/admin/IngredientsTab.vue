<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { categoryService } from '@/services/category';
import { productService } from '@/services/product';
import { apiMessage } from '@/lib/apiError';
import { can } from '@/lib/rbac';
import { usePageGuard } from '@/composables/usePageGuard';
import { useLocaleStore } from '@/stores/locale';
import { useUiStore } from '@/stores/ui';
import type { Category, Product, ProductSKU } from '@/types';
import Button from '@/components/ui/button/Button.vue';
import Input from '@/components/ui/input/Input.vue';
import Label from '@/components/ui/label/Label.vue';
import Textarea from '@/components/ui/textarea/Textarea.vue';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger } from '@/components/ui/alert-dialog';
import PaginationBar from '@/components/ui/PaginationBar.vue';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Card, CardContent } from '@/components/ui/card';
import ProductImportDialog from '@/components/admin/ProductImportDialog.vue';
import { productSchema } from '@/lib/validators';

const { isReady, allowed, authStore } = usePageGuard('products.read');
const ui = useUiStore();
const t = useLocaleStore().t;
const products = ref<Product[]>([]);
const categories = ref<Category[]>([]);
const loading = ref(false);
const page = ref(1);
const perPage = 20;
const total = ref(0);
const search = ref('');
const activeFilter = ref('');
const formOpen = ref(false);
const importOpen = ref(false);
const editingProduct = ref<Product | null>(null);
const editingSKU = ref<ProductSKU | null>(null);
const saving = ref(false);
const costPriceBasis = ref<'1' | '1000'>('1');
const form = reactive({ name: '', description: '', category_id: '', sku: '', unit: 'g', cost_price: 0, stock: 0, minimum_stock: 0 });
const formValid = computed(() => productSchema.safeParse({
  name: form.name,
  minimum_stock: form.minimum_stock,
  sku_updates: [{ sku: form.sku, cost_price: form.cost_price, selling_price: editingSKU.value?.selling_price ?? 0, stock: form.stock, minimum_stock: form.minimum_stock }],
}).success);

const rows = computed(() => products.value.flatMap((product) =>
  (product.skus ?? []).filter((sku) => sku.is_ingredient).map((sku) => ({ product, sku })),
));
const costPriceLabel = computed(() => t('admin.products.costPricePerBasis', { count: costPriceBasis.value, unit: form.unit }));
const canCreate = computed(() => can(authStore.currentUser, 'products.create'));
const canUpdate = computed(() => can(authStore.currentUser, 'products.update'));
const canDelete = computed(() => can(authStore.currentUser, 'products.delete'));
const showActions = computed(() => canUpdate.value || canDelete.value);

async function load() {
  loading.value = true;
  try {
    const active = ['true', 'false'].includes(activeFilter.value) ? activeFilter.value : undefined;
    const res = search.value
      ? await productService.search({ name: search.value, is_active: active, ingredients_only: 'true', get_sku: true, page: page.value, per_page: perPage })
      : await productService.list({ is_active: active, ingredients_only: 'true', get_sku: true, page: page.value, per_page: perPage });
    products.value = res.products ?? [];
    total.value = res.total_count ?? 0;
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    loading.value = false;
  }
}

async function loadCategories() {
  try {
    const res = await categoryService.list({ page: 1, per_page: 100 });
    categories.value = res.categories;
  } catch {
    categories.value = [];
  }
}

function resetForm() {
  form.name = '';
  form.description = '';
  form.category_id = categories.value.find((category) => category.is_active)?.id ?? '';
  form.sku = '';
  form.unit = 'g';
  costPriceBasis.value = '1';
  form.cost_price = 0;
  form.stock = 0;
  form.minimum_stock = 0;
}

function openCreate() {
  editingProduct.value = null;
  editingSKU.value = null;
  resetForm();
  formOpen.value = true;
}

function openEdit(product: Product, sku: ProductSKU) {
  editingProduct.value = product;
  editingSKU.value = sku;
  form.name = product.name;
  form.description = product.description;
  form.category_id = product.category_id;
  form.sku = sku.sku;
  form.unit = sku.unit;
  costPriceBasis.value = '1';
  form.cost_price = sku.cost_price;
  form.stock = sku.stock;
  form.minimum_stock = sku.minimum_stock;
  formOpen.value = true;
}

async function save() {
  if (!formValid.value) return;
  saving.value = true;
  const costPricePerUnit = form.cost_price / Number(costPriceBasis.value);
  const skuUpdate = {
    id: editingSKU.value?.id,
    sku: form.sku,
    barcode: editingSKU.value?.barcode || undefined,
    variant: editingSKU.value?.variant || undefined,
    color: editingSKU.value?.color || undefined,
    size: editingSKU.value?.size || undefined,
    unit: form.unit,
    cost_price: costPricePerUnit,
    selling_price: editingSKU.value?.selling_price ?? 0,
    stock: form.stock,
    minimum_stock: form.minimum_stock,
    weight: editingSKU.value?.weight || undefined,
    volume: editingSKU.value?.volume || undefined,
    expiry_date: editingSKU.value?.expiry_date || undefined,
    batch_number: editingSKU.value?.batch_number || undefined,
    location: editingSKU.value?.location || undefined,
    image_url: editingSKU.value?.image_url || undefined,
    is_active: editingSKU.value?.is_active ?? true,
    stock_tracking_mode: 'DIRECT' as const,
    is_ingredient: true,
  };

  try {
    if (editingProduct.value) {
      await productService.update(editingProduct.value.id, {
        name: form.name,
        description: form.description || undefined,
        category_id: form.category_id,
        cost_price: costPricePerUnit,
        selling_price: editingProduct.value.selling_price,
        minimum_stock: form.minimum_stock,
        is_active: editingProduct.value.is_active,
        sku_updates: [skuUpdate],
      });
      ui.addToast('success', t('admin.products.ingredientUpdated'));
    } else {
      await productService.create({
        name: form.name,
        description: form.description || undefined,
        category_id: form.category_id,
        cost_price: costPricePerUnit,
        selling_price: 0,
        stock: form.stock,
        minimum_stock: form.minimum_stock,
        sku_updates: [skuUpdate],
      });
      ui.addToast('success', t('admin.products.ingredientCreated'));
    }
    formOpen.value = false;
    load();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    saving.value = false;
  }
}

async function remove(sku: ProductSKU) {
  try {
    await productService.deleteSKU(sku.id);
    ui.addToast('success', t('admin.products.ingredientDeleted'));
    load();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  }
}

async function downloadTemplate() {
  try {
    await productService.downloadIngredientSample();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  }
}

async function exportCSV() {
  try {
    await productService.exportIngredients();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  }
}

function applyFilter() {
  page.value = 1;
  load();
}

watch(isReady, (ready) => {
  if (ready) {
    loadCategories();
    load();
  }
}, { immediate: true });

watch(importOpen, (open, wasOpen) => {
  if (wasOpen && !open) load();
});
</script>

<template>
  <div v-if="!allowed" class="flex flex-col items-center justify-center py-24 text-center bg-card rounded-xl border">
    <h3 class="text-xl font-semibold">{{ t('admin.shared.accessRestricted') }}</h3>
    <p class="text-muted-foreground mt-2 max-w-sm">{{ t('admin.shared.noPermission', { action: t('admin.products.noPermissionAction') }) }}</p>
  </div>

  <div v-else class="flex flex-col gap-4">
    <div class="flex items-center justify-between gap-3">
      <h2 class="text-2xl font-bold">{{ t('admin.products.ingredientsTab') }}</h2>
      <div class="flex flex-wrap justify-end gap-2">
        <Button variant="outline" @click="downloadTemplate">{{ t('admin.products.downloadIngredientTemplate') }}</Button>
        <Button variant="outline" @click="exportCSV">{{ t('admin.products.exportIngredients') }}</Button>
        <Button v-if="canCreate" variant="outline" @click="importOpen = true">{{ t('admin.products.importIngredients') }}</Button>
        <Button v-if="canCreate" @click="openCreate">{{ t('admin.products.newIngredient') }}</Button>
      </div>
    </div>

    <Card>
      <CardContent class="flex flex-wrap items-end gap-3 pt-4">
        <div class="min-w-0 flex-1 space-y-1 sm:min-w-56">
          <Label>{{ t('admin.products.searchByName') }}</Label>
          <Input v-model="search" :placeholder="t('admin.products.searchPlaceholder')" @keyup.enter="applyFilter" />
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
        <Button variant="outline" @click="applyFilter">{{ t('admin.shared.filter') }}</Button>
      </CardContent>
    </Card>

    <Card>
      <CardContent class="p-0">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{{ t('admin.shared.name') }}</TableHead>
              <TableHead>{{ t('admin.products.skuCode') }}</TableHead>
              <TableHead>{{ t('admin.products.unit') }}</TableHead>
              <TableHead class="text-right">{{ t('admin.products.stock') }}</TableHead>
              <TableHead class="text-right">{{ t('admin.products.costPricePerUnitHeader') }}</TableHead>
              <TableHead>{{ t('admin.shared.status') }}</TableHead>
              <TableHead v-if="showActions" class="text-right">{{ t('admin.shared.actions') }}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-if="loading"><TableCell :colspan="showActions ? 7 : 6" class="py-8 text-center text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell></TableRow>
            <TableRow v-else-if="rows.length === 0"><TableCell :colspan="showActions ? 7 : 6" class="py-8 text-center text-muted-foreground">{{ t('admin.products.noIngredients') }}</TableCell></TableRow>
            <TableRow v-for="{ product, sku } in rows" :key="sku.id">
              <TableCell class="font-medium">{{ product.name }}</TableCell>
              <TableCell>{{ sku.sku }}</TableCell>
              <TableCell>{{ sku.unit }}</TableCell>
              <TableCell class="text-right tabular-nums">{{ sku.stock }}</TableCell>
              <TableCell class="text-right tabular-nums">
                {{ sku.cost_price.toLocaleString('id-ID') }} / 1 {{ sku.unit }}
                <div class="text-xs text-muted-foreground">{{ (sku.cost_price * 1000).toLocaleString('id-ID') }} / 1.000 {{ sku.unit }}</div>
              </TableCell>
              <TableCell>{{ sku.is_active ? t('admin.shared.active') : t('admin.shared.inactive') }}</TableCell>
              <TableCell v-if="showActions" class="text-right">
                <div class="flex justify-end gap-2">
                  <Button v-if="canUpdate" variant="outline" size="sm" @click="openEdit(product, sku)">{{ t('admin.shared.edit') }}</Button>
                  <AlertDialog v-if="canDelete">
                    <AlertDialogTrigger as-child><Button variant="destructive" size="sm">{{ t('admin.shared.delete') }}</Button></AlertDialogTrigger>
                    <AlertDialogContent>
                      <AlertDialogHeader>
                        <AlertDialogTitle>{{ t('admin.products.deleteIngredientTitle') }}</AlertDialogTitle>
                        <AlertDialogDescription>{{ t('admin.products.deleteIngredientDescription', { name: sku.sku }) }}</AlertDialogDescription>
                      </AlertDialogHeader>
                      <AlertDialogFooter>
                        <AlertDialogCancel>{{ t('admin.shared.cancel') }}</AlertDialogCancel>
                        <AlertDialogAction @click="remove(sku)">{{ t('admin.shared.delete') }}</AlertDialogAction>
                      </AlertDialogFooter>
                    </AlertDialogContent>
                  </AlertDialog>
                </div>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <div class="flex justify-center py-4">
          <PaginationBar :page="page" :per-page="perPage" :total="total" @update:page="page = $event; load()" />
        </div>
      </CardContent>
    </Card>

    <Dialog v-model:open="formOpen">
      <DialogContent class="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>{{ editingProduct ? t('admin.products.editIngredientTitle') : t('admin.products.createIngredientTitle') }}</DialogTitle>
          <DialogDescription>{{ t('admin.products.createIngredientDescription') }}</DialogDescription>
        </DialogHeader>
        <div class="grid gap-4 sm:grid-cols-2">
          <div class="space-y-2 sm:col-span-2">
            <Label>{{ t('admin.shared.name') }} <span class="text-destructive" aria-hidden="true">*</span></Label>
            <Input v-model="form.name" :placeholder="t('admin.products.namePlaceholder')" required />
          </div>
          <div class="space-y-2 sm:col-span-2">
            <Label>{{ t('admin.shared.description') }}</Label>
            <Textarea v-model="form.description" :placeholder="t('admin.products.descriptionPlaceholder')" :rows="2" />
          </div>
          <div class="space-y-2 sm:col-span-2">
            <Label>{{ t('admin.products.category') }}</Label>
            <Select v-model="form.category_id">
              <SelectTrigger><SelectValue :placeholder="t('admin.products.selectCategory')" /></SelectTrigger>
              <SelectContent>
                <SelectItem v-for="category in categories" :key="category.id" :value="category.id">{{ category.name }}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="space-y-2">
            <Label>{{ t('admin.products.skuCode') }} <span class="text-destructive" aria-hidden="true">*</span></Label>
            <Input v-model="form.sku" :placeholder="t('admin.products.skuCodePlaceholder')" required />
          </div>
          <div class="space-y-2">
            <Label>{{ t('admin.products.unit') }}</Label>
            <Select v-model="form.unit">
              <SelectTrigger><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="g">g</SelectItem>
                <SelectItem value="ml">ml</SelectItem>
                <SelectItem value="pcs">pcs</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="space-y-2">
            <Label>{{ t('admin.products.priceBasis') }}</Label>
            <Select v-model="costPriceBasis">
              <SelectTrigger><SelectValue /></SelectTrigger>
              <SelectContent>
                <SelectItem value="1">{{ t('admin.products.costBasisOption', { count: 1, unit: form.unit }) }}</SelectItem>
                <SelectItem value="1000">{{ t('admin.products.costBasisOption', { count: 1000, unit: form.unit }) }}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="space-y-2">
            <Label>{{ costPriceLabel }}</Label>
            <Input v-model.number="form.cost_price" type="number" min="0" step="any" />
            <p class="text-xs text-muted-foreground">{{ t('admin.products.costPriceUnitHint', { unit: form.unit }) }}</p>
          </div>
          <div class="space-y-2">
            <Label>{{ t('admin.products.stock') }}</Label>
            <Input v-model.number="form.stock" type="number" min="0" step="1" />
          </div>
          <div class="space-y-2">
            <Label>{{ t('admin.products.minStock') }}</Label>
            <Input v-model.number="form.minimum_stock" type="number" min="0" step="1" />
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" @click="formOpen = false">{{ t('admin.shared.cancel') }}</Button>
          <Button :disabled="saving || !formValid" @click="save">{{ saving ? t('admin.shared.saving') : t('admin.shared.save') }}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>

    <ProductImportDialog :open="importOpen" mode="ingredients" @update:open="importOpen = $event" />
  </div>
</template>
