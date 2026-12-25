<script setup lang="ts">
/**
 * /admin/settings — per-store settings: default tax + nota/struk format
 * (docs/pos-store-settings.md). Read for all store users; editable only by
 * admin & manager (backend enforces the same guard).
 */
import { ref, computed, watch } from 'vue';
import { settingsService } from '@/services/settings';
import { accountingService } from '@/services/accounting';
import type { PaymentGatewayAccountStatus } from '@/services/settings';
import { useUiStore } from '@/stores/ui';
import { useLocaleStore } from '@/stores/locale';
import { usePageGuard } from '@/composables/usePageGuard';
import { apiMessage } from '@/lib/apiError';
import type { AccountingAccount, StorePaymentMethodSetting, StoreSettings, StoreInfo } from '@/types';
import DashboardShell from '@/components/layout/DashboardShell.vue';
import Button from '@/components/ui/button/Button.vue';
import Input from '@/components/ui/input/Input.vue';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { Checkbox } from '@/components/ui/checkbox';
import { Card, CardContent, CardHeader, CardTitle, CardDescription } from '@/components/ui/card';
import PosReceiptPaper, { type ReceiptData } from '@/components/pos/PosReceiptPaper.vue';
import { TabsContent, TabsList, TabsRoot, TabsTrigger } from 'reka-ui';

const { isReady, authStore } = usePageGuard();
const ui = useUiStore();
const t = useLocaleStore().t;

const allowed = computed(() => {
  const role = authStore.currentUser?.role_name;
  return role === 'admin' || role === 'manager';
});
const isAdmin = computed(() => authStore.currentUser?.role_name === 'admin');

/**
 * Neutral blank state. Real values always come from the server via
 * settingsService.normalizeSettings, which returns every key (proto3 JSON omits
 * zero fields, and an omitted field means the stored value is its zero value —
 * false/0). Never fabricate `true`/`11` here: that would silently turn unchecked
 * rows back on and reset a saved 0% tax to 11% on the next save.
 */
function defaults(): StoreSettings {
  return {
    store_id: '',
    tax_rate: 0,
    service_charge_rate: 0,
    service_charge_taxable: true,
    max_discount_rate: 100,
    receipt_header: '',
    receipt_footer: '',
    receipt_footer_align: 'center',
    show_store_name: false,
    show_store_contact: false,
    show_cashier: false,
    show_customer: false,
    show_item_sku: false,
    show_item_barcode: false,
    show_discount: false,
    show_tax: false,
    show_payment: false,
    show_change: false,
    show_kitchen_print: false,
    self_order_enabled: false,
    payment_methods: [
      { code: 'CASH', enabled: true, available: true, requires_gateway: false, account_id: '' },
      { code: 'CARD', enabled: true, available: true, requires_gateway: false, account_id: '' },
      { code: 'BANK_TRANSFER', enabled: true, available: true, requires_gateway: false, account_id: '' },
      { code: 'QRIS', enabled: false, available: false, requires_gateway: true, account_id: '' },
      { code: 'OTHER', enabled: true, available: true, requires_gateway: false, account_id: '' },
    ],
    updated_by: '',
    updated_at: '',
  };
}

const form = ref<StoreSettings>(defaults());
const storeInfo = ref<StoreInfo>({ name: '', address: '', phone: '', time_zone: 'Asia/Jakarta' });
const activeTab = ref('store-info');
const loading = ref(true);
const saving = ref(false);
const savingInfo = ref(false);
const gatewayAccounts = ref<PaymentGatewayAccountStatus[]>([]);
const ledgerAccounts = ref<AccountingAccount[]>([]);
const cashBankAccounts = computed(() => ledgerAccounts.value.filter((account) => account.account_type === 'ASSET' && account.is_cash_equiv && account.is_active));
const gatewayEnvironment = ref('SANDBOX');
const serverKey = ref('');
const signatureSecretKey = ref('');
const merchantId = ref('');
const clientKey = ref('');
const savingGateway = ref(false);
const activatingGateway = ref(false);

const selectedGateway = computed(() => gatewayAccounts.value.find(
  (account) => account.provider === 'MIDTRANS' && account.environment === gatewayEnvironment.value
));
const activeGateway = computed(() => gatewayAccounts.value.find((account) => account.active));
const paymentMethodLabels: Record<StorePaymentMethodSetting['code'], string> = {
  CASH: 'cash',
  CARD: 'card',
  BANK_TRANSFER: 'bankTransfer',
  QRIS: 'qris',
  OTHER: 'other',
};

type BooleanSettingKey = { [K in keyof StoreSettings]: StoreSettings[K] extends boolean ? K : never }[keyof StoreSettings];
const rowOptions: { key: BooleanSettingKey; label: string }[] = [
  { key: 'show_store_name', label: 'showStoreName' },
  { key: 'show_store_contact', label: 'showStoreContact' },
  { key: 'show_cashier', label: 'showCashier' },
  { key: 'show_customer', label: 'showCustomer' },
  { key: 'show_item_sku', label: 'showItemSku' },
  { key: 'show_item_barcode', label: 'showItemBarcode' },
  { key: 'show_discount', label: 'showDiscount' },
  { key: 'show_tax', label: 'showTax' },
  { key: 'show_payment', label: 'showPayment' },
  { key: 'show_change', label: 'showChange' },
  { key: 'show_kitchen_print', label: 'showKitchenPrint' },
];

async function load() {
  loading.value = true;
  try {
    const res = await settingsService.get();
    // settings is fully normalized (every key present), so it overrides the
    // blank defaults completely — no phantom `true`/11% values can leak in.
    form.value = { ...defaults(), ...res.settings };
    storeInfo.value = res.store_info;
    gatewayAccounts.value = await settingsService.listPaymentGateways();
    try {
      ledgerAccounts.value = (await accountingService.listAccounts({ page: 1, per_page: 100 })).accounts;
    } catch {
      ledgerAccounts.value = [];
    }
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    loading.value = false;
  }
}

async function saveGateway() {
  savingGateway.value = true;
  try {
    gatewayAccounts.value = await settingsService.savePaymentGateway({
      provider: 'MIDTRANS',
      environment: gatewayEnvironment.value,
      merchant_id: merchantId.value,
      server_key: serverKey.value,
      client_key: clientKey.value,
      signature_secret_key: signatureSecretKey.value,
    });
    merchantId.value = '';
    serverKey.value = '';
    clientKey.value = '';
    signatureSecretKey.value = '';
    ui.addToast('success', t('admin.settings.gatewaySaved'));
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    savingGateway.value = false;
  }
}

async function activateGateway() {
  activatingGateway.value = true;
  try {
    gatewayAccounts.value = await settingsService.activatePaymentGateway('MIDTRANS', gatewayEnvironment.value);
    const current = await settingsService.get();
    form.value.payment_methods = current.settings.payment_methods;
    ui.addToast('success', t('admin.settings.gatewayActivated'));
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    activatingGateway.value = false;
  }
}

async function save() {
  saving.value = true;
  try {
    const saved = await settingsService.update({
      tax_rate: Number(form.value.tax_rate) || 0,
      service_charge_rate: Number(form.value.service_charge_rate) || 0,
      service_charge_taxable: !!form.value.service_charge_taxable,
      max_discount_rate: Number(form.value.max_discount_rate) || 0,
      receipt_header: form.value.receipt_header,
      receipt_footer: form.value.receipt_footer,
      receipt_footer_align: form.value.receipt_footer_align || 'center',
      show_store_name: !!form.value.show_store_name,
      show_store_contact: !!form.value.show_store_contact,
      show_cashier: !!form.value.show_cashier,
      show_customer: !!form.value.show_customer,
      show_item_sku: !!form.value.show_item_sku,
      show_item_barcode: !!form.value.show_item_barcode,
      show_discount: !!form.value.show_discount,
      show_tax: !!form.value.show_tax,
      show_payment: !!form.value.show_payment,
      show_change: !!form.value.show_change,
      show_kitchen_print: !!form.value.show_kitchen_print,
      self_order_enabled: !!form.value.self_order_enabled,
      payment_methods: form.value.payment_methods.map(({ code, enabled, available, account_id }) => ({
        code,
        enabled: enabled && available,
        available,
        account_id,
        requires_gateway: code === 'QRIS',
      })),
    });
    form.value = { ...defaults(), ...saved.settings };
    if (saved.store_info.name) storeInfo.value = saved.store_info;
    ui.addToast('success', t('admin.settings.toastSaved'));
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    saving.value = false;
  }
}

async function saveStoreInfo() {
  savingInfo.value = true;
  try {
    storeInfo.value = await settingsService.updateStoreInfo({
      address: storeInfo.value.address,
      phone: storeInfo.value.phone,
    });
    storeInfo.value = await settingsService.updateStoreTimeZone(storeInfo.value.time_zone);
    ui.addToast('success', t('admin.settings.toastSaved'));
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    savingInfo.value = false;
  }
}

// ---- Live preview with sample data --------------------------------------
const taxPct = computed(() => Math.max(0, Math.min(100, Number(form.value.tax_rate) || 0)));

const previewData = computed<ReceiptData>(() => {
  const subtotal = 65000;
  const tax = Math.round(subtotal * (taxPct.value / 100));
  const total = subtotal + tax;
  const currentUser = authStore.currentUser as any;
  return {
    // Prefer the store info edited on this page so the preview shows exactly
    // what will print; fall back to the session user, then placeholders.
    store_name: storeInfo.value.name || currentUser?.store_name || currentUser?.store?.name || t('sidebar.appName'),
    store_address: storeInfo.value.address || currentUser?.store?.address || '',
    store_phone: storeInfo.value.phone || currentUser?.store?.phone || '',
    invoice_number: 'INV-DEMO-0001',
    created_at: new Date().toISOString(),
    cashier_name: authStore.userName || 'Kasir',
    customer_name: '',
    tax_rate: taxPct.value,
    payment_method_label: t('admin.payments.cash'),
    items: [
      { name: 'Es Kopi Susu', quantity: 2, unit_price: 25000 },
      { name: 'Croissant', sku_code: 'SKU-CRO-01', quantity: 1, unit_price: 15000 },
    ],
    subtotal,
    discount: 0,
    tax,
    total,
    paid: total + 10000,
    change: 10000,
  };
});

watch(isReady, (r) => { if (r) void load(); }, { immediate: true });
</script>

<template>
  <DashboardShell>
    <div v-if="!allowed" class="flex flex-col items-center justify-center py-24 text-center bg-card rounded-xl border">
      <h3 class="text-xl font-semibold">{{ t('admin.shared.accessRestricted') }}</h3>
      <p class="text-muted-foreground mt-2 max-w-sm">{{ t('admin.shared.noPermission', { action: t('admin.settings.accessRestrictedAction') }) }}</p>
    </div>

    <div v-else class="flex flex-col gap-4">
      <div>
        <h2 class="text-2xl font-bold">{{ t('admin.settings.title') }}</h2>
        <p class="text-muted-foreground mt-1">{{ t('admin.settings.description') }}</p>
      </div>

      <TabsRoot v-model="activeTab" class="w-full">
        <TabsList class="flex gap-1 overflow-x-auto border-b" :aria-label="t('admin.settings.title')">
          <TabsTrigger value="store-info" class="shrink-0 border-b-2 border-transparent px-4 py-2 text-sm text-muted-foreground data-[state=active]:border-primary data-[state=active]:font-medium data-[state=active]:text-foreground">
            {{ t('admin.settings.tabStoreInfo') }}
          </TabsTrigger>
          <TabsTrigger value="receipt" class="shrink-0 border-b-2 border-transparent px-4 py-2 text-sm text-muted-foreground data-[state=active]:border-primary data-[state=active]:font-medium data-[state=active]:text-foreground">
            {{ t('admin.settings.tabReceipt') }}
          </TabsTrigger>
          <TabsTrigger value="self-order" class="shrink-0 border-b-2 border-transparent px-4 py-2 text-sm text-muted-foreground data-[state=active]:border-primary data-[state=active]:font-medium data-[state=active]:text-foreground">
            {{ t('admin.settings.tabSelfOrder') }}
          </TabsTrigger>
          <TabsTrigger value="payment" class="shrink-0 border-b-2 border-transparent px-4 py-2 text-sm text-muted-foreground data-[state=active]:border-primary data-[state=active]:font-medium data-[state=active]:text-foreground">
            {{ t('admin.settings.tabPayment') }}
          </TabsTrigger>
        </TabsList>

        <TabsContent value="store-info" class="mt-4">
          <Card>
            <CardHeader>
              <CardTitle>{{ t('admin.settings.storeInfoCard') }}</CardTitle>
              <CardDescription>{{ t('admin.settings.storeInfoDesc') }}</CardDescription>
            </CardHeader>
            <CardContent class="space-y-3">
              <div class="flex items-center gap-3">
                <Label class="w-32 shrink-0">{{ t('admin.settings.storeName') }}</Label>
                <Input :model-value="storeInfo.name" disabled class="flex-1 h-9 bg-muted" />
              </div>
              <div class="flex items-start gap-3">
                <Label class="w-32 shrink-0 pt-2">{{ t('admin.settings.storeAddress') }}</Label>
                <Textarea v-model="storeInfo.address" rows="2" class="flex-1" :placeholder="t('admin.settings.storeAddressHint')" />
              </div>
              <div class="flex items-center gap-3">
                <Label class="w-32 shrink-0">{{ t('admin.settings.storePhone') }}</Label>
                <Input v-model="storeInfo.phone" type="tel" class="flex-1 h-9" :placeholder="t('admin.settings.storePhoneHint')" />
              </div>
              <div class="flex items-center gap-3">
                <Label class="w-32 shrink-0">Zona waktu</Label>
                <Input v-model="storeInfo.time_zone" class="flex-1 h-9" placeholder="Asia/Jakarta" />
              </div>
              <div class="flex justify-end">
                <Button variant="outline" :disabled="savingInfo" @click="saveStoreInfo">
                  {{ savingInfo ? t('admin.settings.saving') : t('admin.settings.save') }}
                </Button>
              </div>
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="receipt" class="mt-4">
          <div class="grid grid-cols-1 items-start gap-4 lg:grid-cols-2">
            <div class="flex flex-col gap-4">
              <Card>
                <CardHeader>
                  <CardTitle>{{ t('admin.settings.taxCard') }}</CardTitle>
                </CardHeader>
                <CardContent class="space-y-2">
                  <div class="flex items-center gap-3">
                    <Label class="w-32 shrink-0">{{ t('admin.settings.taxRate') }}</Label>
                    <Input v-model.number="form.tax_rate" type="number" min="0" max="100" step="0.5" class="w-28 h-9 text-right tabular-nums" />
                  </div>
                  <p class="text-xs text-muted-foreground">{{ t('admin.settings.taxHint') }}</p>
                  <div class="flex items-center gap-3">
                    <Label class="w-32 shrink-0">{{ t('admin.settings.serviceChargeRate') }}</Label>
                    <Input v-model.number="form.service_charge_rate" type="number" min="0" max="100" step="0.5" class="w-28 h-9 text-right tabular-nums" />
                  </div>
                  <div class="flex items-center gap-3">
                    <Label class="w-32 shrink-0">{{ t('admin.settings.maxDiscountRate') }}</Label>
                    <Input v-model.number="form.max_discount_rate" type="number" min="0" max="100" step="1" class="w-28 h-9 text-right tabular-nums" />
                  </div>
                  <label class="flex items-center gap-2 text-sm">
                    <Checkbox :checked="form.service_charge_taxable" @update:checked="form.service_charge_taxable = $event" />
                    {{ t('admin.settings.serviceChargeTaxable') }}
                  </label>
                </CardContent>
              </Card>
              <Card>
                <CardHeader>
                  <CardTitle>{{ t('admin.settings.receiptCard') }}</CardTitle>
                </CardHeader>
                <CardContent class="space-y-4">
                  <div class="space-y-1.5">
                    <Label>{{ t('admin.settings.receiptHeader') }}</Label>
                    <Textarea v-model="form.receipt_header" rows="2" :placeholder="t('admin.settings.receiptHeaderHint')" />
                  </div>
                  <div class="space-y-1.5">
                    <Label>{{ t('admin.settings.receiptFooter') }}</Label>
                    <Textarea v-model="form.receipt_footer" rows="2" :placeholder="t('admin.settings.receiptFooterHint')" />
                  </div>
                  <div class="flex items-center gap-3">
                    <Label class="w-32 shrink-0">{{ t('admin.settings.footerAlign') }}</Label>
                    <Select v-model="form.receipt_footer_align">
                      <SelectTrigger class="w-40 h-9">
                        <SelectValue :placeholder="t('admin.settings.alignCenter')" />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="left">{{ t('admin.settings.alignLeft') }}</SelectItem>
                        <SelectItem value="center">{{ t('admin.settings.alignCenter') }}</SelectItem>
                        <SelectItem value="right">{{ t('admin.settings.alignRight') }}</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  <div class="space-y-2">
                    <Label>{{ t('admin.settings.rowOptions') }}</Label>
                    <div class="grid grid-cols-2 gap-x-4 gap-y-2">
                      <label v-for="opt in rowOptions" :key="opt.key" class="flex cursor-pointer items-center gap-2 text-sm">
                        <Checkbox
                          :model-value="form[opt.key] === true"
                          @update:model-value="(v: boolean | 'indeterminate') => (form[opt.key] = v === true)"
                        />
                        {{ t(`admin.settings.${opt.label}`) }}
                      </label>
                    </div>
                  </div>
                </CardContent>
              </Card>
              <div class="flex justify-end">
                <Button :disabled="saving" @click="save">
                  {{ saving ? t('admin.settings.saving') : t('admin.settings.save') }}
                </Button>
              </div>
            </div>

            <Card class="lg:sticky lg:top-4">
              <CardHeader>
                <CardTitle>{{ t('admin.settings.previewCard') }}</CardTitle>
                <CardDescription>{{ t('admin.settings.previewExample') }}</CardDescription>
              </CardHeader>
              <CardContent>
                <div v-if="loading" class="flex justify-center py-10 text-sm text-muted-foreground">{{ t('admin.shared.loading') }}</div>
                <div v-else class="rounded-lg border bg-muted/40 p-3">
                  <PosReceiptPaper :settings="form" :data="previewData" />
                </div>
              </CardContent>
            </Card>
          </div>
        </TabsContent>

        <TabsContent value="self-order" class="mt-4">
          <Card class="max-w-2xl">
            <CardHeader>
              <CardTitle>{{ t('admin.settings.selfOrderCard') }}</CardTitle>
              <CardDescription>{{ t('admin.settings.selfOrderDesc') }}</CardDescription>
            </CardHeader>
            <CardContent class="space-y-2">
              <label class="flex items-center gap-2 text-sm cursor-pointer">
                <Checkbox
                  :model-value="form.self_order_enabled === true"
                  @update:model-value="(v: boolean | 'indeterminate') => (form.self_order_enabled = v === true)"
                />
                {{ t('admin.settings.selfOrderEnabled') }}
              </label>
              <p class="text-xs text-muted-foreground">{{ t('admin.settings.selfOrderHint') }}</p>
            </CardContent>
          </Card>
          <div class="mt-4 flex justify-end">
            <Button :disabled="saving" @click="save">
              {{ saving ? t('admin.settings.saving') : t('admin.settings.save') }}
            </Button>
          </div>
        </TabsContent>

        <TabsContent value="payment" class="mt-4 grid grid-cols-1 items-start gap-4 lg:grid-cols-2">
          <Card>
            <CardHeader>
              <CardTitle>{{ t('admin.settings.gatewayTitle') }}</CardTitle>
              <CardDescription>{{ t('admin.settings.gatewayDescription') }}</CardDescription>
            </CardHeader>
            <CardContent class="space-y-4">
              <div class="space-y-2">
                <Label>{{ t('admin.settings.gatewayProvider') }}</Label>
                <Select model-value="MIDTRANS" disabled>
                  <SelectTrigger><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectItem value="MIDTRANS">Midtrans</SelectItem>
                    <SelectItem value="XENDIT" disabled>Xendit — {{ t('admin.settings.gatewayUnavailable') }}</SelectItem>
                    <SelectItem value="DOKU" disabled>DOKU — {{ t('admin.settings.gatewayUnavailable') }}</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div class="space-y-2">
                <Label>{{ t('admin.settings.gatewayEnvironment') }}</Label>
                <Select v-model="gatewayEnvironment">
                  <SelectTrigger><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectItem value="SANDBOX">Sandbox</SelectItem>
                    <SelectItem value="PRODUCTION">Production</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div v-if="selectedGateway?.configured" class="rounded-md border bg-muted/40 p-3 text-sm">
                <div>{{ t('admin.settings.gatewayConfigured') }}</div>
                <div class="mt-1 text-xs text-muted-foreground">Server {{ selectedGateway.server_key_hint }} · Client {{ selectedGateway.client_key_hint }} · Signature {{ selectedGateway.signature_key_hint }}</div>
              </div>
              <template v-if="isAdmin">
                <div class="space-y-2">
                  <Label>{{ t('admin.settings.gatewayMerchantId') }}</Label>
                  <Input v-model="merchantId" autocomplete="off" />
                </div>
                <div class="space-y-2">
                  <Label>{{ t('admin.settings.gatewayServerKey') }}</Label>
                  <Input v-model="serverKey" type="password" autocomplete="new-password" />
                </div>
                <div class="space-y-2">
                  <Label>{{ t('admin.settings.gatewaySignatureKey') }}</Label>
                  <Input v-model="signatureSecretKey" type="password" autocomplete="new-password" />
                  <p class="text-xs text-muted-foreground">{{ t('admin.settings.gatewaySignatureKeyHint') }}</p>
                </div>
                <div class="space-y-2">
                  <Label>{{ t('admin.settings.gatewayClientKey') }}</Label>
                  <Input v-model="clientKey" type="password" autocomplete="new-password" />
                </div>
                <div class="flex flex-wrap gap-2">
                  <Button variant="outline" :disabled="savingGateway || !merchantId || !serverKey || !clientKey || !signatureSecretKey" @click="saveGateway">
                    {{ savingGateway ? t('admin.settings.saving') : t('admin.settings.gatewaySave') }}
                  </Button>
                  <Button :disabled="activatingGateway || !selectedGateway?.configured || selectedGateway.active" @click="activateGateway">
                    {{ activatingGateway ? t('admin.settings.saving') : t('admin.settings.gatewayActivate') }}
                  </Button>
                </div>
              </template>
              <p v-else class="text-xs text-muted-foreground">{{ t('admin.settings.gatewayAdminOnly') }}</p>
              <p class="text-sm text-muted-foreground">
                {{ activeGateway ? `${t('admin.settings.gatewayActive')}: ${activeGateway.provider} (${activeGateway.environment})` : t('admin.settings.gatewayNoActive') }}
              </p>
              <p class="text-xs text-muted-foreground">{{ t('admin.settings.gatewaySecretHint') }}</p>
            </CardContent>
          </Card>
          <Card>
            <CardHeader>
              <CardTitle>{{ t('admin.settings.paymentMethodsTitle') }}</CardTitle>
              <CardDescription>{{ t('admin.settings.paymentMethodsDescription') }}</CardDescription>
            </CardHeader>
            <CardContent class="space-y-3">
              <label
                v-for="method in form.payment_methods"
                :key="method.code"
                class="flex items-center gap-2 text-sm"
                :class="method.requires_gateway && !method.available ? 'cursor-not-allowed opacity-60' : 'cursor-pointer'"
              >
                <Checkbox
                  :model-value="method.enabled && method.available"
                  :disabled="method.requires_gateway && !method.available"
                  @update:model-value="(v: boolean | 'indeterminate') => {
                    form.payment_methods = form.payment_methods.map((item) => item.code === method.code ? { ...item, enabled: v === true } : item)
                  }"
                />
                <span>{{ t(`admin.payments.${paymentMethodLabels[method.code]}`) }}</span>
                <select v-model="method.account_id" class="ml-auto h-8 max-w-64 rounded-md border bg-background px-2 text-xs" :aria-label="t('admin.settings.paymentAccount')">
                  <option value="">{{ t('admin.settings.defaultAccount') }}</option>
                  <option v-for="account in cashBankAccounts" :key="account.id" :value="account.id">{{ account.code }} — {{ account.name }}</option>
                </select>
                <span v-if="method.requires_gateway && !method.available" class="text-xs text-muted-foreground">
                  {{ t('admin.settings.qrisRequiresGateway') }}
                </span>
              </label>
              <div class="flex justify-end pt-2">
                <Button :disabled="saving" @click="save">
                  {{ saving ? t('admin.settings.saving') : t('admin.settings.save') }}
                </Button>
              </div>
            </CardContent>
          </Card>
        </TabsContent>
      </TabsRoot>
    </div>
  </DashboardShell>
</template>
