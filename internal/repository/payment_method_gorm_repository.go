package repository

import (
	"context"
	"errors"

	gormdb "apiPos/internal/database/gorm"
	"gorm.io/gorm"
)

// PaymentMethodRepository stores the payment methods enabled per tenant.
type PaymentMethodRepository interface {
	ListByStoreID(ctx context.Context, storeID string) ([]gormdb.StorePaymentMethod, error)
	IsEnabled(ctx context.Context, storeID, code string) (bool, error)
	HasActiveGateway(ctx context.Context, storeID string) (bool, error)
}

type PaymentMethodRepo struct {
	*GormBase
}

func NewPaymentMethodRepository(db *gorm.DB) PaymentMethodRepository {
	return &PaymentMethodRepo{GormBase: NewGormBase(db)}
}

func (r *PaymentMethodRepo) ListByStoreID(ctx context.Context, storeID string) ([]gormdb.StorePaymentMethod, error) {
	var methods []gormdb.StorePaymentMethod
	err := r.WithContext(ctx).Where("store_id = ?", storeID).Order("code").Find(&methods).Error
	return methods, err
}

func (r *PaymentMethodRepo) IsEnabled(ctx context.Context, storeID, code string) (bool, error) {
	var method gormdb.StorePaymentMethod
	err := r.WithContext(ctx).Select("enabled").Where("store_id = ? AND code = ?", storeID, code).First(&method).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, nil
		}
		return false, err
	}
	return method.Enabled, nil
}

func (r *PaymentMethodRepo) HasActiveGateway(ctx context.Context, storeID string) (bool, error) {
	var count int64
	err := r.WithContext(ctx).Model(&gormdb.PaymentGatewayAccount{}).
		Where("store_id = ? AND active = TRUE AND enabled = TRUE AND connection_verified_at IS NOT NULL AND octet_length(encrypted_credentials) > 0", storeID).
		Count(&count).Error
	return count > 0, err
}
