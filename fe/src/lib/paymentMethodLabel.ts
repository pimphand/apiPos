const labels: Record<string, string> = {
  CASH: 'cash',
  CARD: 'card',
  BANK_TRANSFER: 'bankTransfer',
  QRIS: 'qris',
  EWALLET: 'ewallet',
  OTHER: 'other',
  MIDTRANS: 'midtrans',
  SPLIT: 'split',
};

export function paymentMethodLabelKey(method: string): string {
  return labels[method] ?? 'other';
}
