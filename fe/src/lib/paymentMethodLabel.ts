const labels: Record<string, string> = {
  CASH: 'cash',
  CARD: 'card',
  BANK_TRANSFER: 'bankTransfer',
  EWALLET: 'ewallet',
  OTHER: 'other',
  MIDTRANS: 'midtrans',
};

export function paymentMethodLabelKey(method: string): string {
  return labels[method] ?? 'other';
}
