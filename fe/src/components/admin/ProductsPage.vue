<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { useAuthStore } from '@/stores/auth';
import { useLocaleStore } from '@/stores/locale';
import { can } from '@/lib/rbac';
import DashboardShell from '@/components/layout/DashboardShell.vue';
import ProductsTab from '@/components/admin/ProductsTab.vue';
import IngredientsTab from '@/components/admin/IngredientsTab.vue';
import CategoriesTab from '@/components/admin/CategoriesTab.vue';
import RecipesTab from '@/components/admin/RecipesTab.vue';

type Tab = 'ingredients' | 'categories' | 'products' | 'recipes';
const props = defineProps<{ initialTab?: Tab }>();
const authStore = useAuthStore();
const t = useLocaleStore().t;
const activeTab = ref<Tab>(props.initialTab ?? 'products');
const canReadProducts = computed(() => can(authStore.currentUser, 'products.read'));
const canCreateProducts = computed(() => can(authStore.currentUser, 'products.create'));
const canUpdateProducts = computed(() => can(authStore.currentUser, 'products.update'));
const canDeleteProducts = computed(() => can(authStore.currentUser, 'products.delete'));
const canReadCategories = computed(() => can(authStore.currentUser, 'categories.read'));
const canReadAny = computed(() => canReadProducts.value || canReadCategories.value);

watch([canReadProducts, canReadCategories], () => {
  if (!authStore.currentUser) return;
  if (activeTab.value === 'categories' && !canReadCategories.value) activeTab.value = 'products';
  if (activeTab.value !== 'categories' && !canReadProducts.value && canReadCategories.value) activeTab.value = 'categories';
}, { immediate: true });

</script>

<template>
  <DashboardShell>
    <div v-if="canReadAny" class="flex flex-col gap-4">
      <div role="tablist" class="flex gap-1 border-b" :aria-label="t('admin.products.title')">
        <button
          v-if="canReadProducts"
          type="button"
          role="tab"
          :aria-selected="activeTab === 'ingredients'"
          :class="['px-4 py-2 text-sm border-b-2', activeTab === 'ingredients' ? 'border-primary text-foreground' : 'border-transparent text-muted-foreground']"
          @click="activeTab = 'ingredients'"
        >{{ t('admin.products.ingredientsTab') }}</button>
        <button
          v-if="canReadCategories"
          type="button"
          role="tab"
          :aria-selected="activeTab === 'categories'"
          :class="['px-4 py-2 text-sm border-b-2', activeTab === 'categories' ? 'border-primary text-foreground' : 'border-transparent text-muted-foreground']"
          @click="activeTab = 'categories'"
        >{{ t('admin.products.categoryTab') }}</button>
        <button
          v-if="canReadProducts"
          type="button"
          role="tab"
          :aria-selected="activeTab === 'products'"
          :class="['px-4 py-2 text-sm border-b-2', activeTab === 'products' ? 'border-primary text-foreground' : 'border-transparent text-muted-foreground']"
          @click="activeTab = 'products'"
        >{{ t('admin.products.productsTab') }}</button>
        <button
          v-if="canReadProducts"
          type="button"
          role="tab"
          :aria-selected="activeTab === 'recipes'"
          :class="['px-4 py-2 text-sm border-b-2', activeTab === 'recipes' ? 'border-primary text-foreground' : 'border-transparent text-muted-foreground']"
          @click="activeTab = 'recipes'"
        >{{ t('admin.products.recipesTab') }}</button>
      </div>

      <IngredientsTab v-if="activeTab === 'ingredients' && canReadProducts" />
      <CategoriesTab v-else-if="activeTab === 'categories' && canReadCategories" />
      <ProductsTab v-else-if="activeTab === 'products' && canReadProducts" />
      <RecipesTab v-else-if="activeTab === 'recipes' && canReadProducts" :can-create="canCreateProducts" :can-update="canUpdateProducts" :can-delete="canDeleteProducts" />
    </div>
    <div v-else class="flex flex-col items-center justify-center py-24 text-center bg-card rounded-xl border">
      <h3 class="text-xl font-semibold">{{ t('admin.shared.accessRestricted') }}</h3>
      <p class="text-muted-foreground mt-2 max-w-sm">{{ t('admin.shared.noPermission', { action: t('admin.products.noPermissionAction') }) }}</p>
    </div>
  </DashboardShell>
</template>
