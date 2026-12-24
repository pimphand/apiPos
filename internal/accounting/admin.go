package accounting

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/repository"
)

// AdminService handles manual journals, account CRUD, and period management.
type AdminService struct {
	repos *repository.Repositories
	post  *PostingService
}

// NewAdminService creates a new AdminService.
func NewAdminService(repos *repository.Repositories) *AdminService {
	return &AdminService{repos: repos, post: NewPostingService(repos.DB())}
}

// CreateAccount creates a new chart-of-accounts entry.
func (s *AdminService) CreateAccount(ctx context.Context, input CreateAccountInput) (*gormdb.ChartOfAccount, error) {
	storeID := input.StoreID
	if storeID == uuid.Nil {
		// Store scope comes from JWT — but GORM callback will set store_id.
		// For direct calls (tests) the caller passes storeID explicitly.
		storeID = input.StoreID
	}
	acc := &gormdb.ChartOfAccount{
		StoreID: storeID, Code: input.Code, Name: input.Name,
		AccountType: input.AccountType, NormalBalance: input.NormalBalance,
		IsCashEquiv: input.IsCashEquiv, IsActive: input.IsActive,
	}
	if input.ParentID != nil && *input.ParentID != uuid.Nil {
		acc.ParentID = input.ParentID
	}
	if err := s.repos.Acct.CreateAccount(ctx, acc); err != nil {
		return nil, err
	}
	return acc, nil
}

// CreateAccountInput holds parameters for CreateAccount.
type CreateAccountInput struct {
	StoreID       uuid.UUID
	Code          string
	Name          string
	AccountType   string
	NormalBalance string
	ParentID      *uuid.UUID
	IsCashEquiv   bool
	IsActive      bool
}

// CreateManualJournal creates a DRAFT manual journal.
func (s *AdminService) CreateManualJournal(ctx context.Context, storeID uuid.UUID, date time.Time, description string, lines []LineInput, createdBy uuid.UUID) (*gormdb.JournalEntry, error) {
	period, err := s.post.ResolvePeriod(ctx, s.repos.DB().WithContext(ctx), storeID, date)
	if err != nil {
		return nil, err
	}
	entryNumber, err := s.post.NextEntryNumber(ctx, s.repos.DB().WithContext(ctx), storeID, date)
	if err != nil {
		return nil, err
	}
	entry := &gormdb.JournalEntry{
		StoreID: storeID, PeriodID: period.ID, EntryNumber: entryNumber,
		EntryDate: date, EntryType: EntryTypeManual, SourceType: SourceTypeManual,
		IdempotencyKey: "MANUAL:" + uuid.NewString(),
		Description:    description, Status: JournalStatusDraft,
		CreatedBy: &createdBy,
	}
	if err := s.repos.DB().WithContext(ctx).Create(entry).Error; err != nil {
		return nil, err
	}
	for _, l := range lines {
		accountID, err := GetAccountID(ctx, s.repos.DB().WithContext(ctx), storeID, l.AccountCode)
		if err != nil {
			return nil, err
		}
		if err := s.repos.DB().WithContext(ctx).Create(&gormdb.JournalLine{
			StoreID: storeID, EntryID: entry.ID, AccountID: accountID,
			Debit: l.Debit.Round(2), Credit: l.Credit.Round(2), Memo: l.Memo,
		}).Error; err != nil {
			return nil, err
		}
	}
	return entry, nil
}

// PostJournal transitions a DRAFT journal to POSTED (balance is enforced by
// the DB trigger and re-checked service-side).
func (s *AdminService) PostJournal(ctx context.Context, entryID uuid.UUID) (*gormdb.JournalEntry, error) {
	var result *gormdb.JournalEntry
	err := s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var entry gormdb.JournalEntry
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", entryID).First(&entry).Error; err != nil {
			return err
		}
		if entry.Status == JournalStatusPosted {
			result = &entry
			return nil
		}
		if entry.Status != JournalStatusDraft {
			return gorm.ErrRecordNotFound
		}
		var period gormdb.AccountingPeriod
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND store_id = ?", entry.PeriodID, entry.StoreID).First(&period).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "failed to load journal period", err)
		}
		if period.Status != PeriodStatusOpen {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "accounting period is closed", nil)
		}
		var lines []gormdb.JournalLine
		if err := tx.Where("entry_id = ?", entryID).Find(&lines).Error; err != nil {
			return err
		}
		var dr, cr decimal.Decimal
		for _, line := range lines {
			dr = dr.Add(line.Debit)
			cr = cr.Add(line.Credit)
		}
		if !dr.Equal(cr) {
			return gorm.ErrRecordNotFound
		}
		now := time.Now()
		entry.Status = JournalStatusPosted
		entry.PostedAt = &now
		if err := tx.Save(&entry).Error; err != nil {
			return err
		}
		result = &entry
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ReverseJournal reverses a POSTED journal (idempotent).
func (s *AdminService) ReverseJournal(ctx context.Context, entryID uuid.UUID, reason string, date time.Time, createdBy uuid.UUID) (*gormdb.JournalEntry, error) {
	var reversal *gormdb.JournalEntry
	err := s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var orig gormdb.JournalEntry
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", entryID).First(&orig).Error; err != nil {
			return err
		}
		if orig.Status != JournalStatusPosted {
			return gorm.ErrRecordNotFound
		}
		var err error
		reversal, err = s.post.PostReversal(ctx, tx, &orig, reason, date)
		return err
	})
	if err != nil {
		return nil, err
	}
	return reversal, nil
}

// CreatePeriod creates an accounting period (or returns the existing one).
func (s *AdminService) CreatePeriod(ctx context.Context, storeID uuid.UUID, periodName, startDate, endDate string) (*gormdb.AccountingPeriod, error) {
	start, err := time.Parse("2006-01-02", startDate)
	if err != nil {
		return nil, err
	}
	end, err := time.Parse("2006-01-02", endDate)
	if err != nil {
		return nil, err
	}
	var existing gormdb.AccountingPeriod
	if err := s.repos.DB().WithContext(ctx).
		Where("store_id = ? AND period_name = ?", storeID, periodName).
		First(&existing).Error; err == nil {
		return &existing, nil
	}
	p := &gormdb.AccountingPeriod{
		StoreID: storeID, PeriodName: periodName,
		StartDate: start, EndDate: end, Status: PeriodStatusOpen,
	}
	if err := s.repos.Acct.CreatePeriod(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

// ClosePeriod closes a period (idempotent).
func (s *AdminService) ClosePeriod(ctx context.Context, storeID, periodID, closedBy uuid.UUID) (*gormdb.AccountingPeriod, error) {
	var result *gormdb.AccountingPeriod
	err := s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		query := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", periodID)
		if storeID != uuid.Nil {
			query = query.Where("store_id = ?", storeID)
		}
		var period gormdb.AccountingPeriod
		if err := query.First(&period).Error; err != nil {
			return err
		}
		if period.Status == PeriodStatusClosed {
			result = &period
			return nil
		}

		var balances []repository.AccountBalance
		if err := tx.Table("general_ledger gl").
			Select("gl.account_id, a.code, a.name, a.account_type, a.normal_balance, COALESCE(SUM(gl.debit),0)::text AS total_debit, COALESCE(SUM(gl.credit),0)::text AS total_credit").
			Joins("JOIN chart_of_accounts a ON a.id = gl.account_id").
			Where("gl.store_id = ? AND gl.entry_date >= ? AND gl.entry_date <= ?", period.StoreID, period.StartDate, period.EndDate).
			Group("gl.account_id, a.code, a.name, a.account_type, a.normal_balance").
			Order("a.code ASC").Scan(&balances).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "failed to calculate period profit", err)
		}
		lines := closingJournalLines(balances)
		if len(lines) > 0 {
			periodID := period.ID
			if _, err := s.post.PostJournal(ctx, tx, PostParams{
				StoreID: period.StoreID, PeriodID: &periodID, Date: period.EndDate,
				EntryType: EntryTypeClosing, SourceType: SourceTypeManual,
				IdempotencyKey: "CLOSE:" + period.ID.String(), Description: "Close accounting period " + period.PeriodName,
				Lines: lines, CreatedBy: optionalUUID(closedBy),
			}); err != nil {
				return err
			}
		}

		now := time.Now()
		period.Status = PeriodStatusClosed
		period.ClosedAt = &now
		period.ClosedBy = optionalUUID(closedBy)
		if err := tx.Save(&period).Error; err != nil {
			return err
		}
		result = &period
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func optionalUUID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

func closingJournalLines(balances []repository.AccountBalance) []LineInput {
	lines := make([]LineInput, 0, len(balances)+1)
	profit := decimal.Zero
	for _, balance := range balances {
		if balance.AccountType != AccountTypeRevenue && balance.AccountType != AccountTypeExpense {
			continue
		}
		debit, _ := decimal.NewFromString(balance.TotalDebit)
		credit, _ := decimal.NewFromString(balance.TotalCredit)
		if balance.AccountType == AccountTypeRevenue {
			amount := credit.Sub(debit)
			profit = profit.Add(amount)
			if amount.IsPositive() {
				lines = append(lines, LineInput{AccountCode: balance.Code, Debit: amount, Memo: "close revenue"})
			} else if amount.IsNegative() {
				lines = append(lines, LineInput{AccountCode: balance.Code, Credit: amount.Abs(), Memo: "close contra revenue"})
			}
			continue
		}
		amount := debit.Sub(credit)
		profit = profit.Sub(amount)
		if amount.IsPositive() {
			lines = append(lines, LineInput{AccountCode: balance.Code, Credit: amount, Memo: "close expense"})
		} else if amount.IsNegative() {
			lines = append(lines, LineInput{AccountCode: balance.Code, Debit: amount.Abs(), Memo: "close contra expense"})
		}
	}
	if profit.IsPositive() {
		lines = append(lines, LineInput{AccountCode: CodeRetainedEarnings, Credit: profit, Memo: "period profit"})
	} else if profit.IsNegative() {
		lines = append(lines, LineInput{AccountCode: CodeRetainedEarnings, Debit: profit.Abs(), Memo: "period loss"})
	}
	return lines
}

// BackfillOpeningBalance ensures an OPENING journal exists for a store.
// Safe to call repeatedly (idempotent via the opening key).
func (s *AdminService) BackfillOpeningBalance(ctx context.Context, storeID uuid.UUID, asOf time.Time) (*gormdb.JournalEntry, error) {
	// Inventory opening = SUM(products.stock * cost_price) at seed time.
	var invValue decimal.Decimal
	err := s.repos.DB().WithContext(ctx).Raw(
		"SELECT COALESCE(SUM(CASE WHEN sku_values.product_id IS NULL THEN p.stock::numeric * p.cost_price::numeric ELSE sku_values.stock_value END), 0) FROM products p LEFT JOIN (SELECT product_id, SUM(CASE WHEN stock_tracking_mode = 'RECIPE' THEN 0 ELSE stock::numeric * cost_price::numeric END) AS stock_value FROM product_skus WHERE store_id = ? GROUP BY product_id) sku_values ON sku_values.product_id = p.id WHERE p.store_id = ?",
		storeID, storeID).Scan(&invValue).Error
	if err != nil {
		return nil, err
	}
	if invValue.IsZero() {
		return nil, nil
	}
	key := "OPENING:" + storeID.String() + ":" + asOf.Format("2006-01-02")
	return s.post.PostJournal(ctx, s.repos.DB().WithContext(ctx), PostParams{
		StoreID: storeID, Date: asOf,
		EntryType:      EntryTypeOpening,
		SourceType:     SourceTypeManual,
		IdempotencyKey: key,
		Description:    "Opening balance for " + storeID.String(),
		Lines: []LineInput{
			{AccountCode: CodeInventory, Debit: invValue.Round(2), Memo: "opening inventory"},
			{AccountCode: CodeOwnerCapital, Credit: invValue.Round(2), Memo: "opening capital"},
		},
	})
}
