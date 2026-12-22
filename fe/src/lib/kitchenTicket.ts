export interface KitchenTicketData {
  title: string;
  invoiceLabel: string;
  tableLabel: string;
  notesLabel: string;
  invoiceNumber?: string;
  tableNo?: string;
  createdAt?: string;
  orderChannel?: string;
  notes?: string;
  items: Array<{ name: string; quantity: number; variant?: string }>;
}

function escapeHtml(value: string): string {
  return value.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
}

export function printKitchenTicket(target: Window, data: KitchenTicketData): void {
  const lines = [
    `<div style="text-align:center;font-weight:bold;text-transform:uppercase;font-size:14px">${escapeHtml(data.title)}</div>`,
    '<div style="border-top:1px dashed #666;margin:4px 0"></div>',
  ];
  if (data.tableNo) lines.push(`<div style="font-weight:bold;font-size:16px">${escapeHtml(data.tableLabel)}: ${escapeHtml(data.tableNo)}</div>`);
  if (data.invoiceNumber) lines.push(`<div>${escapeHtml(data.invoiceLabel)}: ${escapeHtml(data.invoiceNumber)}</div>`);
  if (data.createdAt) lines.push(`<div>${escapeHtml(data.createdAt)}</div>`);
  if (data.orderChannel) lines.push(`<div>${escapeHtml(data.orderChannel)}</div>`);
  lines.push('<div style="border-top:1px dashed #666;margin:4px 0"></div>');
  for (const item of data.items) {
    lines.push(`<div style="font-weight:bold">${item.quantity}× ${escapeHtml(item.name)}</div>`);
    if (item.variant) lines.push(`<div style="color:#555">${escapeHtml(item.variant)}</div>`);
  }
  if (data.notes) {
    lines.push('<div style="border-top:1px dashed #666;margin:4px 0"></div>');
    lines.push(`<div style="font-weight:bold">${escapeHtml(data.notesLabel)}:</div>`);
    lines.push(`<div style="white-space:pre-line">${escapeHtml(data.notes)}</div>`);
  }
  target.document.write(`<!DOCTYPE html><html><head><meta charset="utf-8"><title>${escapeHtml(data.title)}</title><style>@page{size:80mm auto;margin:4mm}body{font-family:'Courier New',Courier,monospace;font-size:12px;color:#000;width:72mm;margin:0 auto}</style></head><body>${lines.join('\n')}<script>window.onload=function(){window.print()}<\/script></body></html>`);
  target.document.close();
}
