import { describe, expect, it } from 'vitest';
import { onlineSalesTotal } from '@/lib/cashierShift';

describe('onlineSalesTotal', () => {
  it('adds the non-cash payment method totals', () => {
    expect(onlineSalesTotal({
      CASH: 147630,
      CARD: 50000,
      BANK_TRANSFER: 120000,
      EWALLET: 9000,
      OTHER: 5000,
    })).toBe(184000);
  });

  it('ignores cash and unclassified sales', () => {
    expect(onlineSalesTotal({ CASH: 147630, '': 5000 })).toBe(0);
  });
});
