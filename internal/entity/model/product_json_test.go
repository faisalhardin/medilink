package model

import (
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/volatiletech/null/v8"
)

func TestTrxVisitProduct_AdjustedPrice_JSONMarshal_Nil(t *testing.T) {
	product := TrxVisitProduct{
		ID:                      1,
		IDTrxInstitutionProduct: 100,
		Name:                    "Test Product",
		Quantity:                2,
		Price:                   50.0,
		TotalPrice:              100.0,
		AdjustedPrice:           sql.NullFloat64{}, // NULL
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
		AdjustedPrice:           sql.NullFloat64{Float64: price, Valid: true},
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
		AdjustedPrice:           sql.NullFloat64{Float64: zero, Valid: true},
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

func TestTrxVisitProduct_AdjustedPrice_WireValue(t *testing.T) {
	tests := []struct {
		name string
		adj  sql.NullFloat64
		want null.Float64
	}{
		{"nil", sql.NullFloat64{}, null.Float64{}},
		{"non-zero", sql.NullFloat64{Float64: 99.99, Valid: true}, null.Float64From(99.99)},
		{"zero", sql.NullFloat64{Float64: 0, Valid: true}, null.Float64From(0)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(TrxVisitProduct{ID: 1, Name: "Test", AdjustedPrice: tc.adj})
			if err != nil {
				t.Fatalf("marshal error: %v", err)
			}

			var decoded struct {
				ID            int64        `json:"id"`
				Name          string       `json:"name"`
				AdjustedPrice null.Float64 `json:"adjusted_price"`
			}
			if err := json.Unmarshal(data, &decoded); err != nil {
				t.Fatalf("unmarshal error: %v", err)
			}
			if decoded.ID != 1 || decoded.Name != "Test" {
				t.Fatalf("other fields lost: %s", data)
			}
			if decoded.AdjustedPrice != tc.want {
				t.Fatalf("expected %v, got %v", tc.want, decoded.AdjustedPrice)
			}
		})
	}
}
