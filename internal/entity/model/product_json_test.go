package model

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTrxVisitProduct_AdjustedPrice_JSONMarshal_Nil(t *testing.T) {
	product := TrxVisitProduct{
		ID:                      1,
		IDTrxInstitutionProduct: 100,
		Name:                    "Test Product",
		Quantity:                2,
		Price:                   50.0,
		TotalPrice:              100.0,
		AdjustedPrice:           nil, // NULL
	}

	data, err := json.Marshal(product)
	if err != nil {
		t.Fatalf("unexpected marshal error: %v", err)
	}

	jsonStr := string(data)

	// Should marshal to null, not {"Float64": 0, "Valid": false}
	if strings.Contains(jsonStr, "Float64") {
		t.Fatalf("expected clean JSON null, got sql.NullFloat64 format: %s", jsonStr)
	}

	// Should have adjusted_price: null
	if !strings.Contains(jsonStr, `"adjusted_price":null`) {
		t.Fatalf("expected adjusted_price:null, got: %s", jsonStr)
	}
}

func TestTrxVisitProduct_AdjustedPrice_JSONMarshal_NonNil(t *testing.T) {
	price := 85.50
	product := TrxVisitProduct{
		ID:                      1,
		IDTrxInstitutionProduct: 100,
		Name:                    "Test Product",
		Quantity:                2,
		Price:                   50.0,
		TotalPrice:              100.0,
		AdjustedPrice:           &price,
	}

	data, err := json.Marshal(product)
	if err != nil {
		t.Fatalf("unexpected marshal error: %v", err)
	}

	jsonStr := string(data)

	// Should marshal to a plain number, not {"Float64": 85.5, "Valid": true}
	if strings.Contains(jsonStr, "Float64") {
		t.Fatalf("expected clean JSON number, got sql.NullFloat64 format: %s", jsonStr)
	}

	// Should have adjusted_price: 85.5 (plain number)
	if !strings.Contains(jsonStr, `"adjusted_price":85.5`) {
		t.Fatalf("expected adjusted_price:85.5, got: %s", jsonStr)
	}
}

func TestTrxVisitProduct_AdjustedPrice_JSONMarshal_Zero(t *testing.T) {
	zero := 0.0
	product := TrxVisitProduct{
		ID:                      1,
		IDTrxInstitutionProduct: 100,
		Name:                    "Test Product",
		Quantity:                2,
		Price:                   50.0,
		TotalPrice:              100.0,
		AdjustedPrice:           &zero,
	}

	data, err := json.Marshal(product)
	if err != nil {
		t.Fatalf("unexpected marshal error: %v", err)
	}

	jsonStr := string(data)

	// Should marshal to 0, not {"Float64": 0, "Valid": true}
	if strings.Contains(jsonStr, "Float64") {
		t.Fatalf("expected clean JSON number, got sql.NullFloat64 format: %s", jsonStr)
	}

	// Should have adjusted_price: 0 (plain number)
	if !strings.Contains(jsonStr, `"adjusted_price":0`) {
		t.Fatalf("expected adjusted_price:0, got: %s", jsonStr)
	}
}

func TestTrxVisitProduct_JSONRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		adj  *float64
	}{
		{"nil", nil},
		{"non-zero", ptr(99.99)},
		{"zero", ptr(0.0)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			original := TrxVisitProduct{
				ID:            1,
				Name:          "Test",
				Price:         100.0,
				TotalPrice:    100.0,
				AdjustedPrice: tc.adj,
			}

			data, err := json.Marshal(original)
			if err != nil {
				t.Fatalf("marshal error: %v", err)
			}

			var decoded TrxVisitProduct
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("unmarshal error: %v", err)
			}

			if tc.adj == nil {
				if decoded.AdjustedPrice != nil {
					t.Fatalf("expected nil, got %v", *decoded.AdjustedPrice)
				}
			} else {
				if decoded.AdjustedPrice == nil {
					t.Fatal("expected non-nil, got nil")
				}
				if *decoded.AdjustedPrice != *tc.adj {
					t.Fatalf("expected %v, got %v", *tc.adj, *decoded.AdjustedPrice)
				}
			}
		})
	}
}

func ptr(f float64) *float64 {
	return &f
}
