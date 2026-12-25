<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import { productService, type SKURecipe } from '@/services/product';
import { categoryService } from '@/services/category';
import { apiMessage } from '@/lib/apiError';
import { usePageGuard } from '@/composables/usePageGuard';
import { useLocaleStore } from '@/stores/locale';
import { useUiStore } from '@/stores/ui';
import type { Category, Product, ProductSKU, ProductSKUUpdate } from '@/types';
import Button from '@/components/ui/button/Button.vue';
import Input from '@/components/ui/input/Input.vue';
import Label from '@/components/ui/label/Label.vue';
import PaginationBar from '@/components/ui/PaginationBar.vue';
import { Card, CardContent } from '@/components/ui/card';
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger } from '@/components/ui/alert-dialog';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import ProductImportDialog from '@/components/admin/ProductImportDialog.vue';
import { z } from 'zod';

const props = defineProps<{ canCreate: boolean; canUpdate: boolean; canDelete: boolean }>();
const { isReady, allowed } = usePageGuard('products.read');
const locale = useLocaleStore();
const t = locale.t;
const ui = useUiStore();
const showActions = computed(() => props.canUpdate || props.canDelete);

const recipeIngredientsSchema = z.array(z.object({
  ingredient_sku_id: z.string().trim().min(1),
  quantity: z.number().int().positive(),
})).min(1).superRefine((ingredients, context) => {
  const ids = ingredients.map((ingredient) => ingredient.ingredient_sku_id);
  if (new Set(ids).size !== ids.length) {
    context.addIssue({ code: 'custom', message: 'Recipe ingredients must be unique' });
  }
});
const recipeProductSchema = z.object({
  name: z.string().trim().min(1),
  categoryID: z.string().trim().min(1),
  sku: z.string().trim().min(1),
  sellingPrice: z.number().finite().nonnegative(),
});

type RecipeOutput = { product: Product; sku: ProductSKU };
type RecipeRow = RecipeOutput & { recipe: SKURecipe; costPerProduct: number | null };

const outputs = ref<RecipeOutput[]>([]);
const rows = ref<RecipeRow[]>([]);
const ingredientCosts = ref(new Map<string, number>());
const ingredientOptions = ref<Array<ProductSKU & { product_name: string }>>([]);
const categories = ref<Category[]>([]);
const formOpen = ref(false);
const importOpen = ref(false);
const saving = ref(false);
const statusSaving = ref(false);
const formStep = ref<'recipe' | 'product'>('recipe');
const editing = ref<RecipeRow | null>(null);
const form = reactive({
  name: '',
  categoryID: '',
  sku: '',
  sellingPrice: 0,
  ingredients: [] as Array<{ ingredient_sku_id: string; quantity: number }>,
});
const loading = ref(false);
const pageLoading = ref(false);
const page = ref(1);
const perPage = 20;
const search = ref('');
const activeFilter = ref<'active' | 'inactive' | 'all'>('active');

const filteredOutputs = computed(() => {
  const term = search.value.trim().toLocaleLowerCase();
  return outputs.value.filter(({ product, sku }) => {
    if (activeFilter.value !== 'all' && sku.is_active !== (activeFilter.value === 'active')) return false;
    if (!term) return true;
    return `${product.name} ${sku.sku} ${sku.variant}`.toLocaleLowerCase().includes(term);
  });
});

async function listAllProducts(ingredientsOnly?: string): Promise<Product[]> {
  const first = await productService.list({ get_sku: true, ingredients_only: ingredientsOnly, page: 1, per_page: 100 });
  const all = [...first.products];
  for (let pageIndex = 2; pageIndex <= Math.ceil(first.total_count / 100); pageIndex += 1) {
    const next = await productService.list({ get_sku: true, ingredients_only: ingredientsOnly, page: pageIndex, per_page: 100 });
    all.push(...next.products);
  }
  return all;
}

async function load() {
  loading.value = true;
  try {
    const [products, ingredients] = await Promise.all([
      listAllProducts(),
      listAllProducts('true'),
    ]);
    outputs.value = products.flatMap((product) =>
      (product.skus ?? [])
        .filter((sku) => sku.stock_tracking_mode === 'RECIPE')
        .map((sku) => ({ product, sku })),
    ).sort((a, b) => a.product.name.localeCompare(b.product.name) || a.sku.sku.localeCompare(b.sku.sku));
    ingredientCosts.value = new Map(
      ingredients.flatMap((product) => (product.skus ?? [])
        .filter((sku) => sku.is_ingredient)
        .map((sku) => [sku.id, sku.cost_price] as const)),
    );
    ingredientOptions.value = ingredients.flatMap((product) => (product.skus ?? [])
      .filter((sku) => sku.is_ingredient && sku.stock_tracking_mode === 'DIRECT' && ['g', 'ml', 'pcs'].includes(sku.unit))
      .map((sku) => ({ ...sku, product_name: product.name })),
    );
    try {
      const categoryResult = await categoryService.list({ is_active: 'true', page: 1, per_page: 100 });
      categories.value = categoryResult.categories;
    } catch {
      categories.value = [];
    }
    page.value = 1;
    await loadPage();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
    outputs.value = [];
    rows.value = [];
  } finally {
    loading.value = false;
  }
}

function costFor(recipe: SKURecipe): number | null {
  if (recipe.ingredients.length === 0) return null;
  let total = 0;
  for (const ingredient of recipe.ingredients) {
    const unitCost = ingredientCosts.value.get(ingredient.ingredient_sku_id);
    if (unitCost === undefined) return null;
    total += unitCost * ingredient.quantity;
  }
  return total;
}

async function loadPage() {
  if (outputs.value.length === 0) {
    rows.value = [];
    return;
  }
  pageLoading.value = true;
  try {
    const start = (page.value - 1) * perPage;
    const selected = filteredOutputs.value.slice(start, start + perPage);
    rows.value = await Promise.all(selected.map(async (output) => {
      const recipe = await productService.getRecipe(output.sku.id);
      return { ...output, recipe, costPerProduct: costFor(recipe) };
    }));
  } catch (err) {
    ui.addToast('error', apiMessage(err));
    rows.value = [];
  } finally {
    pageLoading.value = false;
  }
}

function applySearch() {
  page.value = 1;
  void loadPage();
}

function changeFilter(value: unknown) {
  if (value !== 'active' && value !== 'inactive' && value !== 'all') return;
  activeFilter.value = value;
  page.value = 1;
  void loadPage();
}

function changePage(value: number) {
  page.value = value;
  void loadPage();
}

function formatMoney(value: number): string {
  return new Intl.NumberFormat(locale.locale, { maximumFractionDigits: 2 }).format(value);
}

function lineCost(ingredientSkuID: string, quantity: number): number | null {
  const unitCost = ingredientCosts.value.get(ingredientSkuID);
  return unitCost === undefined ? null : unitCost * quantity;
}

const estimatedCost = computed(() => {
  if (form.ingredients.length === 0) return null;
  let total = 0;
  for (const ingredient of form.ingredients) {
    const unitCost = ingredientCosts.value.get(ingredient.ingredient_sku_id);
    if (!ingredient.ingredient_sku_id || unitCost === undefined) return null;
    total += unitCost * ingredient.quantity;
  }
  return total;
});

function resetForm() {
  editing.value = null;
  formStep.value = 'recipe';
  form.name = '';
  form.categoryID = categories.value[0]?.id ?? '';
  form.sku = '';
  form.sellingPrice = 0;
  form.ingredients = [{ ingredient_sku_id: '', quantity: 1 }];
}

function openCreate() {
  resetForm();
  formOpen.value = true;
}

function openEdit(row: RecipeRow) {
  editing.value = row;
  formStep.value = 'recipe';
  form.name = row.product.name;
  form.categoryID = row.product.category_id;
  form.sku = row.sku.sku;
  form.sellingPrice = row.sku.selling_price;
  form.ingredients = row.recipe.ingredients.map((ingredient) => ({
    ingredient_sku_id: ingredient.ingredient_sku_id,
    quantity: ingredient.quantity,
  }));
  formOpen.value = true;
}

function addIngredient() {
  form.ingredients.push({ ingredient_sku_id: '', quantity: 1 });
}

function recipeIsValid(): boolean {
  return recipeIngredientsSchema.safeParse(form.ingredients).success && estimatedCost.value !== null;
}

function recipeSKUUpdate(row: RecipeRow, overrides: {
  sku?: string;
  costPrice?: number;
  sellingPrice?: number;
  isActive?: boolean;
  ingredients?: Array<{ ingredient_sku_id: string; quantity: number }>;
} = {}): ProductSKUUpdate {
  return {
    id: row.sku.id,
    sku: overrides.sku ?? row.sku.sku,
    unit: row.sku.unit,
    cost_price: overrides.costPrice ?? row.sku.cost_price,
    selling_price: overrides.sellingPrice ?? row.sku.selling_price,
    minimum_stock: row.sku.minimum_stock,
    is_active: overrides.isActive ?? row.sku.is_active,
    stock_tracking_mode: 'RECIPE',
    is_ingredient: false,
    recipe_ingredients: overrides.ingredients ?? row.recipe.ingredients.map((ingredient) => ({
      ingredient_sku_id: ingredient.ingredient_sku_id,
      quantity: ingredient.quantity,
    })),
  };
}

function continueToProduct() {
  if (!recipeIsValid()) {
    ui.addToast('error', t('admin.products.recipeInvalid'));
    return;
  }
  formStep.value = 'product';
}

async function saveRecipe() {
  const cost = estimatedCost.value;
  const productFields = recipeProductSchema.safeParse(form);
  if (!productFields.success) {
    ui.addToast('error', t('admin.products.recipeFieldsRequired'));
    return;
  }
  if (cost === null || !recipeIsValid()) {
    ui.addToast('error', t('admin.products.recipeInvalid'));
    return;
  }

  saving.value = true;
  const { name, categoryID, sku, sellingPrice } = productFields.data;
  const recipeIngredients = form.ingredients.map((ingredient) => ({ ...ingredient }));
  try {
    if (editing.value) {
      await productService.update(editing.value.product.id, {
        name,
        category_id: categoryID,
        cost_price: cost,
        selling_price: sellingPrice,
        is_active: editing.value.product.is_active,
        sku_updates: [recipeSKUUpdate(editing.value, {
          sku, costPrice: cost, sellingPrice,
          isActive: editing.value.sku.is_active, ingredients: recipeIngredients,
        })],
      });
      ui.addToast('success', t('admin.products.toastUpdated'));
    } else {
      await productService.create({
        name,
        category_id: categoryID,
        cost_price: cost,
        selling_price: sellingPrice,
        stock: 0,
        sku_updates: [{
          sku,
          unit: 'pcs',
          cost_price: cost,
          selling_price: sellingPrice,
          stock: 0,
          is_active: true,
          stock_tracking_mode: 'RECIPE',
          is_ingredient: false,
          recipe_ingredients: recipeIngredients,
        }],
      });
      ui.addToast('success', t('admin.products.toastCreated'));
    }
    formOpen.value = false;
    await load();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    saving.value = false;
  }
}

async function deleteRecipe(row: RecipeRow) {
  statusSaving.value = true;
  try {
    await productService.deleteSKU(row.sku.id);
    ui.addToast('success', t('admin.products.recipeDeleted'));
    await load();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    statusSaving.value = false;
  }
}

async function restoreRecipe(row: RecipeRow) {
  statusSaving.value = true;
  try {
    await productService.update(row.product.id, {
      is_active: row.product.is_active,
      sku_updates: [recipeSKUUpdate(row, { isActive: true })],
    });
    ui.addToast('success', t('admin.products.recipeRestored'));
    await load();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    statusSaving.value = false;
  }
}

function onImportOpenChange(value: boolean) {
  importOpen.value = value;
  if (!value) void load();
}

watch(isReady, (ready) => {
  if (ready) void load();
}, { immediate: true });
</script>

<template>
  <div v-if="!allowed" class="flex flex-col items-center justify-center rounded-xl border bg-card py-24 text-center">
    <h3 class="text-xl font-semibold">{{ t('admin.shared.accessRestricted') }}</h3>
    <p class="mt-2 max-w-sm text-muted-foreground">{{ t('admin.shared.noPermission', { action: t('admin.products.noPermissionAction') }) }}</p>
  </div>

  <div v-else class="flex flex-col gap-4">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h2 class="text-2xl font-bold">{{ t('admin.products.recipesTab') }}</h2>
        <p class="text-sm text-muted-foreground">{{ t('admin.products.recipeCostHint') }}</p>
      </div>
      <div class="flex gap-2">
        <!-- <Button variant="outline" :disabled="loading" @click="load" hidden>{{ t('admin.shared.refresh') }}</Button> -->
        <Button v-if="props.canCreate" variant="outline" @click="importOpen = true">{{ t('admin.products.recipeImportButton') }}</Button>
        <Button v-if="props.canCreate" @click="openCreate">{{ t('admin.products.newRecipe') }}</Button>
      </div>
    </div>

    <Card>
      <CardContent class="flex flex-wrap items-end gap-3 pt-4">
        <div class="min-w-0 flex-1 space-y-1 sm:min-w-56">
          <Input v-model="search" :placeholder="t('admin.products.recipeSearchPlaceholder')" @keyup.enter="applySearch" />
        </div>
        <Button variant="outline" @click="applySearch">{{ t('admin.shared.search') }}</Button>
        <div class="min-w-40 space-y-1">
          <Label class="text-xs">{{ t('admin.products.recipeFilter') }}</Label>
          <Select :model-value="activeFilter" @update:model-value="changeFilter">
            <SelectTrigger><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem value="active">{{ t('admin.shared.active') }}</SelectItem>
              <SelectItem value="inactive">{{ t('admin.shared.inactive') }}</SelectItem>
              <SelectItem value="all">{{ t('admin.shared.all') }}</SelectItem>
            </SelectContent>
          </Select>
        </div>
      </CardContent>
    </Card>

    <Card>
      <CardContent class="p-0">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{{ t('admin.shared.name') }}</TableHead>
              <TableHead>{{ t('admin.products.skuCode') }}</TableHead>
              <TableHead>{{ t('admin.products.recipeIngredients') }}</TableHead>
              <TableHead class="text-right">{{ t('admin.products.recipeCostPerProduct') }}</TableHead>
              <TableHead class="text-right">{{ t('admin.products.recipeAvailable') }}</TableHead>
              <TableHead v-if="showActions" class="text-right">{{ t('admin.shared.actions') }}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-if="loading || pageLoading">
              <TableCell :colspan="showActions ? 6 : 5" class="py-8 text-center text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell>
            </TableRow>
            <TableRow v-else-if="rows.length === 0">
              <TableCell :colspan="showActions ? 6 : 5" class="py-8 text-center text-muted-foreground">{{ t('admin.products.noRecipes') }}</TableCell>
            </TableRow>
            <TableRow v-for="row in rows" :key="row.sku.id">
              <TableCell class="font-medium">{{ row.product.name }}<span v-if="row.sku.variant" class="text-muted-foreground"> / {{ row.sku.variant }}</span></TableCell>
              <TableCell>{{ row.sku.sku }}</TableCell>
              <TableCell>
                <details v-if="row.recipe.ingredients.length" class="max-w-sm">
                  <summary class="cursor-pointer text-sm text-primary">{{ t('admin.products.viewRecipeIngredients', { count: row.recipe.ingredients.length }) }}</summary>
                  <ul class="mt-2 space-y-1 text-xs text-muted-foreground">
                    <li v-for="ingredient in row.recipe.ingredients" :key="ingredient.ingredient_sku_id">
                      {{ ingredient.product_name }} · {{ ingredient.quantity }} {{ ingredient.unit }}
                      <span v-if="lineCost(ingredient.ingredient_sku_id, ingredient.quantity) !== null">
                        = {{ formatMoney(lineCost(ingredient.ingredient_sku_id, ingredient.quantity) ?? 0) }}
                      </span>
                    </li>
                  </ul>
                </details>
                <span v-else class="text-muted-foreground">—</span>
              </TableCell>
              <TableCell class="text-right tabular-nums">
                {{ row.costPerProduct === null ? '—' : formatMoney(row.costPerProduct) }}
              </TableCell>
              <TableCell class="text-right tabular-nums">{{ row.recipe.available_stock }}</TableCell>
              <TableCell v-if="showActions" class="text-right">
                <div class="flex justify-end gap-2">
                  <Button v-if="row.sku.is_active && props.canUpdate" variant="outline" size="sm" @click="openEdit(row)">{{ t('admin.products.editRecipe') }}</Button>
                  <AlertDialog v-if="row.sku.is_active && props.canDelete">
                    <AlertDialogTrigger as-child><Button variant="destructive" size="sm" :disabled="statusSaving">{{ t('admin.shared.delete') }}</Button></AlertDialogTrigger>
                    <AlertDialogContent>
                      <AlertDialogHeader>
                        <AlertDialogTitle>{{ t('admin.products.recipeDeleteTitle') }}</AlertDialogTitle>
                        <AlertDialogDescription>{{ t('admin.products.recipeDeleteDescription', { name: row.product.name }) }}</AlertDialogDescription>
                      </AlertDialogHeader>
                      <AlertDialogFooter>
                        <AlertDialogCancel>{{ t('admin.shared.cancel') }}</AlertDialogCancel>
                        <AlertDialogAction @click="deleteRecipe(row)">{{ t('admin.shared.delete') }}</AlertDialogAction>
                      </AlertDialogFooter>
                    </AlertDialogContent>
                  </AlertDialog>
                  <Button v-if="!row.sku.is_active && props.canUpdate" variant="outline" size="sm" :disabled="statusSaving" @click="restoreRecipe(row)">{{ t('admin.shared.restore') }}</Button>
                </div>
              </TableCell>
            </TableRow>
          </TableBody>
        </Table>
        <div class="flex justify-center py-4">
          <PaginationBar :page="page" :per-page="perPage" :total="filteredOutputs.length" @update:page="changePage" />
        </div>
      </CardContent>
    </Card>

    <Dialog v-model:open="formOpen">
      <DialogContent class="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{{ formStep === 'recipe' ? t('admin.products.recipeStepRecipe') : t('admin.products.recipeStepProduct') }}</DialogTitle>
          <DialogDescription>{{ t('admin.products.recipeCreateDescription') }}</DialogDescription>
        </DialogHeader>

        <div class="flex items-center gap-2 text-xs text-muted-foreground">
          <span :class="formStep === 'recipe' ? 'font-semibold text-primary' : ''">1. {{ t('admin.products.recipeStepRecipe') }}</span>
          <span>→</span>
          <span :class="formStep === 'product' ? 'font-semibold text-primary' : ''">2. {{ t('admin.products.recipeStepProduct') }}</span>
        </div>

        <div v-if="formStep === 'recipe'" class="space-y-3 border-t pt-4">
          <div>
            <h3 class="font-semibold">{{ t('admin.products.recipeIngredients') }}</h3>
            <p class="text-xs text-muted-foreground">{{ t('admin.products.recipeDescription') }}</p>
          </div>
          <div v-for="(ingredient, index) in form.ingredients" :key="index" class="grid grid-cols-[minmax(0,1fr)_7rem_auto] items-end gap-2">
            <div class="space-y-1">
              <Label class="text-xs">{{ t('admin.products.recipeIngredient') }}</Label>
              <Select v-model="ingredient.ingredient_sku_id">
                <SelectTrigger class="w-full"><SelectValue :placeholder="t('admin.products.recipeSelectIngredient')" /></SelectTrigger>
                <SelectContent>
                  <SelectItem v-for="item in ingredientOptions" :key="item.id" :value="item.id">
                    {{ item.product_name }} · {{ item.sku }}<span v-if="item.variant"> / {{ item.variant }}</span> ({{ item.unit }})
                  </SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div class="space-y-1">
              <Label class="text-xs">{{ t('admin.products.recipeQuantity') }}</Label>
              <Input v-model.number="ingredient.quantity" type="number" min="1" step="1" />
            </div>
            <Button variant="ghost" size="sm" :aria-label="t('admin.products.remove')" @click="form.ingredients.splice(index, 1)">×</Button>
          </div>
          <p v-if="ingredientOptions.length === 0" class="text-sm text-muted-foreground">{{ t('admin.products.recipeUnitHint') }}</p>
          <Button variant="outline" size="sm" @click="addIngredient">{{ t('admin.products.addIngredient') }}</Button>
          <div class="rounded-md bg-muted px-3 py-2 text-sm">
            {{ t('admin.products.recipeCostPerProduct') }}:
            <strong>{{ estimatedCost === null ? '—' : formatMoney(estimatedCost) }}</strong>
          </div>
        </div>

        <div v-else class="grid gap-4 border-t pt-4 sm:grid-cols-2">
          <div class="space-y-2 sm:col-span-2">
            <Label>{{ t('admin.products.recipeOutputName') }} <span class="text-destructive" aria-hidden="true">*</span></Label>
            <Input v-model="form.name" :placeholder="t('admin.products.namePlaceholder')" required />
          </div>
          <div class="space-y-2 sm:col-span-2">
            <Label>{{ t('admin.products.category') }}</Label>
            <Select v-model="form.categoryID">
              <SelectTrigger><SelectValue :placeholder="t('admin.products.selectCategory')" /></SelectTrigger>
              <SelectContent>
                <SelectItem v-for="category in categories" :key="category.id" :value="category.id">{{ category.name }}</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div class="space-y-2">
            <Label>{{ t('admin.products.recipeOutputSKU') }} <span class="text-destructive" aria-hidden="true">*</span></Label>
            <Input v-model="form.sku" :placeholder="t('admin.products.skuCodePlaceholder')" required />
          </div>
          <div class="space-y-2">
            <Label>{{ t('admin.products.recipeSellingPrice') }}</Label>
            <Input v-model.number="form.sellingPrice" type="number" min="0" step="any" />
          </div>
        </div>

        <DialogFooter>
          <Button variant="outline" :disabled="saving" @click="formOpen = false">{{ t('admin.shared.cancel') }}</Button>
          <Button v-if="formStep === 'product'" variant="outline" :disabled="saving" @click="formStep = 'recipe'">{{ t('admin.products.recipeBack') }}</Button>
          <Button v-if="formStep === 'recipe'" :disabled="saving" @click="continueToProduct">{{ t('admin.products.recipeNext') }}</Button>
          <Button v-else :disabled="saving" @click="saveRecipe">{{ saving ? t('admin.shared.saving') : t('admin.shared.save') }}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
    <ProductImportDialog :open="importOpen" mode="recipes" @update:open="onImportOpenChange" />
  </div>
</template>
