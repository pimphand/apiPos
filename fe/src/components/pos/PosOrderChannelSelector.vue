<script setup lang="ts">
import { computed } from 'vue';
import { useLocaleStore } from '@/stores/locale';
import type { OrderChannel, Table } from '@/types';

const props = defineProps<{
  modelValue: OrderChannel;
  tables?: Table[];
  tableId?: string;
  disabled?: boolean;
}>();

const emit = defineEmits<{
  'update:modelValue': [value: OrderChannel];
  'update:tableId': [value: string];
}>();

const t = useLocaleStore().t;
</script>

<template>
  <div class="flex flex-wrap items-center gap-2">
    <label class="flex items-center gap-2 text-sm">
      <span class="text-muted-foreground">{{ t('orderChannel.title') }}</span>
      <select class="h-9 rounded-md border bg-background px-2" :value="modelValue" :disabled="disabled" @change="emit('update:modelValue', ($event.target as HTMLSelectElement).value as OrderChannel)">
        <option value="dinein">{{ t('orderChannel.dineIn') }}</option>
        <option value="takeaway">{{ t('orderChannel.takeAway') }}</option>
        <option value="delivery">{{ t('orderChannel.delivery') }}</option>
        <option value="other">{{ t('orderChannel.other') }}</option>
      </select>
    </label>
    <label v-if="modelValue === 'dinein'" class="flex items-center gap-2 text-sm">
      <span class="text-muted-foreground">{{ t('admin.tables.title') }}</span>
      <select class="h-9 min-w-28 rounded-md border bg-background px-2" :value="tableId ?? ''" :disabled="disabled" required @change="emit('update:tableId', ($event.target as HTMLSelectElement).value)">
        <option value="">{{ t('admin.tables.selectTable') }}</option>
        <option v-for="table in tables ?? []" :key="table.id" :value="table.id">{{ table.code }}{{ table.name ? ` — ${table.name}` : '' }}</option>
      </select>
    </label>
  </div>
</template>
