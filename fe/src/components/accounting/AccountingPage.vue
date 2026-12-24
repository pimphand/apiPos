<script setup lang="ts">
import { ref, watch, computed } from 'vue';
import { accountingService } from '@/services/accounting';
import { useUiStore } from '@/stores/ui';
import { useLocaleStore } from '@/stores/locale';
import { usePageGuard } from '@/composables/usePageGuard';
import { apiMessage } from '@/lib/apiError';
import { formatCurrency } from '@/lib/utils';
import { saveExportFile } from '@/lib/platform';
import { can } from '@/lib/rbac';
import { storeService } from '@/services/store';
import type {
  AccountingStatementResponse,
  AccountingLedgerResponse,
  AccountingJournalListResponse,
  AccountingAccountListResponse,
  AccountingValidateResponse,
  AccountingExpenseListResponse,
  Store,
} from '@/types';
import DashboardShell from '@/components/layout/DashboardShell.vue';
import ReportFilterPanel from '@/components/reports/ReportFilterPanel.vue';
import Button from '@/components/ui/button/Button.vue';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Download, FileText, AlertTriangle, CheckCircle2 } from '@lucide/vue';

const { isReady, allowed, authStore } = usePageGuard('accounting.read');
const ui = useUiStore();
const t = useLocaleStore().t;

type TabKey = 'trial-balance' | 'income-statement' | 'balance-sheet' | 'changes-in-equity' | 'cash-flow' | 'general-journal' | 'general-ledger' | 'validate' | 'expenses';

const activeTab = ref<TabKey>('trial-balance');
const fromDate = ref('');
const toDate = ref('');
const loading = ref(false);
const exporting = ref<string | null>(null);

const stmt = ref<AccountingStatementResponse | null>(null);
const ledger = ref<AccountingLedgerResponse | null>(null);
const journal = ref<AccountingJournalListResponse | null>(null);
const accountsCache = ref<AccountingAccountListResponse | null>(null);
const validateRes = ref<AccountingValidateResponse | null>(null);
const expensesRes = ref<AccountingExpenseListResponse | null>(null);
const selectedAccount = ref('');
const expenseForm = ref({ expense_account_id: '', payment_account_id: '', amount: '', description: '', vendor: '', reference: '', proof_url: '', paid_at: new Date().toISOString().slice(0, 10) });
const expenseSubmitting = ref(false);
const isSuperadmin = computed(() => authStore.currentUser?.role_name === 'superadmin');
const canPostAccounting = computed(() => !isSuperadmin.value && can(authStore.currentUser, 'accounting.post'));
const stores = ref<Store[]>([]);
const selectedStoreID = ref('');
const expenseAccounts = computed(() => (accountsCache.value?.accounts ?? []).filter((a) => a.account_type === 'EXPENSE' && a.is_active));
const paymentAccounts = computed(() => (accountsCache.value?.accounts ?? []).filter((a) => a.account_type === 'ASSET' && a.is_cash_equiv && a.is_active));

const tabs: { key: TabKey; labelKey: string; reportName?: string }[] = [
  { key: 'trial-balance', labelKey: 'admin.accounting.tabTrialBalance', reportName: 'trial-balance' },
  { key: 'income-statement', labelKey: 'admin.accounting.tabIncomeStatement', reportName: 'income-statement' },
  { key: 'balance-sheet', labelKey: 'admin.accounting.tabBalanceSheet', reportName: 'balance-sheet' },
  { key: 'changes-in-equity', labelKey: 'admin.accounting.tabChangesInEquity', reportName: 'changes-in-equity' },
  { key: 'cash-flow', labelKey: 'admin.accounting.tabCashFlow', reportName: 'cash-flow' },
  { key: 'general-journal', labelKey: 'admin.accounting.tabGeneralJournal', reportName: 'general-journal' },
  { key: 'general-ledger', labelKey: 'admin.accounting.tabGeneralLedger', reportName: 'general-ledger' },
  { key: 'validate', labelKey: 'admin.accounting.tabValidate', reportName: 'validate' },
  { key: 'expenses', labelKey: 'admin.accounting.tabExpenses' },
];

const errorWarnings = computed(() =>
  (stmt.value?.warnings ?? []).filter((w) => w.severity === 'ERROR')
);

function dateParams() {
  return {
    start_date: fromDate.value || undefined,
    end_date: toDate.value || undefined,
    store_id: isSuperadmin.value ? selectedStoreID.value || undefined : undefined,
  };
}

async function loadStores() {
  try {
    const all: Store[] = [];
    let page = 1;
    let total = 0;
    do {
      const result = await storeService.list({ page, per_page: 100 });
      all.push(...result.stores);
      total = result.total_count;
      page += 1;
    } while (all.length < total);
    stores.value = all;
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  }
}

function safeLines<T>(arr: T[] | null | undefined): T[] {
  return Array.isArray(arr) ? arr : [];
}

function clearData() {
  stmt.value = null;
  ledger.value = null;
  journal.value = null;
  validateRes.value = null;
  expensesRes.value = null;
}

async function loadTab() {
  loading.value = true;
  clearData();
  try {
    switch (activeTab.value) {
      case 'trial-balance':
        stmt.value = await accountingService.trialBalance(dateParams());
        break;
      case 'income-statement':
        stmt.value = await accountingService.incomeStatement(dateParams());
        break;
      case 'balance-sheet':
        stmt.value = await accountingService.balanceSheet(dateParams());
        break;
      case 'changes-in-equity':
        stmt.value = await accountingService.changesInEquity(dateParams());
        break;
      case 'cash-flow':
        stmt.value = await accountingService.cashFlow(dateParams());
        break;
      case 'general-journal':
        journal.value = await accountingService.generalJournal({ ...dateParams(), page: 1, per_page: 20 });
        break;
      case 'general-ledger':
        await ensureAccounts();
        if (selectedAccount.value) {
          ledger.value = await accountingService.generalLedger({ account_id: selectedAccount.value, ...dateParams(), page: 1, per_page: 20 });
        }
        break;
      case 'validate':
        validateRes.value = await accountingService.validate(dateParams());
        break;
      case 'expenses':
        await ensureAccounts();
        if (!expenseForm.value.expense_account_id) expenseForm.value.expense_account_id = expenseAccounts.value[0]?.id ?? '';
        if (!expenseForm.value.payment_account_id) expenseForm.value.payment_account_id = paymentAccounts.value[0]?.id ?? '';
        expensesRes.value = await accountingService.listExpenses({ ...dateParams(), page: 1, per_page: 100 });
        break;
    }
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    loading.value = false;
  }
}

async function ensureAccounts() {
  if (accountsCache.value) return;
  accountsCache.value = await accountingService.listAccounts({ store_id: dateParams().store_id, page: 1, per_page: 100 });
  if (!selectedAccount.value && accountsCache.value.accounts.length > 0) {
    selectedAccount.value = accountsCache.value.accounts[0].id;
  }
}

async function onLedgerAccountChange() {
  if (!selectedAccount.value) return;
  loading.value = true;
  try {
    ledger.value = await accountingService.generalLedger({ account_id: selectedAccount.value, ...dateParams(), page: 1, per_page: 20 });
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    loading.value = false;
  }
}

function switchTab(key: TabKey) {
  activeTab.value = key;
  loadTab();
}

function applyFilter() {
  if (isSuperadmin.value) {
    accountsCache.value = null;
    selectedAccount.value = '';
  }
  loadTab();
}

function storeNameFor(id: string) {
  return stores.value.find((store) => store.id === id)?.name ?? id.slice(0, 8);
}

async function exportReport(format: 'pdf' | 'xlsx') {
  const meta = tabs.find((x) => x.key === activeTab.value);
  if (!meta?.reportName) return;
  exporting.value = format;
  try {
    const blob = await accountingService.exportStatement(meta.reportName, {
      format,
      ...dateParams(),
      ...(activeTab.value === 'general-ledger' ? { account_id: selectedAccount.value } : {}),
    });
    const filename = `${meta.reportName}_${new Date().toISOString().slice(0, 10)}.${format}`;
    const saved = await saveExportFile(blob, filename);
    if (saved === 'unsupported') {
      // Browser build (or a native failure): keep the anchor download.
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = filename;
      a.click();
      URL.revokeObjectURL(url);
    }
    if (saved !== 'cancelled') ui.addToast('success', t('admin.accounting.exportSuccess'));
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    exporting.value = null;
  }
}

async function recordExpense() {
  expenseSubmitting.value = true;
  try {
    await accountingService.recordExpense({ ...expenseForm.value, store_id: selectedStoreID.value || undefined });
    ui.addToast('success', t('admin.accounting.expenseSaved'));
    expenseForm.value = { ...expenseForm.value, amount: '', description: '', vendor: '', reference: '', proof_url: '' };
    await loadTab();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    expenseSubmitting.value = false;
  }
}

async function voidExpense(id: string) {
  if (!window.confirm(t('admin.accounting.expenseVoidConfirm'))) return;
  try {
    await accountingService.voidExpense(id, selectedStoreID.value || undefined);
    ui.addToast('success', t('admin.accounting.expenseVoided'));
    await loadTab();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  }
}

watch(isReady, (r) => {
  if (!r) return;
  if (isSuperadmin.value) void loadStores();
  void loadTab();
}, { immediate: true });
</script>

<template>
  <DashboardShell>
    <div v-if="!allowed" class="flex flex-col items-center justify-center py-24 text-center bg-card rounded-xl border">
      <h3 class="text-xl font-semibold">{{ t('admin.shared.accessRestricted') }}</h3>
      <p class="text-muted-foreground mt-2 max-w-sm">{{ t('admin.shared.noPermission', { action: t('admin.accounting.noPermissionAction') }) }}</p>
    </div>

    <div v-else class="flex flex-col gap-4">
      <div class="flex flex-wrap items-start justify-between gap-3">
        <div class="min-w-0">
          <h2 class="text-xl font-bold sm:text-2xl">{{ t('admin.accounting.title') }}</h2>
          <p class="text-muted-foreground mt-1 text-sm sm:text-base">{{ t('admin.accounting.description') }}</p>
        </div>
        <div class="flex shrink-0 gap-2">
          <Button v-if="tabs.find((x) => x.key === activeTab)?.reportName" variant="outline" size="sm" :disabled="exporting !== null" @click="exportReport('pdf')">
            <Download class="mr-1.5 h-4 w-4" /> PDF
          </Button>
          <Button v-if="tabs.find((x) => x.key === activeTab)?.reportName" variant="outline" size="sm" :disabled="exporting !== null" @click="exportReport('xlsx')">
            <Download class="mr-1.5 h-4 w-4" /> Excel
          </Button>
        </div>
      </div>

      <ReportFilterPanel v-model:from-date="fromDate" v-model:to-date="toDate" @apply="applyFilter" />
      <label v-if="isSuperadmin" class="flex items-center gap-3 text-sm">
        <span class="font-medium">{{ t('admin.accounting.storeFilter') }}</span>
        <select v-model="selectedStoreID" class="h-9 max-w-md rounded-md border bg-background px-3" @change="applyFilter">
          <option value="">{{ t('admin.accounting.allStores') }}</option>
          <option v-for="store in stores" :key="store.id" :value="store.id">{{ store.name }}</option>
        </select>
      </label>

      <div v-if="errorWarnings.length > 0" class="flex items-start gap-2 rounded-xl border border-amber-500/40 bg-amber-50 p-3 text-sm dark:bg-amber-950/30">
        <AlertTriangle class="h-4 w-4 mt-0.5 shrink-0 text-amber-600" />
        <div class="min-w-0">
          <p class="font-semibold">{{ t('admin.accounting.validationErrors') }}</p>
          <ul class="mt-1 list-disc pl-5">
            <li v-for="w in errorWarnings" :key="w.code">{{ w.message }} ({{ w.expected }} vs {{ w.actual }})</li>
          </ul>
        </div>
      </div>

      <div class="flex gap-2 overflow-x-auto pb-1 -mx-1 px-1 snap-x snap-mandatory sm:flex-wrap sm:snap-none sm:pb-0">
        <Button
          v-for="tab in tabs"
          :key="tab.key"
          :variant="activeTab === tab.key ? 'default' : 'outline'"
          size="sm"
          class="shrink-0 snap-start"
          @click="switchTab(tab.key)"
        >
          {{ t(tab.labelKey) }}
        </Button>
      </div>

      <Card v-if="activeTab === 'expenses'">
        <CardHeader><CardTitle class="text-base">{{ t('admin.accounting.tabExpenses') }}</CardTitle></CardHeader>
        <CardContent class="space-y-4">
          <form v-if="canPostAccounting" class="grid grid-cols-1 gap-3 rounded-lg border p-4 md:grid-cols-2 xl:grid-cols-4" @submit.prevent="recordExpense">
            <label class="space-y-1 text-sm">
              <span>{{ t('admin.accounting.expenseCategory') }}</span>
              <select v-model="expenseForm.expense_account_id" required class="h-9 w-full rounded-md border bg-background px-3">
                <option value="" disabled>{{ t('admin.accounting.chooseAccount') }}</option>
                <option v-for="a in expenseAccounts" :key="a.id" :value="a.id">{{ a.code }} — {{ a.name }}</option>
              </select>
            </label>
            <label class="space-y-1 text-sm">
              <span>{{ t('admin.accounting.paidFrom') }}</span>
              <select v-model="expenseForm.payment_account_id" required class="h-9 w-full rounded-md border bg-background px-3">
                <option value="" disabled>{{ t('admin.accounting.chooseAccount') }}</option>
                <option v-for="a in paymentAccounts" :key="a.id" :value="a.id">{{ a.code }} — {{ a.name }}</option>
              </select>
            </label>
            <label class="space-y-1 text-sm"><span>{{ t('admin.accounting.amount') }}</span><input v-model="expenseForm.amount" required type="number" min="0.01" step="0.01" class="h-9 w-full rounded-md border bg-background px-3" /></label>
            <label class="space-y-1 text-sm"><span>{{ t('admin.accounting.expenseDate') }}</span><input v-model="expenseForm.paid_at" required type="date" class="h-9 w-full rounded-md border bg-background px-3" /></label>
            <label class="space-y-1 text-sm md:col-span-2"><span>{{ t('admin.accounting.descriptionLabel') }}</span><input v-model="expenseForm.description" required maxlength="1000" class="h-9 w-full rounded-md border bg-background px-3" /></label>
            <label class="space-y-1 text-sm"><span>{{ t('admin.accounting.vendor') }}</span><input v-model="expenseForm.vendor" maxlength="150" class="h-9 w-full rounded-md border bg-background px-3" /></label>
            <label class="space-y-1 text-sm"><span>{{ t('admin.accounting.reference') }}</span><input v-model="expenseForm.reference" maxlength="100" class="h-9 w-full rounded-md border bg-background px-3" /></label>
            <label class="space-y-1 text-sm md:col-span-3"><span>{{ t('admin.accounting.proofUrl') }}</span><input v-model="expenseForm.proof_url" type="url" class="h-9 w-full rounded-md border bg-background px-3" /></label>
            <div class="flex items-end"><Button type="submit" :disabled="expenseSubmitting || !expenseForm.expense_account_id || !expenseForm.payment_account_id" class="w-full">{{ expenseSubmitting ? t('admin.shared.loading') : t('admin.accounting.saveExpense') }}</Button></div>
          </form>
          <p v-else class="text-sm text-muted-foreground">{{ t('admin.accounting.expenseReadOnly') }}</p>
          <div class="overflow-x-auto rounded-lg border">
            <Table class="min-w-[850px]">
              <TableHeader><TableRow><TableHead>{{ t('admin.accounting.colDate') }}</TableHead><TableHead>{{ t('admin.accounting.descriptionLabel') }}</TableHead><TableHead>{{ t('admin.accounting.expenseCategory') }}</TableHead><TableHead>{{ t('admin.accounting.paidFrom') }}</TableHead><TableHead class="text-right">{{ t('admin.accounting.amount') }}</TableHead><TableHead>{{ t('admin.accounting.colStatus') }}</TableHead><TableHead>{{ t('admin.accounting.proofUrl') }}</TableHead><TableHead></TableHead></TableRow></TableHeader>
              <TableBody>
                <TableRow v-if="loading"><TableCell :colspan="8" class="py-8 text-center text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell></TableRow>
                <TableRow v-else-if="!(expensesRes?.expenses ?? []).length"><TableCell :colspan="8" class="py-8 text-center text-muted-foreground">{{ t('admin.reports.noData') }}</TableCell></TableRow>
                <TableRow v-for="expense in expensesRes?.expenses ?? []" :key="expense.id">
                  <TableCell class="whitespace-nowrap">{{ expense.paid_at.slice(0, 10) }}</TableCell><TableCell>{{ expense.description }}<span v-if="expense.vendor" class="block text-xs text-muted-foreground">{{ expense.vendor }}<span v-if="expense.reference"> · {{ expense.reference }}</span></span></TableCell><TableCell>{{ expense.expense_account_name }}</TableCell><TableCell>{{ expense.payment_account_name }}</TableCell><TableCell class="text-right tabular-nums">{{ formatCurrency(Number(expense.amount)) }}</TableCell><TableCell>{{ expense.status }}</TableCell><TableCell><a v-if="expense.proof_url" :href="expense.proof_url" target="_blank" rel="noopener noreferrer" class="text-primary underline">{{ t('admin.accounting.openProof') }}</a></TableCell><TableCell><Button v-if="canPostAccounting && expense.status === 'PAID'" variant="outline" size="sm" @click="voidExpense(expense.id)">{{ t('admin.accounting.voidExpense') }}</Button></TableCell>
                </TableRow>
              </TableBody>
            </Table>
          </div>
        </CardContent>
      </Card>

      <!-- Statement table -->
      <Card v-if="stmt">
        <CardHeader>
          <CardTitle class="text-base">{{ t(tabs.find((x) => x.key === activeTab)?.labelKey ?? '') }}</CardTitle>
        </CardHeader>
        <CardContent class="p-0">
          <div class="overflow-x-auto">
          <Table class="min-w-[640px]">
            <TableHeader>
              <TableRow>
                <TableHead>{{ t('admin.accounting.colCode') }}</TableHead>
                <TableHead>{{ t('admin.accounting.colAccount') }}</TableHead>
                <TableHead class="hidden sm:table-cell">{{ t('admin.accounting.colType') }}</TableHead>
                <TableHead class="text-right">{{ t('admin.accounting.colDebit') }}</TableHead>
                <TableHead class="text-right">{{ t('admin.accounting.colCredit') }}</TableHead>
                <TableHead class="text-right">{{ t('admin.accounting.colBalance') }}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-if="loading">
                <TableCell :colspan="6" class="text-center py-8 text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell>
              </TableRow>
              <template v-else>
                <TableRow v-if="(stmt?.lines ?? []).length === 0">
                  <TableCell :colspan="6" class="text-center py-8 text-muted-foreground">{{ t('admin.reports.noData') }}</TableCell>
                </TableRow>
                <TableRow
                  v-for="(l, i) in (stmt?.lines ?? [])"
                  :key="i"
                  :class="l.is_total ? 'font-bold bg-muted/40' : l.is_subtotal ? 'font-semibold' : ''"
                >
                  <TableCell>{{ l.account_code }}</TableCell>
                  <TableCell>{{ l.account_name }}</TableCell>
                  <TableCell class="hidden sm:table-cell text-muted-foreground">{{ l.account_type }}</TableCell>
                  <TableCell class="text-right tabular-nums">{{ l.debit !== '0.00' ? formatCurrency(Number(l.debit)) : '' }}</TableCell>
                  <TableCell class="text-right tabular-nums">{{ l.credit !== '0.00' ? formatCurrency(Number(l.credit)) : '' }}</TableCell>
                  <TableCell class="text-right font-medium tabular-nums">{{ formatCurrency(Number(l.balance)) }}</TableCell>
                </TableRow>
              </template>
            </TableBody>
          </Table>
          </div>
          <div v-if="(stmt?.lines ?? []).length > 0" class="flex flex-wrap justify-end gap-x-4 gap-y-2 p-4 border-t text-sm font-semibold">
            <span>{{ t('admin.accounting.colDebit') }}: {{ formatCurrency(Number(stmt?.total_debit ?? 0)) }}</span>
            <span>{{ t('admin.accounting.colCredit') }}: {{ formatCurrency(Number(stmt?.total_credit ?? 0)) }}</span>
            <span>{{ t('admin.accounting.colBalance') }}: {{ formatCurrency(Number(stmt?.total_balance ?? 0)) }}</span>
          </div>
        </CardContent>
      </Card>

      <!-- General journal -->
      <Card v-if="activeTab === 'general-journal'">
        <CardHeader>
          <CardTitle class="text-base">{{ t('admin.accounting.tabGeneralJournal') }}</CardTitle>
        </CardHeader>
        <CardContent class="p-0">
          <div class="overflow-x-auto">
          <Table class="min-w-[720px]">
            <TableHeader>
              <TableRow>
                <TableHead>{{ t('admin.accounting.colEntry') }}</TableHead>
                <TableHead>{{ t('admin.accounting.colDate') }}</TableHead>
                <TableHead class="hidden md:table-cell">{{ t('admin.accounting.colType') }}</TableHead>
                <TableHead class="hidden sm:table-cell">{{ t('admin.accounting.colStatus') }}</TableHead>
                <TableHead>{{ t('admin.accounting.colAccount') }}</TableHead>
                <TableHead class="text-right">{{ t('admin.accounting.colDebit') }}</TableHead>
                <TableHead class="text-right">{{ t('admin.accounting.colCredit') }}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-if="loading">
                <TableCell :colspan="7" class="text-center py-8 text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell>
              </TableRow>
              <template v-else>
                <TableRow v-if="!journal || (journal.journals ?? []).length === 0">
                  <TableCell :colspan="7" class="text-center py-8 text-muted-foreground">{{ t('admin.reports.noData') }}</TableCell>
                </TableRow>
                <template v-for="j in (journal?.journals ?? [])" :key="j.id">
                  <TableRow v-for="(l, idx) in (j.lines ?? [])" :key="j.id + idx">
                    <TableCell v-if="idx === 0" :rowspan="(j.lines ?? []).length" class="align-top font-medium whitespace-nowrap">{{ j.entry_number }}</TableCell>
                    <TableCell v-if="idx === 0" :rowspan="(j.lines ?? []).length" class="align-top whitespace-nowrap">{{ j.entry_date }}</TableCell>
                    <TableCell v-if="idx === 0" :rowspan="(j.lines ?? []).length" class="hidden md:table-cell align-top">{{ j.entry_type }}</TableCell>
                    <TableCell v-if="idx === 0" :rowspan="(j.lines ?? []).length" class="hidden sm:table-cell align-top">
                      <span class="inline-flex items-center gap-1">
                        <FileText class="h-3.5 w-3.5" /> {{ j.status }}
                      </span>
                    </TableCell>
                    <TableCell>{{ l.account_code }} — {{ l.account_name }}</TableCell>
                    <TableCell class="text-right tabular-nums">{{ l.debit !== '0.00' ? formatCurrency(Number(l.debit)) : '' }}</TableCell>
                    <TableCell class="text-right tabular-nums">{{ l.credit !== '0.00' ? formatCurrency(Number(l.credit)) : '' }}</TableCell>
                  </TableRow>
                </template>
              </template>
            </TableBody>
          </Table>
          </div>
        </CardContent>
      </Card>

      <!-- General ledger -->
      <Card v-if="activeTab === 'general-ledger'">
        <CardHeader>
          <CardTitle class="text-base">{{ t('admin.accounting.tabGeneralLedger') }}</CardTitle>
        </CardHeader>
        <CardContent class="p-0">
          <div class="flex flex-wrap items-center gap-3 p-4 border-b">
            <label class="text-sm font-medium">{{ t('admin.accounting.colAccount') }}</label>
            <select
              v-model="selectedAccount"
              class="h-9 w-full min-w-0 max-w-[calc(100vw-2rem)] rounded-md border bg-background px-3 text-sm sm:w-auto sm:min-w-56"
              @change="onLedgerAccountChange"
            >
              <option v-if="accountsCache" v-for="a in accountsCache.accounts" :key="a.id" :value="a.id">
                {{ a.code }} — {{ a.name }}{{ isSuperadmin && !selectedStoreID ? ` · ${storeNameFor(a.store_id)}` : '' }}
              </option>
            </select>
          </div>
          <div class="overflow-x-auto">
          <Table class="min-w-[640px]">
            <TableHeader>
              <TableRow>
                <TableHead>{{ t('admin.accounting.colDate') }}</TableHead>
                <TableHead>{{ t('admin.accounting.colEntry') }}</TableHead>
                <TableHead class="text-right">{{ t('admin.accounting.colDebit') }}</TableHead>
                <TableHead class="text-right">{{ t('admin.accounting.colCredit') }}</TableHead>
                <TableHead class="text-right">{{ t('admin.accounting.colBalance') }}</TableHead>
                <TableHead class="hidden md:table-cell">{{ t('admin.accounting.colAccount') }}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-if="loading">
                <TableCell :colspan="6" class="text-center py-8 text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell>
              </TableRow>
              <template v-else>
                <TableRow v-if="!ledger || (ledger.lines ?? []).length === 0">
                  <TableCell :colspan="6" class="text-center py-8 text-muted-foreground">{{ t('admin.reports.noData') }}</TableCell>
                </TableRow>
                <TableRow v-for="l in (ledger?.lines ?? [])" :key="l.entry_id + l.entry_number">
                  <TableCell class="whitespace-nowrap">{{ l.entry_date }}</TableCell>
                  <TableCell class="whitespace-nowrap">{{ l.entry_number }}</TableCell>
                  <TableCell class="text-right tabular-nums">{{ l.debit !== '0.00' ? formatCurrency(Number(l.debit)) : '' }}</TableCell>
                  <TableCell class="text-right tabular-nums">{{ l.credit !== '0.00' ? formatCurrency(Number(l.credit)) : '' }}</TableCell>
                  <TableCell class="text-right font-medium tabular-nums">{{ formatCurrency(Number(l.balance)) }}</TableCell>
                  <TableCell class="hidden md:table-cell text-muted-foreground">{{ l.memo }}</TableCell>
                </TableRow>
              </template>
            </TableBody>
          </Table>
          </div>
          <div v-if="ledger" class="flex flex-wrap justify-end gap-x-4 gap-y-2 p-4 border-t text-sm font-semibold">
            <span>{{ t('admin.accounting.colBalance') }}: {{ formatCurrency(Number(ledger.running_balance)) }}</span>
          </div>
        </CardContent>
      </Card>

      <!-- Validate -->
      <Card v-if="activeTab === 'validate'">
        <CardHeader>
          <CardTitle class="text-base">{{ t('admin.accounting.tabValidate') }}</CardTitle>
        </CardHeader>
        <CardContent class="p-0">
          <div class="overflow-x-auto">
          <Table class="min-w-[640px]">
            <TableHeader>
              <TableRow>
                <TableHead>{{ t('admin.accounting.colCode') }}</TableHead>
                <TableHead class="hidden sm:table-cell">{{ t('admin.accounting.colSeverity') }}</TableHead>
                <TableHead>{{ t('admin.accounting.colMessage') }}</TableHead>
                <TableHead class="text-right">{{ t('admin.accounting.colExpected') }}</TableHead>
                <TableHead class="text-right">{{ t('admin.accounting.colActual') }}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <TableRow v-if="loading">
                <TableCell :colspan="5" class="text-center py-8 text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell>
              </TableRow>
              <template v-else>
                <TableRow v-if="!validateRes || (validateRes.warnings ?? []).length === 0">
                  <TableCell :colspan="5" class="text-center py-8 text-muted-foreground">
                    <CheckCircle2 class="inline h-4 w-4 mr-1.5 text-emerald-600" /> {{ t('admin.accounting.allValid') }}
                  </TableCell>
                </TableRow>
                <TableRow v-for="(w, i) in (validateRes?.warnings ?? [])" :key="i">
                  <TableCell class="font-mono text-xs">{{ w.code }}</TableCell>
                  <TableCell class="hidden sm:table-cell">
                    <span :class="w.severity === 'ERROR' ? 'text-destructive' : 'text-amber-600'">{{ w.severity }}</span>
                  </TableCell>
                  <TableCell>{{ w.message }}</TableCell>
                  <TableCell class="text-right tabular-nums">{{ formatCurrency(Number(w.expected)) }}</TableCell>
                  <TableCell class="text-right tabular-nums">{{ formatCurrency(Number(w.actual)) }}</TableCell>
                </TableRow>
              </template>
            </TableBody>
          </Table>
          </div>
        </CardContent>
      </Card>
    </div>
  </DashboardShell>
</template>
