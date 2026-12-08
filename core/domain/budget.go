package domain

import "math"

type BudgetTotals struct {
	Subtotal       float64
	Discount       float64
	FinalValue     float64
	LaborValue     float64
	MaterialsValue float64
}

// RoundToCents rounds a monetary value to whole cents (2 decimal places).
// Monetary values stay float64 in the domain and in the Supabase contract
// (BudgetItem/BudgetEstimate fields and the budgets table columns), so a
// migration to integer cents would rewrite the domain, the persistence
// contract and stored data. Rounding at every authoritative calculation
// point instead keeps every stored and displayed total exact to the cent:
// each line and each accumulated total is rounded, and the final value is
// computed from the already-rounded subtotal and discount, so the displayed
// arithmetic (subtotal - discount = final, labor + materials = subtotal)
// always closes.
func RoundToCents(value float64) float64 {
	return math.Round(value*100) / 100
}

// BudgetLineTotal mirrors the quantity × unit-price calculation in the current form.
func BudgetLineTotal(quantity, unitPrice float64) float64 {
	return RoundToCents(numberOrZero(quantity) * numberOrZero(unitPrice))
}

// CalculateBudgetTotals mirrors the current UI and Supabase column split:
// service lines count as labor; parts and materials count as materials.
// Every line is rounded to cents before accumulating, every accumulated
// total is rounded again (a sum of cent-exact floats can still carry binary
// noise, e.g. 0.1+0.2), and the final value is derived from the rounded
// subtotal and discount.
func CalculateBudgetTotals(items []BudgetItem, discount float64) BudgetTotals {
	var totals BudgetTotals
	for _, item := range items {
		line := RoundToCents(numberOrZero(item.TotalPrice))
		totals.Subtotal += line
		if item.Category == BudgetItemService {
			totals.LaborValue += line
		} else {
			totals.MaterialsValue += line
		}
	}
	totals.Subtotal = RoundToCents(totals.Subtotal)
	totals.LaborValue = RoundToCents(totals.LaborValue)
	totals.MaterialsValue = RoundToCents(totals.MaterialsValue)
	totals.Discount = RoundToCents(numberOrZero(discount))
	totals.FinalValue = math.Max(0, RoundToCents(totals.Subtotal-totals.Discount))
	return totals
}

func numberOrZero(value float64) float64 {
	if math.IsNaN(value) || value == 0 {
		return 0
	}
	return value
}
