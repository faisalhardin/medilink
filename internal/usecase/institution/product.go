package institution

import (
	"context"

	"github.com/faisalhardin/medilink/internal/entity/model"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
	"github.com/faisalhardin/medilink/internal/library/db/xorm"
	"github.com/faisalhardin/medilink/internal/library/middlewares/auth"
	"github.com/friendsofgo/errors"
)

func (uc *InstitutionUC) InserInstitutionProduct(ctx context.Context, request model.InsertInstitutionProductRequest) (resp model.TrxInstitutionProduct, err error) {
	userDetail, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return
	}

	session, err := uc.Transaction.Begin(ctx)
	defer uc.Transaction.Finish(session, &err)
	ctx = xorm.SetDBSession(ctx, session)

	product := model.TrxInstitutionProduct{
		Name:             request.Name,
		IDMstProduct:     request.IDMstProduct,
		IDMstInstitution: userDetail.InstitutionID,
		Price:            request.Price,
		IsItem:           request.IsItem,
		IsTreatment:      request.IsTreatment,
	}

	if !request.IsItem {
		request.Quantity = 1
	}

	err = uc.InstitutionRepo.InsertInstitutionProduct(ctx, &product)
	if err != nil {
		err = errors.Wrap(err, WrapMsgInserInstitutionProduct)
		return
	}

	productStock := model.DtlInstitutionProductStock{
		IDTrxInstitutionProduct: product.ID,
		Quantity:                request.Quantity,
		UnitType:                request.UnitType,
	}
	err = uc.InstitutionRepo.InsertInstitutionProductStock(ctx, &productStock)
	if err != nil {
		err = errors.Wrap(err, WrapMsgInserInstitutionProduct)
		return
	}

	return product, nil

}

func (uc *InstitutionUC) FindInstitutionProductByParams(ctx context.Context, params model.FindTrxInstitutionProductParams) (products []model.GetInstitutionProductResponse, err error) {
	userDetail, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return
	}
	params.IDMstInstitution = userDetail.InstitutionID
	return uc.InstitutionRepo.FindTrxInstitutionProductJoinStockByParams(ctx, params)
}

func (uc *InstitutionUC) UpdateInstitutionProduct(ctx context.Context, request model.UpdateInstitutionProductRequest) (err error) {
	userDetail, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return
	}

	session, err := uc.Transaction.Begin(ctx)
	if err != nil {
		err = errors.Wrap(err, WrapMsgUpdateInstitutionProduct)
		return
	}
	defer uc.Transaction.Finish(session, &err)
	ctx = xorm.SetDBSession(ctx, session)

	// Use scoped update to prevent cross-clinic product updates
	_, err = uc.InstitutionRepo.UpdateTrxInstitutionProductScoped(ctx, &request, userDetail.InstitutionID)
	if err != nil {
		return err
	}

	if !request.UnitType.Valid {
		return nil
	}

	productStock := model.DtlInstitutionProductStock{
		IDTrxInstitutionProduct: request.ID,
		UnitType:                request.UnitType.String,
	}

	err = uc.InstitutionRepo.UpdateDtlInstitutionProduct(ctx, &productStock)
	if err != nil {
		return err
	}

	return nil
}

func (uc *InstitutionUC) UpdateInstitutionProductStock(ctx context.Context, request model.ProductStockResupplyRequest) (err error) {

	// check product ownership
	userDetail, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return
	}

	if len(request.Products) == 0 {
		err = commonerr.SetNewBadRequest("invalid", "no products provided")
		return
	}

	// Build product IDs list correctly (no pre-allocation with zeros)
	productIDs := make([]int64, 0, len(request.Products))
	for _, product := range request.Products {
		productIDs = append(productIDs, product.IDTrxInstitutionProduct)
	}

	// Verify all products belong to this institution
	productStocks, err := uc.InstitutionRepo.FindTrxInstitutionProductByParams(ctx, model.FindTrxInstitutionProductParams{
		IDs:              productIDs,
		IDMstInstitution: userDetail.InstitutionID,
	})
	if err != nil {
		err = errors.Wrap(err, WrapMsgUpdateInstitutionProductStock)
		return
	}

	// Verify ALL requested products were found (cross-clinic ownership check)
	if len(productStocks) != len(request.Products) {
		err = commonerr.SetNewBadRequest("product invalid", "One or more products are invalid or do not belong to this institution")
		return
	}

	// Build a map for quick lookup of current product ownership
	productStockMap := make(map[int64]model.TrxInstitutionProduct, len(productStocks))
	for _, ps := range productStocks {
		productStockMap[ps.ID] = ps
	}

	// Verify all requested product IDs are accounted for
	for _, reqProduct := range request.Products {
		if _, found := productStockMap[reqProduct.IDTrxInstitutionProduct]; !found {
			err = commonerr.SetNewBadRequest("product invalid", "One or more products are invalid or do not belong to this institution")
			return
		}
	}

	// update product stock within a transaction
	session, err := uc.Transaction.Begin(ctx)
	if err != nil {
		err = errors.Wrap(err, WrapMsgUpdateInstitutionProductStock)
		return
	}
	defer uc.Transaction.Finish(session, &err)
	ctx = xorm.SetDBSession(ctx, session)

	for _, product := range request.Products {
		// Use atomic relative update that also checks for negative stock
		err = uc.InstitutionRepo.AtomicRestockProduct(ctx, product.IDTrxInstitutionProduct, product.Quantity)
		if err != nil {
			return err
		}
	}

	return
}
