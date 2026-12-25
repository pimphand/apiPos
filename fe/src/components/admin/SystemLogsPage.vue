<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { systemLogsService } from '@/services/systemLogs';
import { useLocaleStore } from '@/stores/locale';
import { usePageGuard } from '@/composables/usePageGuard';
import { apiMessage } from '@/lib/apiError';
import Button from '@/components/ui/button/Button.vue';
import Card from '@/components/ui/card/Card.vue';
import CardContent from '@/components/ui/card/CardContent.vue';
import DashboardShell from '@/components/layout/DashboardShell.vue';
import { Terminal } from '@lucide/vue';

const { isReady, authStore } = usePageGuard();
const t = useLocaleStore().t;
const allowed = computed(() => authStore.currentUser?.role_name === 'superadmin');
const loading = ref(false);
const logs = ref('');
const truncated = ref(false);
const loadedAt = ref<Date | null>(null);

async function load() {
  loading.value = true;
  try {
    const result = await systemLogsService.get();
    logs.value = result.logs;
    truncated.value = result.truncated;
    loadedAt.value = new Date();
  } catch (err) {
    logs.value = apiMessage(err);
    truncated.value = false;
  } finally {
    loading.value = false;
  }
}

watch([isReady, allowed], ([ready, canView]) => {
  if (ready && canView) void load();
}, { immediate: true });
</script>

<template>
  <DashboardShell>
    <div v-if="!allowed" class="rounded-xl border bg-card py-24 text-center">
      <h2 class="text-xl font-semibold">{{ t('admin.systemLogs.accessRestricted') }}</h2>
    </div>

    <div v-else class="flex flex-col gap-4">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 class="text-2xl font-bold">{{ t('admin.systemLogs.title') }}</h2>
          <p class="mt-1 text-muted-foreground">{{ t('admin.systemLogs.description') }}</p>
        </div>
        <Button variant="outline" :disabled="loading" @click="load">
          <Terminal class="mr-2 size-4" />
          {{ loading ? t('admin.systemLogs.loading') : t('admin.systemLogs.refresh') }}
        </Button>
      </div>

      <p v-if="loadedAt" class="text-xs text-muted-foreground">
        {{ t('admin.systemLogs.updatedAt') }} {{ loadedAt.toLocaleTimeString() }}
      </p>

      <Card>
        <CardContent class="p-0">
          <pre class="max-h-[70vh] min-h-80 overflow-auto whitespace-pre-wrap break-all rounded-xl bg-slate-950 p-4 font-mono text-xs leading-5 text-slate-100">{{ logs || (loading ? t('admin.systemLogs.loading') : t('admin.systemLogs.empty')) }}</pre>
        </CardContent>
      </Card>
      <p v-if="truncated" class="text-sm text-amber-600">{{ t('admin.systemLogs.truncated') }}</p>
    </div>
  </DashboardShell>
</template>
