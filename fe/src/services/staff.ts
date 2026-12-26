import http from '@/lib/http';

export interface Employee {
  id: string; store_id: string; user_id: string; employee_no: string; full_name: string;
  position_title: string; status: string; phone: string; email: string; started_at: string; ended_at: string;
}
export interface EmployeeInput extends Partial<Employee> { login_username?: string; login_password?: string; login_role?: 'employee' | 'cashier'; }
export interface Page<T> { total_count: number; page: number; per_page: number; }
export interface EmployeeDocument { id: string; employee_id: string; document_type: string; file_name: string; content_type: string; size_bytes: number; expires_at: string; download_url: string; }
export interface Schedule { id: string; employee_id: string; employee_name: string; is_current_employee: boolean; kind: string; title: string; starts_at: string; ends_at: string; break_minutes: number; status: string; }
export interface TimeOff { id: string; employee_id: string; starts_at: string; ends_at: string; reason: string; status: string; review_note: string; }
export interface ShiftSwap { id: string; schedule_id: string; target_schedule_id: string; requested_by: string; status: string; review_note: string; }
export interface Attendance { id: string; employee_id: string; schedule_id: string; check_in_at: string; check_out_at: string; check_in_method: string; check_out_method: string; correction_note: string; }
export interface Compensation { id: string; employee_id: string; base_salary: string; allowances: string; effective_from: string; }
export interface PayrollRun { id: string; period_start: string; period_end: string; status: string; gross_total: string; deduction_total: string; net_total: string; created_at: string; }
export interface PayrollItem { id: string; employee_id: string; employee_name: string; item_type: string; description: string; amount: string; deduction_category: string; legal_basis: string; authorization_reference: string; }
export interface Payslip { run_id: string; employee_id: string; employee_name: string; employee_no: string; period_start: string; period_end: string; status: string; gross_total: string; deduction_total: string; net_total: string; items: PayrollItem[]; }
export interface PerformanceReview { id: string; employee_id: string; reviewer_id: string; period_start: string; period_end: string; attendance_score: string; punctuality_score: string; performance_score: string; comments: string; acknowledged_at: string; scheduled_shifts: number; attended_shifts: number; late_shifts: number; }

export const staffService = {
  async employees(params: { status?: string; search?: string; page?: number; per_page?: number }) {
    const { data } = await http.get<{ employees: Employee[] } & Page<Employee>>('/v1/employees', { params }); return data;
  },
  async createEmployee(data: EmployeeInput) { return (await http.post<{ employee: Employee }>('/v1/employees', data)).data.employee; },
  async updateEmployee(id: string, data: EmployeeInput) { return (await http.put<{ employee: Employee }>(`/v1/employees/${id}`, data)).data.employee; },
  async setEmployeeStatus(id: string, status: string, ended_at = '') { return (await http.patch<{ employee: Employee }>(`/v1/employees/${id}/status`, { status, ended_at })).data.employee; },
  async documents(employeeId: string) { return (await http.get<{ documents: EmployeeDocument[] }>(`/v1/employees/${employeeId}/documents`, { params: { page: 1, per_page: 100 } })).data.documents; },
  async uploadDocument(employeeId: string, file: File, documentType: string, expiresAt: string) {
    const form = new FormData(); form.append('file', file); form.append('document_type', documentType); if (expiresAt) form.append('expires_at', expiresAt);
    return (await http.post<{ document: EmployeeDocument }>(`/v1/employees/${employeeId}/documents/upload`, form)).data.document;
  },
  async deleteDocument(employeeId: string, id: string) { await http.delete(`/v1/employees/${employeeId}/documents/${id}`); },
  async downloadDocument(document: EmployeeDocument) {
    const response = await http.get<Blob>(document.download_url.replace(/^\/api/, ''), { responseType: 'blob' });
    const url = URL.createObjectURL(response.data); const link = window.document.createElement('a'); link.href = url; link.download = document.file_name; link.click(); URL.revokeObjectURL(url);
  },
  async schedules(params: Record<string, unknown>) { return (await http.get<{ schedules: Schedule[] } & Page<Schedule>>('/v1/schedules', { params })).data; },
  async createSchedule(data: Partial<Schedule>) { return (await http.post<{ schedule: Schedule }>('/v1/schedules', data)).data.schedule; },
  async updateSchedule(id: string, data: Partial<Schedule>) { return (await http.put<{ schedule: Schedule }>(`/v1/schedules/${id}`, data)).data.schedule; },
  async timeOff(params: Record<string, unknown>) { return (await http.get<{ requests: TimeOff[] } & Page<TimeOff>>('/v1/schedules/time-off', { params })).data; },
  async requestTimeOff(data: { starts_at: string; ends_at: string; reason: string }) { return (await http.post<{ request: TimeOff }>('/v1/schedules/time-off', data)).data.request; },
  async reviewTimeOff(id: string, decision: string, note: string) { return (await http.post<{ request: TimeOff }>(`/v1/schedules/time-off/${id}/review`, { decision, note })).data.request; },
  async shiftSwaps(params: Record<string, unknown>) { return (await http.get<{ requests: ShiftSwap[] } & Page<ShiftSwap>>('/v1/schedules/swaps', { params })).data; },
  async requestShiftSwap(schedule_id: string, target_schedule_id: string) { return (await http.post<{ request: ShiftSwap }>('/v1/schedules/swaps', { schedule_id, target_schedule_id })).data.request; },
  async reviewShiftSwap(id: string, decision: string, note: string) { return (await http.post<{ request: ShiftSwap }>(`/v1/schedules/swaps/${id}/review`, { decision, note })).data.request; },
  async attendance(params: Record<string, unknown>) { return (await http.get<{ sessions: Attendance[] } & Page<Attendance>>('/v1/attendance', { params })).data; },
  async setPin(employee_id: string, pin: string) { await http.put(`/v1/employees/${employee_id}/attendance-pin`, { pin }); },
  async checkIn(store_id: string, employee_no: string, pin: string) { return (await http.post<{ session: Attendance }>('/v1/attendance/check-in', { store_id, employee_no, pin })).data.session; },
  async checkOut(store_id: string, employee_no: string, pin: string) { return (await http.post<{ session: Attendance }>('/v1/attendance/check-out', { store_id, employee_no, pin })).data.session; },
  async correctAttendance(id: string, check_in_at: string, check_out_at: string, reason: string) { return (await http.post<{ session: Attendance }>(`/v1/attendance/${id}/corrections`, { check_in_at, check_out_at, reason })).data.session; },
  async compensation(params: { employee_id: string; page?: number; per_page?: number }) { return (await http.get<{ compensation: Compensation[] } & Page<Compensation>>('/v1/payroll/compensation', { params })).data; },
  async setCompensation(data: { employee_id: string; base_salary: string; allowances: string; effective_from: string }) { return (await http.post<{ compensation: Compensation }>('/v1/payroll/compensation', data)).data.compensation; },
  async payrollRuns(params: { page?: number; per_page?: number }) { return (await http.get<{ runs: PayrollRun[] } & Page<PayrollRun>>('/v1/payroll/runs', { params })).data; },
  async createPayrollRun(data: { period_start: string; period_end: string; adjustments: Array<{ employee_id: string; item_type: string; description: string; amount: string; deduction_category?: string; legal_basis?: string; authorization_reference?: string }> }) { return (await http.post<{ run: PayrollRun }>('/v1/payroll/runs', data)).data.run; },
  async approvePayrollRun(id: string) { return (await http.post<{ run: PayrollRun }>(`/v1/payroll/runs/${id}/approve`, {})).data.run; },
  async markPayrollPaid(id: string) { return (await http.post<{ run: PayrollRun }>(`/v1/payroll/runs/${id}/paid`, {})).data.run; },
  async payslip(runId: string, employeeId: string) { return (await http.get<Payslip>(`/v1/payroll/runs/${runId}/employees/${employeeId}/payslip`)).data; },
  async reviews(params: Record<string, unknown>) { return (await http.get<{ reviews: PerformanceReview[] } & Page<PerformanceReview>>('/v1/evaluations', { params })).data; },
  async createReview(data: { employee_id: string; period_start: string; period_end: string; performance_score: string; comments: string }) { return (await http.post<{ review: PerformanceReview }>('/v1/evaluations', data)).data.review; },
  async acknowledgeReview(id: string) { return (await http.post<{ review: PerformanceReview }>(`/v1/evaluations/${id}/acknowledge`, {})).data.review; },
};
