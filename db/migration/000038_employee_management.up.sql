ALTER TABLE stores ADD COLUMN time_zone VARCHAR(64) NOT NULL DEFAULT 'Asia/Jakarta';

CREATE TABLE employees (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id),
    user_id UUID NULL REFERENCES users(id),
    employee_no VARCHAR(50) NOT NULL,
    full_name VARCHAR(150) NOT NULL,
    position_title VARCHAR(100) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'INACTIVE', 'RESIGNED')),
    phone VARCHAR(30) NOT NULL DEFAULT '',
    email VARCHAR(150) NOT NULL DEFAULT '',
    started_at DATE,
    ended_at DATE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (store_id, employee_no),
    CHECK (ended_at IS NULL OR started_at IS NULL OR ended_at >= started_at)
);
CREATE INDEX idx_employees_store_id ON employees(store_id);
CREATE UNIQUE INDEX idx_employees_store_user ON employees(store_id, user_id) WHERE user_id IS NOT NULL;

CREATE TABLE employee_documents (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id),
    employee_id UUID NOT NULL REFERENCES employees(id),
    document_type VARCHAR(50) NOT NULL,
    file_name VARCHAR(255) NOT NULL,
    object_key TEXT NOT NULL UNIQUE,
    content_type VARCHAR(100) NOT NULL,
    size_bytes BIGINT NOT NULL CHECK (size_bytes > 0),
    expires_at DATE,
    created_by UUID NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_employee_documents_store_id ON employee_documents(store_id);
CREATE INDEX idx_employee_documents_employee_id ON employee_documents(employee_id);

CREATE TABLE employee_schedules (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id),
    employee_id UUID NOT NULL REFERENCES employees(id),
    kind VARCHAR(20) NOT NULL DEFAULT 'WORK' CHECK (kind IN ('WORK', 'DAY_OFF')),
    title VARCHAR(100) NOT NULL DEFAULT '',
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ NOT NULL,
    break_minutes INT NOT NULL DEFAULT 0 CHECK (break_minutes >= 0),
    status VARCHAR(20) NOT NULL DEFAULT 'PUBLISHED' CHECK (status IN ('DRAFT', 'PUBLISHED', 'CANCELLED')),
    created_by UUID NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at)
);
CREATE INDEX idx_employee_schedules_store_id ON employee_schedules(store_id);
CREATE INDEX idx_employee_schedules_employee_time ON employee_schedules(employee_id, starts_at, ends_at);

CREATE TABLE employee_time_off_requests (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id),
    employee_id UUID NOT NULL REFERENCES employees(id),
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ NOT NULL,
    reason TEXT NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED')),
    reviewed_by UUID REFERENCES users(id),
    review_note TEXT NOT NULL DEFAULT '',
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ends_at > starts_at)
);
CREATE INDEX idx_employee_time_off_store_id ON employee_time_off_requests(store_id);
CREATE INDEX idx_employee_time_off_employee ON employee_time_off_requests(employee_id, starts_at);

CREATE TABLE employee_shift_swaps (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id),
    schedule_id UUID NOT NULL REFERENCES employee_schedules(id),
    target_schedule_id UUID NOT NULL REFERENCES employee_schedules(id),
    requested_by UUID NOT NULL REFERENCES employees(id),
    status VARCHAR(20) NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED')),
    reviewed_by UUID REFERENCES users(id),
    review_note TEXT NOT NULL DEFAULT '',
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (schedule_id <> target_schedule_id)
);
CREATE INDEX idx_employee_shift_swaps_store_id ON employee_shift_swaps(store_id);

CREATE TABLE employee_attendance_credentials (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id),
    employee_id UUID NOT NULL REFERENCES employees(id),
    pin_hash VARCHAR(255) NOT NULL,
    failed_attempts INT NOT NULL DEFAULT 0 CHECK (failed_attempts >= 0),
    locked_until TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (employee_id)
);
CREATE INDEX idx_employee_attendance_credentials_store_id ON employee_attendance_credentials(store_id);

CREATE TABLE employee_attendance_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id),
    employee_id UUID NOT NULL REFERENCES employees(id),
    schedule_id UUID REFERENCES employee_schedules(id),
    check_in_at TIMESTAMPTZ NOT NULL,
    check_out_at TIMESTAMPTZ,
    check_in_method VARCHAR(20) NOT NULL CHECK (check_in_method IN ('PIN', 'MANUAL')),
    check_out_method VARCHAR(20) CHECK (check_out_method IN ('PIN', 'MANUAL')),
    correction_note TEXT NOT NULL DEFAULT '',
    corrected_by UUID REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (check_out_at IS NULL OR check_out_at >= check_in_at)
);
CREATE INDEX idx_employee_attendance_store_id ON employee_attendance_sessions(store_id);
CREATE INDEX idx_employee_attendance_employee_time ON employee_attendance_sessions(employee_id, check_in_at DESC);
CREATE UNIQUE INDEX idx_employee_attendance_one_open ON employee_attendance_sessions(employee_id) WHERE check_out_at IS NULL;
CREATE UNIQUE INDEX idx_employee_attendance_one_per_schedule ON employee_attendance_sessions(schedule_id) WHERE schedule_id IS NOT NULL;

CREATE TABLE employee_attendance_corrections (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id),
    session_id UUID NOT NULL REFERENCES employee_attendance_sessions(id),
    old_check_in_at TIMESTAMPTZ NOT NULL,
    old_check_out_at TIMESTAMPTZ,
    new_check_in_at TIMESTAMPTZ NOT NULL,
    new_check_out_at TIMESTAMPTZ,
    reason TEXT NOT NULL,
    approved_by UUID NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (new_check_out_at IS NULL OR new_check_out_at >= new_check_in_at)
);
CREATE INDEX idx_employee_attendance_corrections_store_id ON employee_attendance_corrections(store_id);

CREATE TABLE employee_compensation (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id),
    employee_id UUID NOT NULL REFERENCES employees(id),
    base_salary NUMERIC(15,2) NOT NULL CHECK (base_salary >= 0),
    allowances NUMERIC(15,2) NOT NULL DEFAULT 0 CHECK (allowances >= 0),
    effective_from DATE NOT NULL,
    created_by UUID NOT NULL REFERENCES users(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_employee_compensation_store_id ON employee_compensation(store_id);
CREATE INDEX idx_employee_compensation_employee_effective ON employee_compensation(employee_id, effective_from DESC);
CREATE UNIQUE INDEX idx_employee_compensation_effective ON employee_compensation(store_id, employee_id, effective_from);

CREATE TABLE employee_payroll_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id),
    period_start DATE NOT NULL,
    period_end DATE NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT', 'APPROVED', 'PAID')),
    gross_total NUMERIC(15,2) NOT NULL DEFAULT 0 CHECK (gross_total >= 0),
    deduction_total NUMERIC(15,2) NOT NULL DEFAULT 0 CHECK (deduction_total >= 0),
    net_total NUMERIC(15,2) NOT NULL DEFAULT 0 CHECK (net_total >= 0),
    created_by UUID NOT NULL REFERENCES users(id),
    approved_by UUID REFERENCES users(id),
    approved_at TIMESTAMPTZ,
    paid_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (period_end >= period_start),
    UNIQUE (store_id, period_start, period_end)
);
CREATE INDEX idx_employee_payroll_runs_store_id ON employee_payroll_runs(store_id);

CREATE TABLE employee_payroll_items (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id),
    run_id UUID NOT NULL REFERENCES employee_payroll_runs(id),
    employee_id UUID NOT NULL REFERENCES employees(id),
    item_type VARCHAR(20) NOT NULL CHECK (item_type IN ('EARNING', 'OVERTIME', 'DEDUCTION')),
    description VARCHAR(200) NOT NULL,
    amount NUMERIC(15,2) NOT NULL CHECK (amount > 0)
);
CREATE INDEX idx_employee_payroll_items_store_id ON employee_payroll_items(store_id);
CREATE INDEX idx_employee_payroll_items_run_employee ON employee_payroll_items(run_id, employee_id);

CREATE TABLE employee_performance_reviews (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    store_id UUID NOT NULL REFERENCES stores(id),
    employee_id UUID NOT NULL REFERENCES employees(id),
    reviewer_id UUID NOT NULL REFERENCES users(id),
    period_start DATE NOT NULL,
    period_end DATE NOT NULL,
    attendance_score NUMERIC(4,2) NOT NULL CHECK (attendance_score BETWEEN 0 AND 5),
    punctuality_score NUMERIC(4,2) NOT NULL CHECK (punctuality_score BETWEEN 0 AND 5),
    performance_score NUMERIC(4,2) NOT NULL CHECK (performance_score BETWEEN 0 AND 5),
    scheduled_shifts INT NOT NULL DEFAULT 0 CHECK (scheduled_shifts >= 0),
    attended_shifts INT NOT NULL DEFAULT 0 CHECK (attended_shifts >= 0),
    late_shifts INT NOT NULL DEFAULT 0 CHECK (late_shifts >= 0),
    comments TEXT NOT NULL DEFAULT '',
    employee_acknowledged_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (period_end >= period_start)
);
CREATE INDEX idx_employee_performance_store_id ON employee_performance_reviews(store_id);
CREATE INDEX idx_employee_performance_employee_period ON employee_performance_reviews(employee_id, period_start DESC);
