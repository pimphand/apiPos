package handler

import (
	"context"

	kdsv1 "apiPos/gen/kds/v1"
	"apiPos/internal/apperror"
	"apiPos/internal/kds"
)

type KDSHandler struct {
	kdsv1.UnimplementedKDSServiceServer
	service *kds.Service
	logs    *ActivityLogger
}

func NewKDSHandler(service *kds.Service, logs *ActivityLogger) *KDSHandler {
	return &KDSHandler{service: service, logs: logs}
}

func (h *KDSHandler) ListTickets(ctx context.Context, req *kdsv1.ListTicketsRequest) (*kdsv1.ListTicketsResponse, error) {
	result, err := h.service.ListTickets(ctx, req.StoreName, req.Station, req.Status, req.Page, req.PerPage)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	response := &kdsv1.ListTicketsResponse{
		Tickets: make([]*kdsv1.KDSQueueTicket, 0, len(result.Tickets)), TotalCount: result.TotalCount,
		Page: result.Page, PerPage: result.PerPage, StoreName: result.StoreName,
	}
	for _, item := range result.Tickets {
		ticket := &kdsv1.KDSQueueTicket{
			TicketId: item.ID.String(), DisplayCode: item.DisplayCode, Station: item.Station,
			Status: item.Status, IsPriority: item.IsPriority,
			CreatedAt: item.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
			TableNo:   item.TableNo, Notes: item.Notes,
			Items: make([]*kdsv1.KDSItem, 0, len(item.Items)),
		}
		if item.StartedAt != nil {
			ticket.StartedAt = item.StartedAt.Format("2006-01-02T15:04:05Z07:00")
		}
		if item.ReadyAt != nil {
			ticket.ReadyAt = item.ReadyAt.Format("2006-01-02T15:04:05Z07:00")
		}
		for _, orderItem := range item.Items {
			ticket.Items = append(ticket.Items, &kdsv1.KDSItem{Name: orderItem.Name, Quantity: orderItem.Quantity, Variant: orderItem.Variant})
		}
		response.Tickets = append(response.Tickets, ticket)
	}
	return response, nil
}

func (h *KDSHandler) UpdateTicketStatus(ctx context.Context, req *kdsv1.UpdateTicketStatusRequest) (*kdsv1.KDSActionResponse, error) {
	status, err := h.service.UpdateTicketStatus(ctx, req.TicketId, req.Status)
	if err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	if h.logs != nil {
		h.logs.LogJSON(ctx, "UPDATE", "kds_tickets", req.TicketId, map[string]string{"status": status})
	}
	return &kdsv1.KDSActionResponse{Success: true, Status: status}, nil
}

func (h *KDSHandler) SetTicketPriority(ctx context.Context, req *kdsv1.SetTicketPriorityRequest) (*kdsv1.KDSActionResponse, error) {
	if err := h.service.SetTicketPriority(ctx, req.TicketId, req.IsPriority); err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	if h.logs != nil {
		h.logs.LogJSON(ctx, "UPDATE", "kds_tickets", req.TicketId, map[string]bool{"is_priority": req.IsPriority})
	}
	return &kdsv1.KDSActionResponse{Success: true}, nil
}

func (h *KDSHandler) MarkOrderServed(ctx context.Context, req *kdsv1.MarkOrderServedRequest) (*kdsv1.KDSActionResponse, error) {
	if err := h.service.MarkOrderServed(ctx, req.TicketId); err != nil {
		return nil, apperror.MapError(err).GRPCStatus().Err()
	}
	if h.logs != nil {
		h.logs.Log(ctx, "UPDATE", "kds_tickets", req.TicketId, `{"order_status":"COMPLETED"}`)
	}
	return &kdsv1.KDSActionResponse{Success: true, Status: "COMPLETED"}, nil
}
