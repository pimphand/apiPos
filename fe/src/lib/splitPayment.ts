type Tender = { payment_method: string; amount: number };

export function isNonCashOverpayment(
  tenders: Tender[],
  currentMethod: string,
  currentAmount: number,
  grandTotal: number,
): boolean {
  const nonCashTotal = tenders.reduce(
    (sum, tender) => sum + (tender.payment_method === 'CASH' ? 0 : tender.amount),
    currentMethod === 'CASH' ? 0 : currentAmount,
  );
  return nonCashTotal > grandTotal;
}
