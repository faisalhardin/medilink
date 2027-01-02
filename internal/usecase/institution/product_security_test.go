package institution

import (
	"context"
	"errors"
	"testing"

	"github.com/faisalhardin/medilink/internal/entity/model"
	institutionrepo "github.com/faisalhardin/medilink/internal/entity/repo/institution"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
	"github.com/faisalhardin/medilink/internal/library/middlewares/auth"
	"github.com/go-xorm/xorm"
)

const (
	testClinicID int64 = 42
	testUserID   int64 = 100
)

type noopTx struct{}

func (noopTx) Begin(context.Context) (*xorm.Session, error) { return nil, nil }
func (noopTx) Finish(*xorm.Session, *error)                 {}

type stubInstitution struct {
	institutionrepo.InstitutionDB
	products          []model.TrxInstitutionProduct
	restockedProducts map[int64]int64
	err               error
}

func (s *stubInstitution) FindTrxInstitutionProductByParams(_ context.Context, params model.FindTrxInstitutionProductParams) ([]model.TrxInstitutionProduct, error) {
	if s.err != nil {
		return nil, s.err
	}
	var result []model.TrxInstitutionProduct
	for _, p := range s.products {
		if p.IDMstInstitution == params.IDMstInstitution {
			for _, id := range params.IDs {
				if p.ID == id {
					result = append(result, p)
					break
				}
			}
		}
	}
	return result, nil
}

func (s *stubInstitution) AtomicRestockProduct(_ context.Context, productID int64, delta int64) error {
	if s.restockedProducts == nil {
		s.restockedProducts = make(map[int64]int64)
	}
	s.restockedProducts[productID] = delta
	return nil
}

func adminCtx() context.Context {
	return auth.SetUserDetailToCtx(context.Background(), model.UserJWTPayload{
		InstitutionID: testClinicID,
		UserID:        testUserID,
	})
}

func TestUpdateInstitutionProductStock_RejectsCrossClinicProducts(t *testing.T) {
	otherClinicProduct := model.TrxInstitutionProduct{
		ID:               1,
		IDMstInstitution: testClinicID + 1, // Different clinic
		Name:             "Other Clinic Product",
	}

	repo := &stubInstitution{products: []model.TrxInstitutionProduct{otherClinicProduct}}
	uc := &InstitutionUC{InstitutionRepo: repo, Transaction: noopTx{}}

	err := uc.UpdateInstitutionProductStock(adminCtx(), model.ProductStockResupplyRequest{
		Products: []model.ProductStockResupplyItem{
			{IDTrxInstitutionProduct: 1, Quantity: 10},
		},
	})

	if err == nil {
		t.Fatal("expected error for cross-clinic product")
	}

	var em *commonerr.ErrorMessage
	if !errors.As(err, &em) || em.Code != 400 {
		t.Fatalf("expected 400 bad request, got %v", err)
	}
}

func TestUpdateInstitutionProductStock_RejectsPartiallyMissingProducts(t *testing.T) {
	ownProduct := model.TrxInstitutionProduct{
		ID:               1,
		IDMstInstitution: testClinicID,
		Name:             "Own Product",
	}

	repo := &stubInstitution{products: []model.TrxInstitutionProduct{ownProduct}}
	uc := &InstitutionUC{InstitutionRepo: repo, Transaction: noopTx{}}

	err := uc.UpdateInstitutionProductStock(adminCtx(), model.ProductStockResupplyRequest{
		Products: []model.ProductStockResupplyItem{
			{IDTrxInstitutionProduct: 1, Quantity: 10},
			{IDTrxInstitutionProduct: 999, Quantity: 5}, // Doesn't exist
		},
	})

	if err == nil {
		t.Fatal("expected error for partially missing products")
	}

	var em *commonerr.ErrorMessage
	if !errors.As(err, &em) || em.Code != 400 {
		t.Fatalf("expected 400 bad request, got %v", err)
	}
}

func TestUpdateInstitutionProductStock_AcceptsOwnClinicProducts(t *testing.T) {
	ownProducts := []model.TrxInstitutionProduct{
		{ID: 1, IDMstInstitution: testClinicID, Name: "Product 1"},
		{ID: 2, IDMstInstitution: testClinicID, Name: "Product 2"},
	}

	repo := &stubInstitution{products: ownProducts}
	uc := &InstitutionUC{InstitutionRepo: repo, Transaction: noopTx{}}

	err := uc.UpdateInstitutionProductStock(adminCtx(), model.ProductStockResupplyRequest{
		Products: []model.ProductStockResupplyItem{
			{IDTrxInstitutionProduct: 1, Quantity: 10},
			{IDTrxInstitutionProduct: 2, Quantity: 5},
		},
	})

	if err != nil {
		t.Fatalf("unexpected error for own clinic products: %v", err)
	}

	// Verify restocking happened for all products
	if len(repo.restockedProducts) != 2 {
		t.Fatalf("expected 2 restocked products, got %d", len(repo.restockedProducts))
	}
	if repo.restockedProducts[1] != 10 || repo.restockedProducts[2] != 5 {
		t.Fatalf("unexpected restock values: %v", repo.restockedProducts)
	}
}

func TestUpdateInstitutionProductStock_RejectsEmptyProducts(t *testing.T) {
	repo := &stubInstitution{}
	uc := &InstitutionUC{InstitutionRepo: repo, Transaction: noopTx{}}

	err := uc.UpdateInstitutionProductStock(adminCtx(), model.ProductStockResupplyRequest{
		Products: []model.ProductStockResupplyItem{},
	})

	if err == nil {
		t.Fatal("expected error for empty products list")
	}

	var em *commonerr.ErrorMessage
	if !errors.As(err, &em) || em.Code != 400 {
		t.Fatalf("expected 400 bad request, got %v", err)
	}
}

func TestUpdateInstitutionProductStock_RejectsUnauthenticated(t *testing.T) {
	uc := &InstitutionUC{Transaction: noopTx{}}

	err := uc.UpdateInstitutionProductStock(context.Background(), model.ProductStockResupplyRequest{
		Products: []model.ProductStockResupplyItem{
			{IDTrxInstitutionProduct: 1, Quantity: 10},
		},
	})

	if err == nil {
		t.Fatal("expected error for unauthenticated request")
	}
}
