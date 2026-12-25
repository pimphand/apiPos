package integration

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"apiPos/internal/apperror"
	"apiPos/internal/auth"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/repository"
	"apiPos/internal/staff"
)

func TestStaffScheduleAndPayrollRegressions(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping staff database regressions")
	}
	db := newTestDB(t, dsn)
	require.NoError(t, db.AutoMigrate(
		&gormdb.Employee{}, &gormdb.EmployeeSchedule{}, &gormdb.EmployeeTimeOffRequest{},
		&gormdb.EmployeeShiftSwap{}, &gormdb.EmployeeAttendanceCredential{}, &gormdb.EmployeeAttendanceSession{},
		&gormdb.EmployeeAttendanceCorrection{}, &gormdb.EmployeeCompensation{}, &gormdb.EmployeePayrollRun{},
		&gormdb.EmployeePayrollItem{}, &gormdb.EmployeePerformanceReview{},
	))

	role := gormdb.Role{Name: "admin"}
	require.NoError(t, db.Create(&role).Error)
	store := gormdb.Store{ID: uuid.New(), Name: "staff-regression-" + uuid.NewString(), TimeZone: "UTC", IsActive: true, IsVerified: true}
	require.NoError(t, db.Create(&store).Error)
	user := gormdb.User{ID: uuid.New(), Username: "staff-" + uuid.NewString(), Email: uuid.NewString() + "@example.test", FullName: "Store Admin", RoleID: role.ID, StoreID: store.ID, IsActive: true, PasswordHash: "test"}
	require.NoError(t, db.Create(&user).Error)
	active := gormdb.Employee{ID: uuid.New(), StoreID: store.ID, UserID: &user.ID, EmployeeNo: "A-1", FullName: "Active Worker", PositionTitle: "Cashier", Status: "ACTIVE"}
	require.NoError(t, db.Create(&active).Error)
	ctx := auth.ContextWithClaims(context.Background(), &auth.Claims{UserID: user.ID.String(), StoreID: store.ID.String(), RoleName: "admin"})
	svc := staff.NewService(repository.New(db))

	t.Run("concurrent overlapping schedules serialize", func(t *testing.T) {
		starts := []string{"2040-01-01T09:00:00Z", "2040-01-01T09:30:00Z"}
		ends := []string{"2040-01-01T10:00:00Z", "2040-01-01T10:30:00Z"}
		results := make(chan error, 2)
		var wg sync.WaitGroup
		for i := range starts {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				_, err := svc.CreateSchedule(ctx, store.ID.String(), user.ID.String(), staff.ScheduleParams{EmployeeID: active.ID.String(), StartsAt: starts[i], EndsAt: ends[i], Kind: "WORK", Status: "PUBLISHED"})
				results <- err
			}(i)
		}
		wg.Wait()
		close(results)
		succeeded, conflicted := 0, 0
		for err := range results {
			if err == nil {
				succeeded++
			} else if errors.Is(err, apperror.ErrFailedPrecondition) {
				conflicted++
			} else {
				t.Fatalf("unexpected schedule result: %v", err)
			}
		}
		require.Equal(t, 1, succeeded)
		require.Equal(t, 1, conflicted)
	})

	t.Run("approved leave blocks later schedule", func(t *testing.T) {
		leave, err := svc.RequestTimeOff(ctx, store.ID.String(), active.ID.String(), "2041-02-10T09:00:00Z", "2041-02-10T17:00:00Z", "Approved leave")
		require.NoError(t, err)
		_, err = svc.ReviewTimeOff(ctx, store.ID.String(), user.ID.String(), leave.ID.String(), "APPROVED", "")
		require.NoError(t, err)
		_, err = svc.CreateSchedule(ctx, store.ID.String(), user.ID.String(), staff.ScheduleParams{EmployeeID: active.ID.String(), StartsAt: "2041-02-10T10:00:00Z", EndsAt: "2041-02-10T12:00:00Z", Kind: "WORK", Status: "PUBLISHED"})
		require.ErrorIs(t, err, apperror.ErrFailedPrecondition)
	})

	t.Run("payroll splits compensation and includes resigned worker", func(t *testing.T) {
		periodStart := time.Date(2042, time.January, 1, 0, 0, 0, 0, time.UTC)
		periodEnd := time.Date(2042, time.January, 31, 0, 0, 0, 0, time.UTC)
		resigned := gormdb.Employee{ID: uuid.New(), StoreID: store.ID, EmployeeNo: "R-1", FullName: "Resigned Worker", PositionTitle: "Cashier", Status: "RESIGNED", StartedAt: datePtr(time.Date(2042, time.January, 10, 0, 0, 0, 0, time.UTC)), EndedAt: datePtr(time.Date(2042, time.January, 20, 0, 0, 0, 0, time.UTC))}
		require.NoError(t, db.Create(&resigned).Error)
		compensations := []gormdb.EmployeeCompensation{
			{StoreID: store.ID, EmployeeID: active.ID, BaseSalary: decimal.NewFromInt(3100), EffectiveFrom: periodStart, CreatedBy: user.ID},
			{StoreID: store.ID, EmployeeID: active.ID, BaseSalary: decimal.NewFromInt(6200), EffectiveFrom: periodStart.AddDate(0, 0, 15), CreatedBy: user.ID},
			{StoreID: store.ID, EmployeeID: resigned.ID, BaseSalary: decimal.NewFromInt(3100), EffectiveFrom: periodStart, CreatedBy: user.ID},
		}
		require.NoError(t, db.Create(&compensations).Error)
		start, end := periodStart.Format("2006-01-02"), periodEnd.Format("2006-01-02")
		_, err := svc.CreatePayrollRun(ctx, store.ID.String(), user.ID.String(), start, end, []staff.PayrollAdjustment{{EmployeeID: active.ID.String(), ItemType: "DEDUCTION", Description: "Fine", Amount: "2400", DeductionCategory: "FINE", LegalBasis: "Company regulation section 4"}})
		require.Error(t, err, "per-employee deduction above 50% must be rejected")
		run, err := svc.CreatePayrollRun(ctx, store.ID.String(), user.ID.String(), start, end, []staff.PayrollAdjustment{{EmployeeID: active.ID.String(), ItemType: "DEDUCTION", Description: "Fine", Amount: "2350", DeductionCategory: "FINE", LegalBasis: "Company regulation section 4"}})
		require.NoError(t, err)
		require.Equal(t, "5800.00", run.GrossTotal.StringFixed(2), fmt.Sprintf("unexpected payroll gross: %s", run.GrossTotal))
		require.Equal(t, "2350.00", run.DeductionTotal.StringFixed(2))
	})
}

func datePtr(value time.Time) *time.Time { return &value }
