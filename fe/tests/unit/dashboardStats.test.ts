import { customerService } from '@/services/customer';
import { inventoryService } from '@/services/inventory';
import { productService } from '@/services/product';
import { reportService } from '@/services/report';
import { loadDashboardStats } from '@/lib/dashboardStats';

vi.mock('@/services/product', () => ({ productService: { list: vi.fn() } }));
vi.mock('@/services/customer', () => ({ customerService: { list: vi.fn() } }));
vi.mock('@/services/inventory', () => ({ inventoryService: { getLowStockAlert: vi.fn() } }));
vi.mock('@/services/report', () => ({ reportService: { getDailySales: vi.fn() } }));

describe('loadDashboardStats', () => {
  it('uses date report totals and list total_count values', async () => {
    vi.mocked(reportService.getDailySales).mockResolvedValue({ total_amount: 21090 } as never);
    vi.mocked(productService.list).mockResolvedValue({ total_count: 28 } as never);
    vi.mocked(customerService.list).mockResolvedValue({ total_count: 15 } as never);
    vi.mocked(inventoryService.getLowStockAlert).mockResolvedValue({ total_count: 3 } as never);

    const stats = await loadDashboardStats('2026-12-25', { sales: true, products: true, customers: true, lowStock: true });

    expect(stats).toEqual({ salesToday: 21090, productCount: 28, customerCount: 15, lowStockCount: 3 });
    expect(reportService.getDailySales).toHaveBeenCalledWith({ start_date: '2026-12-25', end_date: '2026-12-25' });
    expect(productService.list).toHaveBeenCalledWith({ page: 1, per_page: 1 });
    expect(customerService.list).toHaveBeenCalledWith({ page: 1, per_page: 1 });
    expect(inventoryService.getLowStockAlert).toHaveBeenCalledWith({ page: 1, per_page: 1 });
  });

  it('skips endpoints the user cannot read', async () => {
    vi.mocked(reportService.getDailySales).mockClear();
    vi.mocked(productService.list).mockClear();
    vi.mocked(customerService.list).mockClear();
    vi.mocked(inventoryService.getLowStockAlert).mockClear();

    const stats = await loadDashboardStats('2026-12-25', { sales: false, products: false, customers: false, lowStock: false });

    expect(stats).toEqual({ salesToday: null, productCount: null, customerCount: null, lowStockCount: null });
    expect(reportService.getDailySales).not.toHaveBeenCalled();
    expect(productService.list).not.toHaveBeenCalled();
    expect(customerService.list).not.toHaveBeenCalled();
    expect(inventoryService.getLowStockAlert).not.toHaveBeenCalled();
  });
});
