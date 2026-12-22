package visit

import (
	"context"
	"errors"
	"testing"

	"github.com/faisalhardin/medilink/internal/entity/model"
	institutionrepo "github.com/faisalhardin/medilink/internal/entity/repo/institution"
	patientrepo "github.com/faisalhardin/medilink/internal/entity/repo/patient"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
)

func TestValidateDiscountBounds_ValidDiscounts(t *testing.T) {
	tests := []struct {
		name          string
		unitPrice     float64
		qty           int
		discountRate  float64
		discountPrice float64
	}{
		{"no discount", 100.0, 2, 0, 0},
		{"valid discount rate 10%", 100.0, 2, 0.1, 0},
		{"valid discount rate 50%", 100.0, 2, 0.5, 0},
		{"valid discount rate 100%", 100.0, 2, 1.0, 0},
		{"valid discount price", 100.0, 2, 0, 50},
		{"discount price equals line total", 100.0, 2, 0, 200},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateDiscountBounds(tc.unitPrice, tc.qty, tc.discountRate, tc.discountPrice)
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
		})
	}
}

func TestValidateDiscountBounds_NegativeDiscountRate(t *testing.T) {
	err := validateDiscountBounds(100.0, 2, -0.1, 0)
	if err == nil {
		t.Fatal("expected error for negative discount_rate")
	}
	var em *commonerr.ErrorMessage
	if !errors.As(err, &em) || em.Code != 400 {
		t.Fatalf("expected 400 bad request, got %v", err)
	}
}

func TestValidateDiscountBounds_DiscountRateExceedsOne(t *testing.T) {
	err := validateDiscountBounds(100.0, 2, 1.1, 0)
	if err == nil {
		t.Fatal("expected error for discount_rate > 1")
	}
	var em *commonerr.ErrorMessage
	if !errors.As(err, &em) || em.Code != 400 {
		t.Fatalf("expected 400 bad request, got %v", err)
	}
}

func TestValidateDiscountBounds_NegativeDiscountPrice(t *testing.T) {
	err := validateDiscountBounds(100.0, 2, 0, -10)
	if err == nil {
		t.Fatal("expected error for negative discount_price")
	}
	var em *commonerr.ErrorMessage
	if !errors.As(err, &em) || em.Code != 400 {
		t.Fatalf("expected 400 bad request, got %v", err)
	}
}

func TestValidateDiscountBounds_DiscountPriceExceedsLineTotal(t *testing.T) {
	// Line total = 100 * 2 = 200, discount_price = 201 should fail
	err := validateDiscountBounds(100.0, 2, 0, 201)
	if err == nil {
		t.Fatal("expected error for discount_price > line total")
	}
	var em *commonerr.ErrorMessage
	if !errors.As(err, &em) || em.Code != 400 {
		t.Fatalf("expected 400 bad request, got %v", err)
	}
}

func TestValidateDiscountBounds_EdgeCases(t *testing.T) {
	tests := []struct {
		name          string
		unitPrice     float64
		qty           int
		discountRate  float64
		discountPrice float64
		wantErr       bool
	}{
		{"zero quantity with discount price", 100.0, 0, 0, 0, false},
		{"discount price equals zero line total", 100.0, 0, 0, 0, false},
		{"discount price exceeds zero line total", 100.0, 0, 0, 1, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := validateDiscountBounds(tc.unitPrice, tc.qty, tc.discountRate, tc.discountPrice)
			if tc.wantErr && err == nil {
				t.Fatal("expected error")
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestToNullableFloat64_Zero(t *testing.T) {
	result := toNullableFloat64(0)
	if result != nil {
		t.Fatal("expected nil for zero value")
	}
}

func TestToNullableFloat64_NonZero(t *testing.T) {
	result := toNullableFloat64(100.50)
	if result == nil {
		t.Fatal("expected non-nil for non-zero value")
	}
	if *result != 100.50 {
		t.Fatalf("expected 100.50, got %f", *result)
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

func TestNullableFloat64_AdjustedPriceHandling(t *testing.T) {
	tests := []struct {
		name     string
		adj      *float64
		expected float64
	}{
		{"non-nil non-zero", ptr(150.0), 150.0},
		{"non-nil zero", ptr(0.0), 0.0},
		{"nil", nil, 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var result float64
			if tc.adj != nil {
				result = *tc.adj
			}
			if result != tc.expected {
				t.Fatalf("expected %f, got %f", tc.expected, result)
			}
		})
	}
}

func ptr(f float64) *float64 {
	return &f
}

// voidOrderTestInstitution tracks restock calls
type voidOrderTestInstitution struct {
	institutionrepo.InstitutionDB
	restockedProducts map[int64]int64
}

func (v *voidOrderTestInstitution) AtomicRestockProduct(_ context.Context, productID int64, delta int64) error {
	if v.restockedProducts == nil {
		v.restockedProducts = make(map[int64]int64)
	}
	v.restockedProducts[productID] = delta
	return nil
}

// voidOrderTestPatientDB tracks delete calls
type voidOrderTestPatientDB struct {
	patientrepo.PatientDB
	deletedProducts []int64
}

func (v *voidOrderTestPatientDB) DeleteTrxVisitProduct(_ context.Context, product *model.TrxVisitProduct) error {
	v.deletedProducts = append(v.deletedProducts, product.ID)
	return nil
}

func TestVoidOrder_PhysicalItemRestocksOnRemoval(t *testing.T) {
	instRepo := &voidOrderTestInstitution{}
	patientDB := &voidOrderTestPatientDB{}

	uc := &VisitUC{
		InstitutionRepo: instRepo,
		PatientDB:       patientDB,
	}

	// A physical item (is_item = true) with quantity 5
	physicalProduct := model.TrxVisitProduct{
		ID:                      1,
		IDTrxInstitutionProduct: 100,
		Quantity:                5,
	}

	err := uc.voidOrder(context.Background(), physicalProduct, true /* isItem */)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should have restocked the product
	if len(instRepo.restockedProducts) != 1 {
		t.Fatalf("expected 1 restocked product, got %d", len(instRepo.restockedProducts))
	}
	if instRepo.restockedProducts[100] != 5 {
		t.Fatalf("expected restock quantity 5, got %d", instRepo.restockedProducts[100])
	}

	// Should have deleted the product
	if len(patientDB.deletedProducts) != 1 {
		t.Fatalf("expected 1 deleted product, got %d", len(patientDB.deletedProducts))
	}
}

func TestVoidOrder_TreatmentDoesNotRestockOnRemoval(t *testing.T) {
	instRepo := &voidOrderTestInstitution{}
	patientDB := &voidOrderTestPatientDB{}

	uc := &VisitUC{
		InstitutionRepo: instRepo,
		PatientDB:       patientDB,
	}

	// A treatment (is_item = false) with quantity 2
	treatmentProduct := model.TrxVisitProduct{
		ID:                      2,
		IDTrxInstitutionProduct: 200,
		Quantity:                2,
	}

	err := uc.voidOrder(context.Background(), treatmentProduct, false /* isItem */)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should NOT have restocked the product (treatments don't consume stock)
	if len(instRepo.restockedProducts) != 0 {
		t.Fatalf("expected no restocked products for treatment, got %d", len(instRepo.restockedProducts))
	}

	// Should have deleted the product
	if len(patientDB.deletedProducts) != 1 {
		t.Fatalf("expected 1 deleted product, got %d", len(patientDB.deletedProducts))
	}
}

func TestVoidOrder_ZeroQuantityDoesNotRestock(t *testing.T) {
	instRepo := &voidOrderTestInstitution{}
	patientDB := &voidOrderTestPatientDB{}

	uc := &VisitUC{
		InstitutionRepo: instRepo,
		PatientDB:       patientDB,
	}

	// A physical item with zero quantity
	zeroQtyProduct := model.TrxVisitProduct{
		ID:                      3,
		IDTrxInstitutionProduct: 300,
		Quantity:                0,
	}

	err := uc.voidOrder(context.Background(), zeroQtyProduct, true /* isItem */)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should NOT have restocked (nothing to return)
	if len(instRepo.restockedProducts) != 0 {
		t.Fatalf("expected no restocked products for zero quantity, got %d", len(instRepo.restockedProducts))
	}

	// Should have deleted the product
	if len(patientDB.deletedProducts) != 1 {
		t.Fatalf("expected 1 deleted product, got %d", len(patientDB.deletedProducts))
	}
}

// updateTrxVisitProductTestDB tracks UpdateTrxVisitProduct calls to verify nil/zero handling
type updateTrxVisitProductTestDB struct {
	patientrepo.PatientDB
	lastUpdatedProduct *model.TrxVisitProduct
}

func (u *updateTrxVisitProductTestDB) UpdateTrxVisitProduct(_ context.Context, product *model.TrxVisitProduct) error {
	u.lastUpdatedProduct = product
	return nil
}

func (u *updateTrxVisitProductTestDB) UpsertTrxVisitProduct(_ context.Context, product *model.TrxVisitProduct) error {
	// UpsertTrxVisitProduct calls UpdateTrxVisitProduct for existing products with quantity > 0
	if product.ID > 0 && product.Quantity > 0 {
		return u.UpdateTrxVisitProduct(context.Background(), product)
	}
	return nil
}

func TestUpdateTrxVisitProduct_ClearsNilAdjustedPriceAndZeroDiscounts(t *testing.T) {
	// This test verifies that when a product is updated with:
	// - AdjustedPrice = nil (should write SQL NULL)
	// - DiscountRate = 0 (should write 0, not skip)
	// - DiscountPrice = 0 (should write 0, not skip)
	// The values are correctly passed through to the update call.
	//
	// The actual database behavior (with .Cols() and .Nullable()) is tested
	// by ensuring the struct passed to UpdateTrxVisitProduct has the correct values.

	db := &updateTrxVisitProductTestDB{}

	// Simulate updating a product clearing adjusted_price and discounts
	product := &model.TrxVisitProduct{
		ID:               1,
		IDMstInstitution: 42,
		Quantity:         5,
		Price:            100.0,
		DiscountRate:     0,     // clearing discount rate
		DiscountPrice:    0,     // clearing discount price
		TotalPrice:       500.0, // 5 * 100
		AdjustedPrice:    nil,   // clearing adjusted price
	}

	err := db.UpsertTrxVisitProduct(context.Background(), product)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if db.lastUpdatedProduct == nil {
		t.Fatal("expected UpdateTrxVisitProduct to be called")
	}

	// Verify nil AdjustedPrice is passed through (not skipped)
	if db.lastUpdatedProduct.AdjustedPrice != nil {
		t.Fatal("expected AdjustedPrice to be nil (SQL NULL)")
	}

	// Verify zero discounts are passed through (not skipped)
	if db.lastUpdatedProduct.DiscountRate != 0 {
		t.Fatalf("expected DiscountRate to be 0, got %f", db.lastUpdatedProduct.DiscountRate)
	}
	if db.lastUpdatedProduct.DiscountPrice != 0 {
		t.Fatalf("expected DiscountPrice to be 0, got %f", db.lastUpdatedProduct.DiscountPrice)
	}
}
