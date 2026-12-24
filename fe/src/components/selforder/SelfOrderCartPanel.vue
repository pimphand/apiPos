<script setup lang="ts">
import Button from '@/components/ui/button/Button.vue';
import Input from '@/components/ui/input/Input.vue';
import { formatCurrency } from '@/lib/utils';
import { useLocaleStore } from '@/stores/locale';

interface CartLine {
  product_id: string;
  product_name: string;
  sku_id: string;
  sku_code: string;
  variant_label: string;
  unit_price: number;
  quantity: number;
}

const { cart, subtotal, serviceCharge, tax, total, submitting, orderError } = defineProps<{
  cart: CartLine[];
  subtotal: number;
  serviceCharge: number;
  tax: number;
  total: number;
  submitting: boolean;
  orderError: string;
}>();
const customerName = defineModel<string>('customerName', { required: true });
const notes = defineModel<string>('notes', { required: true });
const emit = defineEmits<{
  changeQty: [line: CartLine, delta: number];
  submit: [];
}>();

const t = useLocaleStore().t;
</script>

<template>
  <div v-if="cart.length === 0" class="py-8 text-center text-sm text-muted-foreground">
    {{ t('selfOrder.emptyCart') }}
  </div>
  <div v-else class="space-y-2">
    <div v-for="line in cart" :key="line.sku_id || line.product_id" class="flex items-center justify-between gap-2 text-sm">
      <div class="min-w-0">
        <p class="truncate font-medium">{{ line.product_name }}</p>
        <p v-if="line.variant_label" class="truncate text-xs text-muted-foreground">{{ line.variant_label }}</p>
        <p class="text-xs tabular-nums">{{ formatCurrency(line.unit_price) }} × {{ line.quantity }}</p>
      </div>
      <div class="flex shrink-0 items-center gap-1">
        <Button size="sm" variant="outline" class="h-7 w-7 px-0" @click="emit('changeQty', line, -1)">−</Button>
        <span class="w-6 text-center tabular-nums">{{ line.quantity }}</span>
        <Button size="sm" variant="outline" class="h-7 w-7 px-0" @click="emit('changeQty', line, 1)">+</Button>
      </div>
    </div>

    <div class="space-y-1 border-t pt-2 text-sm">
      <div class="flex justify-between"><span class="text-muted-foreground">{{ t('selfOrder.subtotal') }}</span><span class="tabular-nums">{{ formatCurrency(subtotal) }}</span></div>
      <div v-if="serviceCharge > 0" class="flex justify-between"><span class="text-muted-foreground">{{ t('selfOrder.serviceCharge') }}</span><span class="tabular-nums">{{ formatCurrency(serviceCharge) }}</span></div>
      <div class="flex justify-between"><span class="text-muted-foreground">{{ t('selfOrder.tax') }}</span><span class="tabular-nums">{{ formatCurrency(tax) }}</span></div>
      <div class="flex justify-between font-bold"><span>{{ t('selfOrder.total') }}</span><span class="tabular-nums">{{ formatCurrency(total) }}</span></div>
    </div>

    <div class="space-y-2 pt-1">
      <Input v-model="customerName" :placeholder="t('selfOrder.customerNamePlaceholder')" class="h-9" />
      <Input v-model="notes" :placeholder="t('selfOrder.notesPlaceholder')" class="h-9" />
    </div>

    <p v-if="orderError" class="text-xs text-destructive">{{ orderError }}</p>

    <Button class="w-full" :disabled="cart.length === 0 || submitting" @click="emit('submit')">
      {{ submitting ? t('selfOrder.submitting') : t('selfOrder.submitOrder') }} · {{ formatCurrency(total) }}
    </Button>
  </div>
</template>
