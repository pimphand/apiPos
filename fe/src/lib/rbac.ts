/**
 * RBAC (Role-Based Access Control) helper
 * 
 * Permissions format: {resource}.{action}
 * Examples: products.create, sales.read, inventory.adjust
 */

import type { User } from '@/types';

// Permission resources
export type Resource = 
  | 'users' | 'roles' | 'permissions' 
  | 'categories' | 'products' | 'inventory'
  | 'customers' | 'sales' | 'payments' 
  | 'cashier' | 'reports' | 'activity_logs' | 'tables' | 'accounting' | 'kds'
  | 'suppliers' | 'purchasing' | 'employees' | 'schedules' | 'attendance' | 'payroll' | 'evaluations';

// Permission actions
export type Action = 
  | 'create' | 'read' | 'update' | 'delete' 
  | 'assign' | 'adjust' | 'cancel' | 'refund'
  | 'open_shift' | 'close_shift' | 'view_shift'
  | 'cash_movement' | 'review_shift'
  | 'post' | 'close' | 'request' | 'approve' | 'order' | 'receive' | 'invoice' | 'pay'
  | 'manage' | 'correct' | 'acknowledge';

// Full permission string
export type Permission = `${Resource}.${Action}`;

// Role-permission mapping (default roles)
const ROLE_PERMISSIONS: Record<string, Permission[]> = {
  kitchen: ['kds.read', 'kds.update'],
  superadmin: [
    // Full access to everything (system-wide)
    'users.create', 'users.read', 'users.update', 'users.delete',
    'roles.create', 'roles.read', 'roles.update', 'roles.delete', 'roles.assign',
    'permissions.create', 'permissions.read', 'permissions.update', 'permissions.delete', 'permissions.assign',
    'categories.create', 'categories.read', 'categories.update', 'categories.delete',
    'products.create', 'products.read', 'products.update', 'products.delete',
    'inventory.read', 'inventory.adjust',
    'customers.create', 'customers.read', 'customers.update', 'customers.delete',
    'sales.create', 'sales.read', 'sales.cancel', 'sales.refund',
    'payments.create', 'payments.read',
    'cashier.open_shift', 'cashier.close_shift', 'cashier.view_shift', 'cashier.cash_movement', 'cashier.review_shift',
    'reports.read', 'activity_logs.read',
    'accounting.read', 'accounting.post', 'accounting.close',
    'suppliers.read', 'suppliers.create', 'suppliers.update',
    'purchasing.read', 'purchasing.request', 'purchasing.approve', 'purchasing.order',
    'purchasing.receive', 'purchasing.invoice', 'purchasing.pay',
    'employees.create', 'employees.read', 'employees.update', 'employees.delete',
    'schedules.create', 'schedules.read', 'schedules.update', 'schedules.request', 'schedules.approve',
    'attendance.read', 'attendance.manage', 'attendance.correct',
    'payroll.read', 'payroll.manage', 'payroll.approve', 'payroll.pay',
    'evaluations.read', 'evaluations.create', 'evaluations.acknowledge',
  ],
  admin: [
    // Store administration
    'users.create', 'users.read', 'users.update', 'users.delete',
    'roles.create', 'roles.read', 'roles.update', 'roles.delete', 'roles.assign',
    'permissions.read',
    'categories.create', 'categories.read', 'categories.update', 'categories.delete',
    'products.create', 'products.read', 'products.update', 'products.delete',
    'inventory.read', 'inventory.adjust',
    'customers.create', 'customers.read', 'customers.update', 'customers.delete',
    'sales.create', 'sales.read', 'sales.cancel', 'sales.refund',
    'payments.create', 'payments.read',
    'cashier.open_shift', 'cashier.close_shift', 'cashier.view_shift', 'cashier.cash_movement', 'cashier.review_shift',
    'reports.read',
    'activity_logs.read',
    'accounting.read', 'accounting.post', 'accounting.close',
    'suppliers.read', 'suppliers.create', 'suppliers.update',
    'purchasing.read', 'purchasing.request', 'purchasing.approve', 'purchasing.order',
    'purchasing.receive', 'purchasing.invoice', 'purchasing.pay',
    'employees.create', 'employees.read', 'employees.update', 'employees.delete',
    'schedules.create', 'schedules.read', 'schedules.update', 'schedules.request', 'schedules.approve',
    'attendance.read', 'attendance.manage', 'attendance.correct',
    'payroll.read', 'payroll.manage', 'payroll.approve', 'payroll.pay',
    'evaluations.read', 'evaluations.create', 'evaluations.acknowledge',
  ],
  manager: [
    // Products, inventory, sales, reports
    'products.create', 'products.read', 'products.update', 'products.delete',
    'categories.create', 'categories.read', 'categories.update', 'categories.delete',
    'inventory.read', 'inventory.adjust',
    'customers.create', 'customers.read', 'customers.update', 'customers.delete',
    'sales.create', 'sales.read', 'sales.cancel', 'sales.refund',
    'payments.create', 'payments.read',
    'cashier.open_shift', 'cashier.close_shift', 'cashier.view_shift', 'cashier.review_shift',
    'reports.read',
    'accounting.read',
    'suppliers.read', 'suppliers.create', 'suppliers.update',
    'purchasing.read', 'purchasing.request', 'purchasing.approve', 'purchasing.order',
    'purchasing.receive', 'purchasing.invoice', 'purchasing.pay',
    'employees.read', 'schedules.create', 'schedules.read', 'schedules.update', 'schedules.request', 'schedules.approve',
    'attendance.read', 'attendance.correct', 'evaluations.read', 'evaluations.create',
  ],
  cashier: [
    // Sales, customers, current shift only
    'customers.read',
    'sales.create', 'sales.read',
    'payments.create', 'payments.read',
    'cashier.open_shift', 'cashier.close_shift', 'cashier.view_shift', 'cashier.cash_movement',
    'products.read',
    'schedules.read', 'schedules.request', 'attendance.read', 'evaluations.read', 'evaluations.acknowledge',
  ],
  employee: ['schedules.read', 'schedules.request', 'attendance.read', 'evaluations.read', 'evaluations.acknowledge'],
};

/**
 * Check if a user has a specific permission.
 *
 * Priority:
 * 1. Dynamic permissions fetched from the backend (user.permissions).
 *    This reflects the actual role-permission assignment and should
 *    always be used when available.
 * 2. Hardcoded ROLE_PERMISSIONS fallback for users whose profile
 *    hasn't been enriched yet (e.g. stale cache before refresh).
 */
export function can(user: User | null, permission: Permission): boolean {
  if (!user) return false;
  if (permission === 'kds.read' || permission === 'kds.update') return user.role_name === 'kitchen';
  if (user.role_name === 'superadmin') return true;
  const [resource, action] = permission.split('.');
  if (resource === 'permissions' && action !== 'read') return false;

  // 1. Use the dynamic permissions array when present.
  //    An explicit empty array [] means the role has NO permissions —
  //    do NOT fall back to the hardcoded map.
  if (user.permissions !== undefined) {
    return user.permissions.includes(permission);
  }

  // 2. Fallback to hardcoded defaults ONLY when permissions haven't been
  //    fetched from the backend yet (undefined = not loaded).
  const roleName = user?.role_name || '';
  const rolePerms = ROLE_PERMISSIONS[roleName] || [];
  return rolePerms.includes(permission);
}

/**
 * Check if a user has any of the specified permissions
 */
export function canAny(user: User | null, permissions: Permission[]): boolean {
  return permissions.some(p => can(user, p));
}

/**
 * Check if a user has all of the specified permissions
 */
export function canAll(user: User | null, permissions: Permission[]): boolean {
  return permissions.every(p => can(user, p));
}

/**
 * Get all permissions for a role
 */
export function getRolePermissions(roleName: string): Permission[] {
  return ROLE_PERMISSIONS[roleName] || [];
}

/**
 * Check if user is admin
 */
export function isAdmin(user: User | null): boolean {
  if (!user) return false;
  const role = user?.role_name;
  return role === 'admin' || role === 'superadmin';
}

/**
 * Check if user is manager or admin
 */
export function isManagerOrAbove(user: User | null): boolean {
  if (!user) return false;
  const role = user?.role_name;
  return role === 'superadmin' || role === 'admin' || role === 'manager';
}
