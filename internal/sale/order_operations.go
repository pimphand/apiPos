package sale

import (
	"context"
	"math"
	"strings"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"apiPos/internal/apperror"
	gormdb "apiPos/internal/database/gorm"
)

func (s *Service) MoveSaleTable(ctx context.Context, saleID, tableID, storeID string) (*gormdb.Sale, error) {
	if !isValidUUID(saleID) || !isValidUUID(tableID) || !isValidUUID(storeID) {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid sale, table, or store ID", nil)
	}
	var result gormdb.Sale
	err := s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND store_id = ?", saleID, storeID).First(&result).Error; err != nil {
			return apperror.Wrap(apperror.ErrNotFound, "Sale not found", nil)
		}
		if result.Status != StatusPending || result.OrderChannel != "DINE_IN" {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Only pending dine-in orders can be moved", nil)
		}
		var table gormdb.Table
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND store_id = ? AND is_active = TRUE", tableID, storeID).First(&table).Error; err != nil {
			return apperror.Wrap(apperror.ErrNotFound, "Active table not found in this store", nil)
		}
		result.TableID = &table.ID
		result.TableNo = table.Code
		if err := tx.Model(&gormdb.Sale{}).Where("id = ? AND store_id = ? AND status = ?", result.ID, storeID, StatusPending).
			Updates(map[string]any{"table_id": table.ID, "table_no": table.Code}).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to move order to table", err)
		}
		return nil
	})
	return &result, err
}

// MergePendingSales keeps the source sale as a cancelled audit record. Its item,
// inventory, and shift ledgers remain attributable through the shared group.
func (s *Service) MergePendingSales(ctx context.Context, targetID, sourceID, storeID, reason string) (*gormdb.Sale, error) {
	if !isValidUUID(targetID) || !isValidUUID(sourceID) || !isValidUUID(storeID) || targetID == sourceID {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid sale IDs", nil)
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Merge reason is required", nil)
	}
	var target gormdb.Sale
	err := s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		ids := []string{targetID, sourceID}
		if ids[0] > ids[1] {
			ids[0], ids[1] = ids[1], ids[0]
		}
		var locked []gormdb.Sale
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id IN ? AND store_id = ?", ids, storeID).Order("id").Find(&locked).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to lock orders", err)
		}
		if len(locked) != 2 {
			return apperror.Wrap(apperror.ErrNotFound, "Sale not found", nil)
		}
		byID := map[string]gormdb.Sale{locked[0].ID.String(): locked[0], locked[1].ID.String(): locked[1]}
		target = byID[targetID]
		source := byID[sourceID]
		if target.Status != StatusPending || source.Status != StatusPending {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Only pending orders can be merged", nil)
		}
		if target.StoreID != source.StoreID || target.OrderChannel != source.OrderChannel || target.DiscountType != source.DiscountType ||
			target.TaxRate != source.TaxRate || target.ServiceChargeRate != source.ServiceChargeRate ||
			target.ServiceChargeTaxable != source.ServiceChargeTaxable || !sameUUIDPtr(target.ShiftID, source.ShiftID) || target.CashierID != source.CashierID {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Orders must share a store, cashier shift, channel, and pricing rules", nil)
		}
		var targetItems, sourceItems []gormdb.SaleItem
		if err := tx.Where("sale_id = ?", target.ID).Order("id").Find(&targetItems).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to load target items", err)
		}
		if err := tx.Where("sale_id = ?", source.ID).Order("id").Find(&sourceItems).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to load source items", err)
		}
		if len(targetItems) == 0 || len(sourceItems) == 0 {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Orders must contain items", nil)
		}
		var paymentCount int64
		if err := tx.Model(&gormdb.Payment{}).Where("sale_id IN ?", []uuid.UUID{target.ID, source.ID}).Count(&paymentCount).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to check order payments", err)
		} else if paymentCount > 0 {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Orders with payments cannot be merged", nil)
		}

		combined := append(append([]gormdb.SaleItem(nil), targetItems...), sourceItems...)
		baseTarget, baseSource := itemBaseTotal(targetItems), itemBaseTotal(sourceItems)
		discountInput := target.Discount + source.Discount
		if target.DiscountType == "PERCENT" {
			p1, p2 := 0.0, 0.0
			if baseTarget > 0 {
				p1 = target.Discount / baseTarget * 100
			}
			if baseSource > 0 {
				p2 = source.Discount / baseSource * 100
			}
			if math.Abs(p1-p2) > 0.01 {
				return apperror.Wrap(apperror.ErrFailedPrecondition, "Percentage discounts must match before merging", nil)
			}
			discountInput = p1
		}
		totals, err := totalsFromSaleItems(combined, target, discountInput)
		if err != nil {
			return err
		}

		for _, item := range sourceItems {
			item.ID = uuid.Nil
			item.SaleID = target.ID
			if err := tx.Create(&item).Error; err != nil {
				return apperror.Wrap(apperror.ErrInternal, "Failed to merge order items", err)
			}
		}
		groupID := uuid.New()
		if target.OrderGroupID != nil {
			groupID = *target.OrderGroupID
		} else if source.OrderGroupID != nil {
			groupID = *source.OrderGroupID
		}
		if err := tx.Model(&gormdb.InventoryTransaction{}).Where("reference_type = ? AND reference_id = ? AND store_id = ?", "SALE", source.ID, storeID).
			Update("reference_id", target.ID).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to reassign inventory history", err)
		}
		if err := tx.Model(&gormdb.ShiftItem{}).Where("sale_id = ? AND store_id = ? AND direction = 'OUT'", source.ID, storeID).
			Update("sale_id", target.ID).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to reassign shift ledger", err)
		}
		if err := tx.Model(&gormdb.Sale{}).Where("id = ?", target.ID).Updates(map[string]any{
			"subtotal": totals.Subtotal, "discount": totals.Discount, "tax": totals.Tax,
			"service_charge": totals.ServiceCharge, "grand_total": totals.GrandTotal, "order_group_id": groupID,
		}).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to update merged order", err)
		}
		mergedInto := target.ID
		if err := tx.Model(&gormdb.Sale{}).Where("id = ?", source.ID).Updates(map[string]any{
			"status": StatusCancelled, "cancel_reason": reason, "parent_sale_id": mergedInto, "order_group_id": groupID,
		}).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to archive merged order", err)
		}
		target.Subtotal, target.Discount, target.Tax = totals.Subtotal, totals.Discount, totals.Tax
		target.ServiceCharge, target.GrandTotal, target.OrderGroupID = totals.ServiceCharge, totals.GrandTotal, &groupID
		return nil
	})
	return &target, err
}

type SplitItemInput struct {
	SaleItemID string
	Quantity   int32
}

func (s *Service) SplitPendingSale(ctx context.Context, saleID, storeID, cashierID string, selections []SplitItemInput) (*gormdb.Sale, error) {
	if !isValidUUID(saleID) || !isValidUUID(storeID) || !isValidUUID(cashierID) || len(selections) == 0 {
		return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Invalid split request", nil)
	}
	selection := map[uuid.UUID]int32{}
	for _, row := range selections {
		id, err := uuid.Parse(row.SaleItemID)
		if err != nil || row.Quantity <= 0 {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Split items require valid IDs and positive quantities", nil)
		}
		if _, exists := selection[id]; exists {
			return nil, apperror.Wrap(apperror.ErrInvalidRequest, "Each sale item can be selected once", nil)
		}
		selection[id] = row.Quantity
	}
	var child gormdb.Sale
	err := s.repos.DB().WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var parent gormdb.Sale
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND store_id = ?", saleID, storeID).First(&parent).Error; err != nil {
			return apperror.Wrap(apperror.ErrNotFound, "Sale not found", nil)
		}
		if parent.Status != StatusPending {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Only pending orders can be split", nil)
		}
		var items []gormdb.SaleItem
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("sale_id = ?", parent.ID).Order("id").Find(&items).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to load sale items", err)
		}
		var childItems []gormdb.SaleItem
		usedSelection := make(map[uuid.UUID]bool, len(selection))
		for i := range items {
			qty, ok := selection[items[i].ID]
			if !ok {
				continue
			}
			usedSelection[items[i].ID] = true
			if qty > items[i].Quantity {
				return apperror.Wrap(apperror.ErrInvalidRequest, "Split quantity exceeds the sale item quantity", nil)
			}
			item := items[i]
			splitDiscount, _ := decimal.NewFromFloat(item.Discount).Mul(decimal.NewFromInt(int64(qty))).Div(decimal.NewFromInt(int64(item.Quantity))).Round(2).Float64()
			item.ID = uuid.Nil
			item.Quantity = qty
			item.Discount = splitDiscount
			item.Subtotal, _ = decimal.NewFromFloat(item.UnitPrice).Mul(decimal.NewFromInt(int64(qty))).Sub(decimal.NewFromFloat(splitDiscount)).Round(2).Float64()
			childItems = append(childItems, item)
			items[i].Quantity -= qty
			if items[i].Quantity == 0 {
				if err := tx.Delete(&gormdb.SaleItem{}, "id = ?", items[i].ID).Error; err != nil {
					return apperror.Wrap(apperror.ErrInternal, "Failed to move split item", err)
				}
			} else {
				items[i].Discount = decimal.NewFromFloat(items[i].Discount).Sub(decimal.NewFromFloat(splitDiscount)).Round(2).InexactFloat64()
				items[i].Subtotal, _ = decimal.NewFromFloat(items[i].UnitPrice).Mul(decimal.NewFromInt(int64(items[i].Quantity))).Sub(decimal.NewFromFloat(items[i].Discount)).Round(2).Float64()
				if err := tx.Model(&gormdb.SaleItem{}).Where("id = ?", items[i].ID).Updates(map[string]any{"quantity": items[i].Quantity, "discount": items[i].Discount, "subtotal": items[i].Subtotal}).Error; err != nil {
					return apperror.Wrap(apperror.ErrInternal, "Failed to update split item", err)
				}
			}
		}
		if len(childItems) == 0 {
			return apperror.Wrap(apperror.ErrInvalidRequest, "Select at least one sale item", nil)
		}
		if len(usedSelection) != len(selection) {
			return apperror.Wrap(apperror.ErrInvalidRequest, "A selected item does not belong to this sale", nil)
		}
		var remainingItems []gormdb.SaleItem
		if err := tx.Where("sale_id = ?", parent.ID).Order("id").Find(&remainingItems).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to reload remaining items", err)
		}
		if len(remainingItems) == 0 {
			return apperror.Wrap(apperror.ErrFailedPrecondition, "Split must leave at least one item on the original order", nil)
		}
		originalBase := itemBaseTotal(append(append([]gormdb.SaleItem(nil), remainingItems...), childItems...))
		childBase := itemBaseTotal(childItems)
		discountRate := 0.0
		if originalBase > 0 {
			discountRate = parent.Discount / originalBase * 100
		}
		childDiscount, parentDiscount := 0.0, 0.0
		if parent.DiscountType == "PERCENT" {
			childDiscount, parentDiscount = discountRate, discountRate
		} else {
			childDiscount, _ = decimal.NewFromFloat(parent.Discount).Mul(decimal.NewFromFloat(childBase)).Div(decimal.NewFromFloat(originalBase)).Round(2).Float64()
			parentDiscount, _ = decimal.NewFromFloat(parent.Discount).Sub(decimal.NewFromFloat(childDiscount)).Round(2).Float64()
		}
		parentTotals, err := totalsFromSaleItems(remainingItems, parent, parentDiscount)
		if err != nil {
			return err
		}
		childTotals, err := totalsFromSaleItems(childItems, parent, childDiscount)
		if err != nil {
			return err
		}
		groupID := uuid.New()
		if parent.OrderGroupID != nil {
			groupID = *parent.OrderGroupID
		}
		child = parent
		child.ID = uuid.Nil
		child.InvoiceNumber = generateInvoiceNumber()
		child.ParentSaleID = &parent.ID
		child.OrderGroupID = &groupID
		child.CheckoutID = nil
		child.Subtotal, child.Discount, child.Tax = childTotals.Subtotal, childTotals.Discount, childTotals.Tax
		child.ServiceCharge, child.GrandTotal = childTotals.ServiceCharge, childTotals.GrandTotal
		child.Status = StatusPending
		createChild := tx
		if child.CustomerID == uuid.Nil {
			createChild = tx.Omit("CustomerID")
		}
		if err := createChild.Create(&child).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to create split order", err)
		}
		for _, item := range childItems {
			item.SaleID, item.StoreID = child.ID, child.StoreID
			if err := tx.Create(&item).Error; err != nil {
				return apperror.Wrap(apperror.ErrInternal, "Failed to create split order items", err)
			}
		}
		if err := tx.Model(&gormdb.Sale{}).Where("id = ?", parent.ID).Updates(map[string]any{
			"subtotal": parentTotals.Subtotal, "discount": parentTotals.Discount, "tax": parentTotals.Tax,
			"service_charge": parentTotals.ServiceCharge, "grand_total": parentTotals.GrandTotal, "order_group_id": groupID,
		}).Error; err != nil {
			return apperror.Wrap(apperror.ErrInternal, "Failed to update original order", err)
		}
		return nil
	})
	return &child, err
}

func itemBaseTotal(items []gormdb.SaleItem) float64 {
	total := decimal.Zero
	for _, item := range items {
		total = total.Add(decimal.NewFromFloat(item.UnitPrice).Mul(decimal.NewFromInt(int64(item.Quantity))).Sub(decimal.NewFromFloat(item.Discount)))
	}
	result, _ := total.Round(2).Float64()
	return result
}

func totalsFromSaleItems(items []gormdb.SaleItem, sale gormdb.Sale, discount float64) (SaleTotals, error) {
	inputs := make([]SaleItemInput, 0, len(items))
	for _, item := range items {
		inputs = append(inputs, SaleItemInput{UnitPrice: item.UnitPrice, Quantity: item.Quantity, Discount: item.Discount})
	}
	return ComputeSaleTotalsWithRules(inputs, discount, sale.DiscountType, 100, sale.TaxRate, sale.ServiceChargeRate, sale.ServiceChargeTaxable)
}

func sameUUIDPtr(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
