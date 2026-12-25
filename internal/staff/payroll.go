package staff

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
)

func (s *Service) SetCompensation(ctx context.Context, storeID, actorID, employeeID, baseSalary, allowances, effectiveFrom string) (*gormdb.EmployeeCompensation, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	actor, err := parseID(actorID, "user_id")
	if err != nil {
		return nil, err
	}
	employee, err := s.employee(ctx, storeID, employeeID)
	if err != nil {
		return nil, err
	}
	base, err := parseMoney(baseSalary, "base_salary", true)
	if err != nil {
		return nil, err
	}
	allowance, err := parseMoney(allowances, "allowances", true)
	if err != nil {
		return nil, err
	}
	date, err := parseDate(effectiveFrom, "effective_from", true)
	if err != nil {
		return nil, err
	}
	item := &gormdb.EmployeeCompensation{StoreID: store, EmployeeID: employee.ID, BaseSalary: base, Allowances: allowance, EffectiveFrom: *date, CreatedBy: actor}
	if err = s.repos.DB().WithContext(ctx).Create(item).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to save compensation", err)
	}
	return item, nil
}

func (s *Service) ListCompensation(ctx context.Context, storeID, employeeID string, page, perPage int32) ([]gormdb.EmployeeCompensation, int64, int32, int32, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, 0, 1, 20, err
	}
	employee, err := parseID(employeeID, "employee_id")
	if err != nil {
		return nil, 0, 1, 20, err
	}
	if _, err = s.employee(ctx, storeID, employeeID); err != nil {
		return nil, 0, 1, 20, err
	}
	page, perPage = normalizePage(page, perPage)
	query := s.repos.DB().WithContext(ctx).Model(&gormdb.EmployeeCompensation{}).Where("store_id = ? AND employee_id = ?", store, employee)
	var total int64
	if err = query.Count(&total).Error; err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to count compensation records", err)
	}
	var items []gormdb.EmployeeCompensation
	err = query.Order("effective_from DESC").Offset(int((page - 1) * perPage)).Limit(int(perPage)).Find(&items).Error
	if err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to list compensation", err)
	}
	return items, total, page, perPage, nil
}

func (s *Service) CreatePayrollRun(ctx context.Context, storeID, actorID, periodStart, periodEnd string, adjustments []PayrollAdjustment) (*gormdb.EmployeePayrollRun, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	actor, err := parseID(actorID, "user_id")
	if err != nil {
		return nil, err
	}
	start, err := parseDate(periodStart, "period_start", true)
	if err != nil {
		return nil, err
	}
	end, err := parseDate(periodEnd, "period_end", true)
	if err != nil {
		return nil, err
	}
	if end.Before(*start) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "period_end must not precede period_start", nil)
	}
	var run gormdb.EmployeePayrollRun
	err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		run = gormdb.EmployeePayrollRun{StoreID: store, PeriodStart: *start, PeriodEnd: *end, Status: "DRAFT", CreatedBy: actor}
		if e := tx.Create(&run).Error; e != nil {
			return e
		}
		var employees []gormdb.Employee
		if e := tx.Where("store_id = ? AND status IN ('ACTIVE', 'RESIGNED') AND (started_at IS NULL OR started_at <= ?) AND (ended_at IS NULL OR ended_at >= ?)", store, end.Format("2006-01-02"), start.Format("2006-01-02")).Find(&employees).Error; e != nil {
			return e
		}
		grossByEmployee := make(map[string]decimal.Decimal, len(employees))
		eligible := make(map[string]bool, len(employees))
		for _, employee := range employees {
			employeeKey := employee.ID.String()
			eligible[employeeKey] = true
			var compensations []gormdb.EmployeeCompensation
			if e := tx.Where("store_id = ? AND employee_id = ? AND effective_from <= ?", store, employee.ID, end.Format("2006-01-02")).Order("effective_from ASC").Find(&compensations).Error; e != nil {
				return e
			}
			for _, segment := range compensationSegments(employee, compensations, *start, *end) {
				base := prorateMonthly(segment.Compensation.BaseSalary, segment.StartsAt, segment.EndsAt)
				allowances := prorateMonthly(segment.Compensation.Allowances, segment.StartsAt, segment.EndsAt)
				for _, line := range []struct {
					description string
					amount      decimal.Decimal
				}{{"Gaji pokok", base}, {"Tunjangan", allowances}} {
					if line.amount.IsZero() {
						continue
					}
					item := gormdb.EmployeePayrollItem{StoreID: store, RunID: run.ID, EmployeeID: employee.ID, ItemType: "EARNING", Description: line.description, Amount: line.amount}
					if e := tx.Create(&item).Error; e != nil {
						return e
					}
					run.GrossTotal = run.GrossTotal.Add(line.amount)
					grossByEmployee[employeeKey] = grossByEmployee[employeeKey].Add(line.amount)
				}
			}
		}
		if len(employees) == 0 {
			return apperror.ErrFailedPrecondition
		}
		deductionsByEmployee := make(map[string]decimal.Decimal)
		for _, adjustment := range adjustments {
			employeeID, parseErr := parseID(adjustment.EmployeeID, "employee_id")
			if parseErr != nil {
				return parseErr
			}
			employeeKey := employeeID.String()
			if !eligible[employeeKey] {
				return apperror.Wrap(apperror.ErrInvalidRequest, "Payroll employee must have been employed during the payroll period", nil)
			}
			itemType := strings.ToUpper(strings.TrimSpace(adjustment.ItemType))
			if itemType != "EARNING" && itemType != "OVERTIME" && itemType != "DEDUCTION" {
				return apperror.Wrap(apperror.ErrInvalidRequest, "Payroll item must be EARNING, OVERTIME, or DEDUCTION", nil)
			}
			amount, e := parseMoney(adjustment.Amount, "payroll amount", false)
			if e != nil {
				return e
			}
			description := strings.TrimSpace(adjustment.Description)
			if description == "" {
				return apperror.Wrap(apperror.ErrInvalidRequest, "Payroll item description is required", nil)
			}
			category := strings.ToUpper(strings.TrimSpace(adjustment.DeductionCategory))
			basis := strings.TrimSpace(adjustment.LegalBasis)
			authorization := strings.TrimSpace(adjustment.AuthorizationReference)
			if itemType == "DEDUCTION" {
				if !validDeductionCategory(category) || basis == "" {
					return apperror.Wrap(apperror.ErrInvalidRequest, "A supported deduction category and legal or contractual basis are required", nil)
				}
				if requiresWrittenAuthorization(category) && authorization == "" {
					return apperror.Wrap(apperror.ErrInvalidRequest, "A written authorization reference is required for this deduction", nil)
				}
				if deductionSubjectToCap(category) {
					deductionsByEmployee[employeeKey] = deductionsByEmployee[employeeKey].Add(amount)
				}
			} else {
				category, basis, authorization = "", "", ""
			}
			item := gormdb.EmployeePayrollItem{StoreID: store, RunID: run.ID, EmployeeID: employeeID, ItemType: itemType, Description: description, Amount: amount, DeductionCategory: category, LegalBasis: basis, AuthorizationReference: authorization}
			if e = tx.Create(&item).Error; e != nil {
				return e
			}
			if itemType == "DEDUCTION" {
				run.DeductionTotal = run.DeductionTotal.Add(amount)
			} else {
				run.GrossTotal = run.GrossTotal.Add(amount)
				grossByEmployee[employeeKey] = grossByEmployee[employeeKey].Add(amount)
			}
		}
		for employeeID, deduction := range deductionsByEmployee {
			if deduction.GreaterThan(grossByEmployee[employeeID].Div(decimal.NewFromInt(2))) {
				return apperror.Wrap(apperror.ErrInvalidRequest, "Payroll deductions for an employee cannot exceed 50% of their gross pay", nil)
			}
		}
		if run.GrossTotal.IsZero() {
			return apperror.ErrFailedPrecondition
		}
		run.NetTotal = run.GrossTotal.Sub(run.DeductionTotal)
		if run.NetTotal.IsNegative() {
			return apperror.Wrap(apperror.ErrInvalidRequest, "Payroll deductions exceed earnings", nil)
		}
		return tx.Model(&run).Updates(map[string]any{"gross_total": run.GrossTotal, "deduction_total": run.DeductionTotal, "net_total": run.NetTotal}).Error
	})
	if err != nil {
		if errors.Is(err, apperror.ErrFailedPrecondition) || errors.Is(err, apperror.ErrInvalidRequest) {
			return nil, err
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to create payroll run", err)
	}
	return &run, nil
}

func validDeductionCategory(category string) bool {
	switch category {
	case "FINE", "DAMAGE", "WAGE_ADVANCE", "RENT", "DEBT", "OVERPAYMENT", "THIRD_PARTY", "TAX", "SOCIAL_SECURITY":
		return true
	default:
		return false
	}
}

func requiresWrittenAuthorization(category string) bool {
	return category == "RENT" || category == "DEBT" || category == "THIRD_PARTY"
}

func deductionSubjectToCap(category string) bool {
	switch category {
	case "FINE", "DAMAGE", "WAGE_ADVANCE", "RENT", "DEBT", "OVERPAYMENT":
		return true
	default:
		return false
	}
}

func prorateMonthly(amount decimal.Decimal, start, end time.Time) decimal.Decimal {
	total := decimal.Zero
	for cursor := start; !cursor.After(end); {
		monthStart := time.Date(cursor.Year(), cursor.Month(), 1, 0, 0, 0, 0, cursor.Location())
		monthEnd := monthStart.AddDate(0, 1, -1)
		segmentEnd := earlierDate(end, monthEnd)
		days := int64(segmentEnd.Sub(cursor).Hours()/24) + 1
		total = total.Add(amount.Mul(decimal.NewFromInt(days)).Div(decimal.NewFromInt(int64(monthEnd.Day()))).Round(2))
		cursor = segmentEnd.AddDate(0, 0, 1)
	}
	return total.Round(2)
}

func laterDate(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func earlierDate(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

type compensationSegment struct {
	Compensation gormdb.EmployeeCompensation
	StartsAt     time.Time
	EndsAt       time.Time
}

func compensationSegments(employee gormdb.Employee, compensations []gormdb.EmployeeCompensation, periodStart, periodEnd time.Time) []compensationSegment {
	segments := make([]compensationSegment, 0, len(compensations))
	for i, compensation := range compensations {
		startsAt := laterDate(periodStart, compensation.EffectiveFrom)
		if employee.StartedAt != nil {
			startsAt = laterDate(startsAt, *employee.StartedAt)
		}
		endsAt := periodEnd
		if i+1 < len(compensations) {
			endsAt = earlierDate(endsAt, compensations[i+1].EffectiveFrom.AddDate(0, 0, -1))
		}
		if employee.EndedAt != nil {
			endsAt = earlierDate(endsAt, *employee.EndedAt)
		}
		if !endsAt.Before(startsAt) {
			segments = append(segments, compensationSegment{Compensation: compensation, StartsAt: startsAt, EndsAt: endsAt})
		}
	}
	return segments
}

func (s *Service) ListPayrollRuns(ctx context.Context, storeID string, page, perPage int32) ([]gormdb.EmployeePayrollRun, int64, int32, int32, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, 0, 1, 20, err
	}
	page, perPage = normalizePage(page, perPage)
	query := s.repos.DB().WithContext(ctx).Model(&gormdb.EmployeePayrollRun{}).Where("store_id = ?", store)
	var total int64
	if err = query.Count(&total).Error; err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to count payroll runs", err)
	}
	var items []gormdb.EmployeePayrollRun
	err = query.Order("period_start DESC").Offset(int((page - 1) * perPage)).Limit(int(perPage)).Find(&items).Error
	if err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to list payroll runs", err)
	}
	return items, total, page, perPage, nil
}

func (s *Service) TransitionPayrollRun(ctx context.Context, storeID, actorID, id, target string) (*gormdb.EmployeePayrollRun, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	actor, err := parseID(actorID, "user_id")
	if err != nil {
		return nil, err
	}
	runID, err := parseID(id, "payroll_run_id")
	if err != nil {
		return nil, err
	}
	var run gormdb.EmployeePayrollRun
	err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", store, runID).First(&run).Error; e != nil {
			return e
		}
		now := time.Now().UTC()
		switch target {
		case "APPROVED":
			if run.Status != "DRAFT" {
				return apperror.ErrFailedPrecondition
			}
			run.Status, run.ApprovedBy, run.ApprovedAt = target, &actor, &now
		case "PAID":
			if run.Status != "APPROVED" {
				return apperror.ErrFailedPrecondition
			}
			run.Status, run.PaidAt = target, &now
		default:
			return apperror.ErrInvalidRequest
		}
		return tx.Save(&run).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.ErrNotFound
	}
	if err != nil {
		if errors.Is(err, apperror.ErrFailedPrecondition) || errors.Is(err, apperror.ErrInvalidRequest) {
			return nil, err
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to update payroll run", err)
	}
	return &run, nil
}

func (s *Service) GetPayslip(ctx context.Context, storeID, runID, employeeID string) (*gormdb.EmployeePayrollRun, *gormdb.Employee, []gormdb.EmployeePayrollItem, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, nil, nil, err
	}
	runUUID, err := parseID(runID, "payroll_run_id")
	if err != nil {
		return nil, nil, nil, err
	}
	employeeUUID, err := parseID(employeeID, "employee_id")
	if err != nil {
		return nil, nil, nil, err
	}
	var run gormdb.EmployeePayrollRun
	err = s.repos.DB().WithContext(ctx).Where("store_id = ? AND id = ?", store, runUUID).First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, nil, apperror.ErrNotFound
	}
	if err != nil {
		return nil, nil, nil, apperror.Wrap(apperror.ErrInternal, "Failed to load payroll run", err)
	}
	var employee gormdb.Employee
	err = s.repos.DB().WithContext(ctx).Where("store_id = ? AND id = ?", store, employeeUUID).First(&employee).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, nil, apperror.ErrNotFound
	}
	if err != nil {
		return nil, nil, nil, apperror.Wrap(apperror.ErrInternal, "Failed to load employee", err)
	}
	var items []gormdb.EmployeePayrollItem
	err = s.repos.DB().WithContext(ctx).Where("store_id = ? AND run_id = ? AND employee_id = ?", store, runUUID, employeeUUID).Find(&items).Error
	if err != nil {
		return nil, nil, nil, apperror.Wrap(apperror.ErrInternal, "Failed to load payslip", err)
	}
	return &run, &employee, items, nil
}

func (s *Service) CreatePerformanceReview(ctx context.Context, storeID, reviewerID string, p PerformanceParams) (*gormdb.EmployeePerformanceReview, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	reviewer, err := parseID(reviewerID, "reviewer_id")
	if err != nil {
		return nil, err
	}
	employee, err := s.employee(ctx, storeID, p.EmployeeID)
	if err != nil {
		return nil, err
	}
	start, err := parseDate(p.PeriodStart, "period_start", true)
	if err != nil {
		return nil, err
	}
	end, err := parseDate(p.PeriodEnd, "period_end", true)
	if err != nil {
		return nil, err
	}
	if end.Before(*start) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "period_end must not precede period_start", nil)
	}
	performance, err := parseScore(p.PerformanceScore, "performance_score")
	if err != nil {
		return nil, err
	}
	location, err := s.storeLocation(ctx, store)
	if err != nil {
		return nil, err
	}
	periodStart, err := parseStoreDate(p.PeriodStart, "period_start", location)
	if err != nil {
		return nil, err
	}
	periodEnd, err := parseStoreDate(p.PeriodEnd, "period_end", location)
	if err != nil {
		return nil, err
	}
	periodEnd = periodEnd.AddDate(0, 0, 1)
	db := s.repos.DB().WithContext(ctx)
	var scheduled, attended, late int64
	if err = db.Model(&gormdb.EmployeeSchedule{}).Where("store_id = ? AND employee_id = ? AND kind = 'WORK' AND status = 'PUBLISHED' AND starts_at >= ? AND starts_at < ?", store, employee.ID, periodStart, periodEnd).Count(&scheduled).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to summarize scheduled shifts", err)
	}
	joined := db.Table("employee_schedules AS es").Joins("JOIN employee_attendance_sessions AS eas ON eas.schedule_id = es.id AND eas.store_id = es.store_id").Where("es.store_id = ? AND es.employee_id = ? AND es.kind = 'WORK' AND es.status = 'PUBLISHED' AND es.starts_at >= ? AND es.starts_at < ?", store, employee.ID, periodStart, periodEnd)
	if err = joined.Distinct("es.id").Count(&attended).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to summarize attendance", err)
	}
	if err = joined.Where("eas.check_in_at > es.starts_at").Distinct("es.id").Count(&late).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to summarize punctuality", err)
	}
	attendance, punctuality := decimal.Zero, decimal.Zero
	if scheduled > 0 {
		attendance = decimal.NewFromInt(attended).Div(decimal.NewFromInt(scheduled)).Mul(decimal.NewFromInt(5)).Round(2)
	}
	if attended > 0 {
		punctuality = decimal.NewFromInt(attended - late).Div(decimal.NewFromInt(attended)).Mul(decimal.NewFromInt(5)).Round(2)
	}
	item := &gormdb.EmployeePerformanceReview{StoreID: store, EmployeeID: employee.ID, ReviewerID: reviewer, PeriodStart: *start, PeriodEnd: *end, AttendanceScore: attendance, PunctualityScore: punctuality, PerformanceScore: performance, ScheduledShifts: int32(scheduled), AttendedShifts: int32(attended), LateShifts: int32(late), Comments: strings.TrimSpace(p.Comments)}
	if err = s.repos.DB().WithContext(ctx).Create(item).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to create performance review", err)
	}
	return item, nil
}

func parseScore(value, label string) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(strings.TrimSpace(value))
	if err != nil || d.IsNegative() || d.GreaterThan(decimal.NewFromInt(5)) {
		return decimal.Zero, apperror.Wrap(apperror.ErrInvalidRequest, label+" must be between 0 and 5", nil)
	}
	return d.Round(2), nil
}

func (s *Service) ListPerformanceReviews(ctx context.Context, storeID, employeeID string, page, perPage int32) ([]gormdb.EmployeePerformanceReview, int64, int32, int32, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, 0, 1, 20, err
	}
	page, perPage = normalizePage(page, perPage)
	query := s.repos.DB().WithContext(ctx).Model(&gormdb.EmployeePerformanceReview{}).Where("store_id = ?", store)
	if employeeID != "" {
		id, e := parseID(employeeID, "employee_id")
		if e != nil {
			return nil, 0, page, perPage, e
		}
		query = query.Where("employee_id = ?", id)
	}
	var total int64
	if err = query.Count(&total).Error; err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to count reviews", err)
	}
	var items []gormdb.EmployeePerformanceReview
	err = query.Order("period_start DESC").Offset(int((page - 1) * perPage)).Limit(int(perPage)).Find(&items).Error
	if err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to list reviews", err)
	}
	return items, total, page, perPage, nil
}

func (s *Service) AcknowledgePerformanceReview(ctx context.Context, storeID, userID, id string) (*gormdb.EmployeePerformanceReview, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	user, err := parseID(userID, "user_id")
	if err != nil {
		return nil, err
	}
	reviewID, err := parseID(id, "review_id")
	if err != nil {
		return nil, err
	}
	var review gormdb.EmployeePerformanceReview
	err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", store, reviewID).First(&review).Error; e != nil {
			return e
		}
		var employee gormdb.Employee
		if e := tx.Where("store_id = ? AND id = ? AND user_id = ?", store, review.EmployeeID, user).First(&employee).Error; e != nil {
			return apperror.ErrForbidden
		}
		if review.EmployeeAcknowledgedAt != nil {
			return apperror.ErrFailedPrecondition
		}
		now := time.Now().UTC()
		review.EmployeeAcknowledgedAt = &now
		return tx.Model(&review).Update("employee_acknowledged_at", now).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.ErrNotFound
	}
	if err != nil {
		if errors.Is(err, apperror.ErrForbidden) || errors.Is(err, apperror.ErrFailedPrecondition) {
			return nil, err
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to acknowledge review", err)
	}
	return &review, nil
}
