package staff

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"apiPos/internal/apperror"
	"apiPos/internal/auth"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/repository"
	"apiPos/pkg/validation"
)

type Service struct{ repos *repository.Repositories }

func NewService(repos *repository.Repositories) *Service { return &Service{repos: repos} }

func (s *Service) HasPermission(ctx context.Context, roleName, roleID, permission string) (bool, error) {
	if roleName == "superadmin" {
		return true, nil
	}
	permissions, err := s.repos.RolePermission.GetByRoleID(ctx, roleID)
	if err != nil {
		return false, apperror.Wrap(apperror.ErrInternal, "Failed to check employee permission", err)
	}
	for _, item := range permissions {
		if item.Name == permission {
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) EmployeeIDForUser(ctx context.Context, storeID, userID string) (string, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return "", err
	}
	user, err := parseID(userID, "user_id")
	if err != nil {
		return "", err
	}
	var employee gormdb.Employee
	if err = s.repos.DB().WithContext(ctx).Where("store_id = ? AND user_id = ?", store, user).First(&employee).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", apperror.ErrForbidden
		}
		return "", apperror.Wrap(apperror.ErrInternal, "Failed to identify employee", err)
	}
	return employee.ID.String(), nil
}

type EmployeeParams struct {
	UserID, EmployeeNo, FullName, PositionTitle, Phone, Email, StartedAt string
	LoginUsername, LoginPassword, LoginRole                              string
}

type ScheduleParams struct {
	EmployeeID, Kind, Title, StartsAt, EndsAt, Status string
	BreakMinutes                                      int32
}

type PayrollAdjustment struct{ EmployeeID, ItemType, Description, Amount, DeductionCategory, LegalBasis, AuthorizationReference string }

type PerformanceParams struct {
	EmployeeID, PeriodStart, PeriodEnd, PerformanceScore, Comments string
}

func parseID(value, label string) (uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(value))
	if err != nil {
		return uuid.Nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid "+label, nil)
	}
	return id, nil
}

func parseDate(value, label string, required bool) (*time.Time, error) {
	if strings.TrimSpace(value) == "" {
		if required {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, label+" is required", nil)
		}
		return nil, nil
	}
	t, err := time.Parse("2006-01-02", value)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid "+label, nil)
	}
	return &t, nil
}

func parseTimestamp(value, label string, required bool) (*time.Time, error) {
	if strings.TrimSpace(value) == "" {
		if required {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, label+" is required", nil)
		}
		return nil, nil
	}
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid "+label+"; use RFC3339", nil)
	}
	return &t, nil
}

func parseMoney(value, label string, allowZero bool) (decimal.Decimal, error) {
	d, err := decimal.NewFromString(strings.TrimSpace(value))
	if err != nil || d.IsNegative() || (!allowZero && d.IsZero()) {
		return decimal.Zero, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid "+label, nil)
	}
	return d.Round(2), nil
}

func tenantID(value string) (uuid.UUID, error) { return parseID(value, "store_id") }

func (s *Service) storeLocation(ctx context.Context, storeID uuid.UUID) (*time.Location, error) {
	var store gormdb.Store
	if err := s.repos.DB().WithContext(ctx).Select("time_zone").Where("id = ?", storeID).First(&store).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, apperror.ErrNotFound
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load store timezone", err)
	}
	location, err := time.LoadLocation(store.TimeZone)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Store timezone is invalid", err)
	}
	return location, nil
}

func parseStoreDate(value, label string, location *time.Location) (time.Time, error) {
	parsed, err := time.ParseInLocation("2006-01-02", value, location)
	if err != nil {
		return time.Time{}, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid "+label, nil)
	}
	return parsed, nil
}

func (s *Service) employee(ctx context.Context, storeID, id string) (*gormdb.Employee, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	employeeID, err := parseID(id, "employee_id")
	if err != nil {
		return nil, err
	}
	var employee gormdb.Employee
	err = s.repos.DB().WithContext(ctx).Where("store_id = ? AND id = ?", store, employeeID).First(&employee).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.ErrNotFound
	}
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load employee", err)
	}
	return &employee, nil
}

func (s *Service) CreateEmployee(ctx context.Context, storeID string, params EmployeeParams) (*gormdb.Employee, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	params.EmployeeNo, params.FullName, params.PositionTitle = strings.TrimSpace(params.EmployeeNo), strings.TrimSpace(params.FullName), strings.TrimSpace(params.PositionTitle)
	params.Email = strings.TrimSpace(params.Email)
	if params.EmployeeNo == "" || params.FullName == "" || params.PositionTitle == "" ||
		len(params.EmployeeNo) > 50 || len(params.FullName) > 150 || len(params.PositionTitle) > 100 || len(params.Phone) > 30 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Employee number, name, and position are required", nil)
	}
	if params.Email != "" && (len(params.Email) > 150 || !validation.Email(params.Email)) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Employee email must be a valid email address", nil)
	}
	started, err := parseDate(params.StartedAt, "started_at", false)
	if err != nil {
		return nil, err
	}
	employee := &gormdb.Employee{StoreID: store, EmployeeNo: params.EmployeeNo, FullName: params.FullName, PositionTitle: params.PositionTitle, Phone: strings.TrimSpace(params.Phone), Email: strings.TrimSpace(params.Email), Status: "ACTIVE", StartedAt: started}
	loginRequested := strings.TrimSpace(params.LoginUsername) != "" || params.LoginPassword != "" || strings.TrimSpace(params.LoginRole) != ""
	if loginRequested {
		if err = s.requireUserCreatePermission(ctx); err != nil {
			return nil, err
		}
	}
	if params.UserID != "" {
		if loginRequested {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Choose an existing login account or create a new one", nil)
		}
		userID, parseErr := parseID(params.UserID, "user_id")
		if parseErr != nil {
			return nil, parseErr
		}
		if err = s.validateEmployeeUser(ctx, store, userID); err != nil {
			return nil, err
		}
		employee.UserID = &userID
	}
	if loginRequested {
		err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if e := createEmployeeLogin(ctx, tx, store, employee, params); e != nil {
				return e
			}
			return tx.Create(employee).Error
		})
	} else {
		err = s.repos.DB().WithContext(ctx).Create(employee).Error
	}
	if err != nil {
		return nil, wrapEmployeeError("Failed to create employee", err)
	}
	return employee, nil
}

func (s *Service) GetEmployee(ctx context.Context, storeID, id string) (*gormdb.Employee, error) {
	return s.employee(ctx, storeID, id)
}

func (s *Service) ListEmployees(ctx context.Context, storeID, statusFilter, search string, page, perPage int32) ([]gormdb.Employee, int64, int32, int32, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, 0, 1, 20, err
	}
	page, perPage = normalizePage(page, perPage)
	query := s.repos.DB().WithContext(ctx).Model(&gormdb.Employee{}).Where("store_id = ?", store)
	if statusFilter != "" {
		query = query.Where("status = ?", strings.ToUpper(statusFilter))
	}
	if search != "" {
		like := "%" + strings.TrimSpace(search) + "%"
		query = query.Where("full_name ILIKE ? OR employee_no ILIKE ? OR position_title ILIKE ?", like, like, like)
	}
	var total int64
	if err = query.Count(&total).Error; err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to count employees", err)
	}
	var employees []gormdb.Employee
	err = query.Order("full_name ASC").Offset(int((page - 1) * perPage)).Limit(int(perPage)).Find(&employees).Error
	if err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to list employees", err)
	}
	return employees, total, page, perPage, nil
}

func (s *Service) UpdateEmployee(ctx context.Context, storeID, id string, params EmployeeParams) (*gormdb.Employee, error) {
	params.EmployeeNo, params.FullName, params.PositionTitle = strings.TrimSpace(params.EmployeeNo), strings.TrimSpace(params.FullName), strings.TrimSpace(params.PositionTitle)
	params.Phone = strings.TrimSpace(params.Phone)
	params.Email = strings.TrimSpace(params.Email)
	if params.EmployeeNo == "" || params.FullName == "" || params.PositionTitle == "" ||
		len(params.EmployeeNo) > 50 || len(params.FullName) > 150 || len(params.PositionTitle) > 100 || len(params.Phone) > 30 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Employee number, name, and position are required", nil)
	}
	if params.Email != "" && (len(params.Email) > 150 || !validation.Email(params.Email)) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Employee email must be a valid email address", nil)
	}
	employee, err := s.employee(ctx, storeID, id)
	if err != nil {
		return nil, err
	}
	started, err := parseDate(params.StartedAt, "started_at", false)
	if err != nil {
		return nil, err
	}
	employee.EmployeeNo, employee.FullName, employee.PositionTitle = params.EmployeeNo, params.FullName, params.PositionTitle
	employee.Phone, employee.Email = params.Phone, params.Email
	if params.StartedAt != "" {
		employee.StartedAt = started
	}
	loginRequested := strings.TrimSpace(params.LoginUsername) != "" || params.LoginPassword != "" || strings.TrimSpace(params.LoginRole) != ""
	if loginRequested {
		if err = s.requireUserCreatePermission(ctx); err != nil {
			return nil, err
		}
	}
	if loginRequested && employee.UserID != nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Employee already has a login account", nil)
	}
	if loginRequested && params.UserID != "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Choose an existing login account or create a new one", nil)
	}
	if params.UserID != "" {
		userID, parseErr := parseID(params.UserID, "user_id")
		if parseErr != nil {
			return nil, parseErr
		}
		if err = s.validateEmployeeUser(ctx, employee.StoreID, userID); err != nil {
			return nil, err
		}
		employee.UserID = &userID
	}
	if loginRequested {
		err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if e := createEmployeeLogin(ctx, tx, employee.StoreID, employee, params); e != nil {
				return e
			}
			return tx.Save(employee).Error
		})
	} else {
		err = s.repos.DB().WithContext(ctx).Save(employee).Error
	}
	if err != nil {
		return nil, wrapEmployeeError("Failed to update employee", err)
	}
	return employee, nil
}

func wrapEmployeeError(message string, err error) error {
	var appErr *apperror.AppError
	if errors.As(err, &appErr) {
		return err
	}
	return apperror.Wrap(apperror.ErrInternal, message, err)
}

func (s *Service) requireUserCreatePermission(ctx context.Context) error {
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil {
		return apperror.ErrUnauthorized
	}
	allowed, err := s.HasPermission(ctx, claims.RoleName, claims.RoleID, "users.create")
	if err != nil {
		return err
	}
	if !allowed {
		return apperror.ErrForbidden
	}
	return nil
}

func createEmployeeLogin(ctx context.Context, tx *gorm.DB, store uuid.UUID, employee *gormdb.Employee, params EmployeeParams) error {
	username, password := strings.TrimSpace(params.LoginUsername), params.LoginPassword
	if username == "" || len(username) > 50 || len(password) < 8 || len(password) > 72 || params.Email == "" || len(params.Email) > 100 || !validation.Email(params.Email) || len(employee.FullName) > 100 {
		return apperror.Wrap(apperror.ErrInvalidRequest, "A valid email, username, full name, and password are required to create a login account", nil)
	}
	hasLetter, hasDigit := false, false
	for _, character := range password {
		hasLetter = hasLetter || unicode.IsLetter(character)
		hasDigit = hasDigit || unicode.IsDigit(character)
	}
	if !hasLetter || !hasDigit {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Password must include a letter and a number", nil)
	}
	roleName := strings.ToLower(strings.TrimSpace(params.LoginRole))
	if roleName == "" {
		roleName = "employee"
	}
	if roleName != "employee" && roleName != "cashier" {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Login role must be employee or cashier", nil)
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return apperror.Wrap(apperror.ErrInternal, "Failed to hash employee login password", err)
	}
	var role gormdb.Role
	if err = tx.WithContext(ctx).Where("name = ? AND store_id IS NULL", roleName).First(&role).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Employee login role is unavailable", nil)
	} else if err != nil {
		return apperror.Wrap(apperror.ErrInternal, "Failed to load employee login role", err)
	}
	user := &gormdb.User{Username: username, Email: strings.TrimSpace(params.Email), PasswordHash: string(passwordHash), FullName: employee.FullName, RoleID: role.ID, StoreID: store, IsActive: true}
	if err = tx.WithContext(ctx).Create(user).Error; err != nil {
		return err
	}
	employee.UserID = &user.ID
	return nil
}

func (s *Service) SetEmployeeStatus(ctx context.Context, storeID, id, status, endedAt string) (*gormdb.Employee, error) {
	employee, err := s.employee(ctx, storeID, id)
	if err != nil {
		return nil, err
	}
	status = strings.ToUpper(strings.TrimSpace(status))
	if status != "ACTIVE" && status != "INACTIVE" && status != "RESIGNED" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid employee status", nil)
	}
	var ended *time.Time
	if status == "RESIGNED" {
		ended, err = parseDate(endedAt, "ended_at", true)
		if err != nil {
			return nil, err
		}
		if employee.StartedAt != nil && ended.Before(*employee.StartedAt) {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "ended_at must not precede started_at", nil)
		}
	}
	err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if e := lockScheduleStore(tx, employee.StoreID); e != nil {
			return e
		}
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", employee.StoreID, employee.ID).First(employee).Error; e != nil {
			return e
		}
		employee.Status, employee.EndedAt = status, ended
		if e := tx.Save(employee).Error; e != nil {
			return e
		}
		if status != "ACTIVE" {
			if e := tx.Model(&gormdb.EmployeeSchedule{}).Where("store_id = ? AND employee_id = ? AND status = 'PUBLISHED' AND starts_at > NOW()", employee.StoreID, employee.ID).Update("status", "CANCELLED").Error; e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to update employee status", err)
	}
	return employee, nil
}

func (s *Service) CreateDocument(ctx context.Context, storeID, employeeID, createdBy, documentType, fileName, objectKey, contentType string, size int64, expiresAt *time.Time) (*gormdb.EmployeeDocument, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	employee, err := s.employee(ctx, storeID, employeeID)
	if err != nil {
		return nil, err
	}
	creator, err := parseID(createdBy, "user_id")
	if err != nil {
		return nil, err
	}
	if size <= 0 || strings.TrimSpace(documentType) == "" || strings.TrimSpace(fileName) == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Document metadata is required", nil)
	}
	doc := &gormdb.EmployeeDocument{StoreID: store, EmployeeID: employee.ID, DocumentType: strings.TrimSpace(documentType), FileName: fileName, ObjectKey: objectKey, ContentType: contentType, SizeBytes: size, ExpiresAt: expiresAt, CreatedBy: creator}
	if err = s.repos.DB().WithContext(ctx).Create(doc).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to save employee document", err)
	}
	return doc, nil
}

func (s *Service) ListEmployeeDocuments(ctx context.Context, storeID, employeeID string, page, perPage int32) ([]gormdb.EmployeeDocument, int64, int32, int32, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, 0, 1, 20, err
	}
	if _, err = s.employee(ctx, storeID, employeeID); err != nil {
		return nil, 0, 1, 20, err
	}
	page, perPage = normalizePage(page, perPage)
	query := s.repos.DB().WithContext(ctx).Model(&gormdb.EmployeeDocument{}).Where("store_id = ? AND employee_id = ?", store, employeeID)
	var total int64
	if err = query.Count(&total).Error; err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to count employee documents", err)
	}
	var docs []gormdb.EmployeeDocument
	err = query.Order("created_at DESC").Offset(int((page - 1) * perPage)).Limit(int(perPage)).Find(&docs).Error
	if err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to list employee documents", err)
	}
	return docs, total, page, perPage, nil
}

func (s *Service) GetEmployeeDocument(ctx context.Context, storeID, employeeID, id string) (*gormdb.EmployeeDocument, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	docID, err := parseID(id, "document_id")
	if err != nil {
		return nil, err
	}
	if _, err = s.employee(ctx, storeID, employeeID); err != nil {
		return nil, err
	}
	var doc gormdb.EmployeeDocument
	err = s.repos.DB().WithContext(ctx).Where("store_id = ? AND employee_id = ? AND id = ?", store, employeeID, docID).First(&doc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.ErrNotFound
	}
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load employee document", err)
	}
	return &doc, nil
}

func (s *Service) DeleteEmployeeDocument(ctx context.Context, storeID, employeeID, id string) (*gormdb.EmployeeDocument, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	docID, err := parseID(id, "document_id")
	if err != nil {
		return nil, err
	}
	var doc gormdb.EmployeeDocument
	err = s.repos.DB().WithContext(ctx).Where("store_id = ? AND employee_id = ? AND id = ?", store, employeeID, docID).First(&doc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.ErrNotFound
	}
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load employee document", err)
	}
	if err = s.repos.DB().WithContext(ctx).Delete(&doc).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to delete employee document", err)
	}
	return &doc, nil
}

func normalizePage(page, perPage int32) (int32, int32) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}
	return page, perPage
}

var pinPattern = regexp.MustCompile(`^[0-9]{4,8}$`)

func (s *Service) SetAttendancePIN(ctx context.Context, storeID, employeeID, pin string) error {
	employee, err := s.employee(ctx, storeID, employeeID)
	if err != nil {
		return err
	}
	if !pinPattern.MatchString(pin) {
		return apperror.Wrap(apperror.ErrInvalidRequest, "PIN must contain 4 to 8 digits", nil)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(pin), bcrypt.DefaultCost)
	if err != nil {
		return apperror.Wrap(apperror.ErrInternal, "Failed to protect attendance PIN", err)
	}
	credential := gormdb.EmployeeAttendanceCredential{StoreID: employee.StoreID, EmployeeID: employee.ID, PINHash: string(hash)}
	if err = s.repos.DB().WithContext(ctx).Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "employee_id"}}, DoUpdates: clause.AssignmentColumns([]string{"pin_hash", "failed_attempts", "locked_until", "updated_at"})}).Create(&credential).Error; err != nil {
		return apperror.Wrap(apperror.ErrInternal, "Failed to save attendance PIN", err)
	}
	return nil
}

func (s *Service) attendanceEmployee(ctx context.Context, storeID, employeeNo, pin string) (*gormdb.Employee, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, apperror.ErrInvalidCredentials
	}
	var employee gormdb.Employee
	invalidCredential := false
	err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if e := tx.Where("store_id = ? AND employee_no = ? AND status = 'ACTIVE'", store, strings.TrimSpace(employeeNo)).First(&employee).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				invalidCredential = true
				return nil
			}
			return e
		}
		var credential gormdb.EmployeeAttendanceCredential
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND employee_id = ?", store, employee.ID).First(&credential).Error; e != nil {
			if errors.Is(e, gorm.ErrRecordNotFound) {
				invalidCredential = true
				return nil
			}
			return e
		}
		now := time.Now().UTC()
		if credential.LockedUntil != nil && credential.LockedUntil.After(now) {
			invalidCredential = true
			return nil
		}
		if bcrypt.CompareHashAndPassword([]byte(credential.PINHash), []byte(pin)) != nil {
			attempts, lockedUntil := nextPINFailure(credential.FailedAttempts, now)
			updates := map[string]any{"failed_attempts": attempts}
			if lockedUntil != nil {
				updates["locked_until"] = lockedUntil
			}
			if e := tx.Model(&credential).Updates(updates).Error; e != nil {
				return e
			}
			invalidCredential = true
			return nil
		}
		if credential.FailedAttempts != 0 || credential.LockedUntil != nil {
			if e := tx.Model(&credential).Updates(map[string]any{"failed_attempts": 0, "locked_until": nil}).Error; e != nil {
				return e
			}
		}
		return nil
	})
	if invalidCredential {
		return nil, apperror.ErrInvalidCredentials
	}
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to validate attendance PIN", err)
	}
	return &employee, nil
}

func nextPINFailure(failedAttempts int32, now time.Time) (int32, *time.Time) {
	attempts := failedAttempts + 1
	if attempts < 5 {
		return attempts, nil
	}
	lockedUntil := now.Add(15 * time.Minute)
	return 0, &lockedUntil
}

func (s *Service) CheckInWithPIN(ctx context.Context, storeID, employeeNo, pin string) (*gormdb.EmployeeAttendanceSession, error) {
	store, parseErr := tenantID(storeID)
	if parseErr != nil {
		return nil, apperror.ErrInvalidCredentials
	}
	var tenant gormdb.Store
	if err := s.repos.DB().WithContext(ctx).Select("id", "is_active").Where("id = ? AND is_active = TRUE", store).First(&tenant).Error; err != nil {
		return nil, apperror.ErrInvalidCredentials
	}
	employee, err := s.attendanceEmployee(ctx, storeID, employeeNo, pin)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	session := &gormdb.EmployeeAttendanceSession{StoreID: employee.StoreID, EmployeeID: employee.ID, CheckInAt: now, CheckInMethod: "PIN"}
	var schedule gormdb.EmployeeSchedule
	if s.repos.DB().WithContext(ctx).Where("store_id = ? AND employee_id = ? AND kind = 'WORK' AND status = 'PUBLISHED' AND starts_at <= ? AND ends_at >= ?", employee.StoreID, employee.ID, now, now).First(&schedule).Error == nil {
		session.ScheduleID = &schedule.ID
	}
	if err = s.repos.DB().WithContext(ctx).Create(session).Error; err != nil {
		var pgErr interface{ SQLState() string }
		if errors.As(err, &pgErr) && pgErr.SQLState() == "23505" {
			return nil, apperror.ErrFailedPrecondition
		}
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to record check-in", err)
	}
	return session, nil
}

func (s *Service) CheckOutWithPIN(ctx context.Context, storeID, employeeNo, pin string) (*gormdb.EmployeeAttendanceSession, error) {
	employee, err := s.attendanceEmployee(ctx, storeID, employeeNo, pin)
	if err != nil {
		return nil, err
	}
	var session gormdb.EmployeeAttendanceSession
	err = s.repos.DB().WithContext(ctx).Where("store_id = ? AND employee_id = ? AND check_out_at IS NULL", employee.StoreID, employee.ID).Order("check_in_at DESC").First(&session).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.ErrFailedPrecondition
	}
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to load open attendance", err)
	}
	now := time.Now().UTC()
	result := s.repos.DB().WithContext(ctx).Model(&session).Where("check_out_at IS NULL").Updates(map[string]any{"check_out_at": now, "check_out_method": "PIN"})
	if result.Error != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to record check-out", result.Error)
	}
	if result.RowsAffected == 0 {
		return nil, apperror.ErrFailedPrecondition
	}
	session.CheckOutAt, session.CheckOutMethod = &now, "PIN"
	return &session, nil
}

func (s *Service) ListAttendance(ctx context.Context, storeID, employeeID, startDate, endDate string, page, perPage int32) ([]gormdb.EmployeeAttendanceSession, int64, int32, int32, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, 0, 1, 20, err
	}
	page, perPage = normalizePage(page, perPage)
	query := s.repos.DB().WithContext(ctx).Model(&gormdb.EmployeeAttendanceSession{}).Where("store_id = ?", store)
	if employeeID != "" {
		id, e := parseID(employeeID, "employee_id")
		if e != nil {
			return nil, 0, page, perPage, e
		}
		query = query.Where("employee_id = ?", id)
	}
	if startDate != "" || endDate != "" {
		location, e := s.storeLocation(ctx, store)
		if e != nil {
			return nil, 0, page, perPage, e
		}
		if startDate != "" {
			d, e := parseStoreDate(startDate, "start_date", location)
			if e != nil {
				return nil, 0, page, perPage, e
			}
			query = query.Where("check_in_at >= ?", d)
		}
		if endDate != "" {
			d, e := parseStoreDate(endDate, "end_date", location)
			if e != nil {
				return nil, 0, page, perPage, e
			}
			query = query.Where("check_in_at < ?", d.AddDate(0, 0, 1))
		}
	}
	var total int64
	if err = query.Count(&total).Error; err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to count attendance", err)
	}
	var sessions []gormdb.EmployeeAttendanceSession
	err = query.Order("check_in_at DESC").Offset(int((page - 1) * perPage)).Limit(int(perPage)).Find(&sessions).Error
	if err != nil {
		return nil, 0, page, perPage, apperror.Wrap(apperror.ErrInternal, "Failed to list attendance", err)
	}
	return sessions, total, page, perPage, nil
}

func (s *Service) CorrectAttendance(ctx context.Context, storeID, reviewerID, id, checkInAt, checkOutAt, reason string) (*gormdb.EmployeeAttendanceSession, error) {
	store, err := tenantID(storeID)
	if err != nil {
		return nil, err
	}
	sessionID, err := parseID(id, "attendance_id")
	if err != nil {
		return nil, err
	}
	reviewer, err := parseID(reviewerID, "reviewer_id")
	if err != nil {
		return nil, err
	}
	newIn, err := parseTimestamp(checkInAt, "check_in_at", true)
	if err != nil {
		return nil, err
	}
	newOut, err := parseTimestamp(checkOutAt, "check_out_at", false)
	if err != nil {
		return nil, err
	}
	if err = validateCorrectionTimes(*newIn, newOut, reason); err != nil {
		return nil, err
	}
	var session gormdb.EmployeeAttendanceSession
	err = s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", store, sessionID).First(&session).Error; err != nil {
			return err
		}
		correction := gormdb.EmployeeAttendanceCorrection{StoreID: store, SessionID: session.ID, OldCheckInAt: session.CheckInAt, OldCheckOutAt: session.CheckOutAt, NewCheckInAt: *newIn, NewCheckOutAt: newOut, Reason: strings.TrimSpace(reason), ApprovedBy: reviewer}
		if err := tx.Create(&correction).Error; err != nil {
			return err
		}
		checkOutMethod := any(nil)
		if newOut != nil {
			checkOutMethod = "MANUAL"
		}
		return tx.Model(&session).Updates(map[string]any{"check_in_at": *newIn, "check_out_at": newOut, "check_in_method": "MANUAL", "check_out_method": checkOutMethod, "correction_note": strings.TrimSpace(reason), "corrected_by": reviewer}).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, apperror.ErrNotFound
	}
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "Failed to correct attendance", err)
	}
	session.CheckInAt, session.CheckOutAt, session.CorrectionNote, session.CorrectedBy = *newIn, newOut, strings.TrimSpace(reason), &reviewer
	return &session, nil
}

func validateCorrectionTimes(checkIn time.Time, checkOut *time.Time, reason string) error {
	if checkOut != nil && checkOut.Before(checkIn) {
		return apperror.Wrap(apperror.ErrInvalidRequest, "check_out_at must follow check_in_at", nil)
	}
	if strings.TrimSpace(reason) == "" {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Correction reason is required", nil)
	}
	return nil
}

func ensureEmployee(db *gorm.DB, ctx context.Context, store, employee uuid.UUID) error {
	var found gormdb.Employee
	if err := db.WithContext(ctx).Where("store_id = ? AND id = ?", store, employee).First(&found).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return apperror.ErrNotFound
		}
		return apperror.Wrap(apperror.ErrInternal, "Failed to validate employee", err)
	}
	if found.Status != "ACTIVE" {
		return apperror.ErrFailedPrecondition
	}
	return nil
}

func (s *Service) validateEmployeeUser(ctx context.Context, store, userID uuid.UUID) error {
	var user gormdb.User
	err := s.repos.DB().WithContext(ctx).Preload("Role").Where("id = ? AND store_id = ? AND is_active = TRUE", userID, store).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Login account must be active, belong to this store, and have employee or cashier role", nil)
	}
	if err != nil {
		return apperror.Wrap(apperror.ErrInternal, "Failed to validate employee login account", err)
	}
	if user.Role.Name != "employee" && user.Role.Name != "cashier" {
		return apperror.Wrap(apperror.ErrInvalidRequest, "Login account must use employee or cashier role", nil)
	}
	return nil
}
