import { describe, expect, it } from 'vitest';
import { isNonCashOverpayment } from '@/lib/splitPayment';

describe('isNonCashOverpayment', () => {
  it('allows cash change when non-cash tenders stay within the sale total', () => {
    expect(isNonCashOverpayment([{ payment_method: 'CARD', amount: 80 }], 'CASH', 30, 100)).toBe(false);
  });

  it('rejects non-cash tenders above the sale total', () => {
    expect(isNonCashOverpayment([{ payment_method: 'CARD', amount: 70 }], 'BANK_TRANSFER', 31, 100)).toBe(true);
  });
});
