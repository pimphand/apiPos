<script setup lang="ts">
import { computed, onUnmounted, onMounted, ref, watch } from 'vue';
import { useLocaleStore } from '@/stores/locale';
import { useUiStore } from '@/stores/ui';
import { usePageGuard } from '@/composables/usePageGuard';
import { apiMessage } from '@/lib/apiError';
import { can } from '@/lib/rbac';
import { realtime, RealtimeEventType, type RealtimeEvent } from '@/lib/realtime';
import { kdsService, type KDSListResult, type KDSStation, type KDSTicket, type KDSTicketStatus } from '@/services/kds';
import Badge from '@/components/ui/badge/Badge.vue';
import Button from '@/components/ui/button/Button.vue';
import Card from '@/components/ui/card/Card.vue';
import CardContent from '@/components/ui/card/CardContent.vue';

const refreshEvents = new Set<string>([
  RealtimeEventType.saleCreated,
  RealtimeEventType.saleCancelled,
  RealtimeEventType.saleRefunded,
  RealtimeEventType.kdsTicketCreated,
  RealtimeEventType.kdsTicketUpdated,
  RealtimeEventType.kdsOrderReady,
  RealtimeEventType.kdsOrderServed,
]);

const { isReady, authStore } = usePageGuard('kds.read');
const t = useLocaleStore().t;
const ui = useUiStore();
const stations: Array<{ id: KDSStation; label: string }> = [
  { id: 'BAR', label: 'kds.bar' },
  { id: 'KITCHEN', label: 'kds.kitchen' },
  { id: 'READY_TO_SERVE', label: 'kds.readyToServe' },
];
const station = ref<KDSStation>('BAR');
const storeName = ref('');
const tickets = ref<KDSTicket[]>([]);
const page = ref(1);
const perPage = 100;
const total = ref(0);
const loading = ref(false);
const failed = ref(false);
const errorText = ref('');
const busyID = ref('');
const now = ref(Date.now());
let timer: ReturnType<typeof setInterval> | undefined;
let loadVersion = 0;
const canUpdate = computed(() => can(authStore.currentUser, 'kds.update'));
const pageCount = computed(() => Math.max(1, Math.ceil(total.value / perPage)));

function pathStoreName(): string {
  if (typeof window === 'undefined') return '';
  const segment = window.location.pathname.split('/').filter(Boolean)[1] ?? '';
  try {
    return decodeURIComponent(segment);
  } catch {
    return '';
  }
}

async function load(): Promise<void> {
  const version = ++loadVersion;
  loading.value = true;
  failed.value = false;
  errorText.value = '';
  try {
    const requestedStoreName = storeName.value;
    let result: KDSListResult;
    try {
      result = await kdsService.list({ store_name: requestedStoreName, station: station.value, page: page.value, per_page: perPage });
    } catch (error) {
      if (!requestedStoreName || (error as { code?: string })?.code !== 'NOT_FOUND') throw error;
      result = await kdsService.list({ store_name: '', station: station.value, page: page.value, per_page: perPage });
    }
    if (version !== loadVersion) return;
    tickets.value = result.tickets;
    total.value = result.total_count;
    if (result.store_name && result.store_name !== storeName.value) {
      storeName.value = result.store_name;
      window.history.replaceState(null, '', `/kds/${encodeURIComponent(result.store_name)}`);
    }
    if (page.value > pageCount.value) page.value = pageCount.value;
  } catch (error) {
    if (version === loadVersion) {
      failed.value = true;
      errorText.value = apiMessage(error) || t('kds.loadFailed');
    }
  } finally {
    if (version === loadVersion) loading.value = false;
  }
}

function onRealtime(event: RealtimeEvent): void {
  if (refreshEvents.has(event.event)) void load();
}

async function setStatus(ticket: KDSTicket, status: KDSTicketStatus): Promise<void> {
  busyID.value = ticket.ticket_id;
  try {
    await kdsService.updateStatus(ticket.ticket_id, status);
    await load();
  } catch (error) {
    ui.addToast('error', apiMessage(error) || t('kds.updateFailed'));
  } finally {
    busyID.value = '';
  }
}

async function togglePriority(ticket: KDSTicket): Promise<void> {
  busyID.value = ticket.ticket_id;
  try {
    await kdsService.setPriority(ticket.ticket_id, !ticket.is_priority);
    await load();
  } catch (error) {
    ui.addToast('error', apiMessage(error) || t('kds.updateFailed'));
  } finally {
    busyID.value = '';
  }
}

async function markServed(ticket: KDSTicket): Promise<void> {
  busyID.value = ticket.ticket_id;
  try {
    await kdsService.markServed(ticket.ticket_id);
    await load();
  } catch (error) {
    ui.addToast('error', apiMessage(error) || t('kds.updateFailed'));
  } finally {
    busyID.value = '';
  }
}

function elapsed(createdAt: string): string {
  const seconds = Math.max(0, Math.floor((now.value - Date.parse(createdAt)) / 1000));
  if (!Number.isFinite(seconds)) return '—';
  const minutes = Math.floor(seconds / 60);
  const hours = Math.floor(minutes / 60);
  return hours > 0 ? `${hours}:${String(minutes % 60).padStart(2, '0')}:${String(seconds % 60).padStart(2, '0')}` : `${minutes}:${String(seconds % 60).padStart(2, '0')}`;
}

function statusLabel(status: string): string {
  if (status === 'PREPARING') return t('kds.preparing');
  if (status === 'READY') return t('kds.ready');
  return t('kds.queued');
}

watch(station, () => {
  page.value = 1;
  void load();
});
watch(page, () => void load());
const unsubscribeRealtime: Array<() => void> = [];

watch(isReady, (ready) => {
  if (!ready) return;
  storeName.value = pathStoreName();
  for (const event of [
    RealtimeEventType.saleCreated,
    RealtimeEventType.saleCancelled,
    RealtimeEventType.saleRefunded,
    RealtimeEventType.kdsTicketCreated,
    RealtimeEventType.kdsTicketUpdated,
    RealtimeEventType.kdsOrderReady,
    RealtimeEventType.kdsOrderServed,
  ]) unsubscribeRealtime.push(realtime.on(event, onRealtime));
  realtime.connect();
  void load();
}, { once: true });

onMounted(() => {
  timer = setInterval(() => { now.value = Date.now(); }, 1000);
});

onUnmounted(() => {
  if (timer) clearInterval(timer);
  unsubscribeRealtime.forEach((unsubscribe) => unsubscribe());
});
</script>

<template>
  <main class="min-h-dvh bg-muted/40 p-4 sm:p-6">
    <div class="mx-auto max-w-[1600px] space-y-5">
      <header class="flex flex-wrap items-center justify-between gap-3">
        <div>
          <p class="text-sm font-medium text-muted-foreground">{{ storeName }}</p>
          <h1 class="text-2xl font-bold">{{ t('kds.title') }}</h1>
        </div>
        <Button variant="outline" :disabled="loading" @click="load">{{ t('kds.refresh') }}</Button>
      </header>

      <nav class="flex flex-wrap gap-2" :aria-label="t('kds.stations')">
        <Button
          v-for="item in stations"
          :key="item.id"
          :variant="station === item.id ? 'default' : 'outline'"
          @click="station = item.id"
        >
          {{ t(item.label) }}
          <Badge variant="secondary" class="ml-2 tabular-nums">{{ station === item.id ? total : '' }}</Badge>
        </Button>
      </nav>

      <div v-if="failed" class="rounded-lg border border-destructive/30 bg-card p-6 text-center">
        <p class="text-sm text-destructive">{{ errorText }}</p>
        <Button class="mt-3" variant="outline" @click="load">{{ t('kds.retry') }}</Button>
      </div>
      <div v-else-if="loading && tickets.length === 0" class="py-16 text-center text-muted-foreground">{{ t('common.loading') }}</div>
      <div v-else-if="tickets.length === 0" class="rounded-lg border bg-card py-16 text-center text-muted-foreground">
        {{ t('kds.empty') }}
      </div>
      <div v-else class="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
        <Card v-for="ticket in tickets" :key="ticket.ticket_id" class="overflow-hidden">
          <CardContent class="space-y-4 p-4">
            <div class="flex items-start justify-between gap-3">
              <div>
                <p class="text-lg font-bold">{{ ticket.display_code }}</p>
                <p class="text-sm text-muted-foreground">
                  <span v-if="ticket.table_no">{{ t('kds.table') }} {{ ticket.table_no }} · </span>
                  {{ t('kds.elapsed') }} {{ elapsed(ticket.created_at) }}
                </p>
              </div>
              <div class="flex flex-col items-end gap-1">
                <Badge :variant="ticket.status === 'READY' ? 'default' : 'secondary'">{{ statusLabel(ticket.status) }}</Badge>
                <Badge v-if="ticket.is_priority" variant="destructive">{{ t('kds.priority') }}</Badge>
              </div>
            </div>

            <ul class="divide-y rounded-md border">
              <li v-for="(item, index) in ticket.items" :key="`${ticket.ticket_id}-${index}`" class="flex justify-between gap-3 px-3 py-2 text-sm">
                <span>{{ item.name }}<span v-if="item.variant" class="text-muted-foreground"> · {{ item.variant }}</span></span>
                <strong class="shrink-0">×{{ item.quantity }}</strong>
              </li>
            </ul>

            <div v-if="ticket.notes" class="rounded-md bg-muted p-3 text-sm">
              <span class="font-semibold">{{ t('kds.notes') }}:</span> {{ ticket.notes }}
            </div>

            <div v-if="canUpdate" class="flex flex-wrap gap-2">
              <Button
                v-if="station === 'READY_TO_SERVE'"
                :disabled="busyID === ticket.ticket_id"
                @click="markServed(ticket)"
              >{{ t('kds.markServed') }}</Button>
              <template v-else>
                <Button
                  v-if="ticket.status === 'QUEUED'"
                  :disabled="busyID === ticket.ticket_id"
                  @click="setStatus(ticket, 'PREPARING')"
                >{{ t('kds.start') }}</Button>
                <Button
                  v-else-if="ticket.status === 'PREPARING'"
                  :disabled="busyID === ticket.ticket_id"
                  @click="setStatus(ticket, 'READY')"
                >{{ t('kds.markReady') }}</Button>
                <Button
                  v-if="ticket.status !== 'READY'"
                  variant="outline"
                  :disabled="busyID === ticket.ticket_id"
                  @click="togglePriority(ticket)"
                >{{ ticket.is_priority ? t('kds.removePriority') : t('kds.setPriority') }}</Button>
              </template>
            </div>
          </CardContent>
        </Card>
      </div>

      <footer v-if="pageCount > 1" class="flex items-center justify-between border-t pt-4">
        <Button variant="outline" :disabled="page <= 1 || loading" @click="page--">{{ t('common.previous') }}</Button>
        <span class="text-sm text-muted-foreground">{{ page }} / {{ pageCount }}</span>
        <Button variant="outline" :disabled="page >= pageCount || loading" @click="page++">{{ t('common.next') }}</Button>
      </footer>
    </div>
  </main>
</template>
