package repository

import (
	"context"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	gormdb "apiPos/internal/database/gorm"
)

// SettingsRepository defines the interface for per-store settings operations
type SettingsRepository interface {
	GetByStoreID(ctx context.Context, storeID string) (*gormdb.StoreSetting, error)
	// Upsert inserts the settings row or updates it when a row for the same
	// store already exists (store_id is the primary key).
	Upsert(ctx context.Context, setting *gormdb.StoreSetting) error
	UpsertWithPaymentMethods(ctx context.Context, setting *gormdb.StoreSetting, methods []gormdb.StorePaymentMethod) error
}

// SettingsRepo implements SettingsRepository using GORM
type SettingsRepo struct {
	*GormBase
}

// NewSettingsRepository creates a new SettingsRepo
func NewSettingsRepository(db *gorm.DB) SettingsRepository {
	return &SettingsRepo{GormBase: NewGormBase(db)}
}

// GetByStoreID gets the settings row for a store
func (r *SettingsRepo) GetByStoreID(ctx context.Context, storeID string) (*gormdb.StoreSetting, error) {
	var setting gormdb.StoreSetting
	err := r.WithContext(ctx).Where("store_id = ?", storeID).Limit(1).Find(&setting).Error
	if err != nil {
		return nil, err
	}
	if setting.StoreID == uuid.Nil {
		return nil, gorm.ErrRecordNotFound
	}
	return &setting, nil
}

// Upsert inserts or updates the settings row for the store
func (r *SettingsRepo) Upsert(ctx context.Context, setting *gormdb.StoreSetting) error {
	return r.upsert(ctx, setting, nil)
}

func (r *SettingsRepo) UpsertWithPaymentMethods(ctx context.Context, setting *gormdb.StoreSetting, methods []gormdb.StorePaymentMethod) error {
	return r.upsert(ctx, setting, methods)
}

func (r *SettingsRepo) upsert(ctx context.Context, setting *gormdb.StoreSetting, methods []gormdb.StorePaymentMethod) error {
	cols := []string{
		"tax_rate",
		"service_charge_rate",
		"service_charge_taxable",
		"max_discount_rate",
		"receipt_header",
		"receipt_footer",
		"receipt_footer_align",
		"show_store_name",
		"show_store_contact",
		"show_cashier",
		"show_customer",
		"show_item_sku",
		"show_item_barcode",
		"show_discount",
		"show_tax",
		"show_payment",
		"show_change",
		"show_kitchen_print",
		"self_order_enabled",
		"updated_by",
		"updated_at",
	}
	return r.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "store_id"}},
			DoUpdates: clause.AssignmentColumns(cols),
		}).Create(setting).Error; err != nil {
			return err
		}
		if methods == nil {
			return nil
		}
		if err := tx.Where("store_id = ?", setting.StoreID).Delete(&gormdb.StorePaymentMethod{}).Error; err != nil {
			return err
		}
		if len(methods) == 0 {
			return nil
		}
		for _, method := range methods {
			// Map inserts preserve false instead of applying the model's default:true.
			row := map[string]interface{}{
				"store_id":   method.StoreID,
				"code":       method.Code,
				"enabled":    method.Enabled,
				"account_id": method.AccountID,
			}
			if err := tx.Model(&gormdb.StorePaymentMethod{}).Create(row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
