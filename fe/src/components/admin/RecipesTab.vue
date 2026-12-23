<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { productService, type SKURecipe } from '@/services/product';
import { apiMessage } from '@/lib/apiError';
import { usePageGuard } from '@/composables/usePageGuard';
import { useLocaleStore } from '@/stores/locale';
import { useUiStore } from '@/stores/ui';
import type { Product, ProductSKU } from '@/types';
import Button from '@/components/ui/button/Button.vue';
import Input from '@/components/ui/input/Input.vue';
import PaginationBar from '@/components/ui/PaginationBar.vue';
import { Card, CardContent } from '@/components/ui/card';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';

const props = defineProps<{ canCreate: boolean }>();
const emit = defineEmits<{ createProduct: [] }>();
const { isReady, allowed } = usePageGuard('products.read');
const locale = useLocaleStore();
const t = locale.t;
const ui = useUiStore();

type RecipeOutput = { product: Product; sku: ProductSKU };
type RecipeRow = RecipeOutput & { recipe: SKURecipe; costPerProduct: number | null };

const outputs = ref<RecipeOutput[]>([]);
const rows = ref<RecipeRow[]>([]);
const ingredientCosts = ref(new Map<string, number>());
const loading = ref(false);
const pageLoading = ref(false);
const page = ref(1);
const perPage = 20;
const search = ref('');

const filteredOutputs = computed(() => {
  const term = search.value.trim().toLocaleLowerCase();
  if (!term) return outputs.value;
  return outputs.value.filter(({ product, sku }) =>
    `${product.name} ${sku.sku} ${sku.variant}`.toLocaleLowerCase().includes(term),
  );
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
        <Button variant="outline" :disabled="loading" @click="load">{{ t('admin.shared.refresh') }}</Button>
        <Button v-if="props.canCreate" @click="emit('createProduct')">{{ t('admin.products.newRecipeProduct') }}</Button>
      </div>
    </div>

    <Card>
      <CardContent class="flex flex-wrap items-end gap-3 pt-4">
        <div class="min-w-0 flex-1 space-y-1 sm:min-w-56">
          <Input v-model="search" :placeholder="t('admin.products.recipeSearchPlaceholder')" @keyup.enter="applySearch" />
        </div>
        <Button variant="outline" @click="applySearch">{{ t('admin.shared.search') }}</Button>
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
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-if="loading || pageLoading">
              <TableCell colspan="5" class="py-8 text-center text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell>
            </TableRow>
            <TableRow v-else-if="rows.length === 0">
              <TableCell colspan="5" class="py-8 text-center text-muted-foreground">{{ t('admin.products.noRecipes') }}</TableCell>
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
            </TableRow>
          </TableBody>
        </Table>
        <div class="flex justify-center py-4">
          <PaginationBar :page="page" :per-page="perPage" :total="filteredOutputs.length" @update:page="changePage" />
        </div>
      </CardContent>
    </Card>
  </div>
</template>
