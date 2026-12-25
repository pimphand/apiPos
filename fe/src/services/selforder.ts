/**
 * Public self-order API client (docs/pos-self-order.md). All calls are
 * unauthenticated — the backend resolves the tenant from the table token.
 * Uses a bare axios instance so the auth token interceptor is never involved.
 */
import axios from 'axios';
import { API_BASE_URL } from '@/lib/apiBase';
import type {
  PublicTableInfo,
  PublicMenu,
  SelfOrder,
  CreatePublicOrderRequest,
  PayPublicOrderRequest,
} from '@/types';

function num(v: unknown, fallback = 0): number {
  if (v == null) return fallback;
  const n = Number(v ?? 0);
  return Number.isFinite(n) ? n : fallback;
}

function str(v: unknown): string {
  return v == null ? '' : String(v);
}

function bool(v: unknown, fallback = false): boolean {
  if (v == null) return fallback;
  return v === true || String(v) === 'true' || String(v) === '1';
}

const http = axios.create({
  baseURL: API_BASE_URL,
  timeout: 30000,
  headers: { 'Content-Type': 'application/json' },
});

function normalizeTable(raw: Record<string, unknown>): PublicTableInfo {
  return {
    id: str(raw.id),
    store_id: str(raw.store_id ?? raw.storeId),
    store_name: str(raw.store_name ?? raw.storeName),
    code: str(raw.code),
    name: str(raw.name),
    self_order_enabled: bool(raw.self_order_enabled ?? raw.selfOrderEnabled),
    qris_available: bool(raw.qris_available ?? raw.qrisAvailable),
    cashier_payment_available: bool(raw.cashier_payment_available ?? raw.cashierPaymentAvailable),
    store_address: str(raw.store_address ?? raw.storeAddress),
  };
}

function normalizeMenu(raw: Record<string, unknown>): PublicMenu {
  const products = Array.isArray(raw.products)
    ? (raw.products as Record<string, unknown>[]).map((p) => ({
        id: str(p.id),
        name: str(p.name),
        description: str(p.description),
        category_id: str(p.category_id ?? p.categoryId),
        category_name: str(p.category_name ?? p.categoryName),
        image_url: str(p.image_url ?? p.imageUrl),
        available: bool(p.available),
        selling_price: num(p.selling_price ?? p.sellingPrice),
        variants: Array.isArray(p.variants)
          ? (p.variants as Record<string, unknown>[]).map((v) => ({
              sku_id: str(v.sku_id ?? v.skuId),
              sku_code: str(v.sku_code ?? v.skuCode),
              variant: str(v.variant),
              color: str(v.color),
              size: str(v.size),
              selling_price: num(v.selling_price ?? v.sellingPrice),
              available: bool(v.available),
              image_url: str(v.image_url ?? v.imageUrl),
            }))
          : [],
      }))
    : [];
  return {
    store_name: str(raw.store_name ?? raw.storeName),
    table_code: str(raw.table_code ?? raw.tableCode),
    table_name: str(raw.table_name ?? raw.tableName),
    tax_rate: num(raw.tax_rate ?? raw.taxRate, 11),
    service_charge_rate: num(raw.service_charge_rate ?? raw.serviceChargeRate),
    service_charge_taxable: bool(raw.service_charge_taxable ?? raw.serviceChargeTaxable, true),
    categories: Array.isArray(raw.categories)
      ? (raw.categories as Record<string, unknown>[]).map((c) => ({
          id: str(c.id),
          name: str(c.name),
        }))
      : [],
    products,
  };
}

function normalizeOrder(raw: Record<string, unknown>): SelfOrder {
  return {
    id: str(raw.id),
    invoice_number: str(raw.invoice_number ?? raw.invoiceNumber),
    store_id: str(raw.store_id ?? raw.storeId),
    table_id: str(raw.table_id ?? raw.tableId),
    table_no: str(raw.table_no ?? raw.tableNo),
    status: (str(raw.status) || 'PENDING') as SelfOrder['status'],
    order_status: str(raw.order_status ?? raw.orderStatus),
    order_source: str(raw.order_source ?? raw.orderSource),
    cashier_payment_requested: bool(raw.cashier_payment_requested ?? raw.cashierPaymentRequested),
    customer_name: str(raw.customer_name ?? raw.customerName),
    subtotal: num(raw.subtotal),
    discount: num(raw.discount),
    tax: num(raw.tax),
    grand_total: num(raw.grand_total ?? raw.grandTotal),
    order_token: str(raw.order_token ?? raw.orderToken),
    created_at: str(raw.created_at ?? raw.createdAt),
    updated_at: str(raw.updated_at ?? raw.updatedAt),
  };
}

export const selfOrderService = {
  /** GET /api/v1/public/table/:token — resolve table + store. */
  async resolveTable(token: string): Promise<PublicTableInfo> {
    const res = await http.get<Record<string, unknown>>(`/v1/public/table/${encodeURIComponent(token)}`);
    const data = (res.data?.table ?? res.data) as Record<string, unknown>;
    return normalizeTable(data);
  },

  /** GET /api/v1/public/menu/:token — safe dine-in menu. */
  async getMenu(token: string): Promise<PublicMenu> {
    const res = await http.get<Record<string, unknown>>(`/v1/public/menu/${encodeURIComponent(token)}`);
    return normalizeMenu(res.data);
  },

  /** POST /api/v1/public/orders — submit (PENDING, stock locked). */
  async createOrder(data: CreatePublicOrderRequest): Promise<SelfOrder> {
    const res = await http.post<Record<string, unknown>>('/v1/public/orders', data);
    const order = (res.data?.order ?? res.data) as Record<string, unknown>;
    return normalizeOrder(order);
  },

  /** POST /api/v1/public/orders/:token/cashier-payment — request counter payment. */
  async requestCashierPayment(token: string): Promise<SelfOrder> {
    const res = await http.post<Record<string, unknown>>(
      `/v1/public/orders/${encodeURIComponent(token)}/cashier-payment`, {}
    );
    const order = (res.data?.order ?? res.data) as Record<string, unknown>;
    return normalizeOrder(order);
  },

  /** POST /api/v1/public/orders/:token/pay — pay → PAID. */
  async payOrder(data: PayPublicOrderRequest): Promise<SelfOrder> {
    const res = await http.post<Record<string, unknown>>(
      `/v1/public/orders/${encodeURIComponent(data.order_token)}/pay`,
      { payment_method: data.payment_method, reference: data.reference ?? '' }
    );
    const order = (res.data?.order ?? res.data) as Record<string, unknown>;
    return normalizeOrder(order);
  },

  /** GET /api/v1/public/orders/:token — order status. */
  async getOrderStatus(token: string): Promise<SelfOrder> {
    const res = await http.get<Record<string, unknown>>(`/v1/public/orders/${encodeURIComponent(token)}`);
    const order = (res.data?.order ?? res.data) as Record<string, unknown>;
    return normalizeOrder(order);
  },

  async initiateGatewayCheckout(token: string): Promise<PublicGatewayCheckout> {
    const res = await http.post<PublicGatewayCheckout>(`/v1/public/orders/${encodeURIComponent(token)}/checkout`, {});
    return res.data;
  },

  async getGatewayCheckoutStatus(token: string): Promise<PublicGatewayCheckout> {
    const res = await http.get<PublicGatewayCheckout>(`/v1/public/orders/${encodeURIComponent(token)}/payment-status`);
    return res.data;
  },

  async getPublicOrderReceipt(token: string): Promise<PublicOrderReceipt> {
    const res = await http.get<Record<string, unknown>>(`/v1/public/orders/${encodeURIComponent(token)}/receipt`);
    const raw = res.data ?? {};
    return {
      invoice_number: str(raw.invoice_number ?? raw.invoiceNumber),
      store_name: str(raw.store_name ?? raw.storeName),
      store_address: str(raw.store_address ?? raw.storeAddress),
      store_phone: str(raw.store_phone ?? raw.storePhone),
      receipt_header: str(raw.receipt_header ?? raw.receiptHeader),
      receipt_footer: str(raw.receipt_footer ?? raw.receiptFooter),
      receipt_footer_align: str(raw.receipt_footer_align ?? raw.receiptFooterAlign),
      customer_name: str(raw.customer_name ?? raw.customerName),
      created_at: str(raw.created_at ?? raw.createdAt),
      subtotal: num(raw.subtotal),
      discount: num(raw.discount),
      tax: num(raw.tax),
      service_charge: num(raw.service_charge ?? raw.serviceCharge),
      service_charge_rate: num(raw.service_charge_rate ?? raw.serviceChargeRate),
      tax_rate: num(raw.tax_rate ?? raw.taxRate, 11),
      grand_total: num(raw.grand_total ?? raw.grandTotal),
      payment_method: str(raw.payment_method ?? raw.paymentMethod),
      paid_amount: num(raw.paid_amount ?? raw.paidAmount),
      items: Array.isArray(raw.items) ? (raw.items as Record<string, unknown>[]).map((item) => ({
        product_name: str(item.product_name ?? item.productName),
        sku_code: str(item.sku_code ?? item.skuCode),
        quantity: num(item.quantity),
        unit_price: num(item.unit_price ?? item.unitPrice),
        discount: num(item.discount),
        subtotal: num(item.subtotal),
      })) : [],
    };
  },
};

export interface PublicGatewayCheckout {
  attempt_id: string;
  sale_id?: string;
  provider: string;
  status: string;
  expires_at?: string;
  client_key?: string;
  snap_js_url?: string;
  snap_token?: string;
  redirect_url?: string;
}

export interface PublicOrderReceipt {
  invoice_number: string;
  store_name: string;
  store_address: string;
  store_phone: string;
  receipt_header: string;
  receipt_footer: string;
  receipt_footer_align: string;
  customer_name: string;
  created_at: string;
  subtotal: number;
  discount: number;
  tax: number;
  service_charge: number;
  service_charge_rate: number;
  tax_rate: number;
  grand_total: number;
  payment_method: string;
  paid_amount: number;
  items: Array<{ product_name: string; sku_code: string; quantity: number; unit_price: number; discount: number; subtotal: number }>;
}

export default selfOrderService;
