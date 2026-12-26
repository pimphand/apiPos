package handler

import (
	"context"
	"time"

	attendancev1 "apiPos/gen/attendance/v1"
	employeev1 "apiPos/gen/employee/v1"
	evaluationv1 "apiPos/gen/evaluation/v1"
	payrollv1 "apiPos/gen/payroll/v1"
	schedulev1 "apiPos/gen/schedule/v1"
	"apiPos/internal/apperror"
	"apiPos/internal/auth"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/objectstore"
	"apiPos/internal/staff"
)

type StaffHandler struct {
	employeev1.UnimplementedEmployeeServiceServer
	schedulev1.UnimplementedScheduleServiceServer
	attendancev1.UnimplementedAttendanceServiceServer
	payrollv1.UnimplementedPayrollServiceServer
	evaluationv1.UnimplementedEvaluationServiceServer
	service   *staff.Service
	logs      *ActivityLogger
	documents *objectstore.R2
}

func NewStaffHandler(service *staff.Service, logs *ActivityLogger, documents *objectstore.R2) *StaffHandler {
	return &StaffHandler{service: service, logs: logs, documents: documents}
}
func staffError(err error) error { return apperror.MapError(err).GRPCStatus().Err() }
func formatDate(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.Format("2006-01-02")
}
func formatTimestamp(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func employeeProto(item *gormdb.Employee) *employeev1.Employee {
	userID := ""
	if item.UserID != nil {
		userID = item.UserID.String()
	}
	return &employeev1.Employee{Id: item.ID.String(), StoreId: item.StoreID.String(), UserId: userID, EmployeeNo: item.EmployeeNo, FullName: item.FullName, PositionTitle: item.PositionTitle, Status: item.Status, Phone: item.Phone, Email: item.Email, StartedAt: formatDate(item.StartedAt), EndedAt: formatDate(item.EndedAt), CreatedAt: item.CreatedAt.UTC().Format(time.RFC3339)}
}

func (h *StaffHandler) CreateEmployee(ctx context.Context, req *employeev1.CreateEmployeeRequest) (*employeev1.EmployeeResponse, error) {
	store, err := scopeStore(ctx, req.StoreId)
	if err != nil {
		return nil, staffError(err)
	}
	item, err := h.service.CreateEmployee(ctx, store, staff.EmployeeParams{UserID: req.UserId, EmployeeNo: req.EmployeeNo, FullName: req.FullName, PositionTitle: req.PositionTitle, Phone: req.Phone, Email: req.Email, StartedAt: req.StartedAt, LoginUsername: req.LoginUsername, LoginPassword: req.LoginPassword, LoginRole: req.LoginRole})
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "CREATE", "employees", item.ID.String(), `{"employee_no":"`+item.EmployeeNo+`"}`)
	if req.LoginUsername != "" && item.UserID != nil {
		h.logs.Log(ctx, "CREATE", "users", item.UserID.String(), `{"source":"employee_management"}`)
	}
	return &employeev1.EmployeeResponse{Employee: employeeProto(item)}, nil
}

func (h *StaffHandler) GetEmployee(ctx context.Context, req *employeev1.GetEmployeeRequest) (*employeev1.EmployeeResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	item, err := h.service.GetEmployee(ctx, store, req.Id)
	if err != nil {
		return nil, staffError(err)
	}
	return &employeev1.EmployeeResponse{Employee: employeeProto(item)}, nil
}

func (h *StaffHandler) ListEmployees(ctx context.Context, req *employeev1.ListEmployeesRequest) (*employeev1.ListEmployeesResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	items, total, page, perPage, err := h.service.ListEmployees(ctx, store, req.Status, req.Search, req.Page, req.PerPage)
	if err != nil {
		return nil, staffError(err)
	}
	result := make([]*employeev1.Employee, 0, len(items))
	for i := range items {
		result = append(result, employeeProto(&items[i]))
	}
	return &employeev1.ListEmployeesResponse{Employees: result, TotalCount: total, Page: page, PerPage: perPage}, nil
}

func (h *StaffHandler) UpdateEmployee(ctx context.Context, req *employeev1.UpdateEmployeeRequest) (*employeev1.EmployeeResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	item, err := h.service.UpdateEmployee(ctx, store, req.Id, staff.EmployeeParams{UserID: req.UserId, EmployeeNo: req.EmployeeNo, FullName: req.FullName, PositionTitle: req.PositionTitle, Phone: req.Phone, Email: req.Email, StartedAt: req.StartedAt, LoginUsername: req.LoginUsername, LoginPassword: req.LoginPassword, LoginRole: req.LoginRole})
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "UPDATE", "employees", item.ID.String(), `{}`)
	if req.LoginUsername != "" && item.UserID != nil {
		h.logs.Log(ctx, "CREATE", "users", item.UserID.String(), `{"source":"employee_management"}`)
	}
	return &employeev1.EmployeeResponse{Employee: employeeProto(item)}, nil
}

func (h *StaffHandler) DeactivateEmployee(ctx context.Context, req *employeev1.DeactivateEmployeeRequest) (*employeev1.EmployeeResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	item, err := h.service.SetEmployeeStatus(ctx, store, req.Id, req.Status, req.EndedAt)
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "UPDATE", "employees", item.ID.String(), `{"status":"`+item.Status+`"}`)
	return &employeev1.EmployeeResponse{Employee: employeeProto(item)}, nil
}

func (h *StaffHandler) ListEmployeeDocuments(ctx context.Context, req *employeev1.ListEmployeeDocumentsRequest) (*employeev1.ListEmployeeDocumentsResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	items, total, page, perPage, err := h.service.ListEmployeeDocuments(ctx, store, req.EmployeeId, req.Page, req.PerPage)
	if err != nil {
		return nil, staffError(err)
	}
	result := make([]*employeev1.EmployeeDocument, 0, len(items))
	for _, item := range items {
		downloadURL := ""
		if h.documents != nil {
			downloadURL = "/api/v1/employees/" + req.EmployeeId + "/documents/" + item.ID.String() + "/download"
		}
		result = append(result, &employeev1.EmployeeDocument{Id: item.ID.String(), EmployeeId: item.EmployeeID.String(), DocumentType: item.DocumentType, FileName: item.FileName, ContentType: item.ContentType, SizeBytes: item.SizeBytes, ExpiresAt: formatDate(item.ExpiresAt), DownloadUrl: downloadURL, CreatedAt: item.CreatedAt.UTC().Format(time.RFC3339)})
	}
	return &employeev1.ListEmployeeDocumentsResponse{Documents: result, TotalCount: total, Page: page, PerPage: perPage}, nil
}

func (h *StaffHandler) DeleteEmployeeDocument(ctx context.Context, req *employeev1.DeleteEmployeeDocumentRequest) (*employeev1.DeleteEmployeeDocumentResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	doc, err := h.service.DeleteEmployeeDocument(ctx, store, req.EmployeeId, req.Id)
	if err != nil {
		return nil, staffError(err)
	}
	if h.documents != nil {
		if err = h.documents.Delete(ctx, doc.ObjectKey); err != nil {
			return nil, staffError(apperror.Wrap(apperror.ErrInternal, "Failed to remove employee document", err))
		}
	}
	h.logs.Log(ctx, "DELETE", "employee_documents", doc.ID.String(), `{}`)
	return &employeev1.DeleteEmployeeDocumentResponse{Success: true}, nil
}

func scheduleProto(item *gormdb.EmployeeSchedule, currentEmployeeID string) *schedulev1.EmployeeSchedule {
	return &schedulev1.EmployeeSchedule{Id: item.ID.String(), EmployeeId: item.EmployeeID.String(), Kind: item.Kind, Title: item.Title, StartsAt: item.StartsAt.UTC().Format(time.RFC3339), EndsAt: item.EndsAt.UTC().Format(time.RFC3339), BreakMinutes: item.BreakMinutes, Status: item.Status, EmployeeName: item.Employee.FullName, IsCurrentEmployee: currentEmployeeID != "" && item.EmployeeID.String() == currentEmployeeID}
}

func (h *StaffHandler) selfEmployeeID(ctx context.Context, storeID string) (string, bool, error) {
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims == nil || (claims.RoleName != "employee" && claims.RoleName != "cashier") {
		return "", false, nil
	}
	id, err := h.service.EmployeeIDForUser(ctx, storeID, claims.UserID)
	return id, true, err
}
func timeOffProto(item *gormdb.EmployeeTimeOffRequest) *schedulev1.TimeOffRequest {
	reviewer := ""
	if item.ReviewedBy != nil {
		reviewer = item.ReviewedBy.String()
	}
	return &schedulev1.TimeOffRequest{Id: item.ID.String(), EmployeeId: item.EmployeeID.String(), StartsAt: item.StartsAt.UTC().Format(time.RFC3339), EndsAt: item.EndsAt.UTC().Format(time.RFC3339), Reason: item.Reason, Status: item.Status, ReviewNote: item.ReviewNote, ReviewedBy: reviewer}
}
func swapProto(item *gormdb.EmployeeShiftSwap) *schedulev1.ShiftSwapRequest {
	reviewer := ""
	if item.ReviewedBy != nil {
		reviewer = item.ReviewedBy.String()
	}
	return &schedulev1.ShiftSwapRequest{Id: item.ID.String(), ScheduleId: item.ScheduleID.String(), TargetScheduleId: item.TargetScheduleID.String(), RequestedBy: item.RequestedBy.String(), Status: item.Status, ReviewNote: item.ReviewNote, ReviewedBy: reviewer}
}

func (h *StaffHandler) CreateSchedule(ctx context.Context, req *schedulev1.CreateScheduleRequest) (*schedulev1.ScheduleResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	item, err := h.service.CreateSchedule(ctx, store, getUserIDFromContext(ctx), staff.ScheduleParams{EmployeeID: req.EmployeeId, Kind: req.Kind, Title: req.Title, StartsAt: req.StartsAt, EndsAt: req.EndsAt, BreakMinutes: req.BreakMinutes, Status: req.Status})
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "CREATE", "employee_schedules", item.ID.String(), `{"employee_id":"`+item.EmployeeID.String()+`"}`)
	return &schedulev1.ScheduleResponse{Schedule: scheduleProto(item, "")}, nil
}
func (h *StaffHandler) UpdateSchedule(ctx context.Context, req *schedulev1.UpdateScheduleRequest) (*schedulev1.ScheduleResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	item, err := h.service.UpdateSchedule(ctx, store, req.Id, staff.ScheduleParams{EmployeeID: req.EmployeeId, Kind: req.Kind, Title: req.Title, StartsAt: req.StartsAt, EndsAt: req.EndsAt, BreakMinutes: req.BreakMinutes, Status: req.Status})
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "UPDATE", "employee_schedules", item.ID.String(), `{"status":"`+item.Status+`"}`)
	return &schedulev1.ScheduleResponse{Schedule: scheduleProto(item, "")}, nil
}
func (h *StaffHandler) ListSchedules(ctx context.Context, req *schedulev1.ListSchedulesRequest) (*schedulev1.ListSchedulesResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	currentEmployeeID, selfService, err := h.selfEmployeeID(ctx, store)
	if err != nil {
		return nil, staffError(err)
	}
	employeeID, status := req.EmployeeId, req.Status
	if selfService {
		employeeID, status = "", "PUBLISHED"
	}
	items, total, page, perPage, err := h.service.ListSchedules(ctx, store, employeeID, req.StartDate, req.EndDate, status, req.Page, req.PerPage)
	if err != nil {
		return nil, staffError(err)
	}
	result := make([]*schedulev1.EmployeeSchedule, 0, len(items))
	for i := range items {
		result = append(result, scheduleProto(&items[i], currentEmployeeID))
	}
	return &schedulev1.ListSchedulesResponse{Schedules: result, TotalCount: total, Page: page, PerPage: perPage}, nil
}
func (h *StaffHandler) RequestTimeOff(ctx context.Context, req *schedulev1.RequestTimeOffRequest) (*schedulev1.TimeOffResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	item, err := h.service.RequestTimeOffForUser(ctx, store, getUserIDFromContext(ctx), req.StartsAt, req.EndsAt, req.Reason)
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "CREATE", "employee_time_off_requests", item.ID.String(), `{"employee_id":"`+item.EmployeeID.String()+`"}`)
	return &schedulev1.TimeOffResponse{Request: timeOffProto(item)}, nil
}
func (h *StaffHandler) ListTimeOff(ctx context.Context, req *schedulev1.ListTimeOffRequest) (*schedulev1.ListTimeOffResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	currentEmployeeID, selfService, err := h.selfEmployeeID(ctx, store)
	if err != nil {
		return nil, staffError(err)
	}
	employeeID := req.EmployeeId
	if selfService {
		employeeID = currentEmployeeID
	}
	items, total, page, perPage, err := h.service.ListTimeOff(ctx, store, employeeID, req.Status, req.Page, req.PerPage)
	if err != nil {
		return nil, staffError(err)
	}
	result := make([]*schedulev1.TimeOffRequest, 0, len(items))
	for i := range items {
		result = append(result, timeOffProto(&items[i]))
	}
	return &schedulev1.ListTimeOffResponse{Requests: result, TotalCount: total, Page: page, PerPage: perPage}, nil
}
func (h *StaffHandler) ReviewTimeOff(ctx context.Context, req *schedulev1.ReviewTimeOffRequest) (*schedulev1.TimeOffResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	item, err := h.service.ReviewTimeOff(ctx, store, getUserIDFromContext(ctx), req.Id, req.Decision, req.Note)
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "UPDATE", "employee_time_off_requests", item.ID.String(), `{"status":"`+item.Status+`"}`)
	return &schedulev1.TimeOffResponse{Request: timeOffProto(item)}, nil
}
func (h *StaffHandler) RequestShiftSwap(ctx context.Context, req *schedulev1.RequestShiftSwapRequest) (*schedulev1.ShiftSwapResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	item, err := h.service.RequestShiftSwap(ctx, store, getUserIDFromContext(ctx), req.ScheduleId, req.TargetScheduleId)
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "CREATE", "employee_shift_swaps", item.ID.String(), `{}`)
	return &schedulev1.ShiftSwapResponse{Request: swapProto(item)}, nil
}
func (h *StaffHandler) ListShiftSwaps(ctx context.Context, req *schedulev1.ListShiftSwapsRequest) (*schedulev1.ListShiftSwapsResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	currentEmployeeID, selfService, err := h.selfEmployeeID(ctx, store)
	if err != nil {
		return nil, staffError(err)
	}
	if !selfService {
		currentEmployeeID = ""
	}
	items, total, page, perPage, err := h.service.ListShiftSwaps(ctx, store, currentEmployeeID, req.Status, req.Page, req.PerPage)
	if err != nil {
		return nil, staffError(err)
	}
	result := make([]*schedulev1.ShiftSwapRequest, 0, len(items))
	for i := range items {
		result = append(result, swapProto(&items[i]))
	}
	return &schedulev1.ListShiftSwapsResponse{Requests: result, TotalCount: total, Page: page, PerPage: perPage}, nil
}
func (h *StaffHandler) ReviewShiftSwap(ctx context.Context, req *schedulev1.ReviewShiftSwapRequest) (*schedulev1.ShiftSwapResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	item, err := h.service.ReviewShiftSwap(ctx, store, getUserIDFromContext(ctx), req.Id, req.Decision, req.Note)
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "UPDATE", "employee_shift_swaps", item.ID.String(), `{"status":"`+item.Status+`"}`)
	return &schedulev1.ShiftSwapResponse{Request: swapProto(item)}, nil
}

func attendanceProto(item *gormdb.EmployeeAttendanceSession) *attendancev1.AttendanceSession {
	scheduleID := ""
	if item.ScheduleID != nil {
		scheduleID = item.ScheduleID.String()
	}
	return &attendancev1.AttendanceSession{Id: item.ID.String(), EmployeeId: item.EmployeeID.String(), ScheduleId: scheduleID, CheckInAt: item.CheckInAt.UTC().Format(time.RFC3339), CheckOutAt: formatTimestamp(item.CheckOutAt), CheckInMethod: item.CheckInMethod, CheckOutMethod: item.CheckOutMethod, CorrectionNote: item.CorrectionNote}
}
func (h *StaffHandler) SetAttendancePIN(ctx context.Context, req *attendancev1.SetAttendancePINRequest) (*attendancev1.AttendanceCredentialResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	if err = h.service.SetAttendancePIN(ctx, store, req.EmployeeId, req.Pin); err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "UPDATE", "employee_attendance_credentials", req.EmployeeId, `{"pin_changed":true}`)
	return &attendancev1.AttendanceCredentialResponse{Configured: true}, nil
}
func (h *StaffHandler) CheckInWithPIN(ctx context.Context, req *attendancev1.PINAttendanceRequest) (*attendancev1.AttendanceResponse, error) {
	item, err := h.service.CheckInWithPIN(ctx, req.StoreId, req.EmployeeNo, req.Pin)
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "CREATE", "employee_attendance_sessions", item.ID.String(), `{"method":"PIN","direction":"CHECK_IN"}`)
	return &attendancev1.AttendanceResponse{Session: attendanceProto(item)}, nil
}
func (h *StaffHandler) CheckOutWithPIN(ctx context.Context, req *attendancev1.PINAttendanceRequest) (*attendancev1.AttendanceResponse, error) {
	item, err := h.service.CheckOutWithPIN(ctx, req.StoreId, req.EmployeeNo, req.Pin)
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "UPDATE", "employee_attendance_sessions", item.ID.String(), `{"method":"PIN","direction":"CHECK_OUT"}`)
	return &attendancev1.AttendanceResponse{Session: attendanceProto(item)}, nil
}
func (h *StaffHandler) ListAttendance(ctx context.Context, req *attendancev1.ListAttendanceRequest) (*attendancev1.ListAttendanceResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	currentEmployeeID, selfService, err := h.selfEmployeeID(ctx, store)
	if err != nil {
		return nil, staffError(err)
	}
	employeeID := req.EmployeeId
	if selfService {
		employeeID = currentEmployeeID
	}
	items, total, page, perPage, err := h.service.ListAttendance(ctx, store, employeeID, req.StartDate, req.EndDate, req.Page, req.PerPage)
	if err != nil {
		return nil, staffError(err)
	}
	result := make([]*attendancev1.AttendanceSession, 0, len(items))
	for i := range items {
		result = append(result, attendanceProto(&items[i]))
	}
	return &attendancev1.ListAttendanceResponse{Sessions: result, TotalCount: total, Page: page, PerPage: perPage}, nil
}
func (h *StaffHandler) CorrectAttendance(ctx context.Context, req *attendancev1.CorrectAttendanceRequest) (*attendancev1.AttendanceResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	item, err := h.service.CorrectAttendance(ctx, store, getUserIDFromContext(ctx), req.Id, req.CheckInAt, req.CheckOutAt, req.Reason)
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "UPDATE", "employee_attendance_sessions", item.ID.String(), `{"corrected":true}`)
	return &attendancev1.AttendanceResponse{Session: attendanceProto(item)}, nil
}

func compensationProto(item *gormdb.EmployeeCompensation) *payrollv1.EmployeeCompensation {
	return &payrollv1.EmployeeCompensation{Id: item.ID.String(), EmployeeId: item.EmployeeID.String(), BaseSalary: item.BaseSalary.StringFixed(2), Allowances: item.Allowances.StringFixed(2), EffectiveFrom: item.EffectiveFrom.Format("2006-01-02")}
}
func payrollRunProto(item *gormdb.EmployeePayrollRun) *payrollv1.PayrollRun {
	return &payrollv1.PayrollRun{Id: item.ID.String(), PeriodStart: item.PeriodStart.Format("2006-01-02"), PeriodEnd: item.PeriodEnd.Format("2006-01-02"), Status: item.Status, GrossTotal: item.GrossTotal.StringFixed(2), DeductionTotal: item.DeductionTotal.StringFixed(2), NetTotal: item.NetTotal.StringFixed(2), CreatedAt: item.CreatedAt.UTC().Format(time.RFC3339)}
}
func payrollItemProto(item *gormdb.EmployeePayrollItem, employeeName string) *payrollv1.PayrollItem {
	return &payrollv1.PayrollItem{Id: item.ID.String(), EmployeeId: item.EmployeeID.String(), EmployeeName: employeeName, ItemType: item.ItemType, Description: item.Description, Amount: item.Amount.StringFixed(2), DeductionCategory: item.DeductionCategory, LegalBasis: item.LegalBasis, AuthorizationReference: item.AuthorizationReference}
}
func (h *StaffHandler) SetCompensation(ctx context.Context, req *payrollv1.SetCompensationRequest) (*payrollv1.CompensationResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	item, err := h.service.SetCompensation(ctx, store, getUserIDFromContext(ctx), req.EmployeeId, req.BaseSalary, req.Allowances, req.EffectiveFrom)
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "CREATE", "employee_compensation", item.ID.String(), `{"employee_id":"`+item.EmployeeID.String()+`"}`)
	return &payrollv1.CompensationResponse{Compensation: compensationProto(item)}, nil
}
func (h *StaffHandler) ListCompensation(ctx context.Context, req *payrollv1.ListCompensationRequest) (*payrollv1.ListCompensationResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	items, total, page, perPage, err := h.service.ListCompensation(ctx, store, req.EmployeeId, req.Page, req.PerPage)
	if err != nil {
		return nil, staffError(err)
	}
	result := make([]*payrollv1.EmployeeCompensation, 0, len(items))
	for i := range items {
		result = append(result, compensationProto(&items[i]))
	}
	return &payrollv1.ListCompensationResponse{Compensation: result, TotalCount: total, Page: page, PerPage: perPage}, nil
}
func (h *StaffHandler) CreatePayrollRun(ctx context.Context, req *payrollv1.CreatePayrollRunRequest) (*payrollv1.PayrollRunResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	adjustments := make([]staff.PayrollAdjustment, 0, len(req.Adjustments))
	for _, item := range req.Adjustments {
		adjustments = append(adjustments, staff.PayrollAdjustment{EmployeeID: item.EmployeeId, ItemType: item.ItemType, Description: item.Description, Amount: item.Amount, DeductionCategory: item.DeductionCategory, LegalBasis: item.LegalBasis, AuthorizationReference: item.AuthorizationReference})
	}
	run, err := h.service.CreatePayrollRun(ctx, store, getUserIDFromContext(ctx), req.PeriodStart, req.PeriodEnd, adjustments)
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "CREATE", "employee_payroll_runs", run.ID.String(), `{"status":"DRAFT"}`)
	return &payrollv1.PayrollRunResponse{Run: payrollRunProto(run)}, nil
}
func (h *StaffHandler) ListPayrollRuns(ctx context.Context, req *payrollv1.ListPayrollRunsRequest) (*payrollv1.ListPayrollRunsResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	items, total, page, perPage, err := h.service.ListPayrollRuns(ctx, store, req.Page, req.PerPage)
	if err != nil {
		return nil, staffError(err)
	}
	result := make([]*payrollv1.PayrollRun, 0, len(items))
	for i := range items {
		result = append(result, payrollRunProto(&items[i]))
	}
	return &payrollv1.ListPayrollRunsResponse{Runs: result, TotalCount: total, Page: page, PerPage: perPage}, nil
}
func (h *StaffHandler) ApprovePayrollRun(ctx context.Context, req *payrollv1.ApprovePayrollRunRequest) (*payrollv1.PayrollRunResponse, error) {
	return h.transitionPayroll(ctx, req.Id, "APPROVED")
}
func (h *StaffHandler) MarkPayrollPaid(ctx context.Context, req *payrollv1.MarkPayrollPaidRequest) (*payrollv1.PayrollRunResponse, error) {
	return h.transitionPayroll(ctx, req.Id, "PAID")
}
func (h *StaffHandler) transitionPayroll(ctx context.Context, id, target string) (*payrollv1.PayrollRunResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	run, err := h.service.TransitionPayrollRun(ctx, store, getUserIDFromContext(ctx), id, target)
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "UPDATE", "employee_payroll_runs", run.ID.String(), `{"status":"`+run.Status+`"}`)
	return &payrollv1.PayrollRunResponse{Run: payrollRunProto(run)}, nil
}
func (h *StaffHandler) GetPayslip(ctx context.Context, req *payrollv1.GetPayslipRequest) (*payrollv1.PayslipResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	run, employee, items, err := h.service.GetPayslip(ctx, store, req.RunId, req.EmployeeId)
	if err != nil {
		return nil, staffError(err)
	}
	result := make([]*payrollv1.PayrollItem, 0, len(items))
	for i := range items {
		result = append(result, payrollItemProto(&items[i], employee.FullName))
	}
	return &payrollv1.PayslipResponse{RunId: run.ID.String(), EmployeeId: employee.ID.String(), EmployeeName: employee.FullName, EmployeeNo: employee.EmployeeNo, PeriodStart: run.PeriodStart.Format("2006-01-02"), PeriodEnd: run.PeriodEnd.Format("2006-01-02"), Status: run.Status, GrossTotal: run.GrossTotal.StringFixed(2), DeductionTotal: run.DeductionTotal.StringFixed(2), NetTotal: run.NetTotal.StringFixed(2), Items: result}, nil
}

func reviewProto(item *gormdb.EmployeePerformanceReview) *evaluationv1.PerformanceReview {
	return &evaluationv1.PerformanceReview{Id: item.ID.String(), EmployeeId: item.EmployeeID.String(), ReviewerId: item.ReviewerID.String(), PeriodStart: item.PeriodStart.Format("2006-01-02"), PeriodEnd: item.PeriodEnd.Format("2006-01-02"), AttendanceScore: item.AttendanceScore.StringFixed(2), PunctualityScore: item.PunctualityScore.StringFixed(2), PerformanceScore: item.PerformanceScore.StringFixed(2), Comments: item.Comments, AcknowledgedAt: formatTimestamp(item.EmployeeAcknowledgedAt), CreatedAt: item.CreatedAt.UTC().Format(time.RFC3339), ScheduledShifts: item.ScheduledShifts, AttendedShifts: item.AttendedShifts, LateShifts: item.LateShifts}
}
func (h *StaffHandler) CreatePerformanceReview(ctx context.Context, req *evaluationv1.CreatePerformanceReviewRequest) (*evaluationv1.PerformanceReviewResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	item, err := h.service.CreatePerformanceReview(ctx, store, getUserIDFromContext(ctx), staff.PerformanceParams{EmployeeID: req.EmployeeId, PeriodStart: req.PeriodStart, PeriodEnd: req.PeriodEnd, PerformanceScore: req.PerformanceScore, Comments: req.Comments})
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "CREATE", "employee_performance_reviews", item.ID.String(), `{"employee_id":"`+item.EmployeeID.String()+`"}`)
	return &evaluationv1.PerformanceReviewResponse{Review: reviewProto(item)}, nil
}
func (h *StaffHandler) ListPerformanceReviews(ctx context.Context, req *evaluationv1.ListPerformanceReviewsRequest) (*evaluationv1.ListPerformanceReviewsResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	currentEmployeeID, selfService, err := h.selfEmployeeID(ctx, store)
	if err != nil {
		return nil, staffError(err)
	}
	employeeID := req.EmployeeId
	if selfService {
		employeeID = currentEmployeeID
	}
	items, total, page, perPage, err := h.service.ListPerformanceReviews(ctx, store, employeeID, req.Page, req.PerPage)
	if err != nil {
		return nil, staffError(err)
	}
	result := make([]*evaluationv1.PerformanceReview, 0, len(items))
	for i := range items {
		result = append(result, reviewProto(&items[i]))
	}
	return &evaluationv1.ListPerformanceReviewsResponse{Reviews: result, TotalCount: total, Page: page, PerPage: perPage}, nil
}
func (h *StaffHandler) AcknowledgePerformanceReview(ctx context.Context, req *evaluationv1.AcknowledgePerformanceReviewRequest) (*evaluationv1.PerformanceReviewResponse, error) {
	store, err := scopeStore(ctx, "")
	if err != nil {
		return nil, staffError(err)
	}
	item, err := h.service.AcknowledgePerformanceReview(ctx, store, getUserIDFromContext(ctx), req.Id)
	if err != nil {
		return nil, staffError(err)
	}
	h.logs.Log(ctx, "UPDATE", "employee_performance_reviews", item.ID.String(), `{"acknowledged":true}`)
	return &evaluationv1.PerformanceReviewResponse{Review: reviewProto(item)}, nil
}

var _ employeev1.EmployeeServiceServer = (*StaffHandler)(nil)
var _ schedulev1.ScheduleServiceServer = (*StaffHandler)(nil)
var _ attendancev1.AttendanceServiceServer = (*StaffHandler)(nil)
var _ payrollv1.PayrollServiceServer = (*StaffHandler)(nil)
var _ evaluationv1.EvaluationServiceServer = (*StaffHandler)(nil)
