package purchasing

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

type unitDimension string

const (
	unitMass   unitDimension = "MASS"
	unitVolume unitDimension = "VOLUME"
	unitCount  unitDimension = "COUNT"
)

var explicitPurchaseUnit = regexp.MustCompile(`([0-9]+)\s*(mg|milligrams?|g|grams?|kg|kilograms?|ml|milliliters?|l|liters?|pcs?|pieces?|units?|dozen|dz)\b`)

func unitInfo(value string) (unitDimension, int32, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "mg", "milligram", "milligrams":
		return unitMass, -1, true // mg cannot be represented by the integer base-unit factor.
	case "g", "gram", "grams":
		return unitMass, 1, true
	case "kg", "kilogram", "kilograms":
		return unitMass, 1000, true
	case "ml", "milliliter", "milliliters":
		return unitVolume, 1, true
	case "l", "liter", "liters":
		return unitVolume, 1000, true
	case "pcs", "pc", "piece", "pieces", "unit", "units":
		return unitCount, 1, true
	case "dozen", "dz":
		return unitCount, 12, true
	default:
		return "", 0, false
	}
}

func purchaseUnitInfo(value string) (unitDimension, int32, bool, bool) {
	value = strings.ToLower(strings.TrimSpace(value))
	if dimension, factor, known := unitInfo(value); known {
		return dimension, factor, true, false
	}
	if match := explicitPurchaseUnit.FindStringSubmatchIndex(value); match != nil {
		if strings.IndexFunc(value[:match[0]], unicode.IsDigit) >= 0 || strings.IndexFunc(value[match[1]:], unicode.IsDigit) >= 0 {
			return "", 0, false, true
		}
		parts := explicitPurchaseUnit.FindStringSubmatch(value)
		quantity, err := strconv.ParseInt(parts[1], 10, 32)
		dimension, factor, known := unitInfo(parts[2])
		if err != nil || !known || factor <= 0 || quantity <= 0 || quantity*int64(factor) > int64(^uint32(0)>>1) {
			return "", 0, false, true
		}
		return dimension, int32(quantity * int64(factor)), true, false
	}
	var foundDimension unitDimension
	for _, token := range strings.FieldsFunc(strings.ToLower(value), func(r rune) bool { return !unicode.IsLetter(r) }) {
		dimension, factor, known := unitInfo(token)
		if !known || factor <= 0 {
			continue
		}
		if foundDimension != "" && foundDimension != dimension {
			return "", 0, false, true
		}
		foundDimension = dimension
	}
	if foundDimension == "" {
		return "", 0, false, false
	}
	return foundDimension, 0, true, false
}

// validPurchaseConversion accepts known units only when their dimensions and
// conversion factor match. A custom package name is bound to this SKU's base
// unit by the explicitly entered positive factor.
func validPurchaseConversion(purchaseUnit, stockUnit string, factor int32) bool {
	if factor <= 0 {
		return false
	}
	stockDimension, stockScale, stockKnown := unitInfo(stockUnit)
	if !stockKnown || stockScale <= 0 {
		return false
	}
	purchaseDimension, purchaseScale, purchaseKnown, ambiguous := purchaseUnitInfo(purchaseUnit)
	if ambiguous {
		return false
	}
	if !purchaseKnown {
		return strings.TrimSpace(purchaseUnit) != ""
	}
	if purchaseDimension != stockDimension {
		return false
	}
	if purchaseScale == 0 {
		return true // Explicit pack factors are scoped to the selected SKU.
	}
	if purchaseScale%stockScale != 0 {
		return false
	}
	return factor == purchaseScale/stockScale
}
