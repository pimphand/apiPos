export function loadMidtransSnap(url: string, clientKey: string): Promise<void> {
  const existing = document.getElementById('midtrans-snap') as HTMLScriptElement | null;
  if (existing?.dataset.clientKey === clientKey && (window as any).snap) return Promise.resolve();
  existing?.remove();
  return new Promise((resolve, reject) => {
    const script = document.createElement('script');
    script.id = 'midtrans-snap';
    script.src = url;
    script.setAttribute('data-client-key', clientKey);
    script.dataset.clientKey = clientKey;
    script.onload = () => resolve();
    script.onerror = () => reject(new Error('Could not load Midtrans checkout'));
    document.head.appendChild(script);
  });
}

export function paymentReturnURL(result: 'success' | 'failure' | 'pending', params: Record<string, string>): string {
  const url = new URL(`/payment/return/${result}`, window.location.origin);
  for (const [key, value] of Object.entries(params)) url.searchParams.set(key, value);
  return url.toString();
}
