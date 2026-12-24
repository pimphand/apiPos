import http from '@/lib/http';

export interface PageResult<T> {
  rows: T[];
  total_count: number;
  page: number;
  per_page: number;
}

export interface Supplier {
  id: string;
  code: string;
  name: string;
  email: string;
  phone: string;
  address: string;
  tax_number: string;
  is_active: boolean;
}

export interface SupplierPrice {
  id: string;
  supplier_id: string;
  product_sku_id: string;
  supplier_item_code: string;
  purchase_unit: string;
  stock_units_per_purchase_unit: number;
  unit_price: number;
}

export interface PurchaseRequestItem {
  id: string;
  product_sku_id: string;
  requested_stock_qty: number;
  note: string;
}

export interface PurchaseRequest {
  id: string;
  request_number: string;
  supplier_id: string;
  status: string;
  note: string;
  items: PurchaseRequestItem[];
  created_at: string;
}

export interface PurchaseOrderItem {
  id: string;
  product_sku_id: string;
  order_qty: number;
  purchase_unit: string;
  stock_units_per_purchase_unit: number;
  unit_price: number;
}

export interface PurchaseOrder {
  id: string;
  purchase_request_id: string;
  supplier_id: string;
  po_number: string;
  status: string;
  note: string;
  items: PurchaseOrderItem[];
  ordered_at: string;
}

export interface GoodsReceiptItem {
  id: string;
  purchase_order_item_id: string;
  received_qty: number;
  accepted_qty: number;
  damaged_qty: number;
  batch_number: string;
  expiry_date: string;
}

export interface GoodsReceipt {
  id: string;
  purchase_order_id: string;
  receipt_number: string;
  status: string;
  note: string;
  items: GoodsReceiptItem[];
  received_at: string;
}

export interface SupplierInvoiceItem {
  id: string;
  goods_receipt_item_id: string;
  invoice_qty: number;
  unit_price: number;
}

export interface SupplierInvoice {
  id: string;
  supplier_id: string;
  invoice_number: string;
  invoice_date: string;
  due_date: string;
  subtotal: number;
  tax_amount: number;
  total_amount: number;
  status: string;
  payment_status: string;
  items: SupplierInvoiceItem[];
}

export interface SupplierPaymentAllocation {
  id: string;
  supplier_invoice_id: string;
  amount: number;
}

export interface SupplierPayment {
  id: string;
  supplier_id: string;
  payment_method: string;
  amount: number;
  reference: string;
  paid_at: string;
  note: string;
  allocations: SupplierPaymentAllocation[];
  unallocated_amount: number;
}

export type PurchasingAttachmentOwner = 'GOODS_RECEIPT' | 'SUPPLIER_INVOICE';

export interface PurchasingAttachment {
  id: string;
  owner_type: PurchasingAttachmentOwner;
  owner_id: string;
  file_name: string;
  content_type: string;
  size_bytes: number;
  url: string;
  created_at: string;
}

export interface PurchasingSummary {
  ordered_amount: number;
  ordered_units: number;
  received_units: number;
  damaged_units: number;
  outstanding_units: number;
  invoiced_amount: number;
  paid_amount: number;
}

export interface SupplierBalance {
  supplier_id: string;
  supplier_name: string;
  invoiced: number;
  paid: number;
  outstanding: number;
  unallocated_credit: number;
}

export interface DueInvoice {
  invoice_id: string;
  supplier_id: string;
  supplier_name: string;
  invoice_number: string;
  due_date: string;
  total_amount: number;
  paid_amount: number;
  balance: number;
}

export interface SupplierPurchaseReport {
  supplier_id: string;
  supplier_name: string;
  ordered_units: number;
  received_units: number;
  damaged_units: number;
  outstanding_units: number;
  ordered_amount: number;
}

function record(value: unknown): Record<string, unknown> {
  return value && typeof value === 'object' ? value as Record<string, unknown> : {};
}

function camel(key: string): string {
  return key.replace(/_([a-z])/g, (_, letter: string) => letter.toUpperCase());
}

function value(raw: Record<string, unknown>, key: string): unknown {
  return raw[key] ?? raw[camel(key)];
}

function str(raw: Record<string, unknown>, key: string): string {
  const found = value(raw, key);
  return found == null ? '' : String(found);
}

function num(raw: Record<string, unknown>, key: string): number {
  const parsed = Number(value(raw, key) ?? 0);
  return Number.isFinite(parsed) ? parsed : 0;
}

function rows(raw: Record<string, unknown>, key: string): Record<string, unknown>[] {
  const found = value(raw, key);
  return Array.isArray(found) ? found.map(record) : [];
}

function listResult<T>(raw: Record<string, unknown>, key: string, normalize: (item: Record<string, unknown>) => T): PageResult<T> {
  return {
    rows: rows(raw, key).map(normalize),
    total_count: num(raw, 'total_count'),
    page: num(raw, 'page'),
    per_page: num(raw, 'per_page'),
  };
}

function entity(raw: Record<string, unknown>, key: string): Record<string, unknown> {
  return record(value(raw, key) ?? raw);
}

function supplier(raw: Record<string, unknown>): Supplier {
  return {
    id: str(raw, 'id'), code: str(raw, 'code'), name: str(raw, 'name'),
    email: str(raw, 'email'), phone: str(raw, 'phone'), address: str(raw, 'address'),
    tax_number: str(raw, 'tax_number'), is_active: Boolean(value(raw, 'is_active')),
  };
}

function supplierPrice(raw: Record<string, unknown>): SupplierPrice {
  return {
    id: str(raw, 'id'), supplier_id: str(raw, 'supplier_id'), product_sku_id: str(raw, 'product_sku_id'),
    supplier_item_code: str(raw, 'supplier_item_code'), purchase_unit: str(raw, 'purchase_unit'),
    stock_units_per_purchase_unit: num(raw, 'stock_units_per_purchase_unit'), unit_price: num(raw, 'unit_price'),
  };
}

function purchaseRequest(raw: Record<string, unknown>): PurchaseRequest {
  return {
    id: str(raw, 'id'), request_number: str(raw, 'request_number'), supplier_id: str(raw, 'supplier_id'),
    status: str(raw, 'status'), note: str(raw, 'note'), created_at: str(raw, 'created_at'),
    items: rows(raw, 'items').map(item => ({
      id: str(item, 'id'), product_sku_id: str(item, 'product_sku_id'),
      requested_stock_qty: num(item, 'requested_stock_qty'), note: str(item, 'note'),
    })),
  };
}

function purchaseOrder(raw: Record<string, unknown>): PurchaseOrder {
  return {
    id: str(raw, 'id'), purchase_request_id: str(raw, 'purchase_request_id'), supplier_id: str(raw, 'supplier_id'),
    po_number: str(raw, 'po_number'), status: str(raw, 'status'), note: str(raw, 'note'), ordered_at: str(raw, 'ordered_at'),
    items: rows(raw, 'items').map(item => ({
      id: str(item, 'id'), product_sku_id: str(item, 'product_sku_id'), order_qty: num(item, 'order_qty'),
      purchase_unit: str(item, 'purchase_unit'), stock_units_per_purchase_unit: num(item, 'stock_units_per_purchase_unit'),
      unit_price: num(item, 'unit_price'),
    })),
  };
}

function goodsReceipt(raw: Record<string, unknown>): GoodsReceipt {
  return {
    id: str(raw, 'id'), purchase_order_id: str(raw, 'purchase_order_id'), receipt_number: str(raw, 'receipt_number'),
    status: str(raw, 'status'), note: str(raw, 'note'), received_at: str(raw, 'received_at'),
    items: rows(raw, 'items').map(item => ({
      id: str(item, 'id'), purchase_order_item_id: str(item, 'purchase_order_item_id'),
      received_qty: num(item, 'received_qty'), accepted_qty: num(item, 'accepted_qty'), damaged_qty: num(item, 'damaged_qty'),
      batch_number: str(item, 'batch_number'), expiry_date: str(item, 'expiry_date'),
    })),
  };
}

function supplierInvoice(raw: Record<string, unknown>): SupplierInvoice {
  return {
    id: str(raw, 'id'), supplier_id: str(raw, 'supplier_id'), invoice_number: str(raw, 'invoice_number'),
    invoice_date: str(raw, 'invoice_date'), due_date: str(raw, 'due_date'), subtotal: num(raw, 'subtotal'),
    tax_amount: num(raw, 'tax_amount'), total_amount: num(raw, 'total_amount'), status: str(raw, 'status'),
    payment_status: str(raw, 'payment_status'),
    items: rows(raw, 'items').map(item => ({
      id: str(item, 'id'), goods_receipt_item_id: str(item, 'goods_receipt_item_id'),
      invoice_qty: num(item, 'invoice_qty'), unit_price: num(item, 'unit_price'),
    })),
  };
}

function supplierPayment(raw: Record<string, unknown>): SupplierPayment {
  return {
    id: str(raw, 'id'), supplier_id: str(raw, 'supplier_id'), payment_method: str(raw, 'payment_method'),
    amount: num(raw, 'amount'), reference: str(raw, 'reference'), paid_at: str(raw, 'paid_at'), note: str(raw, 'note'),
    unallocated_amount: num(raw, 'unallocated_amount'),
    allocations: rows(raw, 'allocations').map(item => ({
      id: str(item, 'id'), supplier_invoice_id: str(item, 'supplier_invoice_id'), amount: num(item, 'amount'),
    })),
  };
}

function purchasingAttachment(raw: Record<string, unknown>): PurchasingAttachment {
  return {
    id: str(raw, 'id'),
    owner_type: str(raw, 'owner_type') as PurchasingAttachmentOwner,
    owner_id: str(raw, 'owner_id'),
    file_name: str(raw, 'file_name'),
    content_type: str(raw, 'content_type'),
    size_bytes: num(raw, 'size_bytes'),
    url: str(raw, 'url'),
    created_at: str(raw, 'created_at'),
  };
}

export const purchasingService = {
  async listAttachments(owner_type: PurchasingAttachmentOwner, owner_id: string): Promise<PurchasingAttachment[]> {
    const response = await http.get<Record<string, unknown>>('/v1/purchasing-attachments', { params: { owner_type, owner_id } });
    return rows(response.data, 'attachments').map(purchasingAttachment);
  },
  async uploadAttachment(owner_type: PurchasingAttachmentOwner, owner_id: string, file: File): Promise<PurchasingAttachment> {
    const form = new FormData();
    form.append('owner_type', owner_type);
    form.append('owner_id', owner_id);
    form.append('file', file);
    const response = await http.post<Record<string, unknown>>('/v1/purchasing-attachments', form, {
      headers: { 'Content-Type': 'multipart/form-data' },
      timeout: 120000,
    });
    return purchasingAttachment(entity(response.data, 'attachment'));
  },
  async listSuppliers(params: { search?: string; is_active?: string; page?: number; per_page?: number }): Promise<PageResult<Supplier>> {
    const response = await http.get<Record<string, unknown>>('/v1/suppliers', { params });
    return listResult(response.data, 'suppliers', supplier);
  },
  async createSupplier(input: Omit<Supplier, 'id'>): Promise<Supplier> {
    const response = await http.post<Record<string, unknown>>('/v1/suppliers', input);
    return supplier(entity(response.data, 'supplier'));
  },
  async updateSupplier(id: string, input: Omit<Supplier, 'id'>): Promise<Supplier> {
    const response = await http.put<Record<string, unknown>>(`/v1/suppliers/${id}`, input);
    return supplier(entity(response.data, 'supplier'));
  },
  async listPrices(supplierId: string, params: { page?: number; per_page?: number }): Promise<PageResult<SupplierPrice>> {
    const response = await http.get<Record<string, unknown>>(`/v1/suppliers/${supplierId}/prices`, { params });
    return listResult(response.data, 'prices', supplierPrice);
  },
  async upsertPrice(input: Omit<SupplierPrice, 'id'>): Promise<SupplierPrice> {
    const response = await http.put<Record<string, unknown>>(`/v1/suppliers/${input.supplier_id}/prices/${input.product_sku_id}`, input);
    return supplierPrice(entity(response.data, 'price'));
  },
  async listRequests(params: { status?: string; page?: number; per_page?: number }): Promise<PageResult<PurchaseRequest>> {
    const response = await http.get<Record<string, unknown>>('/v1/purchase-requests', { params });
    return listResult(response.data, 'requests', purchaseRequest);
  },
  async createRequest(input: { supplier_id?: string; note?: string; items: Array<Omit<PurchaseRequestItem, 'id'>> }): Promise<PurchaseRequest> {
    const response = await http.post<Record<string, unknown>>('/v1/purchase-requests', input);
    return purchaseRequest(entity(response.data, 'request'));
  },
  async updateRequest(id: string, input: { supplier_id?: string; note?: string; items: Array<Omit<PurchaseRequestItem, 'id'>> }): Promise<PurchaseRequest> {
    const response = await http.put<Record<string, unknown>>(`/v1/purchase-requests/${id}`, input);
    return purchaseRequest(entity(response.data, 'request'));
  },
  async submitRequest(id: string): Promise<PurchaseRequest> {
    const response = await http.post<Record<string, unknown>>(`/v1/purchase-requests/${id}/submit`);
    return purchaseRequest(entity(response.data, 'request'));
  },
  async approveRequest(id: string): Promise<PurchaseRequest> {
    const response = await http.post<Record<string, unknown>>(`/v1/purchase-requests/${id}/approve`);
    return purchaseRequest(entity(response.data, 'request'));
  },
  async rejectRequest(id: string, reason: string): Promise<PurchaseRequest> {
    const response = await http.post<Record<string, unknown>>(`/v1/purchase-requests/${id}/reject`, { id, reason });
    return purchaseRequest(entity(response.data, 'request'));
  },
  async listOrders(params: { status?: string; page?: number; per_page?: number }): Promise<PageResult<PurchaseOrder>> {
    const response = await http.get<Record<string, unknown>>('/v1/purchase-orders', { params });
    return listResult(response.data, 'orders', purchaseOrder);
  },
  async getOrder(id: string): Promise<PurchaseOrder> {
    const response = await http.get<Record<string, unknown>>(`/v1/purchase-orders/${id}`);
    return purchaseOrder(entity(response.data, 'order'));
  },
  async createOrder(input: { purchase_request_id: string; supplier_id?: string; po_number?: string; note?: string }): Promise<PurchaseOrder> {
    const response = await http.post<Record<string, unknown>>('/v1/purchase-orders', input);
    return purchaseOrder(entity(response.data, 'order'));
  },
  async cancelOrder(id: string): Promise<PurchaseOrder> {
    const response = await http.post<Record<string, unknown>>(`/v1/purchase-orders/${id}/cancel`);
    return purchaseOrder(entity(response.data, 'order'));
  },
  async listReceipts(params: { purchase_order_id?: string; status?: string; page?: number; per_page?: number }): Promise<PageResult<GoodsReceipt>> {
    const response = await http.get<Record<string, unknown>>('/v1/goods-receipts', { params });
    return listResult(response.data, 'receipts', goodsReceipt);
  },
  async createReceipt(input: { purchase_order_id: string; receipt_number?: string; note?: string; items: Array<Omit<GoodsReceiptItem, 'id'>> }): Promise<GoodsReceipt> {
    const response = await http.post<Record<string, unknown>>('/v1/goods-receipts', input);
    return goodsReceipt(entity(response.data, 'receipt'));
  },
  async updateReceipt(id: string, input: { purchase_order_id: string; receipt_number?: string; note?: string; items: Array<Omit<GoodsReceiptItem, 'id'>> }): Promise<GoodsReceipt> {
    const response = await http.put<Record<string, unknown>>(`/v1/goods-receipts/${id}`, input);
    return goodsReceipt(entity(response.data, 'receipt'));
  },
  async postReceipt(id: string): Promise<GoodsReceipt> {
    const response = await http.post<Record<string, unknown>>(`/v1/goods-receipts/${id}/post`);
    return goodsReceipt(entity(response.data, 'receipt'));
  },
  async listInvoices(params: { supplier_id?: string; status?: string; page?: number; per_page?: number }): Promise<PageResult<SupplierInvoice>> {
    const response = await http.get<Record<string, unknown>>('/v1/supplier-invoices', { params });
    return listResult(response.data, 'invoices', supplierInvoice);
  },
  async createInvoice(input: { supplier_id: string; invoice_number: string; invoice_date: string; due_date?: string; tax_amount: number; items: Array<Omit<SupplierInvoiceItem, 'id'>> }): Promise<SupplierInvoice> {
    const response = await http.post<Record<string, unknown>>('/v1/supplier-invoices', input);
    return supplierInvoice(entity(response.data, 'invoice'));
  },
  async updateInvoice(id: string, input: { supplier_id: string; invoice_number: string; invoice_date: string; due_date?: string; tax_amount: number; items: Array<Omit<SupplierInvoiceItem, 'id'>> }): Promise<SupplierInvoice> {
    const response = await http.put<Record<string, unknown>>(`/v1/supplier-invoices/${id}`, input);
    return supplierInvoice(entity(response.data, 'invoice'));
  },
  async postInvoice(id: string): Promise<SupplierInvoice> {
    const response = await http.post<Record<string, unknown>>(`/v1/supplier-invoices/${id}/post`);
    return supplierInvoice(entity(response.data, 'invoice'));
  },
  async listPayments(params: { supplier_id?: string; page?: number; per_page?: number }): Promise<PageResult<SupplierPayment>> {
    const response = await http.get<Record<string, unknown>>('/v1/supplier-payments', { params });
    return listResult(response.data, 'payments', supplierPayment);
  },
  async createPayment(input: { supplier_id: string; payment_method: string; amount: number; reference?: string; paid_at?: string; note?: string }): Promise<SupplierPayment> {
    const response = await http.post<Record<string, unknown>>('/v1/supplier-payments', input);
    return supplierPayment(entity(response.data, 'payment'));
  },
  async allocatePayment(id: string, allocations: Array<{ supplier_invoice_id: string; amount: number }>): Promise<SupplierPayment> {
    const response = await http.post<Record<string, unknown>>(`/v1/supplier-payments/${id}/allocations`, { id, allocations });
    return supplierPayment(entity(response.data, 'payment'));
  },
  async summary(params: { start_date?: string; end_date?: string }): Promise<PurchasingSummary> {
    const response = await http.get<Record<string, unknown>>('/v1/reports/purchasing/summary', { params });
    const raw = entity(response.data, 'summary');
    return {
      ordered_amount: num(raw, 'ordered_amount'), ordered_units: num(raw, 'ordered_units'),
      received_units: num(raw, 'received_units'), damaged_units: num(raw, 'damaged_units'),
      outstanding_units: num(raw, 'outstanding_units'), invoiced_amount: num(raw, 'invoiced_amount'),
      paid_amount: num(raw, 'paid_amount'),
    };
  },
  async balances(params: { start_date?: string; end_date?: string; page?: number; per_page?: number }): Promise<PageResult<SupplierBalance> & { store_subledger_total: number; store_gl_payables_balance: number; reconciliation_difference: number }> {
    const response = await http.get<Record<string, unknown>>('/v1/reports/purchasing/supplier-balances', { params });
    return {
      ...listResult(response.data, 'balances', raw => ({
        supplier_id: str(raw, 'supplier_id'), supplier_name: str(raw, 'supplier_name'),
        invoiced: num(raw, 'invoiced'), paid: num(raw, 'paid'), outstanding: num(raw, 'outstanding'),
        unallocated_credit: num(raw, 'unallocated_credit'),
      })),
      store_subledger_total: num(response.data, 'store_subledger_total'),
      store_gl_payables_balance: num(response.data, 'store_gl_payables_balance'),
      reconciliation_difference: num(response.data, 'reconciliation_difference'),
    };
  },
  async dueInvoices(params: { start_date?: string; end_date?: string; supplier_id?: string; page?: number; per_page?: number }): Promise<PageResult<DueInvoice>> {
    const response = await http.get<Record<string, unknown>>('/v1/reports/purchasing/invoices-due', { params });
    return listResult(response.data, 'invoices', raw => ({
      invoice_id: str(raw, 'invoice_id'), supplier_id: str(raw, 'supplier_id'), supplier_name: str(raw, 'supplier_name'),
      invoice_number: str(raw, 'invoice_number'), due_date: str(raw, 'due_date'), total_amount: num(raw, 'total_amount'),
      paid_amount: num(raw, 'paid_amount'), balance: num(raw, 'balance'),
    }));
  },
  async supplierPurchases(params: { start_date?: string; end_date?: string; supplier_id?: string; page?: number; per_page?: number }): Promise<PageResult<SupplierPurchaseReport>> {
    const response = await http.get<Record<string, unknown>>('/v1/reports/purchasing/by-supplier', { params });
    return listResult(response.data, 'suppliers', raw => ({
      supplier_id: str(raw, 'supplier_id'), supplier_name: str(raw, 'supplier_name'),
      ordered_units: num(raw, 'ordered_units'), received_units: num(raw, 'received_units'),
      damaged_units: num(raw, 'damaged_units'), outstanding_units: num(raw, 'outstanding_units'),
      ordered_amount: num(raw, 'ordered_amount'),
    }));
  },
};
