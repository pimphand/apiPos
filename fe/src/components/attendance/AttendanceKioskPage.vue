<script setup lang="ts">
import { ref } from 'vue';
import { apiMessage } from '@/lib/apiError';
import { staffService, type Attendance } from '@/services/staff';
import Button from '@/components/ui/button/Button.vue';
import Input from '@/components/ui/input/Input.vue';

const params = new URLSearchParams(window.location.search);
const form = ref({ store_id: params.get('store_id') ?? '', employee_no: '', pin: '' });
const busy = ref(false);
const message = ref('');
const error = ref('');
const result = ref<Attendance | null>(null);

async function submit(action: 'checkIn' | 'checkOut') {
  if (busy.value) return;
  busy.value = true;
  message.value = '';
  error.value = '';
  result.value = null;
  try {
    result.value = await staffService[action](form.value.store_id.trim(), form.value.employee_no.trim(), form.value.pin);
    message.value = action === 'checkIn' ? 'Check-in berhasil.' : 'Check-out berhasil.';
    form.value.pin = '';
  } catch (cause) {
    error.value = apiMessage(cause);
  } finally {
    busy.value = false;
  }
}
</script>

<template>
  <main class="mx-auto flex min-h-screen max-w-lg items-center px-4 py-10">
    <section class="w-full rounded-xl border bg-card p-6 shadow-sm" aria-labelledby="attendance-title">
      <h1 id="attendance-title" class="text-2xl font-semibold">Absensi karyawan</h1>
      <p class="mb-6 mt-2 text-sm text-muted-foreground">Masukkan nomor karyawan dan PIN absensi untuk mencatat waktu kerja.</p>
      <form class="space-y-4" @submit.prevent>
        <label class="block space-y-1 text-sm font-medium">ID toko
          <Input v-model="form.store_id" autocomplete="organization" required />
        </label>
        <label class="block space-y-1 text-sm font-medium">Nomor karyawan
          <Input v-model="form.employee_no" autocomplete="username" required />
        </label>
        <label class="block space-y-1 text-sm font-medium">PIN absensi
          <Input v-model="form.pin" type="password" inputmode="numeric" autocomplete="current-password" minlength="4" maxlength="8" pattern="[0-9]{4,8}" required />
        </label>
        <div class="grid grid-cols-2 gap-3 pt-2">
          <Button class="w-full" :disabled="busy || !form.store_id || !form.employee_no || !form.pin" @click="submit('checkIn')">Check-in</Button>
          <Button class="w-full" variant="outline" :disabled="busy || !form.store_id || !form.employee_no || !form.pin" @click="submit('checkOut')">Check-out</Button>
        </div>
      </form>
      <p v-if="message" role="status" class="mt-4 rounded-md bg-emerald-50 p-3 text-sm text-emerald-800">{{ message }} {{ result?.check_in_at && message.startsWith('Check-in') ? new Date(result.check_in_at).toLocaleString() : '' }}{{ result?.check_out_at && message.startsWith('Check-out') ? new Date(result.check_out_at).toLocaleString() : '' }}</p>
      <p v-if="error" role="alert" class="mt-4 rounded-md bg-destructive/10 p-3 text-sm text-destructive">{{ error }}</p>
    </section>
  </main>
</template>
