package integration

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"apiPos/internal/accounting"
	gormdb "apiPos/internal/database/gorm"
	expensesvc "apiPos/internal/expense"
	"apiPos/internal/repository"
)

func TestRecordExpensePostsAmountAndReducesCashBalance(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("TEST_DATABASE_DSN"))
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN is not set; skipping database-backed expense test")
	}
	db := newTestDB(t, dsn)
	require.NoError(t, db.AutoMigrate(&gormdb.Expense{}))
	role := gormdb.Role{ID: uuid.New(), Name: "admin"}
	require.NoError(t, db.Create(&role).Error)
	tenant := seedTenant(t, db, role, "expense", 100)
	require.NoError(t, accounting.EnsureCOAForStore(context.Background(), db, tenant.store.ID))

	var expenseAccount, cashAccount gormdb.ChartOfAccount
	require.NoError(t, db.Where("store_id = ? AND code = ?", tenant.store.ID, accounting.CodeOperatingExpenses).First(&expenseAccount).Error)
	require.NoError(t, db.Where("store_id = ? AND code = ?", tenant.store.ID, accounting.CodeCash).First(&cashAccount).Error)

	service := expensesvc.NewService(repository.New(db), accounting.NewPostingService(db))
	amount := decimal.RequireFromString("1000.00")
	created, err := service.Record(context.Background(), expensesvc.RecordParams{
		StoreID: tenant.store.ID, CreatedBy: &tenant.user.ID,
		ExpenseAccountID: expenseAccount.ID, PaymentAccountID: cashAccount.ID,
		Amount: amount, Description: "Sandbox expense", PaidAt: time.Now(),
	})
	require.NoError(t, err)
	require.Equal(t, amount.String(), created.Amount.String())

	var entry gormdb.JournalEntry
	require.NoError(t, db.Where("store_id = ? AND source_id = ?", tenant.store.ID, created.ID).First(&entry).Error)
	var lines []gormdb.JournalLine
	require.NoError(t, db.Where("entry_id = ?", entry.ID).Find(&lines).Error)
	require.Len(t, lines, 2)
	assert.Equal(t, amount, lines[0].Debit)
	assert.Equal(t, amount, lines[1].Credit)
}
