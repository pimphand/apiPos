import http from '@/lib/http';

export type KDSStation = 'BAR' | 'KITCHEN' | 'READY_TO_SERVE';
export type KDSTicketStatus = 'QUEUED' | 'PREPARING' | 'READY';

export interface KDSItem {
  name: string;
  quantity: number;
  variant: string;
}

export interface KDSTicket {
  ticket_id: string;
  display_code: string;
  station: KDSStation;
  status: KDSTicketStatus;
  is_priority: boolean;
  created_at: string;
  started_at: string;
  ready_at: string;
  table_no: string;
  notes: string;
  items: KDSItem[];
}

export interface KDSListResult {
  tickets: KDSTicket[];
  total_count: number;
  page: number;
  per_page: number;
  store_name: string;
}

function normalizeTicket(raw: Record<string, unknown>): KDSTicket {
  const items = Array.isArray(raw.items) ? raw.items as Record<string, unknown>[] : [];
  const station = String(raw.station ?? 'KITCHEN');
  const status = String(raw.status ?? 'QUEUED');
  return {
    ticket_id: String(raw.ticket_id ?? raw.ticketId ?? ''),
    display_code: String(raw.display_code ?? raw.displayCode ?? ''),
    station: station === 'READY_TO_SERVE' || station === 'BAR' ? station : 'KITCHEN',
    status: status === 'PREPARING' || status === 'READY' ? status : 'QUEUED',
    is_priority: Boolean(raw.is_priority ?? raw.isPriority),
    created_at: String(raw.created_at ?? raw.createdAt ?? ''),
    started_at: String(raw.started_at ?? raw.startedAt ?? ''),
    ready_at: String(raw.ready_at ?? raw.readyAt ?? ''),
    table_no: String(raw.table_no ?? raw.tableNo ?? ''),
    notes: String(raw.notes ?? ''),
    items: items.map((item) => ({
      name: String(item.name ?? ''),
      quantity: Number(item.quantity ?? 0),
      variant: String(item.variant ?? ''),
    })),
  };
}

export const kdsService = {
  async list(params: { store_name: string; station: KDSStation; status?: string; page: number; per_page: number }): Promise<KDSListResult> {
    const response = await http.get<Record<string, unknown>>('/v1/kds/tickets', { params });
    const data = response.data ?? {};
    return {
      tickets: (Array.isArray(data.tickets) ? data.tickets : []).map((item) => normalizeTicket(item as Record<string, unknown>)),
      total_count: Number(data.total_count ?? data.totalCount ?? 0),
      page: Number(data.page ?? params.page),
      per_page: Number(data.per_page ?? data.perPage ?? params.per_page),
      store_name: String(data.store_name ?? data.storeName ?? ''),
    };
  },

  async updateStatus(ticketId: string, status: KDSTicketStatus): Promise<void> {
    await http.patch(`/v1/kds/tickets/${encodeURIComponent(ticketId)}/status`, { status });
  },

  async setPriority(ticketId: string, isPriority: boolean): Promise<void> {
    await http.patch(`/v1/kds/tickets/${encodeURIComponent(ticketId)}/priority`, { is_priority: isPriority });
  },

  async markServed(ticketId: string): Promise<void> {
    await http.post(`/v1/kds/tickets/${encodeURIComponent(ticketId)}/served`, {});
  },
};
