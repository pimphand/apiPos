import { z } from 'zod';

const strongPassword = z.string().min(8, 'Password must be at least 8 characters')
  .refine((value) => new TextEncoder().encode(value).length <= 72, 'Password must be at most 72 bytes')
  .refine((value) => /\p{L}/u.test(value) && /\d/.test(value), 'Password must include a letter and a number');

const requiredEmail = z.string().trim().min(1, 'Email is required').email('Enter a valid email address').max(100, 'Email must be at most 100 characters');

/**
 * Client-side validation schemas (Zod).
 * These mirror the backend rules for UX/defense-in-depth only — the server is
 * always the source of truth and re-validates every request.
 */

export const loginSchema = z.object({
  username: z
    .string({ error: 'Username is required' })
    .trim()
    .min(1, 'Username is required')
    .max(50, 'Username must be at most 50 characters'),
  password: z
    .string({ error: 'Password is required' })
    .min(1, 'Password is required')
    .max(128, 'Password must be at most 128 characters'),
});

export type LoginForm = z.infer<typeof loginSchema>;

export const registerSchema = z
  .object({
    full_name: z
      .string({ error: 'Full name is required' })
      .trim()
      .min(1, 'Full name is required')
      .max(200, 'Full name must be at most 200 characters'),
    store_name: z
      .string({ error: 'Store name is required' })
      .trim()
      .min(1, 'Store name is required')
      .max(100, 'Store name must be at most 100 characters'),
    username: z
      .string({ error: 'Username is required' })
      .trim()
      .min(3, 'Username must be at least 3 characters')
      .max(50, 'Username must be at most 50 characters')
      .regex(/^[a-zA-Z0-9_.-]+$/, 'Username may only contain letters, numbers, dots, dashes and underscores'),
    email: z
      .string({ error: 'Email is required' })
      .trim()
      .email('Enter a valid email address')
      .max(100, 'Email must be at most 100 characters'),
    password: strongPassword,
    confirm_password: z.string({ error: 'Please confirm your password' }),
  })
  .refine((data) => data.password === data.confirm_password, {
    message: 'Passwords do not match',
    path: ['confirm_password'],
  });

export type RegisterForm = z.infer<typeof registerSchema>;

export const productSchema = z.object({
  name: z.string().trim().min(1, 'Name is required').max(200, 'Name must be at most 200 characters'),
  minimum_stock: z.number().int().min(0),
  sku_updates: z.array(z.object({
    sku: z.string().trim().min(1, 'SKU is required').max(100),
    cost_price: z.number().finite().min(0),
    selling_price: z.number().finite().min(0),
    stock: z.number().int().min(0),
    minimum_stock: z.number().int().min(0),
  })).min(1),
});

export const categorySchema = z.object({
  name: z.string().trim().min(1, 'Name is required').max(100),
});

export const userSchema = z.object({
  full_name: z.string().trim().min(1, 'Full name is required').max(100),
  username: z.string().trim().min(1, 'Username is required').max(50),
  email: requiredEmail,
  role_id: z.string().min(1, 'Role is required'),
  password: strongPassword,
});

export const editUserSchema = userSchema.omit({ password: true });

export const customerSchema = z.object({
  name: z.string().trim().min(1, 'Name is required').max(100),
  email: z.string().trim().refine((email) => email === '' || z.email().safeParse(email).success, 'Enter a valid email address').max(100),
});

export const supplierSchema = z.object({
  code: z.string().trim().min(1, 'Supplier code is required'),
  name: z.string().trim().min(1, 'Supplier name is required'),
  email: z.string().trim().refine((email) => email === '' || z.email().safeParse(email).success, 'Enter a valid email address').max(150),
});

export const employeeSchema = z.object({
  employee_no: z.string().trim().min(1, 'Employee number is required'),
  full_name: z.string().trim().min(1, 'Name is required'),
  position_title: z.string().trim().min(1, 'Position is required'),
  email: z.string().trim().refine((email) => email === '' || z.email().safeParse(email).success, 'Enter a valid email address').max(150),
});

export const employeeCreateSchema = employeeSchema.extend({
  full_name: z.string().trim().min(1, 'Name is required').max(100),
  email: requiredEmail,
  login_username: z.string().trim().min(3).max(50).regex(/^[a-zA-Z0-9_.-]+$/),
  login_password: strongPassword,
  login_role: z.enum(['employee', 'cashier']),
});

export const roleSchema = z.object({ name: z.string().trim().min(1, 'Name is required').max(50) });
export const permissionSchema = z.object({
  name: z.string().trim().min(1, 'Name is required').max(100),
  resource: z.string().trim().min(1),
  action: z.string().trim().min(1),
});

/** Cap pagination bounds (page >= 1, per_page 1..100) to mirror the backend. */
export const paginationSchema = z.object({
  page: z.coerce.number().int().min(1).default(1),
  per_page: z.coerce.number().int().min(1).max(100).default(20),
});

/** Generic field-level error helper. Returns a map keyed by field name. */
export function firstError(error: z.ZodError, fields: string[], fallback = 'Please check your input'): string {
  const issue = error.issues.find((i) => fields.includes(String(i.path[0])));
  return issue ? issue.message : fallback;
}
