package kds

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"apiPos/internal/apperror"
	"apiPos/internal/auth"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/realtime"
)

const (
	StationBar          = "BAR"
	StationKitchen      = "KITCHEN"
	StationReadyToServe = "READY_TO_SERVE"

	StatusQueued     = "QUEUED"
	StatusPreparing  = "PREPARING"
	StatusReady      = "READY"
	StatusCancelled  = "CANCELLED"
	maxKDSNotesRunes = 500
)

type Service struct{ db *gorm.DB }

func NewService(db *gorm.DB) *Service { return &Service{db: db} }

type TicketItem struct {
	Name     string
	Quantity int32
	Variant  string
}

type QueueTicket struct {
	ID          uuid.UUID
	DisplayCode string
	Station     string
	Status      string
	IsPriority  bool
	CreatedAt   time.Time
	StartedAt   *time.Time
	ReadyAt     *time.Time
	TableNo     string
	Notes       string
	Items       []TicketItem
}

type ListResult struct {
	Tickets    []QueueTicket
	TotalCount int64
	Page       int32
	PerPage    int32
	StoreName  string
}

func (s *Service) ListTickets(ctx context.Context, storeName, station, status string, page, perPage int32) (*ListResult, error) {
	storeID, resolvedName, err := s.storeScope(ctx, storeName)
	if err != nil {
		return nil, err
	}
	station = strings.ToUpper(strings.TrimSpace(station))
	if station == "" {
		station = StationBar
	}
	if station != StationBar && station != StationKitchen && station != StationReadyToServe {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid KDS station", nil)
	}
	status = strings.ToUpper(strings.TrimSpace(status))
	if status != "" && status != StatusQueued && status != StatusPreparing && status != StatusReady {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid KDS ticket status", nil)
	}
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}

	result := &ListResult{Tickets: []QueueTicket{}, Page: page, PerPage: perPage, StoreName: resolvedName}
	if station == StationReadyToServe {
		if status != "" && status != StatusReady {
			return result, nil
		}
		return s.listReadyOrders(ctx, storeID, result)
	}

	query := s.db.WithContext(ctx).Model(&gormdb.KDSTicket{}).
		Joins("JOIN sales ON sales.id = kds_tickets.sale_id AND sales.store_id = kds_tickets.store_id").
		Where("kds_tickets.store_id = ? AND kds_tickets.station = ? AND kds_tickets.status <> ?", storeID, station, StatusCancelled).
		Where("sales.status = ? AND sales.order_status <> ?", "PAID", "COMPLETED")
	if status != "" {
		query = query.Where("kds_tickets.status = ?", status)
	}
	if err := query.Count(&result.TotalCount).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to list KDS tickets", err)
	}

	var rows []ticketRow
	err = query.Select(`kds_tickets.id, kds_tickets.sale_id, kds_tickets.station,
		kds_tickets.status, kds_tickets.is_priority, kds_tickets.created_at,
		kds_tickets.started_at, kds_tickets.ready_at, sales.invoice_number,
		COALESCE(sales.table_no, '') AS table_no, sales.notes`).
		Order("kds_tickets.is_priority DESC, kds_tickets.created_at ASC").
		Offset(int((page - 1) * perPage)).Limit(int(perPage)).Scan(&rows).Error
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to list KDS tickets", err)
	}
	items, err := s.itemsBySale(ctx, storeID, saleIDs(rows), station)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		result.Tickets = append(result.Tickets, ticketFromRow(row, items[row.SaleID]))
	}
	return result, nil
}

func (s *Service) listReadyOrders(ctx context.Context, storeID uuid.UUID, result *ListResult) (*ListResult, error) {
	query := s.db.WithContext(ctx).Model(&gormdb.Sale{}).
		Where("store_id = ? AND status = ? AND order_status = ?", storeID, "PAID", "READY")
	if err := query.Count(&result.TotalCount).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to list ready orders", err)
	}
	var sales []gormdb.Sale
	if err := query.Select("id, store_id, invoice_number, table_no, notes, created_at").
		Order("EXISTS (SELECT 1 FROM kds_tickets WHERE kds_tickets.store_id = sales.store_id AND kds_tickets.sale_id = sales.id AND kds_tickets.is_priority = TRUE) DESC, sales.created_at ASC").
		Offset(int((result.Page - 1) * result.PerPage)).
		Limit(int(result.PerPage)).Find(&sales).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to list ready orders", err)
	}
	if len(sales) == 0 {
		return result, nil
	}
	saleIDs := make([]uuid.UUID, 0, len(sales))
	for _, sale := range sales {
		saleIDs = append(saleIDs, sale.ID)
	}
	var tickets []gormdb.KDSTicket
	if err := s.db.WithContext(ctx).Where("store_id = ? AND sale_id IN ? AND status = ?", storeID, saleIDs, StatusReady).
		Order("created_at ASC, station ASC").Find(&tickets).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load ready tickets", err)
	}
	ticketsBySale := make(map[uuid.UUID][]gormdb.KDSTicket, len(sales))
	for _, ticket := range tickets {
		ticketsBySale[ticket.SaleID] = append(ticketsBySale[ticket.SaleID], ticket)
	}
	items, err := s.itemsBySale(ctx, storeID, saleIDs, "")
	if err != nil {
		return nil, err
	}
	for _, sale := range sales {
		stationTickets := ticketsBySale[sale.ID]
		if len(stationTickets) == 0 {
			continue
		}
		primary := stationTickets[0]
		row := ticketRow{
			ID: primary.ID, SaleID: sale.ID, Station: StationReadyToServe,
			Status: StatusReady, CreatedAt: primary.CreatedAt, InvoiceNumber: sale.InvoiceNumber,
			TableNo: sale.TableNo, Notes: sale.Notes,
		}
		for _, ticket := range stationTickets {
			row.IsPriority = row.IsPriority || ticket.IsPriority
			if ticket.CreatedAt.Before(row.CreatedAt) {
				row.CreatedAt = ticket.CreatedAt
			}
		}
		result.Tickets = append(result.Tickets, ticketFromRow(row, items[sale.ID]))
	}
	return result, nil
}

type ticketRow struct {
	ID            uuid.UUID  `gorm:"column:id"`
	SaleID        uuid.UUID  `gorm:"column:sale_id"`
	Station       string     `gorm:"column:station"`
	Status        string     `gorm:"column:status"`
	IsPriority    bool       `gorm:"column:is_priority"`
	CreatedAt     time.Time  `gorm:"column:created_at"`
	StartedAt     *time.Time `gorm:"column:started_at"`
	ReadyAt       *time.Time `gorm:"column:ready_at"`
	InvoiceNumber string     `gorm:"column:invoice_number"`
	TableNo       string     `gorm:"column:table_no"`
	Notes         *string    `gorm:"column:notes"`
}

type itemRow struct {
	SaleID   uuid.UUID `gorm:"column:sale_id"`
	Name     string    `gorm:"column:name"`
	Quantity int32     `gorm:"column:quantity"`
	Variant  string    `gorm:"column:variant"`
}

func (s *Service) itemsBySale(ctx context.Context, storeID uuid.UUID, ids []uuid.UUID, station string) (map[uuid.UUID][]TicketItem, error) {
	bySale := make(map[uuid.UUID][]TicketItem, len(ids))
	if len(ids) == 0 {
		return bySale, nil
	}
	query := s.db.WithContext(ctx).Table("sale_items").
		Select(`sale_items.sale_id, products.name, sale_items.quantity,
			COALESCE(product_skus.variant, '') AS variant`).
		Joins("JOIN products ON products.id = sale_items.product_id AND products.store_id = sale_items.store_id").
		Joins("LEFT JOIN product_skus ON product_skus.id = sale_items.product_sku_id AND product_skus.store_id = sale_items.store_id").
		Where("sale_items.store_id = ? AND sale_items.sale_id IN ?", storeID, ids)
	if station != "" {
		query = query.Where("sale_items.kds_station = ?", station)
	}
	var rows []itemRow
	if err := query.Order("sale_items.created_at ASC, sale_items.id ASC").Scan(&rows).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load KDS items", err)
	}
	for _, row := range rows {
		bySale[row.SaleID] = append(bySale[row.SaleID], TicketItem{Name: row.Name, Quantity: row.Quantity, Variant: row.Variant})
	}
	return bySale, nil
}

func ticketFromRow(row ticketRow, items []TicketItem) QueueTicket {
	result := QueueTicket{
		ID: row.ID, DisplayCode: row.InvoiceNumber, Station: row.Station, Status: row.Status,
		IsPriority: row.IsPriority, CreatedAt: row.CreatedAt, StartedAt: row.StartedAt,
		ReadyAt: row.ReadyAt, TableNo: row.TableNo, Items: items,
	}
	if row.Notes != nil {
		result.Notes = limitNotes(*row.Notes)
	}
	return result
}

func limitNotes(notes string) string {
	if utf8.RuneCountInString(notes) <= maxKDSNotesRunes {
		return notes
	}
	runes := []rune(notes)
	return string(runes[:maxKDSNotesRunes])
}

func saleIDs(rows []ticketRow) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.SaleID)
	}
	return ids
}

func (s *Service) UpdateTicketStatus(ctx context.Context, ticketID, next string) (string, error) {
	storeID, _, err := s.storeScope(ctx, "")
	if err != nil {
		return "", err
	}
	id, err := uuid.Parse(ticketID)
	if err != nil {
		return "", apperror.Wrap(apperror.ErrInvalidRequest, "Invalid KDS ticket ID", nil)
	}
	next = strings.ToUpper(strings.TrimSpace(next))
	if next != StatusPreparing && next != StatusReady {
		return "", apperror.Wrap(apperror.ErrInvalidRequest, "Invalid KDS ticket status", nil)
	}
	var ticket gormdb.KDSTicket
	orderReady := false
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Select("id", "sale_id").Where("id = ? AND store_id = ?", id, storeID).First(&ticket).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperror.Wrap(apperror.ErrNotFound, "KDS ticket not found", nil)
			}
			return apperror.Wrap(apperror.ErrInternal, "Failed to load KDS ticket", err)
		}
		// Serialize station completions for this sale so the last ticket cannot
		// miss another station's uncommitted READY update.
		var sale gormdb.Sale
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Select("id", "status").Where("id = ? AND store_id = ?", ticket.SaleID, storeID).First(&sale).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperror.Wrap(apperror.ErrNotFound, "KDS ticket not found", nil)
			}
			return apperror.Wrap(apperror.ErrInternal, "Failed to load KDS order", err)
		}
		if sale.Status != "PAID" {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Order is not paid", nil)
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND store_id = ?", id, storeID).First(&ticket).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperror.Wrap(apperror.ErrNotFound, "KDS ticket not found", nil)
			}
			return apperror.Wrap(apperror.ErrInternal, "Failed to load KDS ticket", err)
		}
		if ticket.Status == next {
			return nil
		}
		if !validTransition(ticket.Status, next) {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Invalid KDS ticket transition", nil)
		}
		updates := map[string]any{"status": next, "updated_at": time.Now()}
		if next == StatusPreparing {
			now := time.Now()
			updates["started_at"] = now
			ticket.StartedAt = &now
		}
		if next == StatusReady {
			now := time.Now()
			updates["ready_at"] = now
			ticket.ReadyAt = &now
		}
		if err := tx.Model(&ticket).Updates(updates).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to update KDS ticket", err)
		}
		ticket.Status = next
		if next != StatusReady {
			return nil
		}
		var unfinished int64
		if err := tx.Model(&gormdb.KDSTicket{}).
			Where("store_id = ? AND sale_id = ? AND status <> ?", storeID, ticket.SaleID, StatusReady).
			Count(&unfinished).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to check KDS readiness", err)
		}
		if unfinished != 0 {
			return nil
		}
		result := tx.Model(&gormdb.Sale{}).
			Where("id = ? AND store_id = ? AND status = ? AND order_status <> ?", ticket.SaleID, storeID, "PAID", "COMPLETED").
			Update("order_status", "READY")
		if result.Error != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to mark order ready", result.Error)
		}
		orderReady = result.RowsAffected > 0
		return nil
	})
	if err != nil {
		return "", err
	}
	realtime.Publish(realtime.Event{Event: realtime.EventKDSTicketUpdated, Resource: "kds_tickets", StoreID: storeID.String()})
	if orderReady {
		realtime.Publish(realtime.Event{Event: realtime.EventKDSOrderReady, Resource: "kds_tickets", StoreID: storeID.String()})
	}
	return ticket.Status, nil
}

func (s *Service) SetTicketPriority(ctx context.Context, ticketID string, priority bool) error {
	storeID, _, err := s.storeScope(ctx, "")
	if err != nil {
		return err
	}
	id, err := uuid.Parse(ticketID)
	if err != nil {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Invalid KDS ticket ID", nil)
	}
	result := s.db.WithContext(ctx).Model(&gormdb.KDSTicket{}).
		Where("id = ? AND store_id = ? AND status IN ?", id, storeID, []string{StatusQueued, StatusPreparing}).
		Updates(map[string]any{"is_priority": priority, "updated_at": time.Now()})
	if result.Error != nil {
		return apperror.Wrap(apperror.ErrInternal, "Failed to update KDS priority", result.Error)
	}
	if result.RowsAffected == 0 {
		return apperror.Wrap(apperror.ErrNotFound, "Active KDS ticket not found", nil)
	}
	realtime.Publish(realtime.Event{Event: realtime.EventKDSTicketUpdated, Resource: "kds_tickets", StoreID: storeID.String()})
	return nil
}

func (s *Service) MarkOrderServed(ctx context.Context, ticketID string) error {
	storeID, _, err := s.storeScope(ctx, "")
	if err != nil {
		return err
	}
	id, err := uuid.Parse(ticketID)
	if err != nil {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Invalid KDS ticket ID", nil)
	}
	served := false
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ticket gormdb.KDSTicket
		if err := tx.Where("id = ? AND store_id = ?", id, storeID).First(&ticket).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperror.Wrap(apperror.ErrNotFound, "KDS ticket not found", nil)
			}
			return apperror.Wrap(apperror.ErrInternal, "Failed to load KDS ticket", err)
		}
		var sale gormdb.Sale
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND store_id = ?", ticket.SaleID, storeID).First(&sale).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return apperror.Wrap(apperror.ErrNotFound, "Order not found", nil)
			}
			return apperror.Wrap(apperror.ErrInternal, "Failed to load KDS order", err)
		}
		if sale.Status != "PAID" {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Order is not paid", nil)
		}
		if sale.OrderStatus == "COMPLETED" {
			return nil
		}
		if sale.OrderStatus != "READY" {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Order is not ready to serve", nil)
		}
		if err := tx.Model(&sale).Update("order_status", "COMPLETED").Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to mark order served", err)
		}
		served = true
		return nil
	})
	if err != nil {
		return err
	}
	if served {
		realtime.Publish(realtime.Event{Event: realtime.EventKDSOrderServed, Resource: "kds_tickets", StoreID: storeID.String()})
	}
	return nil
}

func (s *Service) storeScope(ctx context.Context, requestedName string) (uuid.UUID, string, error) {
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return uuid.Nil, "", apperror.ErrUnauthorized
	}
	if claims.RoleName != "kitchen" {
		return uuid.Nil, "", apperror.ErrForbidden
	}
	storeID, err := uuid.Parse(claims.StoreID)
	if err != nil || storeID == uuid.Nil {
		return uuid.Nil, "", apperror.ErrForbidden
	}
	var store gormdb.Store
	if err := s.db.WithContext(ctx).Select("id", "name").Where("id = ?", storeID).First(&store).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return uuid.Nil, "", apperror.Wrap(apperror.ErrNotFound, "Store not found", nil)
		}
		return uuid.Nil, "", apperror.Wrap(apperror.ErrInternal, "Failed to resolve store", err)
	}
	if requestedName != "" && requestedName != store.Name {
		return uuid.Nil, "", apperror.Wrap(apperror.ErrNotFound, "KDS page not found", nil)
	}
	return storeID, store.Name, nil
}

func validTransition(current, next string) bool {
	return (current == StatusQueued && next == StatusPreparing) ||
		(current == StatusPreparing && next == StatusReady)
}

// CreateTicketsTx adds one ticket per station in the sale items. Call it in
// the same transaction that changes the sale to PAID.
func CreateTicketsTx(tx *gorm.DB, sale *gormdb.Sale) (bool, error) {
	if sale == nil || sale.Status != "PAID" {
		return false, nil
	}
	var stations []string
	if err := tx.Model(&gormdb.SaleItem{}).
		Where("sale_id = ? AND store_id = ?", sale.ID, sale.StoreID).
		Distinct().Pluck("kds_station", &stations).Error; err != nil {
		return false, apperror.Wrap(apperror.ErrInternal, "Failed to route KDS items", err)
	}
	if len(stations) == 0 {
		return false, nil
	}
	tickets := make([]gormdb.KDSTicket, 0, len(stations))
	for _, station := range stations {
		if station != StationBar && station != StationKitchen {
			return false, apperror.Wrap(apperror.ErrFailedPrecondition, fmt.Sprintf("Invalid KDS station %q", station), nil)
		}
		tickets = append(tickets, gormdb.KDSTicket{StoreID: sale.StoreID, SaleID: sale.ID, Station: station, Status: StatusQueued})
	}
	created := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "store_id"}, {Name: "sale_id"}, {Name: "station"}},
		DoNothing: true,
	}).Create(&tickets)
	if created.Error != nil {
		return false, apperror.Wrap(apperror.ErrInternal, "Failed to create KDS tickets", created.Error)
	}
	if created.RowsAffected > 0 && sale.OrderStatus == "COMPLETED" {
		if err := tx.Model(&gormdb.Sale{}).
			Where("id = ? AND store_id = ? AND order_status = ?", sale.ID, sale.StoreID, "COMPLETED").
			Update("order_status", "ORDERED").Error; err != nil {
			return false, apperror.Wrap(apperror.ErrInternal, "Failed to start KDS order", err)
		}
		sale.OrderStatus = "ORDERED"
	}
	return created.RowsAffected > 0, nil
}

func CancelTicketsTx(tx *gorm.DB, saleID, storeID uuid.UUID) error {
	return tx.Model(&gormdb.KDSTicket{}).
		Where("sale_id = ? AND store_id = ? AND status <> ?", saleID, storeID, StatusCancelled).
		Updates(map[string]any{"status": StatusCancelled, "updated_at": time.Now()}).Error
}
