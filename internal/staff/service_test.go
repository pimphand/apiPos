package staff

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	gormdb "apiPos/internal/database/gorm"
)

func TestCreateEmployeeRejectsInvalidEmailBeforePersistence(t *testing.T) {
	svc := NewService(nil)
	_, err := svc.CreateEmployee(context.Background(), uuid.NewString(), EmployeeParams{
		EmployeeNo: "EMP-1", FullName: "Employee", PositionTitle: "Cashier", Email: "bukan-email",
	})
	require.Error(t, err)
}

func TestUpdateEmployeeRejectsMissingRequiredFieldsBeforeDatabaseAccess(t *testing.T) {
	svc := NewService(nil)
	_, err := svc.UpdateEmployee(context.Background(), uuid.NewString(), uuid.NewString(), EmployeeParams{Email: "worker@example.com"})
	if err == nil {
		t.Fatal("UpdateEmployee accepted missing employee number, name, and position")
	}
}

func TestProrateMonthly(t *testing.T) {
	monthStart := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name  string
		start time.Time
		end   time.Time
		want  string
	}{
		{"full January", monthStart, time.Date(2026, time.January, 31, 0, 0, 0, 0, time.UTC), "3100.00"},
		{"half January by days", monthStart, time.Date(2026, time.January, 15, 0, 0, 0, 0, time.UTC), "1500.00"},
		{"full February", time.Date(2026, time.February, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, time.February, 28, 0, 0, 0, 0, time.UTC), "3100.00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := prorateMonthly(decimal.NewFromInt(3100), tt.start, tt.end).StringFixed(2)
			if got != tt.want {
				t.Fatalf("prorateMonthly() = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestCompensationSegmentsRespectChangesAndEmploymentDates(t *testing.T) {
	date := func(day int) time.Time { return time.Date(2026, time.January, day, 0, 0, 0, 0, time.UTC) }
	employee := gormdb.Employee{StartedAt: ptr(date(10)), EndedAt: ptr(date(20))}
	compensations := []gormdb.EmployeeCompensation{
		{EffectiveFrom: date(1), BaseSalary: decimal.NewFromInt(3100)},
		{EffectiveFrom: date(16), BaseSalary: decimal.NewFromInt(6200)},
	}
	segments := compensationSegments(employee, compensations, date(1), date(31))
	if len(segments) != 2 {
		t.Fatalf("got %d compensation segments, want 2", len(segments))
	}
	if got := prorateMonthly(segments[0].Compensation.BaseSalary, segments[0].StartsAt, segments[0].EndsAt).StringFixed(2); got != "600.00" {
		t.Fatalf("first segment salary = %s, want 600.00", got)
	}
	if got := prorateMonthly(segments[1].Compensation.BaseSalary, segments[1].StartsAt, segments[1].EndsAt).StringFixed(2); got != "1000.00" {
		t.Fatalf("second segment salary = %s, want 1000.00", got)
	}
}

func TestNextPINFailureLocksAfterFiveAttempts(t *testing.T) {
	now := time.Date(2026, time.December, 25, 12, 0, 0, 0, time.UTC)
	for failed := int32(0); failed < 4; failed++ {
		attempts, lockedUntil := nextPINFailure(failed, now)
		if attempts != failed+1 || lockedUntil != nil {
			t.Fatalf("attempt %d returned attempts=%d lockedUntil=%v", failed+1, attempts, lockedUntil)
		}
	}
	attempts, lockedUntil := nextPINFailure(4, now)
	if attempts != 0 || lockedUntil == nil || !lockedUntil.Equal(now.Add(15*time.Minute)) {
		t.Fatalf("fifth failed attempt did not create a 15 minute lock: attempts=%d lockedUntil=%v", attempts, lockedUntil)
	}
}

func TestValidateCorrectionTimes(t *testing.T) {
	checkIn := time.Date(2026, time.December, 25, 9, 0, 0, 0, time.UTC)
	checkOut := checkIn.Add(time.Hour)
	if err := validateCorrectionTimes(checkIn, &checkOut, "clock correction"); err != nil {
		t.Fatalf("valid correction rejected: %v", err)
	}
	if err := validateCorrectionTimes(checkIn, nil, ""); err == nil {
		t.Fatal("correction with empty reason was accepted")
	}
	beforeCheckIn := checkIn.Add(-time.Minute)
	if err := validateCorrectionTimes(checkIn, &beforeCheckIn, "clock correction"); err == nil {
		t.Fatal("checkout before check-in was accepted")
	}
}

func TestDeductionValidation(t *testing.T) {
	if !validDeductionCategory("FINE") || !requiresWrittenAuthorization("RENT") || !deductionSubjectToCap("FINE") {
		t.Fatal("recognized deduction rules were not applied")
	}
	if validDeductionCategory("FREE_FORM") || requiresWrittenAuthorization("FINE") || deductionSubjectToCap("THIRD_PARTY") {
		t.Fatal("unexpected deduction category rules")
	}
}

func ptr[T any](value T) *T { return &value }
