import { productService } from '@/services/product';
import { customerService } from '@/services/customer';
import { inventoryService } from '@/services/inventory';
import { reportService } from '@/services/report';

export interface DashboardStatsPermissions {
  sales: boolean;
  products: boolean;
  customers: boolean;
  lowStock: boolean;
}

export async function loadDashboardStats(today: string, permissions: DashboardStatsPermissions) {
  const stats = {
    salesToday: null as number | null,
    productCount: null as number | null,
    customerCount: null as number | null,
    lowStockCount: null as number | null,
  };
  const requests: Promise<void>[] = [];
  if (permissions.sales) requests.push(reportService.getDailySales({ start_date: today, end_date: today }).then((result) => { stats.salesToday = result.total_amount; }));
  if (permissions.products) requests.push(productService.list({ page: 1, per_page: 1 }).then((result) => { stats.productCount = result.total_count; }));
  if (permissions.customers) requests.push(customerService.list({ page: 1, per_page: 1 }).then((result) => { stats.customerCount = result.total_count; }));
  if (permissions.lowStock) requests.push(inventoryService.getLowStockAlert({ page: 1, per_page: 1 }).then((result) => { stats.lowStockCount = result.total_count; }));
  await Promise.allSettled(requests);
  return stats;
}
