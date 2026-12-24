package staff

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
)

func (s *Service) CreateSchedule(ctx context.Context, storeID, createdBy string, p ScheduleParams) (*gormdb.EmployeeSchedule, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	creator, err := parseID(createdBy, "user_id")
	if err != nil {
		return nil, err
	}
	employeeID, err := parseID(p.EmployeeID, "employee_id")
	if err != nil {
		return nil, err
	}
	if err = ensureEmployee(s.repos.DB(), ctx, store, employeeID); err != nil {
		return nil, err
	}
	starts, err := parseTimestamp(p.StartsAt, "starts_at", true)
	if err != nil {
		return nil, err
	}
	ends, err := parseTimestamp(p.EndsAt, "ends_at", true)
	if err != nil {
		return nil, err
	}
	if !ends.After(*starts) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "ends_at must follow starts_at", nil)
	}
	kind := strings.ToUpper(strings.TrimSpace(p.Kind))
	if kind == "" {
		kind = "WORK"
	}
	if kind != "WORK" && kind != "DAY_OFF" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid schedule kind", nil)
	}
	status := strings.ToUpper(strings.TrimSpace(p.Status))
	if status == "" {
		status = "PUBLISHED"
	}
	if status != "DRAFT" && status != "PUBLISHED" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "New schedules must be DRAFT or PUBLISHED", nil)
	}
	if p.BreakMinutes < 0 || time.Duration(p.BreakMinutes)*time.Minute >= ends.Sub(*starts) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid break_minutes", nil)
	}
	if status == "PUBLISHED" {
		var count int64
		err = s.repos.DB().WithContext(ctx).Model(&gormdb.EmployeeSchedule{}).Where("store_id = ? AND employee_id = ? AND status = 'PUBLISHED' AND starts_at < ? AND ends_at > ?", store, employeeID, ends, starts).Count(&count).Error
		if err != nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "Failed to check schedule conflicts", err)
		}
		if count > 0 {
			return nil, apperror.ErrFailedPrecondition
		}
	}
	item := &gormdb.EmployeeSchedule{StoreID: store, EmployeeID: employeeID, Kind: kind, Title: strings.TrimSpace(p.Title), StartsAt: *starts, EndsAt: *ends, BreakMinutes: p.BreakMinutes, Status: status, CreatedBy: creator}
	if err = s.repos.DB().WithContext(ctx).Create(item).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to create schedule", err)
	}
	return item, nil
}

func (s *Service) UpdateSchedule(ctx context.Context, storeID, id string, p ScheduleParams) (*gormdb.EmployeeSchedule, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	scheduleID, err := parseID(id, "schedule_id")
	if err != nil {
		return nil, err
	}
	employeeID, err := parseID(p.EmployeeID, "employee_id")
	if err != nil {
		return nil, err
	}
	if err = ensureEmployee(s.repos.DB(), ctx, store, employeeID); err != nil {
		return nil, err
	}
	starts, err := parseTimestamp(p.StartsAt, "starts_at", true)
	if err != nil {
		return nil, err
	}
	ends, err := parseTimestamp(p.EndsAt, "ends_at", true)
	if err != nil {
		return nil, err
	}
	if !ends.After(*starts) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "ends_at must follow starts_at", nil)
	}
	kind := strings.ToUpper(strings.TrimSpace(p.Kind))
	if kind != "WORK" && kind != "DAY_OFF" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid schedule kind", nil)
	}
	status := strings.ToUpper(strings.TrimSpace(p.Status))
	if status != "DRAFT" && status != "PUBLISHED" && status != "CANCELLED" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid schedule status", nil)
	}
	if p.BreakMinutes < 0 || time.Duration(p.BreakMinutes)*time.Minute >= ends.Sub(*starts) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid break_minutes", nil)
	}
	var item gormdb.EmployeeSchedule
	err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", store, scheduleID).First(&item).Error; e != nil {
			return e
		}
		if !item.StartsAt.After(time.Now()) {
			return apperror.ErrFailedPrecondition
		}
		var attendanceCount int64
		if e := tx.Model(&gormdb.EmployeeAttendanceSession{}).Where("store_id = ? AND schedule_id = ?", store, item.ID).Count(&attendanceCount).Error; e != nil {
			return e
		}
		if attendanceCount > 0 {
			return apperror.ErrFailedPrecondition
		}
		if status == "PUBLISHED" {
			var count int64
			if e := tx.Model(&gormdb.EmployeeSchedule{}).Where("store_id = ? AND id <> ? AND employee_id = ? AND status = 'PUBLISHED' AND starts_at < ? AND ends_at > ?", store, item.ID, employeeID, *ends, *starts).Count(&count).Error; e != nil {
				return e
			}
			if count > 0 {
				return apperror.ErrFailedPrecondition
			}
		}
		item.EmployeeID, item.Kind, item.Title, item.StartsAt, item.EndsAt, item.BreakMinutes, item.Status = employeeID, kind, strings.TrimSpace(p.Title), *starts, *ends, p.BreakMinutes, status
		return tx.Save(&item).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.ErrNotFound
	}
	if err != nil {
		if errors.Is(err, apperror.ErrFailedPrecondition) {
			return nil, err
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to update schedule", err)
	}
	return &item, nil
}

func (s *Service) ListSchedules(ctx context.Context, storeID, employeeID, startDate, endDate, status string, page, perPage int32) ([]gormdb.EmployeeSchedule, int64, int32, int32, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, 0, 1, 20, err
	}
	page, perPage = normalizePage(page, perPage)
	query := s.repos.DB().WithContext(ctx).Model(&gormdb.EmployeeSchedule{}).Where("store_id = ?", store)
	if employeeID != "" {
		id, e := parseID(employeeID, "employee_id")
		if e != nil {
			return nil, 0, page, perPage, e
		}
		query = query.Where("employee_id = ?", id)
	}
	if startDate != "" {
		location, e := s.storeLocation(ctx, store)
		if e != nil {
			return nil, 0, page, perPage, e
		}
		d, e := parseStoreDate(startDate, "start_date", location)
		if e != nil {
			return nil, 0, page, perPage, e
		}
		query = query.Where("ends_at >= ?", d)
	}
	if endDate != "" {
		location, e := s.storeLocation(ctx, store)
		if e != nil {
			return nil, 0, page, perPage, e
		}
		d, e := parseStoreDate(endDate, "end_date", location)
		if e != nil {
			return nil, 0, page, perPage, e
		}
		query = query.Where("starts_at < ?", d.AddDate(0, 0, 1))
	}
	if status != "" {
		query = query.Where("status = ?", strings.ToUpper(status))
	}
	var total int64
	if err = query.Count(&total).Error; err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to count schedules", err)
	}
	var items []gormdb.EmployeeSchedule
	err = query.Order("starts_at ASC").Offset(int((page - 1) * perPage)).Limit(int(perPage)).Find(&items).Error
	if err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to list schedules", err)
	}
	return items, total, page, perPage, nil
}

func (s *Service) RequestTimeOff(ctx context.Context, storeID, employeeID, startsAt, endsAt, reason string) (*gormdb.EmployeeTimeOffRequest, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	employee, err := s.employee(ctx, storeID, employeeID)
	if err != nil {
		return nil, err
	}
	starts, err := parseTimestamp(startsAt, "starts_at", true)
	if err != nil {
		return nil, err
	}
	ends, err := parseTimestamp(endsAt, "ends_at", true)
	if err != nil {
		return nil, err
	}
	if !ends.After(*starts) || strings.TrimSpace(reason) == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "A valid time-off range and reason are required", nil)
	}
	item := &gormdb.EmployeeTimeOffRequest{StoreID: store, EmployeeID: employee.ID, StartsAt: *starts, EndsAt: *ends, Reason: strings.TrimSpace(reason), Status: "PENDING"}
	if err = s.repos.DB().WithContext(ctx).Create(item).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to create time-off request", err)
	}
	return item, nil
}

func (s *Service) RequestTimeOffForUser(ctx context.Context, storeID, userID, startsAt, endsAt, reason string) (*gormdb.EmployeeTimeOffRequest, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	user, err := parseID(userID, "user_id")
	if err != nil {
		return nil, err
	}
	var employee gormdb.Employee
	err = s.repos.DB().WithContext(ctx).Where("store_id = ? AND user_id = ? AND status = 'ACTIVE'", store, user).First(&employee).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.ErrForbidden
	}
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to identify employee", err)
	}
	return s.RequestTimeOff(ctx, storeID, employee.ID.String(), startsAt, endsAt, reason)
}

func (s *Service) ListTimeOff(ctx context.Context, storeID, employeeID, status string, page, perPage int32) ([]gormdb.EmployeeTimeOffRequest, int64, int32, int32, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, 0, 1, 20, err
	}
	page, perPage = normalizePage(page, perPage)
	query := s.repos.DB().WithContext(ctx).Model(&gormdb.EmployeeTimeOffRequest{}).Where("store_id = ?", store)
	if employeeID != "" {
		id, e := parseID(employeeID, "employee_id")
		if e != nil {
			return nil, 0, page, perPage, e
		}
		query = query.Where("employee_id = ?", id)
	}
	if status != "" {
		query = query.Where("status = ?", strings.ToUpper(status))
	}
	var total int64
	if err = query.Count(&total).Error; err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to count time-off requests", err)
	}
	var items []gormdb.EmployeeTimeOffRequest
	err = query.Order("created_at DESC").Offset(int((page - 1) * perPage)).Limit(int(perPage)).Find(&items).Error
	if err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to list time-off requests", err)
	}
	return items, total, page, perPage, nil
}

func (s *Service) ReviewTimeOff(ctx context.Context, storeID, reviewerID, id, decision, note string) (*gormdb.EmployeeTimeOffRequest, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	requestID, err := parseID(id, "request_id")
	if err != nil {
		return nil, err
	}
	reviewer, err := parseID(reviewerID, "reviewer_id")
	if err != nil {
		return nil, err
	}
	decision = strings.ToUpper(strings.TrimSpace(decision))
	if decision != "APPROVED" && decision != "REJECTED" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Decision must be APPROVED or REJECTED", nil)
	}
	var item gormdb.EmployeeTimeOffRequest
	err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", store, requestID).First(&item).Error; e != nil {
			return e
		}
		if item.Status != "PENDING" {
			return apperror.ErrFailedPrecondition
		}
		if decision == "APPROVED" {
			var count int64
			if e := tx.Model(&gormdb.EmployeeSchedule{}).Where("store_id = ? AND employee_id = ? AND status = 'PUBLISHED' AND kind = 'WORK' AND starts_at < ? AND ends_at > ?", store, item.EmployeeID, item.EndsAt, item.StartsAt).Count(&count).Error; e != nil {
				return e
			}
			if count != 0 {
				return apperror.ErrFailedPrecondition
			}
		}
		now := time.Now().UTC()
		item.Status, item.ReviewedBy, item.ReviewedAt, item.ReviewNote = decision, &reviewer, &now, strings.TrimSpace(note)
		return tx.Save(&item).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.ErrNotFound
	}
	if err != nil {
		if errors.Is(err, apperror.ErrFailedPrecondition) {
			return nil, err
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to review time-off request", err)
	}
	return &item, nil
}

func (s *Service) RequestShiftSwap(ctx context.Context, storeID, userID, scheduleID, targetScheduleID string) (*gormdb.EmployeeShiftSwap, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	user, err := parseID(userID, "user_id")
	if err != nil {
		return nil, err
	}
	first, err := parseID(scheduleID, "schedule_id")
	if err != nil {
		return nil, err
	}
	second, err := parseID(targetScheduleID, "target_schedule_id")
	if err != nil {
		return nil, err
	}
	var requester gormdb.Employee
	err = s.repos.DB().WithContext(ctx).Where("store_id = ? AND user_id = ? AND status = 'ACTIVE'", store, user).First(&requester).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.ErrForbidden
	}
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to identify employee", err)
	}
	var a, b gormdb.EmployeeSchedule
	if err = s.repos.DB().WithContext(ctx).Where("store_id = ? AND id = ? AND employee_id = ? AND status = 'PUBLISHED' AND kind = 'WORK'", store, first, requester.ID).First(&a).Error; err != nil {
		return nil, apperror.ErrNotFound
	}
	if err = s.repos.DB().WithContext(ctx).Where("store_id = ? AND id = ? AND status = 'PUBLISHED' AND kind = 'WORK'", store, second).First(&b).Error; err != nil {
		return nil, apperror.ErrNotFound
	}
	if a.ID == b.ID || !a.StartsAt.After(time.Now()) || !b.StartsAt.After(time.Now()) {
		return nil, apperror.ErrFailedPrecondition
	}
	item := &gormdb.EmployeeShiftSwap{StoreID: store, ScheduleID: a.ID, TargetScheduleID: b.ID, RequestedBy: requester.ID, Status: "PENDING"}
	if err = s.repos.DB().WithContext(ctx).Create(item).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to create shift swap request", err)
	}
	return item, nil
}

func (s *Service) ListShiftSwaps(ctx context.Context, storeID, status string, page, perPage int32) ([]gormdb.EmployeeShiftSwap, int64, int32, int32, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, 0, 1, 20, err
	}
	page, perPage = normalizePage(page, perPage)
	query := s.repos.DB().WithContext(ctx).Model(&gormdb.EmployeeShiftSwap{}).Where("store_id = ?", store)
	if status != "" {
		query = query.Where("status = ?", strings.ToUpper(status))
	}
	var total int64
	if err = query.Count(&total).Error; err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to count shift swaps", err)
	}
	var items []gormdb.EmployeeShiftSwap
	err = query.Order("created_at DESC").Offset(int((page - 1) * perPage)).Limit(int(perPage)).Find(&items).Error
	if err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to list shift swaps", err)
	}
	return items, total, page, perPage, nil
}

func (s *Service) ReviewShiftSwap(ctx context.Context, storeID, reviewerID, id, decision, note string) (*gormdb.EmployeeShiftSwap, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	requestID, err := parseID(id, "request_id")
	if err != nil {
		return nil, err
	}
	reviewer, err := parseID(reviewerID, "reviewer_id")
	if err != nil {
		return nil, err
	}
	decision = strings.ToUpper(strings.TrimSpace(decision))
	if decision != "APPROVED" && decision != "REJECTED" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Decision must be APPROVED or REJECTED", nil)
	}
	var item gormdb.EmployeeShiftSwap
	err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", store, requestID).First(&item).Error; e != nil {
			return e
		}
		if item.Status != "PENDING" {
			return apperror.ErrFailedPrecondition
		}
		var a, b gormdb.EmployeeSchedule
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ? AND status = 'PUBLISHED'", store, item.ScheduleID).First(&a).Error; e != nil {
			return e
		}
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ? AND status = 'PUBLISHED'", store, item.TargetScheduleID).First(&b).Error; e != nil {
			return e
		}
		if decision == "APPROVED" {
			if !a.StartsAt.After(time.Now()) || !b.StartsAt.After(time.Now()) {
				return apperror.ErrFailedPrecondition
			}
			var count int64
			if e := tx.Model(&gormdb.EmployeeSchedule{}).Where("store_id = ? AND employee_id = ? AND id NOT IN (?, ?) AND status = 'PUBLISHED' AND kind = 'WORK' AND starts_at < ? AND ends_at > ?", store, b.EmployeeID, a.ID, b.ID, a.EndsAt, a.StartsAt).Count(&count).Error; e != nil {
				return e
			}
			if count > 0 {
				return apperror.ErrFailedPrecondition
			}
			if e := tx.Model(&gormdb.EmployeeSchedule{}).Where("store_id = ? AND employee_id = ? AND id NOT IN (?, ?) AND status = 'PUBLISHED' AND kind = 'WORK' AND starts_at < ? AND ends_at > ?", store, a.EmployeeID, a.ID, b.ID, b.EndsAt, b.StartsAt).Count(&count).Error; e != nil {
				return e
			}
			if count > 0 {
				return apperror.ErrFailedPrecondition
			}
			if e := tx.Model(&a).Update("employee_id", b.EmployeeID).Error; e != nil {
				return e
			}
			if e := tx.Model(&b).Update("employee_id", a.EmployeeID).Error; e != nil {
				return e
			}
		}
		now := time.Now().UTC()
		item.Status, item.ReviewedBy, item.ReviewedAt, item.ReviewNote = decision, &reviewer, &now, strings.TrimSpace(note)
		return tx.Save(&item).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.ErrNotFound
	}
	if err != nil {
		if errors.Is(err, apperror.ErrFailedPrecondition) {
			return nil, err
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to review shift swap", err)
	}
	return &item, nil
}
