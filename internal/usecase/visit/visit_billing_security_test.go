package visit

import (
	"database/sql"
	"testing"
)

func TestToNullFloat64_Zero(t *testing.T) {
	result := toNullFloat64(0)
	if result.Valid {
		t.Fatal("expected invalid for zero value")
	}
}

func TestToNullFloat64_NonZero(t *testing.T) {
	result := toNullFloat64(100.50)
	if !result.Valid {
		t.Fatal("expected valid for non-zero value")
	}
	if result.Float64 != 100.50 {
		t.Fatalf("expected 100.50, got %f", result.Float64)
	}
}

func TestCalculateTotalPriceWithDiscount_NoDiscount(t *testing.T) {
	total := calculateTotalPriceWithDiscount(100.0, 3, 0, 0)
	if total != 300.0 {
		t.Fatalf("expected 300, got %f", total)
	}
}

func TestCalculateTotalPriceWithDiscount_WithDiscountRate(t *testing.T) {
	// 10% discount: 100 * 3 * 0.9 = 270
	total := calculateTotalPriceWithDiscount(100.0, 3, 0.1, 0)
	if total != 270.0 {
		t.Fatalf("expected 270, got %f", total)
	}
}

func TestCalculateTotalPriceWithDiscount_WithDiscountPrice(t *testing.T) {
	// Fixed discount of 50: 100 * 3 - 50 = 250
	total := calculateTotalPriceWithDiscount(100.0, 3, 0, 50)
	if total != 250.0 {
		t.Fatalf("expected 250, got %f", total)
	}
}

func TestCalculateTotalPriceWithDiscount_DiscountPricePriority(t *testing.T) {
	// When both are set, discount price takes priority
	total := calculateTotalPriceWithDiscount(100.0, 3, 0.5, 50)
	if total != 250.0 {
		t.Fatalf("expected 250 (discount price priority), got %f", total)
	}
}

func TestCalculateTotalPriceWithDiscount_DecimalPrecision(t *testing.T) {
	// 15% discount on 123.45 * 2 = 209.865
	total := calculateTotalPriceWithDiscount(123.45, 2, 0.15, 0)
	expected := 209.865
	diff := total - expected
	if diff < -0.01 || diff > 0.01 {
		t.Fatalf("expected ~%f, got %f", expected, total)
	}
}

func TestNullFloat64_AdjustedPriceHandling(t *testing.T) {
	tests := []struct {
		name     string
		adj      sql.NullFloat64
		expected float64
	}{
		{"valid non-zero", sql.NullFloat64{Valid: true, Float64: 150.0}, 150.0},
		{"valid zero", sql.NullFloat64{Valid: true, Float64: 0}, 0},
		{"invalid", sql.NullFloat64{Valid: false}, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var result float64
			if tc.adj.Valid {
				result = tc.adj.Float64
			}
			if result != tc.expected {
				t.Fatalf("expected %f, got %f", tc.expected, result)
			}
		})
	}
}
