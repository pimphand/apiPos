<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import Button from '@/components/ui/button/Button.vue';
import Input from '@/components/ui/input/Input.vue';
import Label from '@/components/ui/label/Label.vue';
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
} from '@/components/ui/dialog';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select';
import { useLocaleStore } from '@/stores/locale';
import { formatCurrency } from '@/lib/utils';
import { paymentMethodLabelKey } from '@/lib/paymentMethodLabel';
import { isNonCashOverpayment } from '@/lib/splitPayment';
import { Textarea } from '@/components/ui/textarea';
import type { Customer } from '@/types';

/**
 * Payment dialog for the POS. Collects customer / payment method /
 * amount paid and lets the parent handle the actual sale (the parent owns the
 * cart, shift state and services). Local input state resets each time the
 * dialog opens; `grandTotal` comes from the parent so the change/insufficient
 * preview always matches the cart.
 */
const props = defineProps<{
  open: boolean;
  customers: Customer[];
  grandTotal: number;
  description?: string;
  enabledMethods: string[];
  processing?: boolean;
  gatewayAvailable?: boolean;
  readOnlySale?: boolean;
  customerName: string; // v-model — '' means walk-in
}>();

const emit = defineEmits<{
  'update:open': [value: boolean];
  'update:customerName': [value: string];
  cancel: [];
  submit: [
    payload: { customer_name: string; payment_method: string; amount_paid: number; payments: { payment_method: string; amount: number }[]; notes: string }
  ];
}>();

const t = useLocaleStore().t;
const manualMethods = computed(() => props.enabledMethods.filter((method) => ['CASH', 'CARD', 'BANK_TRANSFER', 'OTHER'].includes(method)));

const paymentMethod = ref('CASH');
const amountPaid = ref(0);
const orderNotes = ref('');
const tenders = ref<{ payment_method: string; amount: number }[]>([]);
const splitPayment = ref(false);

/** Quick-cash buttons: denominations ADD UP (like counting the notes handed
 * over). 'Uang Pas' sets the exact grand total. */
const QUICK_CASH = [10000, 20000, 50000, 100000] as const;
const fmtId = (n: number) => new Intl.NumberFormat('id-ID').format(n);

// Local view-model for the customer name input (props are read-only).
const customerName = computed({
  get: () => props.customerName,
  set: (v: string) => emit('update:customerName', v),
});

const collectedAmount = computed(() => tenders.value.reduce((sum, tender) => sum + tender.amount, 0) + amountPaid.value);
const change = computed(() => Math.max(0, collectedAmount.value - props.grandTotal));
const remaining = computed(() => Math.max(0, props.grandTotal - collectedAmount.value));
const splitNonCashOverpayment = computed(() => splitPayment.value
  && isNonCashOverpayment(tenders.value, paymentMethod.value, amountPaid.value, props.grandTotal));

// Reset inputs every time the dialog opens.
watch(
  () => props.open,
  (open) => {
    if (open) {
      const firstMethod = props.enabledMethods.includes('CASH')
        ? 'CASH'
        : props.enabledMethods.find((method) => method !== 'QRIS') || (props.enabledMethods.includes('QRIS') ? 'MIDTRANS' : 'CASH');
      paymentMethod.value = firstMethod;
      amountPaid.value = 0;
      tenders.value = [];
      splitPayment.value = false;
      orderNotes.value = '';
    }
  }
);

// Ensure amountPaid is always a number (Input component may not propagate type="number")
function setAmountPaid(value: string | number) {
  amountPaid.value = Number(value) || 0;
}

/** Add a quick-cash denomination to the tendered amount (counting cash). */
function addQuickCash(note: number) {
  amountPaid.value = (Number(amountPaid.value) || 0) + note;
}

/** 'Uang Pas': tendered amount = the exact grand total. */
function payExact() {
  amountPaid.value = Math.max(0, props.grandTotal - tenders.value.reduce((sum, tender) => sum + tender.amount, 0));
}

function addTender() {
  if (amountPaid.value <= 0 || paymentMethod.value === 'MIDTRANS') return;
  tenders.value.push({ payment_method: paymentMethod.value, amount: amountPaid.value });
  amountPaid.value = 0;
}

function startSplitPayment() {
  splitPayment.value = true;
  if (paymentMethod.value === 'MIDTRANS') paymentMethod.value = manualMethods.value[0] || 'CASH';
}

function useSinglePayment() {
  splitPayment.value = false;
  tenders.value = [];
}

function cancel() {
  emit('cancel');
}

function submit() {
  if (props.processing || splitNonCashOverpayment.value || (paymentMethod.value !== 'MIDTRANS' && collectedAmount.value < props.grandTotal)) return;
  const payments = [...tenders.value, ...(amountPaid.value > 0 ? [{ payment_method: paymentMethod.value, amount: amountPaid.value }] : [])];
  const totalPaid = payments.reduce((sum, tender) => sum + tender.amount, 0);
  emit('submit', {
    customer_name: customerName.value.trim(),
    payment_method: props.readOnlySale || paymentMethod.value === 'MIDTRANS' ? paymentMethod.value : payments.length > 1 ? 'SPLIT' : payments[0]?.payment_method || paymentMethod.value,
    amount_paid: paymentMethod.value === 'MIDTRANS' ? 0 : totalPaid,
    payments: props.readOnlySale || paymentMethod.value === 'MIDTRANS' ? [] : payments,
    notes: orderNotes.value.trim(),
  });
}
</script>

<template>
  <Dialog :open="open" @update:open="(v) => emit('update:open', v)">
    <DialogContent class="sm:max-w-md">
      <DialogHeader>
        <DialogTitle>{{ t('admin.pos.paymentTitle') }}</DialogTitle>
        <DialogDescription>{{ description || t('admin.pos.paymentDescription') }}</DialogDescription>
      </DialogHeader>

      <div class="space-y-4">
        <div v-if="!readOnlySale" class="space-y-2">
          <Label>{{ t('admin.pos.customer') }}</Label>
          <Input
            v-model="customerName"
            list="pos-customer-suggestions"
            :placeholder="t('admin.pos.customerNamePlaceholder')"
          />
          <datalist id="pos-customer-suggestions">
            <option v-for="c in customers" :key="c.id" :value="c.name" />
          </datalist>
        </div>

        <Button
          v-if="!splitPayment && !readOnlySale && manualMethods.length > 1"
          variant="outline"
          size="sm"
          class="w-full"
          @click="startSplitPayment"
        >
          {{ t('admin.pos.splitPayment') }}
        </Button>

        <div v-if="splitPayment" class="flex items-start justify-between gap-3 rounded-md border bg-muted/40 p-3">
          <div class="space-y-1">
            <p class="text-sm font-medium">{{ t('admin.pos.splitPayment') }}</p>
            <p class="text-xs text-muted-foreground">{{ t('admin.pos.splitPaymentHint') }}</p>
          </div>
          <Button variant="ghost" size="sm" class="shrink-0" @click="useSinglePayment">
            {{ t('admin.pos.singlePayment') }}
          </Button>
        </div>

        <div v-if="tenders.length" class="space-y-1 rounded-md border p-2">
          <div v-for="(tender, index) in tenders" :key="`${tender.payment_method}-${index}`" class="flex items-center justify-between text-sm">
            <span>{{ t(`admin.payments.${paymentMethodLabelKey(tender.payment_method)}`) }}</span>
            <span class="tabular-nums">{{ formatCurrency(tender.amount) }}</span>
            <Button variant="ghost" size="sm" class="h-7 px-2" @click="tenders.splice(index, 1)">{{ t('admin.pos.remove') }}</Button>
          </div>
        </div>

        <div class="space-y-2">
          <Label>{{ t('admin.pos.paymentMethod') }}</Label>
          <Select v-model="paymentMethod">
            <SelectTrigger class="w-full"><SelectValue /></SelectTrigger>
            <SelectContent>
              <SelectItem
                v-for="method in manualMethods"
                :key="method"
                :value="method"
              >
                {{ t(`admin.payments.${paymentMethodLabelKey(method)}`) }}
              </SelectItem>
              <SelectItem v-if="!splitPayment && enabledMethods.includes('QRIS') && gatewayAvailable" value="MIDTRANS">
                {{ t('admin.payments.qris') }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>

        <div class="rounded-lg bg-muted p-4 text-center">
          <div class="text-sm text-muted-foreground">{{ t('admin.pos.grandTotal') }}</div>
          <div class="text-2xl font-bold tabular-nums">{{ formatCurrency(grandTotal) }}</div>
        </div>

        <div v-if="paymentMethod !== 'MIDTRANS'" class="space-y-2">
          <Label>{{ t('admin.pos.amountPaid') }}</Label>
          <Input
            v-model="amountPaid"
            type="number"
            min="0"
            placeholder="0"
            class="text-lg h-11 tabular-nums"
            @update:modelValue="setAmountPaid"
          />

          <!-- Quick cash shortcuts: denominations add up like counting notes. -->
          <div v-if="paymentMethod === 'CASH'" class="space-y-1.5 pt-1">
            <Button
              variant="outline"
              size="sm"
              class="h-8 w-full font-semibold"
              @click="payExact"
            >
              {{ t('admin.pos.exactCash') }}
            </Button>
            <div class="grid grid-cols-4 gap-1.5">
              <Button
                v-for="note in QUICK_CASH"
                :key="note"
                variant="outline"
                size="sm"
                class="h-8 px-0 tabular-nums"
                @click="addQuickCash(note)"
              >
                {{ fmtId(note) }}
              </Button>
            </div>
          </div>
          <Button v-if="splitPayment" variant="outline" size="sm" class="w-full" :disabled="amountPaid <= 0 || splitNonCashOverpayment" @click="addTender">
            {{ t('admin.pos.addTender') }}
          </Button>
        </div>
        <p v-else class="rounded-lg border bg-muted/40 p-3 text-sm text-muted-foreground">
          {{ t('admin.pos.midtransHint') }}
        </p>

        <div v-if="!readOnlySale" class="space-y-2">
          <Label>{{ t('admin.pos.orderNotes') }}</Label>
          <Textarea
            v-model="orderNotes"
            rows="2"
            :placeholder="t('admin.pos.orderNotesPlaceholder')"
            class="text-sm"
          />
        </div>

        <div v-if="splitPayment" class="rounded-md bg-muted/40 px-3 py-2 text-sm">
          <div class="flex justify-between">
            <span class="text-muted-foreground">{{ t('admin.pos.paymentReceived') }}</span>
            <span class="font-medium tabular-nums">{{ formatCurrency(collectedAmount) }}</span>
          </div>
          <div v-if="remaining > 0" class="mt-1 flex justify-between font-medium">
            <span>{{ t('admin.pos.remaining') }}</span>
            <span class="tabular-nums">{{ formatCurrency(remaining) }}</span>
          </div>
          <div v-else class="mt-1 flex justify-between font-medium text-emerald-600">
            <span>{{ t('admin.pos.change') }}</span>
            <span class="tabular-nums">{{ formatCurrency(change) }}</span>
          </div>
          <p v-if="splitNonCashOverpayment" class="mt-2 text-xs text-destructive">
            {{ t('admin.pos.splitNonCashOverpayment') }}
          </p>
        </div>
        <div
          v-else-if="paymentMethod !== 'MIDTRANS' && collectedAmount > 0 && collectedAmount < grandTotal"
          class="text-center text-destructive font-medium"
        >
          {{ t('admin.pos.insufficient') }}
        </div>
        <div v-else-if="paymentMethod !== 'MIDTRANS' && collectedAmount === 0" class="text-center text-muted-foreground text-sm">
          {{ t('admin.pos.inputAmountToSeeChange') }}
        </div>
        <div v-else-if="paymentMethod !== 'MIDTRANS'" class="text-center text-emerald-600 font-medium">
          {{ t('admin.pos.change') }}: {{ formatCurrency(change) }}
        </div>
      </div>

      <DialogFooter>
        <Button variant="outline" @click="cancel">{{ t('admin.shared.cancel') }}</Button>
        <Button :disabled="processing || splitNonCashOverpayment || (paymentMethod !== 'MIDTRANS' && collectedAmount < grandTotal) || (paymentMethod === 'MIDTRANS' && !gatewayAvailable)" @click="submit">
          {{ processing ? t('admin.pos.processing') : t('admin.pos.pay') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
