package report

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"

	"apiPos/internal/accounting"
	"apiPos/internal/repository"
)

func TestProfitFromBalancesSeparatesRevenueAndExpense(t *testing.T) {
	got := profitFromBalances([]repository.AccountBalance{
		{AccountType: accounting.AccountTypeRevenue, NormalBalance: accounting.NormalBalanceCredit, TotalCredit: "120.00"},
		{AccountType: accounting.AccountTypeExpense, NormalBalance: accounting.NormalBalanceDebit, TotalDebit: "40.00"},
	})
	if !got.Equal(decimal.NewFromInt(80)) {
		t.Fatalf("profit = %s, want 80.00", got)
	}
}

func TestCashFlowTotalsReconcileToCashMovement(t *testing.T) {
	operating, investing, financing, cash := cashFlowTotals([]repository.AccountBalance{
		{Code: accounting.CodeCash, AccountType: accounting.AccountTypeAsset, IsCashEquiv: true, TotalDebit: "100.00"},
		{Code: accounting.CodeSalesRevenue, AccountType: accounting.AccountTypeRevenue, NormalBalance: accounting.NormalBalanceCredit, TotalCredit: "100.00"},
		{Code: accounting.CodeInventory, AccountType: accounting.AccountTypeAsset, NormalBalance: accounting.NormalBalanceDebit, TotalDebit: "20.00"},
		{Code: "1500", AccountType: accounting.AccountTypeAsset, NormalBalance: accounting.NormalBalanceDebit, TotalDebit: "30.00"},
		{Code: "2200", AccountType: accounting.AccountTypeLiability, NormalBalance: accounting.NormalBalanceCredit, TotalCredit: "50.00"},
	})
	if !operating.Equal(decimal.NewFromInt(80)) || !investing.Equal(decimal.NewFromInt(-30)) || !financing.Equal(decimal.NewFromInt(50)) {
		t.Fatalf("cash flow = operating %s, investing %s, financing %s", operating, investing, financing)
	}
	if !operating.Add(investing).Add(financing).Equal(cash) {
		t.Fatalf("classified cash %s does not match cash movement %s", operating.Add(investing).Add(financing), cash)
	}
}

func TestCashShiftWarningKeepsReconciliationDifference(t *testing.T) {
	require.Nil(t, cashShiftWarning(0, decimal.Zero, decimal.Zero, decimal.Zero))
	warning := cashShiftWarning(2, decimal.NewFromInt(300), decimal.NewFromInt(295), decimal.NewFromInt(-5))
	require.NotNil(t, warning)
	require.Equal(t, "CASH_SHIFT_RECONCILIATION", warning.Code)
	require.Equal(t, "300.00", warning.Expected)
	require.Equal(t, "295.00", warning.Actual)
	require.Contains(t, warning.Message, "-5.00")
}
