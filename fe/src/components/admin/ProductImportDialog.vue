<script setup lang="ts">
import { ref, computed } from 'vue';
import { productService } from '@/services/product';
import { useUiStore } from '@/stores/ui';
import { useLocaleStore } from '@/stores/locale';
import { apiMessage } from '@/lib/apiError';
import { isNativeFileDialogAvailable, pickImportFile } from '@/lib/platform';
import type { ImportResult } from '@/types';
import Button from '@/components/ui/button/Button.vue';
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from '@/components/ui/dialog';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';

const props = withDefaults(defineProps<{ open: boolean; mode?: 'products' | 'ingredients' | 'recipes' }>(), { mode: 'products' });
const emit = defineEmits<{ 'update:open': [value: boolean] }>();

const ui = useUiStore();
const t = useLocaleStore().t;

const file = ref<File | null>(null);
const uploading = ref(false);
const result = ref<ImportResult | null>(null);

// Desktop builds use the OS file dialog; the browser keeps the file input.
const nativeDialog = isNativeFileDialogAvailable();

const isValid = computed(() => {
  if (!file.value || file.value.size > 10 * 1024 * 1024) return false;
  return ['.csv', '.xlsx'].some((extension) => file.value?.name.toLowerCase().endsWith(extension));
});
const text = computed(() => props.mode === 'recipes' ? {
  title: t('admin.products.recipeImportTitle'),
  description: t('admin.products.recipeImportDescription'),
  templateHint: t('admin.products.recipeImportTemplateHint'),
  dragDrop: t('admin.products.recipeImportDragDrop'),
  dragDropHint: t('admin.products.recipeImportDragDropHint'),
  button: t('admin.products.recipeImportButton'),
} : props.mode === 'ingredients' ? {
  title: t('admin.products.ingredientImportTitle'),
  description: t('admin.products.ingredientImportDescription'),
  templateHint: t('admin.products.ingredientImportTemplateHint'),
  dragDrop: t('admin.products.ingredientImportDragDrop'),
  dragDropHint: t('admin.products.ingredientImportDragDropHint'),
  button: t('admin.products.ingredientImportButton'),
} : {
  title: t('admin.products.importTitle'),
  description: t('admin.products.importDescription'),
  templateHint: t('admin.products.importTemplateHint'),
  dragDrop: t('admin.products.importDragDrop'),
  dragDropHint: t('admin.products.importDragDropHint'),
  button: t('admin.products.importButton'),
});

function onFileChange(e: Event) {
  const input = e.target as HTMLInputElement;
  file.value = input.files?.[0] ?? null;
  result.value = null;
}

async function pickWithDialog() {
  if (!nativeDialog) return;
  const picked = await pickImportFile();
  if (picked) {
    file.value = picked;
    result.value = null;
  }
}

async function downloadSample() {
  try {
    if (props.mode === 'recipes') await productService.downloadRecipeSample();
    else if (props.mode === 'ingredients') await productService.downloadIngredientSample();
    else await productService.downloadSample();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  }
}

async function doImport() {
  if (!file.value) return;
  uploading.value = true;
  result.value = null;
  try {
    const res = props.mode === 'recipes'
      ? await productService.importRecipes(file.value)
      : props.mode === 'ingredients'
        ? await productService.importIngredients(file.value)
        : await productService.importProducts(file.value);
    result.value = res;
    if (res.failed === 0 && res.imported > 0) {
      ui.addToast('success', props.mode === 'recipes'
        ? t('admin.products.recipeImportSuccess', { count: res.imported })
        : props.mode === 'ingredients'
          ? t('admin.products.ingredientImportSuccess', { count: res.imported })
          : t('admin.products.importSuccess', { count: res.imported }));
    } else if (res.imported > 0) {
      ui.addToast('warning', props.mode === 'recipes'
        ? t('admin.products.recipeImportPartial', { imported: res.imported, failed: res.failed })
        : props.mode === 'ingredients'
          ? t('admin.products.ingredientImportPartial', { imported: res.imported, failed: res.failed })
          : t('admin.products.importPartial', { imported: res.imported, failed: res.failed }));
    } else {
      ui.addToast('error', props.mode === 'recipes'
        ? t('admin.products.recipeImportFailed')
        : props.mode === 'ingredients' ? t('admin.products.ingredientImportFailed') : t('admin.products.importFailed'));
    }
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    uploading.value = false;
  }
}

function close() {
  file.value = null;
  result.value = null;
  emit('update:open', false);
}

function onDrop(e: DragEvent) {
  const f = e.dataTransfer?.files?.[0];
  if (f) {
    file.value = f;
    result.value = null;
  }
}
</script>

<template>
  <Dialog :open="props.open" @update:open="close">
    <DialogContent class="sm:max-w-lg">
      <DialogHeader>
        <DialogTitle>{{ text.title }}</DialogTitle>
        <DialogDescription>{{ text.description }}</DialogDescription>
      </DialogHeader>

      <div class="space-y-4">
        <!-- Download sample -->
        <div class="flex items-center gap-2 text-sm">
          <span class="text-muted-foreground">{{ text.templateHint }}</span>
          <Button variant="link" class="h-auto p-0 text-sm" @click="downloadSample">
            {{ t('admin.products.importDownloadSample') }}
          </Button>
        </div>

        <!-- Drop zone / file input -->
        <div
          class="relative flex flex-col items-center justify-center rounded-lg border-2 border-dashed p-8 text-center transition-colors hover:border-primary/50"
          :class="file ? 'border-primary/30 bg-primary/5' : 'border-muted-foreground/25'"
          @dragover.prevent
          @drop.prevent="onDrop"
          @click="pickWithDialog"
        >
          <input
            v-if="!nativeDialog"
            type="file"
            accept=".csv,.xlsx"
            class="absolute inset-0 cursor-pointer opacity-0"
            @change="onFileChange"
          />
          <div v-if="file" class="space-y-1">
            <p class="font-medium text-sm">{{ file.name }}</p>
            <p class="text-xs text-muted-foreground">{{ (file.size / 1024).toFixed(1) }} KB</p>
          </div>
          <div v-else class="space-y-1 text-muted-foreground">
            <p class="text-sm font-medium">{{ text.dragDrop }}</p>
            <p class="text-xs">{{ text.dragDropHint }}</p>
          </div>
        </div>
        <p v-if="file && !isValid" class="text-sm text-destructive">{{ t('admin.products.importFileValidation') }}</p>

        <!-- Results -->
        <div v-if="result" class="rounded-lg border bg-muted/30 p-4 space-y-3">
          <div class="flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
            <span>{{ t('admin.products.importTotal') }}: <strong>{{ result.total }}</strong></span>
            <span class="text-green-600">{{ t('admin.products.imported') }}: <strong>{{ result.imported }}</strong></span>
            <span v-if="result.failed > 0" class="text-destructive">{{ t('admin.products.importFailedCount') }}: <strong>{{ result.failed }}</strong></span>
          </div>

          <div v-if="result.errors?.length" class="max-h-48 overflow-y-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead class="w-16">{{ t('admin.products.importRow') }}</TableHead>
                  <TableHead>{{ t('admin.products.importError') }}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                <TableRow v-for="err in result.errors" :key="err.row">
                  <TableCell class="tabular-nums">{{ err.row }}</TableCell>
                  <TableCell class="text-destructive text-sm">{{ err.msg }}</TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </div>
        </div>
      </div>

      <DialogFooter>
        <Button variant="outline" @click="close">{{ t('admin.shared.cancel') }}</Button>
        <Button :disabled="!isValid || uploading" @click="doImport">
          {{ uploading ? t('admin.shared.saving') : text.button }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
