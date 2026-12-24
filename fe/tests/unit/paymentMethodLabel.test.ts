import { describe, expect, it } from 'vitest';
import { paymentMethodLabelKey } from '@/lib/paymentMethodLabel';

describe('paymentMethodLabelKey', () => {
  it('uses the QRIS label for the shared e-wallet method and gateway', () => {
    expect(paymentMethodLabelKey('EWALLET')).toBe('ewallet');
    expect(paymentMethodLabelKey('MIDTRANS')).toBe('midtrans');
    expect(paymentMethodLabelKey('SPLIT')).toBe('split');
  });

  it('falls back to the other payment label for unknown methods', () => {
    expect(paymentMethodLabelKey('UNKNOWN')).toBe('other');
  });
});
