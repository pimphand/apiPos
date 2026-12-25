import http from '@/lib/http';
import { accountingService } from '@/services/accounting';

describe('accountingService.recordExpense', () => {
  afterEach(() => vi.restoreAllMocks());

  it.each([1000, '1000.00'])('sends amount as a decimal string for %s input', async (amount) => {
    const post = vi.spyOn(http, 'post').mockResolvedValue({ data: {} });

    await accountingService.recordExpense({
      expense_account_id: 'expense', payment_account_id: 'cash', amount, description: 'Bahan',
    });

    expect(post).toHaveBeenCalledWith('/v1/accounting/expenses', expect.objectContaining({ amount: String(amount) }));
    expect(typeof (post.mock.calls[0]?.[1] as { amount: unknown }).amount).toBe('string');
  });
});
