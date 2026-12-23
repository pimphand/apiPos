export function onlineSalesTotal(revenueByMethod: Record<string, number> = {}): number {
  return Object.entries(revenueByMethod).reduce(
    (total, [method, amount]) => (method && method !== 'CASH' ? total + amount : total),
    0,
  );
}
