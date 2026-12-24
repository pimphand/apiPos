package expense

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"apiPos/internal/accounting"
	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
	"apiPos/internal/repository"
)

type Service struct {
	db      *gorm.DB
	posting *accounting.PostingService
}

func NewService(repos *repository.Repositories, posting *accounting.PostingService) *Service {
	return &Service{db: repos.DB(), posting: posting}
}

type RecordParams struct {
	StoreID          uuid.UUID
	CreatedBy        *uuid.UUID
	ExpenseAccountID uuid.UUID
	PaymentAccountID uuid.UUID
	Amount           decimal.Decimal
	Description      string
	Vendor           string
	Reference        string
	ProofURL         string
	PaidAt           time.Time
}

func (s *Service) Record(ctx context.Context, params RecordParams) (*gormdb.Expense, error) {
	if params.StoreID == uuid.Nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "expense store is required", nil)
	}
	params.Amount = params.Amount.Round(2)
	if params.Amount.LessThanOrEqual(decimal.Zero) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "expense amount must be greater than zero", nil)
	}
	params.Description = strings.TrimSpace(params.Description)
	if params.Description == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "expense description is required", nil)
	}
	if len(params.Description) > 1000 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "expense description is too long", nil)
	}
	params.Vendor = strings.TrimSpace(params.Vendor)
	params.Reference = strings.TrimSpace(params.Reference)
	if len(params.Vendor) > 150 || len(params.Reference) > 100 || len(params.ProofURL) > 2048 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "expense vendor, reference or proof URL is too long", nil)
	}
	if params.ProofURL != "" {
		proof, err := url.ParseRequestURI(params.ProofURL)
		if err != nil || (proof.Scheme != "https" && proof.Scheme != "http") || proof.Host == "" {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "proof URL must use HTTP or HTTPS", err)
		}
	}
	if params.PaidAt.IsZero() {
		params.PaidAt = time.Now()
	}

	var result *gormdb.Expense
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var expenseAccount, paymentAccount gormdb.ChartOfAccount
		if err := tx.Where("store_id = ? AND id = ? AND account_type = ? AND is_active = TRUE", params.StoreID, params.ExpenseAccountID, accounting.AccountTypeExpense).First(&expenseAccount).Error; err != nil {
			return apperror.Wrap(apperror.ErrInvalidRequest, "invalid expense category account", err)
		}
		if err := tx.Where("store_id = ? AND id = ? AND account_type = ? AND is_cash_equiv = TRUE AND is_active = TRUE", params.StoreID, params.PaymentAccountID, accounting.AccountTypeAsset).First(&paymentAccount).Error; err != nil {
			return apperror.Wrap(apperror.ErrInvalidRequest, "invalid cash or bank account", err)
		}

		id := uuid.New()
		journal, err := s.posting.PostJournal(ctx, tx, accounting.PostParams{
			StoreID: params.StoreID, Date: params.PaidAt, EntryType: accounting.EntryTypeExpense,
			SourceType: accounting.SourceTypeExpense, SourceID: &id,
			IdempotencyKey: "EXPENSE:" + id.String(), Description: params.Description,
			CreatedBy: params.CreatedBy,
			Lines: []accounting.LineInput{
				{AccountCode: expenseAccount.Code, Debit: params.Amount.Round(2), Memo: params.Description},
				{AccountCode: paymentAccount.Code, Credit: params.Amount.Round(2), Memo: "expense payment"},
			},
		})
		if err != nil {
			return err
		}
		expense := &gormdb.Expense{
			ID: id, StoreID: params.StoreID, ExpenseAccountID: expenseAccount.ID,
			PaymentAccountID: paymentAccount.ID, Amount: params.Amount,
			Description: params.Description, Vendor: params.Vendor, Reference: params.Reference,
			ProofURL: params.ProofURL, Status: "PAID", PaidAt: params.PaidAt,
			JournalEntryID: journal.ID, CreatedBy: params.CreatedBy,
		}
		if err := tx.Create(expense).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "failed to record expense", err)
		}
		result = expense
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

type ListResult struct {
	Items []ListItem
	Total int64
}

type ListItem struct {
	Expense        gormdb.Expense
	ExpenseAccount string
	PaymentAccount string
}

func (s *Service) List(ctx context.Context, storeID uuid.UUID, startDate, endDate string, page, perPage int32) (*ListResult, error) {
	if page <= 0 {
		page = 1
	}
	if perPage <= 0 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}
	query := s.db.WithContext(ctx).Table("expenses e").
		Select("e.*, ea.name AS expense_account, pa.name AS payment_account").
		Joins("JOIN chart_of_accounts ea ON ea.id = e.expense_account_id AND ea.store_id = e.store_id").
		Joins("JOIN chart_of_accounts pa ON pa.id = e.payment_account_id AND pa.store_id = e.store_id")
	if storeID != uuid.Nil {
		query = query.Where("e.store_id = ?", storeID)
	}
	if startDate != "" {
		query = query.Where("e.paid_at >= ?", startDate)
	}
	if endDate != "" {
		query = query.Where("e.paid_at < (?::date + INTERVAL '1 day')", endDate)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "failed to count expenses", err)
	}
	var rows []struct {
		gormdb.Expense
		ExpenseAccount string
		PaymentAccount string
	}
	if err := query.Order("e.paid_at DESC, e.id DESC").Offset(int((page - 1) * perPage)).Limit(int(perPage)).Scan(&rows).Error; err != nil {
		return nil, apperror.Wrap(apperror.ErrInternal, "failed to list expenses", err)
	}
	items := make([]ListItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, ListItem{Expense: row.Expense, ExpenseAccount: row.ExpenseAccount, PaymentAccount: row.PaymentAccount})
	}
	return &ListResult{Items: items, Total: total}, nil
}

func (s *Service) Void(ctx context.Context, storeID, expenseID uuid.UUID, voidedBy *uuid.UUID) (*gormdb.Expense, error) {
	if storeID == uuid.Nil {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "expense store is required", nil)
	}
	var result *gormdb.Expense
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var item gormdb.Expense
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("store_id = ? AND id = ?", storeID, expenseID).First(&item).Error; err != nil {
			return apperror.Wrap(apperror.ErrNotFound, "expense not found", err)
		}
		if item.Status == "VOID" {
			result = &item
			return nil
		}
		var journal gormdb.JournalEntry
		if err := tx.Where("store_id = ? AND id = ?", storeID, item.JournalEntryID).First(&journal).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "expense journal not found", err)
		}
		if _, err := s.posting.PostReversal(ctx, tx, &journal, "Void expense: "+item.Description, time.Now()); err != nil {
			return err
		}
		item.Status = "VOID"
		if err := tx.Save(&item).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "failed to void expense", err)
		}
		result = &item
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
