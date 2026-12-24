package purchasing

import (
	"context"

	gormdb "apiPos/internal/database/gorm"
	"github.com/google/uuid"
)

const (
	AttachmentGoodsReceipt    = "GOODS_RECEIPT"
	AttachmentSupplierInvoice = "SUPPLIER_INVOICE"
)

func (s *Service) validateAttachmentOwner(ctx context.Context, storeID uuid.UUID, ownerType string, ownerID uuid.UUID) error {
	switch ownerType {
	case AttachmentGoodsReceipt:
		var row gormdb.GoodsReceipt
		if err := s.db.WithContext(ctx).Where("store_id = ? AND id = ?", storeID, ownerID).First(&row).Error; err != nil {
			return lookupFailure("goods receipt not found", err)
		}
		if row.Status != ReceiptDraft && row.Status != ReceiptPosted {
			return failed("evidence can only be attached to an active receipt")
		}
	case AttachmentSupplierInvoice:
		var row gormdb.SupplierInvoice
		if err := s.db.WithContext(ctx).Where("store_id = ? AND id = ?", storeID, ownerID).First(&row).Error; err != nil {
			return lookupFailure("supplier invoice not found", err)
		}
		if row.Status != InvoiceDraft && row.Status != InvoicePosted {
			return failed("evidence can only be attached to an active invoice")
		}
	default:
		return invalid("unsupported purchasing attachment owner type")
	}
	return nil
}

func (s *Service) ValidateAttachmentOwner(ctx context.Context, storeID uuid.UUID, ownerType string, ownerID uuid.UUID) error {
	return s.validateAttachmentOwner(ctx, storeID, ownerType, ownerID)
}

func (s *Service) CreateAttachment(ctx context.Context, row *gormdb.PurchasingAttachment) error {
	if err := s.validateAttachmentOwner(ctx, row.StoreID, row.OwnerType, row.OwnerID); err != nil {
		return err
	}
	if err := s.db.WithContext(ctx).Create(row).Error; err != nil {
		return dbFailure("failed to save purchasing attachment", err)
	}
	return nil
}

func (s *Service) ListAttachments(ctx context.Context, storeID uuid.UUID, ownerType string, ownerID uuid.UUID) ([]gormdb.PurchasingAttachment, error) {
	if err := s.validateAttachmentOwner(ctx, storeID, ownerType, ownerID); err != nil {
		return nil, err
	}
	var rows []gormdb.PurchasingAttachment
	if err := s.db.WithContext(ctx).
		Where("store_id = ? AND owner_type = ? AND owner_id = ?", storeID, ownerType, ownerID).
		Order("created_at DESC, id DESC").
		Find(&rows).Error; err != nil {
		return nil, dbFailure("failed to list purchasing attachments", err)
	}
	return rows, nil
}
