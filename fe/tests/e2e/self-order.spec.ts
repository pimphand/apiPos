import { expect, test, type Page } from '@playwright/test';

const table = {
  id: 'table-1',
  store_id: 'store-1',
  store_name: 'Kedai Contoh',
  store_address: 'Jl. Contoh No. 1, Jakarta',
  code: 'BB3',
  name: 'Meja BB3',
  self_order_enabled: true,
  qris_available: true,
  cashier_payment_available: true,
};

const menu = {
  store_name: table.store_name,
  table_code: table.code,
  table_name: table.name,
  tax_rate: 11,
  service_charge_rate: 0,
  service_charge_taxable: true,
  categories: [{ id: 'drinks', name: 'Minuman' }],
  products: [{
    id: 'coffee',
    name: 'Kopi Susu',
    description: 'Kopi susu segar.',
    category_id: 'drinks',
    category_name: 'Minuman',
    image_url: '',
    selling_price: 0,
    available: true,
    variants: [{
      sku_id: 'regular',
      sku_code: 'KOPI-REG',
      variant: 'Regular',
      color: '',
      size: '',
      selling_price: 30000,
      available: true,
      image_url: '',
    }],
  }],
};

function order(cashierRequested = false) {
  return {
    id: 'sale-1',
    invoice_number: 'SO-1001',
    store_id: 'store-1',
    table_id: 'table-1',
    table_no: 'BB3',
    status: 'PENDING',
    order_status: 'ORDERED',
    order_source: 'SELF_ORDER',
    cashier_payment_requested: cashierRequested,
    customer_name: '',
    subtotal: 30000,
    discount: 0,
    tax: 3300,
    grand_total: 33300,
    order_token: 'public-order-token',
    created_at: new Date().toISOString(),
    updated_at: new Date().toISOString(),
  };
}

async function mockSelfOrder(page: Page, onCreate: (body: Record<string, unknown>) => void = () => {}) {
  await page.route('**/api/v1/public/**', async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    if (path.includes('/public/table/')) return route.fulfill({ json: { table } });
    if (path.includes('/public/menu/')) return route.fulfill({ json: menu });
    if (path.endsWith('/public/orders') && request.method() === 'POST') {
      onCreate(request.postDataJSON());
      return route.fulfill({ json: { order: order() } });
    }
    if (path.endsWith('/cashier-payment')) return route.fulfill({ json: { order: order(true) } });
    if (path.endsWith('/payment-status')) return route.fulfill({ json: { status: 'PENDING' } });
    if (path.endsWith('/public/orders/public-order-token')) return route.fulfill({ json: { order: order(true) } });
    if (path.endsWith('/checkout')) {
      return route.fulfill({ json: {
        attempt_id: 'attempt-1',
        provider: 'MIDTRANS',
        status: 'PENDING',
        expires_at: new Date(Date.now() + 300000).toISOString(),
        client_key: 'sandbox-client',
        snap_js_url: 'https://app.sandbox.midtrans.com/snap/snap.js',
        snap_token: 'sandbox-snap-token',
      } });
    }
    return route.fulfill({ status: 404, json: { message: 'not mocked' } });
  });
}

test('self-order stays within phone and desktop widths and submits one cashier order', async ({ browser }) => {
  for (const width of [360, 430, 1280]) {
    const context = await browser.newContext({ viewport: { width, height: 900 } });
    const page = await context.newPage();
    let creates = 0;
    let submitted: Record<string, unknown> = {};
    await mockSelfOrder(page, (body) => { creates += 1; submitted = body; });
    await page.goto('/o/?table=fixture-table-token');
    await expect(page.getByRole('heading', { name: 'Kedai Contoh' })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(1);

    if (width === 360) {
      await page.getByRole('button', { name: 'Lihat detail Kopi Susu' }).click();
      const addButton = page.getByRole('button', { name: /Tambah ke Keranjang/ });
      await expect(addButton).toBeDisabled();
      await page.getByRole('button', { name: /Regular/ }).click();
      await expect(addButton).toBeEnabled();
      await addButton.click();
      await page.getByRole('button', { name: /Checkout/ }).click();
      await expect(page.getByRole('heading', { name: 'Tambahkan ke keranjangmu' })).toBeVisible();
      await page.getByRole('button', { name: /Lanjutkan/ }).click();
      await page.getByRole('button', { name: /Terapkan promo/ }).click();
      await expect(page.getByText(/Kode promo dan voucher belum tersedia/)).toBeVisible();
      await page.getByRole('button', { name: 'Tutup' }).click();
      await page.getByRole('button', { name: /QRIS/ }).click();
      await page.getByRole('button', { name: /Bayar di kasir/ }).click();
      await page.getByRole('button', { name: /Lanjutkan Pembayaran/ }).click();
      await expect(page.getByRole('alert')).toHaveText('Nama pemesan wajib diisi.');
      expect(creates).toBe(0);
      await page.getByLabel(/Nama pemesan/).fill('Budi');
      await page.getByRole('button', { name: /Lanjutkan Pembayaran/ }).click();
      await expect(page.getByRole('alert')).toHaveText('Nomor HP wajib diisi.');
      expect(creates).toBe(0);
      await page.getByLabel(/Nomor HP/).fill('081234567890');
      await page.getByRole('button', { name: /Lanjutkan Pembayaran/ }).click();
      await expect(page.getByText('SO-1001')).toBeVisible();
      expect(creates).toBe(1);
      expect(submitted.customer_name).toBe('Budi');
      expect(submitted.customer_phone).toBe('081234567890');
    }
    await context.close();
  }
});

test('self-order starts QRIS through the shared Midtrans Snap checkout', async ({ page }) => {
  let creates = 0;
  await mockSelfOrder(page, () => { creates += 1; });
  await page.route('**/snap.js', (route) => route.fulfill({
    contentType: 'application/javascript',
    body: 'window.snap={pay:(token)=>{window.__snapToken=token;}};',
  }));
  await page.goto('/o/?table=fixture-table-token');
  await page.getByRole('button', { name: 'Lihat detail Kopi Susu' }).click();
  await page.getByRole('button', { name: /Regular/ }).click();
  await page.getByRole('button', { name: /Tambah ke Keranjang/ }).click();
  await page.getByRole('button', { name: /Checkout/ }).click();
  await page.getByRole('button', { name: /Lanjutkan/ }).click();
  await page.getByLabel(/Nama pemesan/).fill('Budi');
  await page.getByLabel(/Nomor HP/).fill('081234567890');
  await page.getByRole('button', { name: /Lanjutkan Pembayaran/ }).click();
  await expect.poll(() => page.evaluate(() => (window as any).__snapToken)).toBe('sandbox-snap-token');
  expect(creates).toBe(1);
});
