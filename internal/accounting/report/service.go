package report

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

	"apiPos/internal/accounting"
	"apiPos/internal/apperror"
	"apiPos/internal/auth"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/repository"
	"apiPos/pkg/timeutil"
)

// ValidationWarning is returned when a reconciliation check fails.
type ValidationWarning struct {
	Code        string
	Severity    string
	Message     string
	AccountCode string
	Expected    string
	Actual      string
}

// decOrZero parses a decimal string, returning zero on error.
func decOrZero(s string) decimal.Decimal {
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Zero
	}
	return d
}

// StatementLine is one row of a financial statement.
type StatementLine struct {
	AccountCode  string
	AccountName  string
	AccountType  string
	Debit        decimal.Decimal
	Credit       decimal.Decimal
	Balance      decimal.Decimal
	PriorBalance decimal.Decimal
	Delta        decimal.Decimal
	IsSubtotal   bool
	IsTotal      bool
}

// StatementResult holds a financial statement.
type StatementResult struct {
	Title        string
	StartDate    string
	EndDate      string
	Lines        []StatementLine
	TotalDebit   decimal.Decimal
	TotalCredit  decimal.Decimal
	TotalBalance decimal.Decimal
	Warnings     []ValidationWarning
	GeneratedAt  string
}

// LedgerResult holds a paginated general-ledger view for one account.
type LedgerResult struct {
	Lines          []LedgerLine
	TotalCount     int64
	Page           int32
	PerPage        int32
	RunningBalance decimal.Decimal
}

// LedgerLine is one general-ledger entry with running balance.
type LedgerLine struct {
	EntryDate   string
	EntryNumber string
	SourceType  string
	SourceID    string
	Debit       decimal.Decimal
	Credit      decimal.Decimal
	Balance     decimal.Decimal
	Memo        string
	EntryID     string
}

// Service implements the 7 financial statements over general_ledger.
type Service struct {
	repos   *repository.Repositories
	posting *accounting.PostingService
}

// NewService creates a new accounting statement Service.
func NewService(repos *repository.Repositories) *Service {
	return &Service{repos: repos, posting: accounting.NewPostingService(repos.DB())}
}

func (s *Service) db() *repository.Repositories { return s.repos }

// resolveStoreID returns the store to report on: explicit request value wins,
// otherwise the tenant scope from JWT claims (superadmin sees all).
func (s *Service) resolveStoreID(ctx context.Context, requested string) (string, error) {
	if claims, ok := auth.ClaimsFromContext(ctx); ok && claims != nil {
		if claims.StoreID != "" {
			if requested != "" && requested != claims.StoreID {
				return "", apperror.Wrap(apperror.ErrForbidden, "report store does not match authenticated store", nil)
			}
			return claims.StoreID, nil
		}
		if claims.RoleName != "superadmin" {
			return "", apperror.Wrap(apperror.ErrForbidden, "store-scoped user has no assigned store", nil)
		}
	}
	return requested, nil
}

// TrialBalance returns the trial balance for a period.
func (s *Service) TrialBalance(ctx context.Context, storeID, startDate, endDate string) (*StatementResult, error) {
	storeID, err := s.resolveStoreID(ctx, storeID)
	if err != nil {
		return nil, err
	}
	balances, err := s.repos.Acct.AccountBalances(ctx, storeID, startDate, endDate)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "failed to get trial balance", err)
	}
	result := &StatementResult{Title: "Trial Balance", StartDate: startDate, EndDate: endDate, GeneratedAt: timeutil.FormatDateTime(time.Now())}
	totalDr := decimal.Zero
	totalCr := decimal.Zero
	for _, b := range balances {
		dr := decOrZero(b.TotalDebit)
		cr := decOrZero(b.TotalCredit)
		var bal decimal.Decimal
		if b.NormalBalance == accounting.NormalBalanceDebit {
			bal = dr.Sub(cr)
		} else {
			bal = cr.Sub(dr)
		}
		if bal.IsZero() {
			continue
		}
		result.Lines = append(result.Lines, StatementLine{
			AccountCode: b.Code, AccountName: b.Name, AccountType: b.AccountType,
			Debit: dr, Credit: cr, Balance: bal,
		})
		totalDr = totalDr.Add(dr)
		totalCr = totalCr.Add(cr)
	}
	result.TotalDebit = totalDr
	result.TotalCredit = totalCr
	result.TotalBalance = totalDr.Sub(totalCr)
	result.Warnings = s.validateBalances(balances)
	return result, nil
}

// GeneralLedger returns paginated ledger lines for one account with a running balance.
func (s *Service) GeneralLedger(ctx context.Context, storeID, accountID, startDate, endDate string, page, perPage int32) (*LedgerResult, error) {
	storeID, err := s.resolveStoreID(ctx, storeID)
	if err != nil {
		return nil, err
	}
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}
	entries, total, err := s.repos.Acct.LedgerLines(ctx, storeID, accountID, startDate, endDate, page, perPage)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "failed to get general ledger", err)
	}
	var acc gormdb.ChartOfAccount
	accountQuery := s.repos.DB().WithContext(ctx).Where("id = ?", accountID)
	if storeID != "" {
		accountQuery = accountQuery.Where("store_id = ?", storeID)
	}
	if err := accountQuery.First(&acc).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrNotFound, "account not found", err)
	}
	running := decimal.Zero
	if startDate != "" {
		opening, err := s.repos.Acct.AccountBalancesAsOf(ctx, storeID, addDay(startDate, -1))
		if err != nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "failed to get ledger opening balance", err)
		}
		for _, b := range opening {
			if b.AccountID == acc.ID.String() {
				running = accountBalance(b)
				break
			}
		}
	}
	for previousPage := int32(1); previousPage < page; previousPage++ {
		previous, _, err := s.repos.Acct.LedgerLines(ctx, storeID, accountID, startDate, endDate, previousPage, perPage)
		if err != nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "failed to calculate ledger page balance", err)
		}
		for _, entry := range previous {
			running = running.Add(ledgerMovement(entry, acc.NormalBalance))
		}
	}
	result := &LedgerResult{TotalCount: total, Page: page, PerPage: perPage}
	for _, e := range entries {
		running = running.Add(ledgerMovement(e, acc.NormalBalance))
		srcID := ""
		if e.SourceID != nil {
			srcID = e.SourceID.String()
		}
		result.Lines = append(result.Lines, LedgerLine{
			EntryDate: e.EntryDate.Format("2006-01-02"), EntryNumber: e.EntryNumber,
			SourceType: e.SourceType, SourceID: srcID, Debit: e.Debit, Credit: e.Credit,
			Balance: running, Memo: e.Memo, EntryID: e.EntryID.String(),
		})
	}
	result.RunningBalance = running
	return result, nil
}

func ledgerMovement(entry gormdb.GeneralLedgerEntry, normalBalance string) decimal.Decimal {
	if normalBalance == accounting.NormalBalanceDebit {
		return entry.Debit.Sub(entry.Credit)
	}
	return entry.Credit.Sub(entry.Debit)
}

// GeneralJournal exports posted journal lines for one store and date range.
func (s *Service) GeneralJournal(ctx context.Context, storeID, startDate, endDate string) (*StatementResult, error) {
	storeID, err := s.resolveStoreID(ctx, storeID)
	if err != nil {
		return nil, err
	}
	result := &StatementResult{Title: "General Journal", StartDate: startDate, EndDate: endDate, GeneratedAt: timeutil.FormatDateTime(time.Now())}
	for page := int32(1); ; page++ {
		entries, total, err := s.repos.Acct.ListJournals(ctx, storeID, "", "POSTED", startDate, endDate, page, 100)
		if err != nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "failed to list journal entries", err)
		}
		for _, entry := range entries {
			lines, err := s.repos.Acct.GetJournalLines(ctx, entry.ID.String())
			if err != nil {
				return nil, apperror.Wrap(apperror.ErrInternal, "failed to load journal lines", err)
			}
			for _, line := range lines {
				var account gormdb.ChartOfAccount
				accountQuery := s.repos.DB().WithContext(ctx).Where("id = ?", line.AccountID)
				if storeID != "" {
					accountQuery = accountQuery.Where("store_id = ?", storeID)
				}
				if err := accountQuery.First(&account).Error; err != nil {
					return nil, apperror.Wrap(apperror.ErrInternal, "failed to load journal account", err)
				}
				result.Lines = append(result.Lines, StatementLine{
					AccountCode: account.Code,
					AccountName: entry.EntryNumber + " · " + account.Name + " · " + line.Memo,
					AccountType: entry.EntryType, Debit: line.Debit, Credit: line.Credit,
				})
				result.TotalDebit = result.TotalDebit.Add(line.Debit)
				result.TotalCredit = result.TotalCredit.Add(line.Credit)
			}
		}
		if int64(page*100) >= total || len(entries) == 0 {
			break
		}
	}
	result.TotalBalance = result.TotalDebit.Sub(result.TotalCredit)
	return result, nil
}

// IncomeStatement returns the profit-and-loss statement for a period.
func (s *Service) IncomeStatement(ctx context.Context, storeID, startDate, endDate string) (*StatementResult, error) {
	storeID, err := s.resolveStoreID(ctx, storeID)
	if err != nil {
		return nil, err
	}
	balances, err := s.repos.Acct.AccountBalancesExcludingClosing(ctx, storeID, startDate, endDate)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "failed to get income statement", err)
	}
	result := &StatementResult{Title: "Income Statement", StartDate: startDate, EndDate: endDate, GeneratedAt: timeutil.FormatDateTime(time.Now())}
	revTotal := decimal.Zero
	expTotal := decimal.Zero
	for _, b := range balances {
		if b.AccountType != accounting.AccountTypeRevenue && b.AccountType != accounting.AccountTypeExpense {
			continue
		}
		dr := decOrZero(b.TotalDebit)
		cr := decOrZero(b.TotalCredit)
		var bal decimal.Decimal
		if b.NormalBalance == accounting.NormalBalanceDebit {
			bal = dr.Sub(cr)
		} else {
			bal = cr.Sub(dr)
		}
		if bal.IsZero() {
			continue
		}
		isSub := false
		result.Lines = append(result.Lines, StatementLine{
			AccountCode: b.Code, AccountName: b.Name, AccountType: b.AccountType,
			Debit: dr, Credit: cr, Balance: bal, IsSubtotal: isSub,
		})
		if b.AccountType == accounting.AccountTypeRevenue {
			revTotal = revTotal.Add(bal)
		} else {
			expTotal = expTotal.Add(bal)
		}
	}
	net := revTotal.Sub(expTotal)
	result.TotalDebit = revTotal
	result.TotalCredit = expTotal
	result.TotalBalance = net
	// Net profit summary line.
	result.Lines = append(result.Lines, StatementLine{
		AccountName: "Net Profit", Balance: net, IsTotal: true,
	})
	result.Warnings = s.validateBalances(balances)
	return result, nil
}

// BalanceSheet returns the statement of financial position as-of a date.
func (s *Service) BalanceSheet(ctx context.Context, storeID, asOf string) (*StatementResult, error) {
	storeID, err := s.resolveStoreID(ctx, storeID)
	if err != nil {
		return nil, err
	}
	if asOf == "" {
		asOf = time.Now().Format("2006-01-02")
	}
	asOfDate, err := time.Parse("2006-01-02", asOf)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "invalid balance sheet date", err)
	}
	balances, err := s.repos.Acct.AccountBalancesAsOf(ctx, storeID, asOf)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "failed to get balance sheet", err)
	}
	result := &StatementResult{Title: "Balance Sheet", EndDate: asOf, GeneratedAt: timeutil.FormatDateTime(time.Now())}
	assets := decimal.Zero
	liab := decimal.Zero
	equity := decimal.Zero
	for _, b := range balances {
		if b.AccountType != accounting.AccountTypeAsset && b.AccountType != accounting.AccountTypeLiability && b.AccountType != accounting.AccountTypeEquity {
			continue
		}
		dr := decOrZero(b.TotalDebit)
		cr := decOrZero(b.TotalCredit)
		bal := accountBalance(b)
		if bal.IsZero() {
			continue
		}
		result.Lines = append(result.Lines, StatementLine{
			AccountCode: b.Code, AccountName: b.Name, AccountType: b.AccountType,
			Debit: dr, Credit: cr, Balance: bal,
		})
		switch b.AccountType {
		case accounting.AccountTypeAsset:
			assets = assets.Add(bal)
		case accounting.AccountTypeLiability:
			liab = liab.Add(bal)
		case accounting.AccountTypeEquity:
			equity = equity.Add(bal)
		}
	}

	yearStart := time.Date(asOfDate.Year(), time.January, 1, 0, 0, 0, 0, asOfDate.Location()).Format("2006-01-02")
	priorEnd := time.Date(asOfDate.Year(), time.January, 1, 0, 0, 0, 0, asOfDate.Location()).AddDate(0, 0, -1).Format("2006-01-02")
	priorBalances, err := s.repos.Acct.AccountBalancesAsOf(ctx, storeID, priorEnd)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "failed to get prior-year profit", err)
	}
	currentBalances, err := s.repos.Acct.AccountBalances(ctx, storeID, yearStart, asOf)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "failed to get current-year profit", err)
	}
	priorProfit := profitFromBalances(priorBalances)
	currentProfit := profitFromBalances(currentBalances)
	if !priorProfit.IsZero() {
		result.Lines = append(result.Lines, StatementLine{AccountName: "Unclosed Prior Earnings", Balance: priorProfit, IsSubtotal: true})
		equity = equity.Add(priorProfit)
	}
	if !currentProfit.IsZero() {
		result.Lines = append(result.Lines, StatementLine{AccountName: "Current Year Profit", Balance: currentProfit, IsSubtotal: true})
		equity = equity.Add(currentProfit)
	}
	result.TotalDebit = assets
	result.TotalCredit = liab.Add(equity)
	result.TotalBalance = assets.Sub(liab.Add(equity))
	if !result.TotalBalance.IsZero() {
		result.Warnings = append(result.Warnings, ValidationWarning{
			Code: "BS_EQUATION", Severity: "ERROR",
			Message:  "Balance Sheet: Assets != Liabilities + Equity",
			Expected: result.TotalDebit.StringFixed(2),
			Actual:   result.TotalCredit.StringFixed(2),
		})
	}
	return result, nil
}

func accountBalance(b repository.AccountBalance) decimal.Decimal {
	dr, cr := decOrZero(b.TotalDebit), decOrZero(b.TotalCredit)
	if b.NormalBalance == accounting.NormalBalanceDebit {
		return dr.Sub(cr)
	}
	return cr.Sub(dr)
}

func profitFromBalances(balances []repository.AccountBalance) decimal.Decimal {
	profit := decimal.Zero
	for _, b := range balances {
		if b.AccountType == accounting.AccountTypeRevenue {
			profit = profit.Add(accountBalance(b))
		} else if b.AccountType == accounting.AccountTypeExpense {
			profit = profit.Sub(accountBalance(b))
		}
	}
	return profit
}

// ChangesInEquity returns the statement of changes in equity for a period.
func (s *Service) ChangesInEquity(ctx context.Context, storeID, startDate, endDate string) (*StatementResult, error) {
	storeID, err := s.resolveStoreID(ctx, storeID)
	if err != nil {
		return nil, err
	}
	balances, err := s.repos.Acct.AccountBalancesExcludingClosing(ctx, storeID, startDate, endDate)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "failed to get changes in equity", err)
	}
	result := &StatementResult{Title: "Changes in Equity", StartDate: startDate, EndDate: endDate, GeneratedAt: timeutil.FormatDateTime(time.Now())}
	var beginning, profit, ending decimal.Decimal
	// Opening equity = all EQUITY balances before startDate.
	var opening []repository.AccountBalance
	if startDate != "" {
		prev := addDay(startDate, -1)
		opening, err = s.repos.Acct.AccountBalancesAsOf(ctx, storeID, prev)
		if err != nil {
			return nil, apperror.Wrap(apperror.ErrInternal, "failed to get opening equity", err)
		}
	}
	for _, b := range opening {
		if b.AccountType != accounting.AccountTypeEquity {
			continue
		}
		dr := decOrZero(b.TotalDebit)
		cr := decOrZero(b.TotalCredit)
		var bal decimal.Decimal
		if b.NormalBalance == accounting.NormalBalanceDebit {
			bal = dr.Sub(cr)
		} else {
			bal = cr.Sub(dr)
		}
		beginning = beginning.Add(bal)
	}
	beginning = beginning.Add(profitFromBalances(opening))
	for _, b := range balances {
		if b.AccountType == accounting.AccountTypeEquity {
			dr := decOrZero(b.TotalDebit)
			cr := decOrZero(b.TotalCredit)
			var bal decimal.Decimal
			if b.NormalBalance == accounting.NormalBalanceDebit {
				bal = dr.Sub(cr)
			} else {
				bal = cr.Sub(dr)
			}
			result.Lines = append(result.Lines, StatementLine{
				AccountCode: b.Code, AccountName: b.Name, AccountType: b.AccountType,
				Debit: dr, Credit: cr, Balance: bal,
			})
		} else if b.AccountType == accounting.AccountTypeRevenue || b.AccountType == accounting.AccountTypeExpense {
			dr := decOrZero(b.TotalDebit)
			cr := decOrZero(b.TotalCredit)
			var bal decimal.Decimal
			if b.NormalBalance == accounting.NormalBalanceDebit {
				bal = dr.Sub(cr)
			} else {
				bal = cr.Sub(dr)
			}
			if b.AccountType == accounting.AccountTypeRevenue {
				profit = profit.Add(bal)
			} else {
				profit = profit.Sub(bal)
			}
		}
	}
	// Ending equity includes all unclosed earnings as well as posted equity.
	all, err := s.repos.Acct.AccountBalancesAsOf(ctx, storeID, endDate)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "failed to get ending equity", err)
	}
	for _, b := range all {
		if b.AccountType == accounting.AccountTypeEquity {
			ending = ending.Add(accountBalance(b))
		}
	}
	ending = ending.Add(profitFromBalances(all))
	result.TotalBalance = ending
	result.Lines = append(result.Lines,
		StatementLine{AccountName: "Beginning Equity", Balance: beginning, IsSubtotal: true},
		StatementLine{AccountName: "Net Profit / (Loss)", Balance: profit, IsSubtotal: true},
		StatementLine{AccountName: "Ending Equity", Balance: ending, IsTotal: true},
	)
	return result, nil
}

// CashFlow returns the indirect cash-flow statement for a period.
func (s *Service) CashFlow(ctx context.Context, storeID, startDate, endDate string) (*StatementResult, error) {
	storeID, err := s.resolveStoreID(ctx, storeID)
	if err != nil {
		return nil, err
	}
	balances, err := s.repos.Acct.AccountBalancesExcludingClosing(ctx, storeID, startDate, endDate)
	if err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "failed to get cash flow", err)
	}
	operating, investing, financing, cashDelta := cashFlowTotals(balances)

	result := &StatementResult{Title: "Cash Flow Statement", StartDate: startDate, EndDate: endDate, GeneratedAt: timeutil.FormatDateTime(time.Now())}
	result.Lines = []StatementLine{
		{AccountName: "Net Cash from Operating", Balance: operating, IsTotal: true},
		{AccountName: "Net Cash from Investing", Balance: investing, IsTotal: true},
		{AccountName: "Net Cash from Financing", Balance: financing, IsTotal: true},
		{AccountName: "Net Change in Cash", Balance: cashDelta, IsTotal: true},
	}
	if !operating.Add(investing).Add(financing).Equal(cashDelta) {
		result.Warnings = append(result.Warnings, ValidationWarning{
			Code: "CASH_FLOW_RECONCILIATION", Severity: "WARN",
			Message:  "Cash flow categories do not reconcile to cash-equivalent account movement",
			Expected: cashDelta.StringFixed(2), Actual: operating.Add(investing).Add(financing).StringFixed(2),
		})
	}
	result.TotalBalance = cashDelta
	return result, nil
}

func cashFlowClass(b repository.AccountBalance) string {
	if b.AccountType == accounting.AccountTypeRevenue || b.AccountType == accounting.AccountTypeExpense {
		return "OPERATING"
	}
	switch b.Code {
	case accounting.CodeInputVAT, accounting.CodeReceivables, accounting.CodeSupplierAdvances,
		accounting.CodeInventory, accounting.CodePayables, accounting.CodeTaxPayable, accounting.CodeGRNI:
		return "OPERATING"
	}
	if b.AccountType == accounting.AccountTypeAsset {
		return "INVESTING"
	}
	if b.AccountType == accounting.AccountTypeLiability || b.AccountType == accounting.AccountTypeEquity {
		return "FINANCING"
	}
	return "OPERATING"
}

func cashFlowTotals(balances []repository.AccountBalance) (operating, investing, financing, cashDelta decimal.Decimal) {
	for _, b := range balances {
		movement := decOrZero(b.TotalDebit).Sub(decOrZero(b.TotalCredit))
		if b.IsCashEquiv {
			cashDelta = cashDelta.Add(movement)
			continue
		}
		cashEffect := movement.Neg()
		switch cashFlowClass(b) {
		case "INVESTING":
			investing = investing.Add(cashEffect)
		case "FINANCING":
			financing = financing.Add(cashEffect)
		default:
			operating = operating.Add(cashEffect)
		}
	}
	return operating, investing, financing, cashDelta
}

func (s *Service) validateBalances(balances []repository.AccountBalance) []ValidationWarning {
	var totalDr, totalCr decimal.Decimal
	for _, b := range balances {
		dr := decOrZero(b.TotalDebit)
		cr := decOrZero(b.TotalCredit)
		bal := dr.Sub(cr)
		if bal.IsZero() {
			continue
		}
		totalDr = totalDr.Add(dr)
		totalCr = totalCr.Add(cr)
	}
	if !totalDr.Equal(totalCr) {
		return []ValidationWarning{{
			Code: "TB_IMBALANCE", Severity: "ERROR",
			Message:  "Trial Balance: total debit != total credit",
			Expected: totalDr.StringFixed(2), Actual: totalCr.StringFixed(2),
		}}
	}
	return nil
}

func addDay(dateStr string, days int) string {
	t, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		return dateStr
	}
	return t.AddDate(0, 0, days).Format("2006-01-02")
}
