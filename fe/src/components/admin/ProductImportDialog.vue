<script setup lang="ts">
import { ref, computed } from 'vue';
import { productService } from '@/services/product';
import { useUiStore } from '@/stores/ui';
import { useLocaleStore } from '@/stores/locale';
import { apiMessage } from '@/lib/apiError';
import { isNativeFileDialogAvailable, pickImportFile } from '@/lib/platform';
import { z } from 'zod';
import type { ImportPreview, ImportResult } from '@/types';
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
const preview = ref<ImportPreview | null>(null);
const duplicateMode = ref<'skip' | 'update' | 'cancel'>('skip');

// Desktop builds use the OS file dialog; the browser keeps the file input.
const nativeDialog = isNativeFileDialogAvailable();

const importFileSchema = z.object({
  name: z.string().refine((name) => ['.csv', '.xlsx'].some((extension) => name.toLowerCase().endsWith(extension))),
  size: z.number().max(10 * 1024 * 1024),
});
const isValid = computed(() => !!file.value && importFileSchema.safeParse({ name: file.value.name, size: file.value.size }).success);
const modeActions = {
  products: {
    title: 'admin.products.importTitle', description: 'admin.products.importDescription',
    templateHint: 'admin.products.importTemplateHint', dragDrop: 'admin.products.importDragDrop',
    dragDropHint: 'admin.products.importDragDropHint', button: 'admin.products.importButton',
    success: 'admin.products.importSuccess', partial: 'admin.products.importPartial', failed: 'admin.products.importFailed',
    download: () => productService.downloadSample(), preview: (selectedFile: File) => productService.previewProducts(selectedFile),
  },
  ingredients: {
    title: 'admin.products.ingredientImportTitle', description: 'admin.products.ingredientImportDescription',
    templateHint: 'admin.products.ingredientImportTemplateHint', dragDrop: 'admin.products.ingredientImportDragDrop',
    dragDropHint: 'admin.products.ingredientImportDragDropHint', button: 'admin.products.ingredientImportButton',
    success: 'admin.products.ingredientImportSuccess', partial: 'admin.products.ingredientImportPartial', failed: 'admin.products.ingredientImportFailed',
    download: () => productService.downloadIngredientSample(), preview: (selectedFile: File) => productService.previewIngredients(selectedFile),
  },
  recipes: {
    title: 'admin.products.recipeImportTitle', description: 'admin.products.recipeImportDescription',
    templateHint: 'admin.products.recipeImportTemplateHint', dragDrop: 'admin.products.recipeImportDragDrop',
    dragDropHint: 'admin.products.recipeImportDragDropHint', button: 'admin.products.recipeImportButton',
    success: 'admin.products.recipeImportSuccess', partial: 'admin.products.recipeImportPartial', failed: 'admin.products.recipeImportFailed',
    download: () => productService.downloadRecipeSample(), import: (selectedFile: File) => productService.importRecipes(selectedFile),
  },
} as const;
const text = computed(() => {
  const mode = modeActions[props.mode];
  return {
    title: t(mode.title), description: t(mode.description), templateHint: t(mode.templateHint),
    dragDrop: t(mode.dragDrop), dragDropHint: t(mode.dragDropHint), button: t(mode.button),
  };
});

function importStatusText(status: string): string {
  const key: Record<string, string> = {
    valid: 'admin.products.importStatusValid',
    invalid: 'admin.products.importStatusInvalid',
    exists: 'admin.products.importStatusExists',
    duplicate_in_file: 'admin.products.importStatusDuplicate',
  };
  return key[status] ? t(key[status]) : status;
}

function onFileChange(e: Event) {
  const input = e.target as HTMLInputElement;
  file.value = input.files?.[0] ?? null;
  result.value = null;
  preview.value = null;
}

async function pickWithDialog() {
  if (!nativeDialog) return;
  const picked = await pickImportFile();
  if (picked) {
    file.value = picked;
    result.value = null;
    preview.value = null;
  }
}

async function downloadSample() {
  try {
    await modeActions[props.mode].download();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  }
}

async function doImport() {
  const selectedFile = file.value;
  if (!selectedFile || !isValid.value) return;
  uploading.value = true;
  result.value = null;
  try {
    const mode = modeActions[props.mode];
    if (props.mode !== 'recipes') {
      preview.value = props.mode === 'ingredients'
        ? await productService.previewIngredients(selectedFile)
        : await productService.previewProducts(selectedFile);
      return;
    }
    const res = await productService.importRecipes(selectedFile);
    result.value = res;
    if (res.failed === 0 && res.imported > 0) {
      ui.addToast('success', t(mode.success, { count: res.imported }));
    } else if (res.imported > 0) {
      ui.addToast('warning', t(mode.partial, { imported: res.imported, failed: res.failed }));
    } else {
      ui.addToast('error', t(mode.failed));
    }
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    uploading.value = false;
  }
}

async function commitImport() {
  const selectedFile = file.value;
  if (!selectedFile || !preview.value || preview.value.failed > 0 || duplicateMode.value === 'cancel') return;
  uploading.value = true;
  try {
    const res = props.mode === 'ingredients'
      ? await productService.importIngredients(selectedFile, duplicateMode.value)
      : await productService.importProducts(selectedFile, duplicateMode.value);
    result.value = res;
    preview.value = null;
    ui.addToast('success', t(props.mode === 'ingredients' ? 'admin.products.ingredientImportSuccess' : 'admin.products.importSuccess', { count: res.imported }));
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    uploading.value = false;
  }
}

function close() {
  file.value = null;
  result.value = null;
  preview.value = null;
  emit('update:open', false);
}

function onDrop(e: DragEvent) {
  const f = e.dataTransfer?.files?.[0];
  if (f) {
    file.value = f;
    result.value = null;
    preview.value = null;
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

        <div v-if="preview" class="space-y-3 rounded-lg border bg-muted/30 p-4">
          <div class="flex flex-wrap gap-4 text-sm">
            <span>{{ t('admin.products.importTotal') }}: <strong>{{ preview.total }}</strong></span>
            <span>{{ t('admin.products.importPreviewValid') }}: <strong>{{ preview.valid }}</strong></span>
            <span v-if="preview.failed" class="text-destructive">{{ t('admin.products.importFailedCount') }}: <strong>{{ preview.failed }}</strong></span>
          </div>
          <p v-if="preview.duplicate_skus.length" class="text-sm text-destructive">{{ t('admin.products.importDuplicateFile') }}: {{ preview.duplicate_skus.join(', ') }}</p>
          <p v-if="preview.existing_skus.length" class="text-sm">{{ t('admin.products.importExisting') }}: {{ preview.existing_skus.join(', ') }}</p>
          <p v-if="preview.stock_overwrite_count" class="text-sm text-amber-700">{{ t('admin.products.importStockWarning', { count: preview.stock_overwrite_count }) }}</p>
          <div class="max-h-48 overflow-y-auto">
            <Table>
              <TableHeader><TableRow><TableHead>{{ t('admin.products.importRow') }}</TableHead><TableHead>SKU</TableHead><TableHead>{{ t('admin.products.importStatus') }}</TableHead></TableRow></TableHeader>
              <TableBody>
                <TableRow v-for="row in preview.rows" :key="row.row">
                  <TableCell>{{ row.row }}</TableCell><TableCell>{{ row.sku }}</TableCell>
                  <TableCell :class="row.status === 'invalid' ? 'text-destructive' : ''">{{ row.message || importStatusText(row.status) }}</TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </div>
          <div v-if="preview.existing_skus.length || preview.duplicate_skus.length" class="space-y-2">
            <p class="text-sm font-medium">{{ t('admin.products.importDuplicateMode') }}</p>
            <label class="flex items-center gap-2 text-sm"><input v-model="duplicateMode" type="radio" value="skip">{{ t('admin.products.importSkipDuplicates') }}</label>
            <label class="flex items-center gap-2 text-sm"><input v-model="duplicateMode" type="radio" value="update">{{ t('admin.products.importUpdateDuplicates') }}</label>
            <label class="flex items-center gap-2 text-sm"><input v-model="duplicateMode" type="radio" value="cancel">{{ t('admin.products.importCancel') }}</label>
          </div>
        </div>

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
        <Button v-if="!preview || props.mode === 'recipes'" :disabled="!isValid || uploading" @click="doImport">
          {{ uploading ? t('admin.shared.saving') : (props.mode === 'recipes' ? text.button : t('admin.products.importPreviewButton')) }}
        </Button>
        <Button v-else :disabled="uploading || preview.failed > 0 || duplicateMode === 'cancel'" @click="commitImport">
          {{ uploading ? t('admin.shared.saving') : t('admin.products.importCommitButton') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
