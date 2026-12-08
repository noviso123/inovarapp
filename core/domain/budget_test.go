package domain

import (
	"math"
	"testing"
)

func TestBudgetLineTotal(t *testing.T) {
	if got := BudgetLineTotal(2, 125.5); got != 251 {
		t.Fatalf("line total = %v, want 251", got)
	}
	if got := BudgetLineTotal(math.NaN(), 50); got != 0 {
		t.Fatalf("invalid quantity should follow JavaScript fallback to zero; got %v", got)
	}
}

func TestCalculateBudgetTotalsAndSupabaseSplit(t *testing.T) {
	items := []BudgetItem{
		{Quantity: 2, UnitPrice: 100, TotalPrice: 200, Category: BudgetItemService},
		{Quantity: 3, UnitPrice: 25, TotalPrice: 75, Category: BudgetItemPart},
		{Quantity: 1, UnitPrice: 25, TotalPrice: 25, Category: BudgetItemMaterial},
	}
	totals := CalculateBudgetTotals(items, 30)
	if totals.Subtotal != 300 || totals.Discount != 30 || totals.FinalValue != 270 || totals.LaborValue != 200 || totals.MaterialsValue != 100 {
		t.Fatalf("unexpected budget totals: %#v", totals)
	}
}

func TestBudgetLineTotalRoundsToCents(t *testing.T) {
	// Sem arredondamento, 3×0.1 e 3×1.15 não são exatamente 0.3 e 3.45 em
	// float64, e o erro se propaga para os totais e para o banco.
	if got := BudgetLineTotal(3, 0.1); got != 0.3 {
		t.Fatalf("line total 3x0.1 = %v, want 0.3", got)
	}
	if got := BudgetLineTotal(3, 1.15); got != 3.45 {
		t.Fatalf("line total 3x1.15 = %v, want 3.45", got)
	}
}

func TestCalculateBudgetTotalsRoundsToCents(t *testing.T) {
	items := []BudgetItem{
		{TotalPrice: 0.1, Category: BudgetItemService},
		{TotalPrice: 0.2, Category: BudgetItemPart},
	}
	totals := CalculateBudgetTotals(items, 0.1)
	if totals.Subtotal != 0.3 || totals.LaborValue != 0.1 || totals.MaterialsValue != 0.2 || totals.Discount != 0.1 || totals.FinalValue != 0.2 {
		t.Fatalf("unexpected budget totals: %#v", totals)
	}
	// A soma em float64 de dois valores exatos em centavos (0.1+0.2) ainda
	// carrega ruído binário; o invariante é que a soma, arredondada para
	// centavos como em qualquer ponto autoritativo, fecha com o subtotal.
	if RoundToCents(totals.LaborValue+totals.MaterialsValue) != totals.Subtotal {
		t.Fatalf("labor + materials = %v, want subtotal %v", totals.LaborValue+totals.MaterialsValue, totals.Subtotal)
	}
	if RoundToCents(totals.Subtotal-totals.Discount) != totals.FinalValue {
		t.Fatalf("subtotal - discount = %v, want final %v", totals.Subtotal-totals.Discount, totals.FinalValue)
	}
}

func TestCalculateBudgetTotalsSplitAddsUpToSubtotal(t *testing.T) {
	items := []BudgetItem{
		{TotalPrice: 33.33, Category: BudgetItemService},
		{TotalPrice: 33.33, Category: BudgetItemPart},
		{TotalPrice: 33.34, Category: BudgetItemMaterial},
	}
	totals := CalculateBudgetTotals(items, 33.33)
	if totals.Subtotal != 100 || totals.LaborValue != 33.33 || totals.MaterialsValue != 66.67 || totals.FinalValue != 66.67 {
		t.Fatalf("unexpected budget totals: %#v", totals)
	}
	if RoundToCents(totals.LaborValue+totals.MaterialsValue) != totals.Subtotal || RoundToCents(totals.Subtotal-totals.Discount) != totals.FinalValue {
		t.Fatalf("rateio não fecha: %#v", totals)
	}
}

func TestCalculateBudgetTotalsRoundsHalfCentDiscount(t *testing.T) {
	totals := CalculateBudgetTotals([]BudgetItem{{TotalPrice: 1, Category: BudgetItemService}}, 0.125)
	if totals.Discount != 0.13 || totals.FinalValue != 0.87 {
		t.Fatalf("unexpected budget totals: %#v", totals)
	}
}

func TestCalculateBudgetTotalsFloorsFinalAtZero(t *testing.T) {
	totals := CalculateBudgetTotals([]BudgetItem{{TotalPrice: 50, Category: BudgetItemService}}, 75)
	if totals.FinalValue != 0 {
		t.Fatalf("final value = %v, want 0", totals.FinalValue)
	}
	negativeDiscount := CalculateBudgetTotals([]BudgetItem{{TotalPrice: 50}}, -10)
	if negativeDiscount.FinalValue != 60 {
		t.Fatalf("negative discount behavior changed: %#v", negativeDiscount)
	}
}
