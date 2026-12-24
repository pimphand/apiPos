package report

import (
	"context"
	"fmt"

	"github.com/shopspring/decimal"

	"apiPos/internal/accounting"
	"apiPos/internal/apperror"
	"apiPos/internal/repository"
)

// Validate runs all reconciliation checks for a store over a period (or as of
// a date). Warnings are data, never errors — the UI renders them as banners.
func (s *Service) Validate(ctx context.Context, storeID, startDate, endDate string) ([]ValidationWarning, error) {
	storeID, err := s.resolveStoreID(ctx, storeID)
	if err != nil {
		return nil, err
	}
	var warnings []ValidationWarning

	balances, err := s.repos.Acct.AccountBalances(ctx, storeID, startDate, endDate)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "failed to validate accounting balances", err)
	}
	warnings = append(warnings, s.validateBalances(balances)...)

	if endDate != "" {
		bsBalances, err := s.repos.Acct.AccountBalancesAsOf(ctx, storeID, endDate)
		if err != nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "failed to validate balance sheet", err)
		}
		assets, liabilitiesAndEquity := decimal.Zero, decimal.Zero
		for _, b := range bsBalances {
			switch b.AccountType {
			case accounting.AccountTypeAsset:
				assets = assets.Add(accountBalance(b))
			case accounting.AccountTypeLiability, accounting.AccountTypeEquity:
				liabilitiesAndEquity = liabilitiesAndEquity.Add(accountBalance(b))
			}
		}
		asOfBalances, err := s.repos.Acct.AccountBalances(ctx, storeID, "", endDate)
		if err != nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "failed to validate unclosed earnings", err)
		}
		liabilitiesAndEquity = liabilitiesAndEquity.Add(profitFromBalances(asOfBalances))
		if !assets.Equal(liabilitiesAndEquity) {
			warnings = append(warnings, ValidationWarning{
				Code: "BS_EQUATION", Severity: "ERROR",
				Message:  "Balance Sheet: Assets != Liabilities + Equity",
				Expected: assets.StringFixed(2), Actual: liabilitiesAndEquity.StringFixed(2),
			})
		}
	}

	var paidSales, saleJournals int64
	salesQuery := s.repos.DB().WithContext(ctx).Table("sales").Where("status = 'PAID'")
	journalsQuery := s.repos.DB().WithContext(ctx).Table("journal_entries").Where("entry_type = 'SALE' AND status = 'POSTED'")
	if storeID != "" {
		salesQuery = salesQuery.Where("store_id = ?", storeID)
		journalsQuery = journalsQuery.Where("store_id = ?", storeID)
	}
	if startDate != "" {
		salesQuery = salesQuery.Where("created_at >= ?", startDate)
		journalsQuery = journalsQuery.Where("entry_date >= ?", startDate)
	}
	if endDate != "" {
		salesQuery = salesQuery.Where("created_at < (?::date + INTERVAL '1 day')", endDate)
		journalsQuery = journalsQuery.Where("entry_date <= ?", endDate)
	}
	if err := salesQuery.Count(&paidSales).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "failed to count paid sales", err)
	}
	if err := journalsQuery.Count(&saleJournals).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "failed to count sale journals", err)
	}
	if paidSales != saleJournals {
		warnings = append(warnings, ValidationWarning{
			Code: "COMPLETENESS_SALE_JOURNAL", Severity: "WARN",
			Message:  "SALE journal count != PAID sales count",
			Expected: decimal.NewFromInt(paidSales).String(), Actual: decimal.NewFromInt(saleJournals).String(),
		})
	}

	var cashShifts struct {
		MismatchCount int64           `gorm:"column:mismatch_count"`
		Expected      decimal.Decimal `gorm:"column:expected_cash"`
		Actual        decimal.Decimal `gorm:"column:actual_cash"`
		Difference    decimal.Decimal `gorm:"column:difference"`
	}
	cashQuery := s.repos.DB().WithContext(ctx).Table("cashier_shifts").
		Select("COUNT(*) AS mismatch_count, COALESCE(SUM(expected_cash),0) AS expected_cash, COALESCE(SUM(actual_cash),0) AS actual_cash, COALESCE(SUM(cash_difference),0) AS difference").
		Where("status = 'CLOSED' AND ABS(cash_difference) >= 0.01")
	if storeID != "" {
		cashQuery = cashQuery.Where("store_id = ?", storeID)
	}
	if startDate != "" {
		cashQuery = cashQuery.Where("closed_at >= ?", startDate)
	}
	if endDate != "" {
		cashQuery = cashQuery.Where("closed_at < (?::date + INTERVAL '1 day')", endDate)
	}
	if err := cashQuery.Scan(&cashShifts).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "failed to reconcile cashier cash differences", err)
	}
	if warning := cashShiftWarning(cashShifts.MismatchCount, cashShifts.Expected, cashShifts.Actual, cashShifts.Difference); warning != nil {
		warnings = append(warnings, *warning)
	}

	var glInv decimal.Decimal
	for _, b := range balances {
		if b.Code == accounting.CodeInventory {
			glInv = decOrZero(b.TotalDebit).Sub(decOrZero(b.TotalCredit))
		}
	}
	stockQuery := s.repos.DB().WithContext(ctx).Raw(
		"SELECT COALESCE(SUM(CASE WHEN sku_values.product_id IS NULL THEN p.stock::numeric * p.cost_price::numeric ELSE sku_values.stock_value END), 0) FROM products p LEFT JOIN (SELECT product_id, SUM(CASE WHEN stock_tracking_mode = 'RECIPE' THEN 0 ELSE stock::numeric * cost_price::numeric END) AS stock_value FROM product_skus GROUP BY product_id) sku_values ON sku_values.product_id = p.id WHERE p.store_id IS NOT NULL")
	if storeID != "" {
		stockQuery = s.repos.DB().WithContext(ctx).Raw(
			"SELECT COALESCE(SUM(CASE WHEN sku_values.product_id IS NULL THEN p.stock::numeric * p.cost_price::numeric ELSE sku_values.stock_value END), 0) FROM products p LEFT JOIN (SELECT product_id, SUM(CASE WHEN stock_tracking_mode = 'RECIPE' THEN 0 ELSE stock::numeric * cost_price::numeric END) AS stock_value FROM product_skus WHERE store_id = ? GROUP BY product_id) sku_values ON sku_values.product_id = p.id WHERE p.store_id = ?", storeID, storeID)
	}
	var stockValue decimal.Decimal
	if err := stockQuery.Scan(&stockValue).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "failed to reconcile inventory value", err)
	}
	if !glInv.IsZero() && !stockValue.IsZero() {
		diff := glInv.Sub(stockValue).Abs()
		allow := stockValue.Mul(decimal.NewFromFloat(0.05))
		if diff.GreaterThan(allow) {
			warnings = append(warnings, ValidationWarning{
				Code: "INVENTORY_DRIFT", Severity: "WARN",
				Message:  "Inventory GL != stock * cost_price",
				Expected: stockValue.StringFixed(2), Actual: glInv.StringFixed(2),
			})
		}
	}
	return warnings, nil
}

func cashShiftWarning(count int64, expected, actual, difference decimal.Decimal) *ValidationWarning {
	if count == 0 {
		return nil
	}
	return &ValidationWarning{
		Code: "CASH_SHIFT_RECONCILIATION", Severity: "WARN",
		Message:  fmt.Sprintf("%d closed cashier shifts contain cash differences: %s", count, difference.StringFixed(2)),
		Expected: expected.StringFixed(2), Actual: actual.StringFixed(2),
	}
}

// accountBalanceByCode is a small helper for tests.
func accountBalanceByCode(balances []repository.AccountBalance, code string) (decimal.Decimal, bool) {
	for _, b := range balances {
		if b.Code == code {
			return accountBalance(b), true
		}
	}
	return decimal.Zero, false
}
