<script setup lang="ts">
import { ref, computed, watch } from 'vue';
import { userService } from '@/services/user';
import { roleService } from '@/services/role';
import { useUiStore } from '@/stores/ui';
import { useLocaleStore } from '@/stores/locale';
import { usePageGuard } from '@/composables/usePageGuard';
import { apiMessage } from '@/lib/apiError';
import { recordsWithId } from '@/lib/records';
import { can } from '@/lib/rbac';
import { editUserSchema, userSchema } from '@/lib/validators';
import type { User } from '@/types';
import Button from '@/components/ui/button/Button.vue';
import DashboardShell from '@/components/layout/DashboardShell.vue';
import Input from '@/components/ui/input/Input.vue';
import Label from '@/components/ui/label/Label.vue';
import Badge from '@/components/ui/badge/Badge.vue';
import Switch from '@/components/ui/switch/Switch.vue';
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription, DialogFooter } from '@/components/ui/dialog';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger } from '@/components/ui/alert-dialog';
import PaginationBar from '@/components/ui/PaginationBar.vue';
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table';
import { Card, CardContent } from '@/components/ui/card';
import { Search } from '@lucide/vue';

const props = defineProps<{ embedded?: boolean }>();
const { isReady, allowed, authStore } = usePageGuard('users.read');
const ui = useUiStore();
const t = useLocaleStore().t;

interface Role {
  id: string;
  name: string;
}

const users = ref<User[]>([]);
const roles = ref<Role[]>([]);
const loading = ref(false);
const page = ref(1);
const perPage = 20;
const total = ref(0);
const roleFilter = ref('');
const search = ref('');

// Dialog state
const dialogOpen = ref(false);
const editing = ref<User | null>(null);
const saving = ref(false);

const form = ref({
  username: '',
  email: '',
  full_name: '',
  password: '',
  role_id: '',
  store_id: '',
});
const userFormValid = computed(() => (editing.value ? editUserSchema : userSchema).safeParse(form.value).success);

const filteredTotal = computed(() => total.value);

async function loadRoles() {
  try {
    const res = await roleService.list({ page: 1, per_page: 100 });
    roles.value = recordsWithId<Role>(res.roles).filter((r) => r.name !== 'superadmin' || authStore.currentUser?.role_name === 'superadmin').map((r) => ({ id: r.id, name: r.name }));
  } catch {
    roles.value = [];
  }
}

async function load() {
  loading.value = true;
  try {
    const q = search.value.trim().toLowerCase();
    const res = await userService.list({
      page: page.value,
      per_page: perPage,
      role_id: roleFilter.value !== 'all' ? roleFilter.value || undefined : undefined,
      is_active: undefined,
    });
    let list = recordsWithId<User>(res.users);
    // List endpoint has no text search; apply it client-side so the search box
    // filters by username, name, or email.
    if (q) {
      list = list.filter((u) =>
        [u.username, u.full_name, u.email].some((v) => (v || '').toLowerCase().includes(q))
      );
    }
    users.value = list;
    total.value = q ? list.length : (res.total_count ?? 0);
  } finally {
    loading.value = false;
  }
}

function applyFilters() {
  page.value = 1;
  load();
}

function openCreate() {
  editing.value = null;
  form.value = { username: '', email: '', full_name: '', password: '', role_id: roles.value.find((role) => role.name === 'cashier')?.id || '', store_id: '' };
  dialogOpen.value = true;
}

function openEdit(u: User) {
  editing.value = u;
  form.value = {
    username: u.username,
    email: u.email,
    full_name: u.full_name,
    password: '',
    role_id: u.role_id || '',
    store_id: u.store_id || '',
  };
  dialogOpen.value = true;
}

async function save() {
  if (!userFormValid.value) return;
  saving.value = true;
  try {
    if (editing.value) {
      await userService.update(editing.value.id, {
        username: form.value.username,
        email: form.value.email,
        full_name: form.value.full_name,
        role_id: form.value.role_id || undefined,
      });
      ui.addToast('success', t('admin.users.toastUpdated'));
    } else {
      await userService.create({
        username: form.value.username,
        email: form.value.email,
        full_name: form.value.full_name,
        password: form.value.password,
        role_id: form.value.role_id,
        store_id: form.value.store_id || undefined,
      });
      ui.addToast('success', t('admin.users.toastCreated'));
    }
    dialogOpen.value = false;
    load();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  } finally {
    saving.value = false;
  }
}

async function toggleActive(u: User) {
  try {
    await userService.toggleActive(u.id, !u.is_active);
    ui.addToast('success', u.is_active ? t('admin.users.toastDeactivated') : t('admin.users.toastActivated'));
    load();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  }
}

async function removeUser(u: User) {
  try {
    await userService.delete(u.id);
    ui.addToast('success', t('admin.users.toastDeleted'));
    load();
  } catch (err) {
    ui.addToast('error', apiMessage(err));
  }
}

const canCreate = computed(() => can(authStore.currentUser, 'users.create'));
const canUpdate = computed(() => can(authStore.currentUser, 'users.update'));
const canDelete = computed(() => can(authStore.currentUser, 'users.delete'));
// Hide the Actions column entirely when the user has no mutating permissions.
const showActions = computed(() => canCreate.value || canUpdate.value || canDelete.value);

watch(isReady, async (r) => {
  if (r) {
    await loadRoles();
    await load();
  }
}, { immediate: true });
</script>

<template>
  <component :is="props.embedded ? 'div' : DashboardShell">
  <a v-if="props.embedded" href="/admin/employees" class="inline-flex items-center rounded-md border px-3 py-2 text-sm font-medium hover:bg-muted">Kembali ke manajemen karyawan</a>
  <div v-if="!allowed" class="flex flex-col items-center justify-center py-24 text-center bg-card rounded-xl border">
    <h3 class="text-xl font-semibold">{{ t('admin.shared.accessRestricted') }}</h3>
    <p class="text-muted-foreground mt-2 max-w-sm">
      {{ t('admin.shared.noPermission', { action: t('admin.users.noPermissionAction') }) }}
    </p>
  </div>

  <div v-else class="flex flex-col gap-4">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between sm:gap-4">
      <div>
        <h2 class="text-2xl font-bold">{{ t('admin.users.title') }}</h2>
        <p class="text-muted-foreground mt-1">{{ t('admin.users.description') }}</p>
      </div>
      <Button v-if="canCreate" @click="openCreate">{{ t('admin.users.newUser') }}</Button>
    </div>

    <Card>
      <CardContent class="flex flex-wrap items-end gap-3 pt-4">
        <div class="space-y-1">
          <Label>{{ t('admin.shared.search') }}</Label>
          <Input v-model="search" :placeholder="t('admin.users.searchPlaceholder')" class="w-full sm:w-64" @keyup.enter="applyFilters" />
        </div>
        <div class="space-y-1">
          <Label>{{ t('admin.users.role') }}</Label>
          <Select v-model="roleFilter">
            <SelectTrigger class="w-full sm:w-48"><SelectValue :placeholder="t('admin.users.allRoles')" /></SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{{ t('admin.users.allRoles') }}</SelectItem>
              <SelectItem v-for="r in roles" :key="r.id" :value="r.id">{{ r.name }}</SelectItem>
            </SelectContent>
          </Select>
        </div>
        <Button variant="outline" size="icon" :title="t('admin.shared.search')" :aria-label="t('admin.shared.search')" @click="applyFilters"><Search class="h-4 w-4" aria-hidden="true" /></Button>
      </CardContent>
    </Card>

    <Card>
      <CardContent class="p-0">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{{ t('admin.users.user') }}</TableHead>
              <TableHead>{{ t('admin.shared.email') }}</TableHead>
              <TableHead>{{ t('admin.users.role') }}</TableHead>
              <TableHead>{{ t('admin.shared.status') }}</TableHead>
              <TableHead v-if="showActions" class="text-right">{{ t('admin.shared.actions') }}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow v-if="loading">
              <TableCell :colspan="showActions ? 5 : 4" class="text-center py-8 text-muted-foreground">{{ t('admin.shared.loading') }}</TableCell>
            </TableRow>
            <template v-else>
              <TableRow v-if="users.length === 0">
                <TableCell :colspan="showActions ? 5 : 4" class="text-center py-8 text-muted-foreground">{{ t('admin.users.noData') }}</TableCell>
              </TableRow>
              <TableRow v-for="u in users" :key="u.id">
                <TableCell>
                  <div class="font-medium">{{ u.full_name || u.username }}</div>
                  <div class="text-xs text-muted-foreground">@{{ u.username }}</div>
                </TableCell>
                <TableCell>{{ u.email }}</TableCell>
                <TableCell>
                  <Badge variant="outline">{{ u.role_name || u.role_id || '—' }}</Badge>
                </TableCell>
                <TableCell>
                  <div class="flex items-center gap-2">
                    <Switch v-if="canUpdate" :model-value="u.is_active" size="sm" @update:model-value="toggleActive(u)" />
                    <span class="text-xs text-muted-foreground">{{ u.is_active ? t('admin.shared.active') : t('admin.shared.inactive') }}</span>
                  </div>
                </TableCell>
                <TableCell v-if="showActions" class="text-right">
                  <div class="flex justify-end gap-2">
                    <Button v-if="canUpdate" variant="outline" size="sm" @click="openEdit(u)">{{ t('admin.shared.edit') }}</Button>
                    <AlertDialog v-if="canDelete">
                      <AlertDialogTrigger as-child>
                        <Button variant="destructive" size="sm">{{ t('admin.shared.delete') }}</Button>
                      </AlertDialogTrigger>
                      <AlertDialogContent>
                        <AlertDialogHeader>
                          <AlertDialogTitle>{{ t('admin.users.deleteTitle') }}</AlertDialogTitle>
                          <AlertDialogDescription>
                            {{ t('admin.users.deleteDescription', { username: u.username }) }}
                          </AlertDialogDescription>
                        </AlertDialogHeader>
                        <AlertDialogFooter>
                          <AlertDialogCancel>{{ t('admin.shared.cancel') }}</AlertDialogCancel>
                          <AlertDialogAction @click="removeUser(u)">{{ t('admin.shared.delete') }}</AlertDialogAction>
                        </AlertDialogFooter>
                      </AlertDialogContent>
                    </AlertDialog>
                  </div>
                </TableCell>
              </TableRow>
            </template>
          </TableBody>
        </Table>
        <div class="flex justify-center py-4">
          <PaginationBar :page="page" :per-page="perPage" :total="filteredTotal" @update:page="page = $event; load()" />
        </div>
      </CardContent>
    </Card>

    <Dialog v-model:open="dialogOpen">
      <DialogContent class="sm:max-w-md">
        <DialogHeader>
          <DialogTitle>{{ editing ? t('admin.users.editTitle') : t('admin.users.createTitle') }}</DialogTitle>
          <DialogDescription>
            {{ editing ? t('admin.users.editDescription') : t('admin.users.createDescription') }}
          </DialogDescription>
        </DialogHeader>
        <div class="grid gap-4">
          <div class="space-y-2">
            <Label>{{ t('admin.users.fullName') }} <span class="text-destructive" aria-hidden="true">*</span></Label>
            <Input v-model="form.full_name" :placeholder="t('admin.users.fullNamePlaceholder')" required />
          </div>
          <div class="space-y-2">
            <Label>{{ t('admin.users.username') }} <span class="text-destructive" aria-hidden="true">*</span></Label>
            <Input v-model="form.username" :placeholder="t('admin.users.usernamePlaceholder')" autocomplete="off" required />
          </div>
          <div class="space-y-2">
            <Label>{{ t('admin.shared.email') }} <span class="text-destructive" aria-hidden="true">*</span></Label>
            <Input v-model="form.email" type="email" :placeholder="t('admin.users.emailPlaceholder')" autocomplete="off" required />
          </div>
          <div class="space-y-2">
            <Label>{{ t('admin.users.password') }} <span v-if="!editing" class="text-destructive" aria-hidden="true">*</span></Label>
            <Input v-model="form.password" type="password" :placeholder="t('admin.users.passwordPlaceholder')" autocomplete="new-password" :required="!editing" />
          </div>
          <div class="space-y-2">
            <Label>{{ t('admin.users.role') }} <span class="text-destructive" aria-hidden="true">*</span></Label>
            <Select v-model="form.role_id">
              <SelectTrigger><SelectValue :placeholder="t('admin.users.selectRole')" /></SelectTrigger>
              <SelectContent>
                <SelectItem v-for="r in roles" :key="r.id" :value="r.id">{{ r.name }}</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" @click="dialogOpen = false">{{ t('admin.shared.cancel') }}</Button>
          <Button :disabled="saving || !userFormValid" @click="save">{{ saving ? t('admin.shared.saving') : t('admin.shared.save') }}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  </div>
  </component>
</template>
