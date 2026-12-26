<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { usePageGuard } from '@/composables/usePageGuard';
import { useUiStore } from '@/stores/ui';
import { apiMessage } from '@/lib/apiError';
import { employeeCreateSchema, employeeSchema } from '@/lib/validators';
import { recordsWithId } from '@/lib/records';
import { can } from '@/lib/rbac';
import { staffService, type Employee, type EmployeeInput, type EmployeeDocument, type Schedule, type TimeOff, type ShiftSwap, type Attendance, type PayrollRun, type PerformanceReview, type Payslip } from '@/services/staff';
import { userService } from '@/services/user';
import { roleService } from '@/services/role';
import UsersPage from '@/components/admin/UsersPage.vue';
import type { User } from '@/types';
import Button from '@/components/ui/button/Button.vue';
import Input from '@/components/ui/input/Input.vue';
import Label from '@/components/ui/label/Label.vue';
import Badge from '@/components/ui/badge/Badge.vue';
import { Card, CardContent } from '@/components/ui/card';
import DashboardShell from '@/components/layout/DashboardShell.vue';

const { isReady, allowed, authStore } = usePageGuard('schedules.read');
const ui = useUiStore();
const tabs = [
  { id: 'employees', label: 'Karyawan', permission: 'employees.read' },
  { id: 'users', label: 'Akun login', permission: 'users.read' },
  { id: 'schedule', label: 'Jadwal & izin', permission: 'schedules.read' },
  { id: 'attendance', label: 'Absensi', permission: 'attendance.read' },
  { id: 'payroll', label: 'Payroll', permission: 'payroll.read' },
  { id: 'evaluation', label: 'Evaluasi', permission: 'evaluations.read' },
] as const;
type Tab = typeof tabs[number]['id'];
const props = defineProps<{ initialTab?: Tab }>();
const tab = ref<Tab>(props.initialTab ?? 'employees');
const loading = ref(false);
const employees = ref<Employee[]>([]);
const employeeOptions = ref<Employee[]>([]);
const loginUsers = ref<User[]>([]);
const schedules = ref<Schedule[]>([]);
const timeOff = ref<TimeOff[]>([]);
const swaps = ref<ShiftSwap[]>([]);
const attendance = ref<Attendance[]>([]);
const payrollRuns = ref<PayrollRun[]>([]);
const reviews = ref<PerformanceReview[]>([]);
const documents = ref<EmployeeDocument[]>([]);
const selectedEmployee = ref('');
const payslip = ref<Payslip | null>(null);
const page = ref(1);
const total = ref(0);
const perPage = 20;
const pageCount = computed(() => Math.max(1, Math.ceil(total.value / perPage)));
const search = ref('');
const canCreateEmployee = computed(() => can(authStore.currentUser, 'employees.create'));
const canUpdateEmployee = computed(() => can(authStore.currentUser, 'employees.update'));
const canManageEmployeeLogin = computed(() => can(authStore.currentUser, 'users.create'));
const canReadEmployeeProfiles = computed(() => can(authStore.currentUser, 'employees.read'));
const canDeleteEmployeeDocument = computed(() => can(authStore.currentUser, 'employees.delete'));
const canManageSchedule = computed(() => can(authStore.currentUser, 'schedules.create'));
const canReviewSchedule = computed(() => can(authStore.currentUser, 'schedules.approve'));
const canManagePayroll = computed(() => can(authStore.currentUser, 'payroll.manage'));
const canReadPayroll = computed(() => can(authStore.currentUser, 'payroll.read'));
const canApprovePayroll = computed(() => can(authStore.currentUser, 'payroll.approve'));
const canCreateReview = computed(() => can(authStore.currentUser, 'evaluations.create'));
const canAcknowledgeReview = computed(() => can(authStore.currentUser, 'evaluations.acknowledge'));
const selfService = computed(() => ['employee', 'cashier'].includes(authStore.currentUser?.role_name ?? ''));

const emptyEmployeeForm = () => ({ user_id: '', employee_no: '', full_name: '', position_title: '', phone: '', email: '', started_at: '', login_username: '', login_password: '', login_role: 'employee' as 'employee' | 'cashier' });
const employeeForm = ref(emptyEmployeeForm());
const editingEmployee = ref('');
const employeeLoginRequired = computed(() => canManageEmployeeLogin.value && (!editingEmployee.value || !employeeForm.value.user_id));
const employeeFormValid = computed(() => (employeeLoginRequired.value
  ? employeeCreateSchema.safeParse(employeeForm.value).success
  : employeeSchema.safeParse(employeeForm.value).success));
const scheduleForm = ref({ employee_id: '', kind: 'WORK', title: '', starts_at: '', ends_at: '', break_minutes: 0 });
const timeOffForm = ref({ starts_at: '', ends_at: '', reason: '' });
const swapForm = ref({ schedule_id: '', target_schedule_id: '' });
const pinForm = ref({ employee_id: '', pin: '' });
const attendanceFilter = ref({ employee_id: '', start_date: '', end_date: '' });
const compForm = ref({ employee_id: '', base_salary: '', allowances: '0', effective_from: new Date().toISOString().slice(0, 10) });
const compList = ref([] as Array<{ id: string; employee_id: string; base_salary: string; allowances: string; effective_from: string }>);
const runForm = ref({ period_start: new Date().toISOString().slice(0, 8) + '01', period_end: new Date().toISOString().slice(0, 10) });
const adjustment = ref({ employee_id: '', item_type: 'OVERTIME', description: '', amount: '', deduction_category: '', legal_basis: '', authorization_reference: '' });
const adjustments = ref<Array<{ employee_id: string; item_type: string; description: string; amount: string; deduction_category?: string; legal_basis?: string; authorization_reference?: string }>>([]);
const payslipEmployeeId = ref('');
const reviewForm = ref({ employee_id: '', period_start: new Date().toISOString().slice(0, 8) + '01', period_end: new Date().toISOString().slice(0, 10), performance_score: '3', comments: '' });

function notifyError(error: unknown) { ui.addToast('error', apiMessage(error)); }
function rfc3339(value: string) { return value ? new Date(value).toISOString() : ''; }
function visibleTabs() { return tabs.filter((item) => can(authStore.currentUser, item.permission)); }

async function loadEmployees() {
  const result = await staffService.employees({ search: search.value || undefined, page: page.value, per_page: perPage });
  employees.value = recordsWithId<Employee>(result.employees); total.value = result.total_count ?? 0;
  if (!selectedEmployee.value && employees.value[0]) selectedEmployee.value = employees.value[0].id;
}
async function loadEmployeeOptions() {
  employeeOptions.value = recordsWithId<Employee>((await staffService.employees({ page: 1, per_page: 100 })).employees);
}
async function loadLoginUsers() {
  try {
    const [roles, linkedEmployees] = await Promise.all([
      roleService.list({ page: 1, per_page: 100 }),
      staffService.employees({ page: 1, per_page: 100 }),
    ]);
    const roleIds = recordsWithId<{ id: string; name: string }>(roles.roles).filter((role) => role.name === 'employee' || role.name === 'cashier').map((role) => role.id);
    const users = recordsWithId<User>((await Promise.all(roleIds.map((role_id) => userService.list({ role_id, is_active: 'true', page: 1, per_page: 100 })))).flatMap((result) => result.users ?? []));
    const linkedIds = new Set(recordsWithId<Employee>(linkedEmployees.employees).map((employee) => employee.user_id).filter(Boolean));
    loginUsers.value = users.filter((user) => !linkedIds.has(user.id));
  } catch (error) { notifyError(error); }
}
const futureWorkSchedules = computed(() => schedules.value.filter((item) => item.status === 'PUBLISHED' && item.kind === 'WORK' && new Date(item.starts_at).getTime() > Date.now()));
const ownSchedules = computed(() => futureWorkSchedules.value.filter((item) => item.is_current_employee));
const swapTargets = computed(() => futureWorkSchedules.value.filter((item) => !item.is_current_employee));
async function searchEmployees() { page.value = 1; await loadEmployees(); }
async function changeEmployeePage(delta: number) { page.value += delta; await loadEmployees(); }
async function loadTab() {
  loading.value = true;
  try {
    if (tab.value === 'employees') {
      await loadEmployees();
    }
    if (tab.value === 'schedule') {
      if (canManageSchedule.value) await loadEmployeeOptions();
      const [scheduleResult, timeOffResult, swapResult] = await Promise.all([
        staffService.schedules({ page: 1, per_page: 100 }), staffService.timeOff({ page: 1, per_page: 100 }), staffService.shiftSwaps({ page: 1, per_page: 100 }),
      ]);
      schedules.value = scheduleResult.schedules ?? []; timeOff.value = timeOffResult.requests ?? []; swaps.value = swapResult.requests ?? [];
    }
    if (tab.value === 'attendance') {
      if (canReadEmployeeProfiles.value) await loadEmployeeOptions();
      const result = await staffService.attendance({ ...attendanceFilter.value, page: 1, per_page: 100 }); attendance.value = result.sessions ?? [];
    }
    if (tab.value === 'payroll') {
      if (canReadPayroll.value) await loadEmployeeOptions();
      payrollRuns.value = (await staffService.payrollRuns({ page: 1, per_page: 100 })).runs ?? [];
      if (!payslipEmployeeId.value && employeeOptions.value[0]) payslipEmployeeId.value = employeeOptions.value[0].id;
    }
    if (tab.value === 'evaluation') {
      if (canReadEmployeeProfiles.value) await loadEmployeeOptions();
      reviews.value = (await staffService.reviews({ page: 1, per_page: 100 })).reviews ?? [];
    }
  } catch (error) { notifyError(error); } finally { loading.value = false; }
}
watch(isReady, (ready) => {
  if (!ready) return;
  const available = visibleTabs();
  tab.value = props.initialTab && available.some((item) => item.id === props.initialTab)
    ? props.initialTab
    : available[0]?.id ?? 'employees';
  void loadTab();
}, { immediate: true });
watch(tab, () => { if (isReady.value) void loadTab(); });

function editEmployee(employee: Employee) {
  editingEmployee.value = employee.id;
  employeeForm.value = { ...emptyEmployeeForm(), user_id: employee.user_id || '', employee_no: employee.employee_no, full_name: employee.full_name, position_title: employee.position_title, phone: employee.phone, email: employee.email, started_at: employee.started_at };
  if (!employee.user_id) void loadLoginUsers();
}
function clearEmployeeForm() { editingEmployee.value = ''; employeeForm.value = emptyEmployeeForm(); }
async function saveEmployee() {
  if (!employeeFormValid.value) return;
  try {
    const data: EmployeeInput = { ...employeeForm.value };
    if (!employeeLoginRequired.value) {
      delete data.login_username;
      delete data.login_password;
      delete data.login_role;
    }
    if (editingEmployee.value) await staffService.updateEmployee(editingEmployee.value, data);
    else await staffService.createEmployee(data);
    clearEmployeeForm(); await loadEmployees(); ui.addToast('success', 'Data karyawan tersimpan');
  } catch (error) { notifyError(error); }
}
async function changeStatus(employee: Employee) {
  try { await staffService.setEmployeeStatus(employee.id, employee.status === 'ACTIVE' ? 'INACTIVE' : 'ACTIVE'); await loadEmployees(); }
  catch (error) { notifyError(error); }
}
async function loadDocuments(employeeId: string) {
  selectedEmployee.value = employeeId;
  try { documents.value = await staffService.documents(employeeId); } catch (error) { notifyError(error); }
}
async function uploadDocument(event: Event) {
  const input = event.target as HTMLInputElement; const file = input.files?.[0]; if (!file || !selectedEmployee.value) return;
  try { await staffService.uploadDocument(selectedEmployee.value, file, 'OTHER', ''); documents.value = await staffService.documents(selectedEmployee.value); ui.addToast('success', 'Dokumen diunggah'); }
  catch (error) { notifyError(error); } finally { input.value = ''; }
}
async function saveSchedule() {
  try { await staffService.createSchedule({ ...scheduleForm.value, starts_at: rfc3339(scheduleForm.value.starts_at), ends_at: rfc3339(scheduleForm.value.ends_at), status: 'PUBLISHED' }); scheduleForm.value = { employee_id: '', kind: 'WORK', title: '', starts_at: '', ends_at: '', break_minutes: 0 }; await loadTab(); ui.addToast('success', 'Jadwal tersimpan'); }
  catch (error) { notifyError(error); }
}
async function cancelSchedule(item: Schedule) {
  try { await staffService.updateSchedule(item.id, { ...item, status: 'CANCELLED' }); await loadTab(); } catch (error) { notifyError(error); }
}
async function requestTimeOff() {
  try { await staffService.requestTimeOff({ starts_at: rfc3339(timeOffForm.value.starts_at), ends_at: rfc3339(timeOffForm.value.ends_at), reason: timeOffForm.value.reason }); await loadTab(); ui.addToast('success', 'Permintaan izin dikirim'); }
  catch (error) { notifyError(error); }
}
async function reviewTimeOff(item: TimeOff, decision: string) {
  try { await staffService.reviewTimeOff(item.id, decision, ''); await loadTab(); } catch (error) { notifyError(error); }
}
async function requestSwap() {
  try { await staffService.requestShiftSwap(swapForm.value.schedule_id, swapForm.value.target_schedule_id); await loadTab(); ui.addToast('success', 'Permintaan tukar shift dikirim'); }
  catch (error) { notifyError(error); }
}
async function reviewSwap(item: ShiftSwap, decision: string) {
  try { await staffService.reviewShiftSwap(item.id, decision, ''); await loadTab(); } catch (error) { notifyError(error); }
}
async function setPin() {
  try { await staffService.setPin(pinForm.value.employee_id, pinForm.value.pin); pinForm.value.pin = ''; ui.addToast('success', 'PIN absensi diperbarui'); }
  catch (error) { notifyError(error); }
}
async function saveCompensation() {
  try { await staffService.setCompensation(compForm.value); compList.value = (await staffService.compensation({ employee_id: compForm.value.employee_id, page: 1, per_page: 100 })).compensation; ui.addToast('success', 'Kompensasi disimpan'); }
  catch (error) { notifyError(error); }
}
function addAdjustment() {
  if (!adjustment.value.employee_id || !adjustment.value.description || !adjustment.value.amount) return;
  adjustments.value.push({ ...adjustment.value }); adjustment.value = { employee_id: '', item_type: 'OVERTIME', description: '', amount: '', deduction_category: '', legal_basis: '', authorization_reference: '' };
}
async function createPayroll() {
  try { await staffService.createPayrollRun({ ...runForm.value, adjustments: adjustments.value }); adjustments.value = []; await loadTab(); ui.addToast('success', 'Draft payroll dibuat'); }
  catch (error) { notifyError(error); }
}
async function changePayrollStatus(run: PayrollRun, action: 'approve' | 'paid') {
  try { if (action === 'approve') await staffService.approvePayrollRun(run.id); else await staffService.markPayrollPaid(run.id); await loadTab(); }
  catch (error) { notifyError(error); }
}
async function showPayslip(run: PayrollRun) {
  if (!payslipEmployeeId.value) return;
  try { payslip.value = await staffService.payslip(run.id, payslipEmployeeId.value); } catch (error) { notifyError(error); }
}
async function acknowledgeReview(review: PerformanceReview) {
  try { await staffService.acknowledgeReview(review.id); await loadTab(); ui.addToast('success', 'Evaluasi telah dikonfirmasi'); }
  catch (error) { notifyError(error); }
}
async function createReview() {
  try { await staffService.createReview({ ...reviewForm.value, period_start: reviewForm.value.period_start, period_end: reviewForm.value.period_end }); await loadTab(); ui.addToast('success', 'Evaluasi disimpan'); }
  catch (error) { notifyError(error); }
}

const visibleEmployees = computed(() => employees.value);
function printPayslip() { window.print(); }
async function removeDocument(document: EmployeeDocument) {
  try { await staffService.deleteDocument(document.employee_id, document.id); await loadDocuments(document.employee_id); }
  catch (error) { notifyError(error); }
}
</script>

<template>
  <DashboardShell>
    <section v-if="!allowed" class="rounded-xl border bg-card p-8 text-center">
      <h2 class="text-xl font-semibold">Akses dibatasi</h2>
      <p class="mt-2 text-muted-foreground">Akun ini tidak memiliki akses manajemen karyawan.</p>
    </section>
    <UsersPage v-else-if="tab === 'users'" embedded />
    <div v-else class="space-y-5">
      <header><h1 class="text-2xl font-bold">Manajemen Karyawan</h1><p class="mt-1 text-muted-foreground">Data karyawan, jadwal, absensi, payroll, dan evaluasi. Akun login bisa dibuat langsung bersama data karyawan.</p></header>
      <nav class="flex flex-wrap gap-2" aria-label="Bagian manajemen karyawan">
        <Button v-for="item in visibleTabs()" :key="item.id" size="sm" :variant="tab === item.id ? 'default' : 'outline'" @click="tab = item.id">{{ item.label }}</Button>
      </nav>

      <div v-if="tab === 'employees'" class="grid gap-4 xl:grid-cols-[1.1fr_.9fr]">
        <Card><CardContent class="space-y-4 pt-5">
          <div class="flex flex-wrap items-end gap-2"><div class="min-w-56 flex-1 space-y-1"><Label>Cari karyawan</Label><Input v-model="search" placeholder="Nama, nomor, jabatan" @keyup.enter="searchEmployees" /></div><Button variant="outline" @click="searchEmployees">Cari</Button><Button v-if="editingEmployee" variant="outline" @click="clearEmployeeForm">Batal edit</Button></div>
          <div class="overflow-x-auto"><table class="w-full text-sm"><thead><tr class="border-b text-left"><th class="p-2">No.</th><th class="p-2">Nama</th><th class="p-2">Jabatan</th><th class="p-2">Status</th><th class="p-2">Akun login</th><th class="p-2">Aksi</th></tr></thead><tbody><tr v-for="employee in visibleEmployees" :key="employee.id" class="border-b"><td class="p-2">{{ employee.employee_no }}</td><td class="p-2">{{ employee.full_name }}</td><td class="p-2">{{ employee.position_title }}</td><td class="p-2"><Badge>{{ employee.status }}</Badge></td><td class="p-2"><Badge v-if="employee.user_id" variant="outline">Terhubung</Badge><span v-else class="text-muted-foreground">Belum ada</span></td><td class="space-x-2 p-2"><Button v-if="canUpdateEmployee" size="sm" variant="outline" @click="editEmployee(employee)">Edit</Button><Button size="sm" variant="outline" @click="loadDocuments(employee.id)">Dokumen</Button><Button v-if="canUpdateEmployee" size="sm" variant="outline" @click="changeStatus(employee)">{{ employee.status === 'ACTIVE' ? 'Nonaktifkan' : 'Aktifkan' }}</Button></td></tr></tbody></table></div>
          <p v-if="loading" class="text-sm text-muted-foreground">Memuat…</p><div class="flex items-center justify-between gap-3"><p class="text-xs text-muted-foreground">Total: {{ total }}</p><div v-if="pageCount > 1" class="flex items-center gap-2"><Button size="sm" variant="outline" :disabled="page <= 1" @click="changeEmployeePage(-1)">Sebelumnya</Button><span class="text-xs">{{ page }} / {{ pageCount }}</span><Button size="sm" variant="outline" :disabled="page >= pageCount" @click="changeEmployeePage(1)">Berikutnya</Button></div></div>
        </CardContent></Card>
        <Card v-if="canCreateEmployee || editingEmployee"><CardContent class="space-y-3 pt-5">
          <h2 class="font-semibold">{{ editingEmployee ? 'Ubah profil karyawan' : (canManageEmployeeLogin ? 'Tambah karyawan dan akun login' : 'Tambah karyawan') }}</h2>
          <div class="grid gap-3 sm:grid-cols-2">
            <div class="space-y-1"><Label>Nomor karyawan</Label><Input v-model="employeeForm.employee_no" /></div>
            <div class="space-y-1"><Label>Nama lengkap</Label><Input v-model="employeeForm.full_name" /></div>
            <div class="space-y-1"><Label>Jabatan</Label><Input v-model="employeeForm.position_title" /></div>
            <div class="space-y-1"><Label>Tanggal mulai</Label><Input v-model="employeeForm.started_at" type="date" /></div>
            <div class="space-y-1"><Label>Telepon</Label><Input v-model="employeeForm.phone" /></div>
            <div class="space-y-1"><Label>Email</Label><Input v-model="employeeForm.email" type="email" /></div>
            <div v-if="editingEmployee && canManageEmployeeLogin && !employeeForm.user_id" class="col-span-full space-y-1">
              <Label>Gunakan akun login yang sudah ada</Label>
              <select v-model="employeeForm.user_id" class="h-10 w-full rounded-md border bg-background px-3"><option value="">Buat akun login baru</option><option v-for="user in loginUsers" :key="user.id" :value="user.id">{{ user.full_name }} · {{ user.username }} ({{ user.role_name }})</option></select>
            </div>
            <div v-if="employeeLoginRequired" class="col-span-full space-y-3 rounded-lg border p-3">
              <div><h3 class="text-sm font-medium">Akun login</h3><p class="text-xs text-muted-foreground">Akun dibuat otomatis bersama data karyawan. Kata sandi minimal 8 karakter dan harus memuat huruf serta angka.</p></div>
              <div class="grid gap-3 sm:grid-cols-2">
                <div class="space-y-1"><Label>Username</Label><Input v-model="employeeForm.login_username" autocomplete="username" /></div>
                <div class="space-y-1"><Label>Kata sandi awal</Label><Input v-model="employeeForm.login_password" type="password" autocomplete="new-password" /></div>
                <div class="space-y-1"><Label>Hak akses</Label><select v-model="employeeForm.login_role" class="h-10 w-full rounded-md border bg-background px-3"><option value="employee">Karyawan</option><option value="cashier">Kasir</option></select></div>
              </div>
            </div>
            <p v-else-if="employeeForm.user_id" class="col-span-full rounded-lg border p-3 text-sm text-muted-foreground">Akun login sudah terhubung dengan karyawan ini. Ubah atau nonaktifkan akun melalui menu Akun login.</p>
          </div>
          <Button :disabled="!employeeFormValid" @click="saveEmployee">{{ editingEmployee ? 'Simpan perubahan' : (employeeLoginRequired ? 'Simpan karyawan & akun' : 'Simpan karyawan') }}</Button>
        </CardContent></Card>
        <Card v-if="selectedEmployee"><CardContent class="space-y-3 pt-5"><h2 class="font-semibold">Dokumen karyawan</h2><Input v-if="canUpdateEmployee" type="file" accept="application/pdf,image/jpeg,image/png" @change="uploadDocument" /><div v-for="doc in documents" :key="doc.id" class="flex items-center justify-between gap-2 border-b py-2 text-sm"><span>{{ doc.file_name }} · {{ doc.document_type }}</span><span class="flex gap-2"><Button size="sm" variant="outline" :disabled="!doc.download_url" @click="staffService.downloadDocument(doc)">Unduh</Button><Button v-if="canDeleteEmployeeDocument" size="sm" variant="destructive" @click="removeDocument(doc)">Hapus</Button></span></div></CardContent></Card>
      </div>

      <div v-if="tab === 'schedule'" class="grid gap-4 xl:grid-cols-2">
        <Card v-if="canManageSchedule"><CardContent class="space-y-3 pt-5"><h2 class="font-semibold">Buat jadwal</h2><div class="grid gap-3 sm:grid-cols-2"><div class="space-y-1"><Label>Karyawan</Label><select v-model="scheduleForm.employee_id" class="h-10 w-full rounded-md border bg-background px-3"><option value="">Pilih karyawan</option><option v-for="employee in employeeOptions" :key="employee.id" :value="employee.id">{{ employee.employee_no }} — {{ employee.full_name }}</option></select></div><div class="space-y-1"><Label>Jenis jadwal</Label><select v-model="scheduleForm.kind" class="h-10 w-full rounded-md border bg-background px-3"><option value="WORK">Shift kerja</option><option value="DAY_OFF">Hari libur</option></select></div><div class="space-y-1"><Label>Mulai</Label><Input v-model="scheduleForm.starts_at" type="datetime-local" /></div><div class="space-y-1"><Label>Selesai</Label><Input v-model="scheduleForm.ends_at" type="datetime-local" /></div><div class="space-y-1"><Label>Label</Label><Input v-model="scheduleForm.title" placeholder="Pagi / Kasir" /></div><div class="space-y-1"><Label>Istirahat (menit)</Label><Input v-model.number="scheduleForm.break_minutes" type="number" min="0" /></div></div><Button :disabled="!scheduleForm.employee_id || !scheduleForm.starts_at || !scheduleForm.ends_at" @click="saveSchedule">Terbitkan jadwal</Button></CardContent></Card>
        <Card><CardContent class="space-y-3 pt-5"><h2 class="font-semibold">Jadwal</h2><div v-for="item in schedules" :key="item.id" class="flex flex-wrap items-center justify-between gap-2 border-b py-2 text-sm"><span>{{ item.is_current_employee ? 'Saya' : (item.employee_name || 'Karyawan') }} · {{ item.kind }} · {{ new Date(item.starts_at).toLocaleString() }} – {{ new Date(item.ends_at).toLocaleTimeString() }}</span><Button v-if="canManageSchedule && item.status==='PUBLISHED'" size="sm" variant="outline" @click="cancelSchedule(item)">Batalkan</Button></div></CardContent></Card>
        <Card><CardContent class="space-y-3 pt-5"><h2 class="font-semibold">Ajukan izin / tukar shift</h2><div class="grid gap-2 sm:grid-cols-2"><Input v-model="timeOffForm.starts_at" type="datetime-local" aria-label="Mulai izin"/><Input v-model="timeOffForm.ends_at" type="datetime-local" aria-label="Selesai izin"/><Input v-model="timeOffForm.reason" placeholder="Alasan izin"/><Button @click="requestTimeOff">Kirim izin</Button><select v-model="swapForm.schedule_id" class="h-10 rounded-md border bg-background px-3" aria-label="Shift saya"><option value="">Pilih shift saya</option><option v-for="item in ownSchedules" :key="item.id" :value="item.id">{{ new Date(item.starts_at).toLocaleString() }} · {{ item.title || item.kind }}</option></select><select v-model="swapForm.target_schedule_id" class="h-10 rounded-md border bg-background px-3" aria-label="Shift tujuan"><option value="">Pilih shift tujuan</option><option v-for="item in swapTargets" :key="item.id" :value="item.id">{{ item.employee_name }} · {{ new Date(item.starts_at).toLocaleString() }} · {{ item.title || item.kind }}</option></select><Button :disabled="!swapForm.schedule_id || !swapForm.target_schedule_id" @click="requestSwap">Ajukan pertukaran</Button></div><div v-for="item in timeOff" :key="item.id" class="flex justify-between border-t py-2 text-sm"><span>{{ item.reason }} · {{ item.status }}</span><span v-if="canReviewSchedule && item.status==='PENDING'" class="space-x-1"><Button size="sm" @click="reviewTimeOff(item,'APPROVED')">Setujui</Button><Button size="sm" variant="outline" @click="reviewTimeOff(item,'REJECTED')">Tolak</Button></span></div><div v-for="item in swaps" :key="item.id" class="flex justify-between border-t py-2 text-sm"><span>Tukar shift · {{ item.status }}</span><span v-if="canReviewSchedule && item.status==='PENDING'" class="space-x-1"><Button size="sm" @click="reviewSwap(item,'APPROVED')">Setujui</Button><Button size="sm" variant="outline" @click="reviewSwap(item,'REJECTED')">Tolak</Button></span></div></CardContent></Card>
      </div>

      <div v-if="tab === 'attendance'" class="space-y-4">
        <Card v-if="canUpdateEmployee"><CardContent class="flex flex-wrap items-end gap-3 pt-5"><div class="space-y-1"><Label>Karyawan</Label><select v-model="pinForm.employee_id" class="h-10 rounded-md border bg-background px-3"><option value="">Pilih karyawan</option><option v-for="employee in employeeOptions" :key="employee.id" :value="employee.id">{{ employee.employee_no }} — {{ employee.full_name }}</option></select></div><div class="space-y-1"><Label>PIN baru (4–8 digit)</Label><Input v-model="pinForm.pin" type="password" inputmode="numeric" maxlength="8" /></div><Button @click="setPin">Simpan PIN</Button></CardContent></Card>
        <Card><CardContent class="space-y-3 pt-5"><div class="flex flex-wrap items-end gap-2"><div v-if="!selfService" class="space-y-1"><Label>Filter karyawan</Label><select v-model="attendanceFilter.employee_id" class="h-10 rounded-md border bg-background px-3"><option value="">Semua</option><option v-for="employee in employeeOptions" :key="employee.id" :value="employee.id">{{ employee.full_name }}</option></select></div><div class="space-y-1"><Label>Dari</Label><Input v-model="attendanceFilter.start_date" type="date" /></div><div class="space-y-1"><Label>Sampai</Label><Input v-model="attendanceFilter.end_date" type="date" /></div><Button variant="outline" @click="loadTab">Muat absensi</Button></div><div class="overflow-x-auto"><table class="w-full text-sm"><thead><tr class="border-b text-left"><th class="p-2">Karyawan</th><th class="p-2">Check-in</th><th class="p-2">Check-out</th><th class="p-2">Metode</th></tr></thead><tbody><tr v-for="row in attendance" :key="row.id" class="border-b"><td class="p-2">{{ selfService ? 'Saya' : (employeeOptions.find(e=>e.id===row.employee_id)?.full_name || row.employee_id) }}</td><td class="p-2">{{ new Date(row.check_in_at).toLocaleString() }}</td><td class="p-2">{{ row.check_out_at ? new Date(row.check_out_at).toLocaleString() : 'Belum checkout' }}</td><td class="p-2">{{ row.check_in_method }} / {{ row.check_out_method }}</td></tr></tbody></table></div></CardContent></Card>
      </div>

      <div v-if="tab === 'payroll'" class="grid gap-4 xl:grid-cols-2">
        <Card v-if="canManagePayroll"><CardContent class="space-y-3 pt-5"><h2 class="font-semibold">Kompensasi per periode</h2><div class="grid gap-2 sm:grid-cols-2"><select v-model="compForm.employee_id" class="h-10 rounded-md border bg-background px-3"><option value="">Pilih karyawan</option><option v-for="employee in employeeOptions" :key="employee.id" :value="employee.id">{{ employee.full_name }}</option></select><Input v-model="compForm.base_salary" type="number" min="0" step="0.01" placeholder="Gaji pokok"/><Input v-model="compForm.allowances" type="number" min="0" step="0.01" placeholder="Tunjangan"/><Input v-model="compForm.effective_from" type="date"/></div><Button @click="saveCompensation">Simpan kompensasi</Button><div v-for="item in compList" :key="item.id" class="text-sm">{{ item.effective_from }} · {{ item.base_salary }} + {{ item.allowances }}</div></CardContent></Card>
        <Card v-if="canManagePayroll"><CardContent class="space-y-3 pt-5"><h2 class="font-semibold">Buat draft payroll</h2><div class="grid gap-2 sm:grid-cols-2"><Input v-model="runForm.period_start" type="date" aria-label="Awal periode"/><Input v-model="runForm.period_end" type="date" aria-label="Akhir periode"/></div><p class="text-xs text-muted-foreground">Lembur dan potongan dimasukkan sebagai item yang harus diperiksa sebelum payroll disetujui.</p><div class="grid gap-2 sm:grid-cols-2"><select v-model="adjustment.employee_id" class="h-10 rounded-md border bg-background px-3"><option value="">Pilih karyawan</option><option v-for="employee in employeeOptions" :key="employee.id" :value="employee.id">{{ employee.full_name }}</option></select><select v-model="adjustment.item_type" class="h-10 rounded-md border bg-background px-3"><option value="OVERTIME">Lembur</option><option value="EARNING">Tunjangan/pendapatan</option><option value="DEDUCTION">Potongan</option></select><Input v-model="adjustment.description" placeholder="Keterangan"/><Input v-model="adjustment.amount" type="number" min="0.01" step="0.01" placeholder="Nominal"/><template v-if="adjustment.item_type==='DEDUCTION'"><select v-model="adjustment.deduction_category" class="h-10 rounded-md border bg-background px-3" aria-label="Kategori potongan"><option value="">Kategori potongan</option><option value="FINE">Denda</option><option value="DAMAGE">Ganti rugi</option><option value="WAGE_ADVANCE">Uang muka upah</option><option value="RENT">Sewa</option><option value="DEBT">Utang/cicilan</option><option value="OVERPAYMENT">Kelebihan pembayaran</option><option value="THIRD_PARTY">Pihak ketiga</option><option value="TAX">Pajak</option><option value="SOCIAL_SECURITY">Jaminan sosial</option></select><Input v-model="adjustment.legal_basis" placeholder="Dasar perjanjian/aturan"/><Input v-if="['RENT','DEBT','THIRD_PARTY'].includes(adjustment.deduction_category)" v-model="adjustment.authorization_reference" placeholder="Referensi persetujuan tertulis"/></template><Button variant="outline" @click="addAdjustment">Tambah item</Button></div><p v-for="(item,index) in adjustments" :key="index" class="text-sm">{{ employeeOptions.find(e=>e.id===item.employee_id)?.full_name || item.employee_id }} · {{ item.item_type }} · {{ item.description }} · {{ item.amount }}</p><Button @click="createPayroll">Buat draft</Button></CardContent></Card>
        <Card><CardContent class="space-y-3 pt-5"><h2 class="font-semibold">Payroll runs</h2><div v-for="run in payrollRuns" :key="run.id" class="flex flex-wrap items-center justify-between gap-2 border-b py-2 text-sm"><span>{{ run.period_start }} – {{ run.period_end }} · {{ run.status }} · net {{ run.net_total }}</span><span class="space-x-1"><Button size="sm" variant="outline" :disabled="!payslipEmployeeId" @click="showPayslip(run)">Slip</Button><Button v-if="canApprovePayroll && run.status==='DRAFT'" size="sm" @click="changePayrollStatus(run,'approve')">Setujui</Button><Button v-if="canManagePayroll && run.status==='APPROVED'" size="sm" @click="changePayrollStatus(run,'paid')">Tandai dibayar</Button></span></div><div class="flex items-center gap-2"><select v-model="payslipEmployeeId" class="h-10 rounded-md border bg-background px-3" aria-label="Pilih karyawan untuk slip"><option value="">Pilih karyawan</option><option v-for="employee in employeeOptions" :key="employee.id" :value="employee.id">{{ employee.full_name }} · {{ employee.employee_no }}</option></select></div><div v-if="payslip" class="rounded border p-3 text-sm"><h3 class="font-semibold">Slip {{ payslip.employee_name }} · {{ payslip.period_start }}</h3><p>Bruto {{ payslip.gross_total }} · Potongan {{ payslip.deduction_total }} · Bersih {{ payslip.net_total }}</p><div v-for="item in payslip.items" :key="item.id">{{ item.item_type }} · {{ item.description }} · {{ item.amount }}<span v-if="item.item_type==='DEDUCTION'"> · {{ item.deduction_category }} · {{ item.legal_basis }} {{ item.authorization_reference }}</span></div><Button size="sm" variant="outline" class="mt-2" @click="printPayslip">Cetak slip</Button></div></CardContent></Card>
      </div>

      <div v-if="tab === 'evaluation'" class="grid gap-4 xl:grid-cols-2">
        <Card v-if="canCreateReview"><CardContent class="space-y-3 pt-5"><h2 class="font-semibold">Evaluasi periode</h2><div class="grid gap-2 sm:grid-cols-2"><select v-model="reviewForm.employee_id" class="h-10 rounded-md border bg-background px-3"><option value="">Pilih karyawan</option><option v-for="employee in employeeOptions" :key="employee.id" :value="employee.id">{{ employee.full_name }}</option></select><Input v-model="reviewForm.period_start" type="date" aria-label="Awal periode"/><Input v-model="reviewForm.period_end" type="date" aria-label="Akhir periode"/><Input v-model="reviewForm.performance_score" type="number" min="0" max="5" step="0.01" placeholder="Penilaian kinerja (0–5)"/><Input v-model="reviewForm.comments" placeholder="Catatan evaluasi"/></div><Button @click="createReview">Simpan evaluasi</Button></CardContent></Card>
        <Card><CardContent class="space-y-3 pt-5"><h2 class="font-semibold">Hasil evaluasi</h2><div v-for="review in reviews" :key="review.id" class="border-b py-2 text-sm"><p class="font-medium">{{ selfService ? 'Saya' : (employeeOptions.find(e=>e.id===review.employee_id)?.full_name || review.employee_id) }} · {{ review.period_start }}–{{ review.period_end }}</p><p>Hadir {{ review.attended_shifts }}/{{ review.scheduled_shifts }} · terlambat {{ review.late_shifts }} · skor hadir {{ review.attendance_score }} · tepat waktu {{ review.punctuality_score }} · kinerja {{ review.performance_score }}</p><p>{{ review.comments }}</p><Button v-if="canAcknowledgeReview && !review.acknowledged_at" size="sm" variant="outline" @click="acknowledgeReview(review)">Konfirmasi evaluasi</Button></div></CardContent></Card>
      </div>
    </div>
  </DashboardShell>
</template>
