package visit

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/faisalhardin/medilink/internal/entity/constant"
	roleconst "github.com/faisalhardin/medilink/internal/entity/constant/role"
	"github.com/faisalhardin/medilink/internal/entity/model"
	anamnesarepo "github.com/faisalhardin/medilink/internal/entity/repo/anamnesa"
	diagnosisrepo "github.com/faisalhardin/medilink/internal/entity/repo/diagnosis"
	institutionRepo "github.com/faisalhardin/medilink/internal/entity/repo/institution"
	journeyDB "github.com/faisalhardin/medilink/internal/entity/repo/journey"
	patientRepo "github.com/faisalhardin/medilink/internal/entity/repo/patient"
	procedurerepo "github.com/faisalhardin/medilink/internal/entity/repo/procedure"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
	"github.com/faisalhardin/medilink/internal/library/db/xorm"
	"github.com/faisalhardin/medilink/internal/library/middlewares/auth"
	customtime "github.com/faisalhardin/medilink/pkg/type/time"
	"github.com/pkg/errors"
	"github.com/shopspring/decimal"
	"github.com/volatiletech/null/v8"
	"golang.org/x/sync/errgroup"
)

// toNullableFloat64 maps the request value to the nullable column. An omitted or
// null adjusted_price is stored as NULL, which commission queries read as
// "use total_price". An explicit 0 is stored as 0 (free or waived).
func toNullableFloat64(v null.Float64) sql.NullFloat64 {
	return sql.NullFloat64{Float64: v.Float64, Valid: v.Valid}
}

// lockVisitRow locks the clinic-scoped visit for the current transaction, so
// concurrent product and archive writes on one visit run one at a time.
func (u *VisitUC) lockVisitRow(ctx context.Context, institutionID, visitID int64) error {
	err := u.PatientDB.LockVisitRow(ctx, institutionID, visitID)
	if errors.Is(err, constant.ErrorNoAffectedRow) {
		return commonerr.Set404()
	}
	if err != nil {
		return errors.Wrap(err, WrapErrMsgPrefix+"lockVisitRow")
	}
	return nil
}

// validateDiscountBounds checks that discount values are within valid ranges.
// Returns an error if any discount would result in a negative line total.
func validateDiscountBounds(unitPrice float64, qty int, discountRate, discountPrice float64) error {
	if discountRate < 0 {
		return commonerr.SetNewBadRequest("invalid discount", "discount_rate cannot be negative")
	}
	if discountRate > 1 {
		return commonerr.SetNewBadRequest("invalid discount", "discount_rate cannot exceed 1 (100%)")
	}
	if discountPrice < 0 {
		return commonerr.SetNewBadRequest("invalid discount", "discount_price cannot be negative")
	}
	lineTotal := unitPrice * float64(qty)
	if discountPrice > lineTotal {
		return commonerr.SetNewBadRequest("invalid discount", "discount_price cannot exceed line total")
	}
	return nil
}

// calculateTotalPriceWithDiscount computes total_price applying discounts consistently.
// Priority: discount_price (absolute) > discount_rate (percentage).
// Caller must validate discount bounds before calling this function.
func calculateTotalPriceWithDiscount(unitPrice float64, qty int, discountRate, discountPrice float64) float64 {
	decimalUnitPrice := decimal.NewFromFloat(unitPrice)
	decimalQty := decimal.NewFromInt(int64(qty))
	sumPrice := decimalQty.Mul(decimalUnitPrice)

	if discountPrice > 0 {
		sumPrice = sumPrice.Sub(decimal.NewFromFloat(discountPrice))
	} else if discountRate > 0 {
		sumPrice = sumPrice.Mul(decimal.NewFromFloat(1 - discountRate))
	}

	return sumPrice.InexactFloat64()
}

const (
	WrapErrMsgPrefix             = "VisitUC."
	WrapMsgInsertNewVisit        = WrapErrMsgPrefix + "InsertNewVisit"
	WrapMsgGetPatientVisits      = WrapErrMsgPrefix + "GetPatientVisits"
	WrapMsgUpdatePatientVisit    = WrapErrMsgPrefix + "UpdatePatientVisit"
	WrapMsgInsertVisitTouchpoint = WrapErrMsgPrefix + "InsertVisitTouchpoint"
	WrapMsgUpdateVisitTouchpoint = WrapErrMsgPrefix + "UpdateVisitTouchpoint"
	WrapMsgGetVisitTouchpoint    = WrapErrMsgPrefix + "GetVisitTouchpoint"
	WrapMsgInsertVisitProduct    = WrapErrMsgPrefix + "InsertVisitProduct"
	WrapMsgReduceProductStock    = WrapErrMsgPrefix + "ReduceProductStock"

	ErrVisitCompensationLocked = "VISIT_COMPENSATION_LOCKED"
	MsgVisitCompensationLocked = "visit compensation is locked"

	defaultLimit = 5
)

type VisitUC struct {
	PatientDB       patientRepo.PatientDB
	InstitutionRepo institutionRepo.InstitutionDB
	Transaction     xorm.DBTransactionInterface
	JourneyDB       journeyDB.JourneyDB
	AnamnesaDB      anamnesarepo.AnamnesaDB
	DiagnosisDB     diagnosisrepo.DiagnosisDB
	ProcedureDB     procedurerepo.ProcedureDB
}

func NewVisitUC(u *VisitUC) *VisitUC {
	return u
}

func (u *VisitUC) InsertNewVisit(ctx context.Context, req model.InsertNewVisitRequest) (err error) {
	session, err := u.Transaction.Begin(ctx)
	if err != nil {
		return errors.Wrap(err, WrapMsgInsertNewVisit)
	}
	defer u.Transaction.Finish(session, &err)
	ctx = xorm.SetDBSession(ctx, session)

	userDetail, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return
	}

	mstPatient, err := u.PatientDB.GetPatients(ctx, model.GetPatientParams{
		PatientUUIDs:  []string{req.PatientUUID},
		InstitutionID: userDetail.InstitutionID,
	})
	if err != nil {
		return errors.Wrap(err, WrapMsgInsertNewVisit)
	}

	if len(mstPatient) == 0 {
		return commonerr.SetNewBadRequest("patient is not found", "no patient with given uuid")
	}

	journeyPoint, err := u.JourneyDB.GetJourneyPointByShortID(ctx, req.JourneyPointShortID, userDetail.InstitutionID)
	if err != nil {
		if errors.Is(err, constant.ErrorRowNotFound) {
			return commonerr.Set404()
		}
		return errors.Wrap(err, WrapMsgInsertNewVisit)
	}
	if journeyPoint == nil || journeyPoint.ID == 0 {
		return commonerr.Set404()
	}

	journeyBoard, err := u.JourneyDB.GetJourneyBoardByJourneyPoint(ctx, *journeyPoint)
	if err != nil && errors.Is(err, constant.ErrorRowNotFound) {
		return commonerr.SetNewBadRequest("journey point is not found", "no journey point with given id")
	}
	if err != nil {
		return errors.Wrap(err, WrapMsgInsertNewVisit)
	}
	if err = rejectIfBoardHidden(userDetail, journeyBoard); err != nil {
		return err
	}

	patientID := mstPatient[0].ID
	institutionID := userDetail.InstitutionID

	roomID, err := u.resolveStepRoom(ctx, institutionID, journeyPoint.ID, req.ServicePointID, stepRoomMove)
	if err != nil {
		return err
	}

	// Lock the counter before the visit insert: the serial backfill locks in the same order.
	serial, err := u.PatientDB.NextVisitSerialNumber(ctx, institutionID)
	if err != nil {
		return errors.Wrap(err, WrapMsgInsertNewVisit)
	}

	newTrxVisit := &model.TrxPatientVisit{
		IDMstPatient:                patientID,
		IDMstInstitution:            institutionID,
		IDMstJourneyPoint:           journeyPoint.ID,
		IDMstJourneyBoard:           journeyBoard.ID,
		IDMstServicePoint:           roomID,
		UpdateTimeMstJourneyPointID: time.Now().Unix(),
		VisitSerialNumber:           sql.NullInt64{Int64: serial, Valid: true},
	}

	err = u.PatientDB.RecordPatientVisit(ctx, newTrxVisit)
	if err != nil {
		return errors.Wrap(err, WrapMsgInsertNewVisit)
	}

	visitDetail := model.DtlPatientVisit{
		IDTrxPatientVisit: newTrxVisit.ID,
		Notes:             req.Notes,
		JourneyPointName:  journeyPoint.Name,
		IDMstJourneyPoint: journeyPoint.ID,
		IDMstServicePoint: roomID,
	}
	visitDetail.AddContributor(userDetail.Email)

	err = u.PatientDB.InsertDtlPatientVisit(ctx, &visitDetail)
	if err != nil {
		return errors.Wrap(err, WrapMsgInsertNewVisit)
	}

	return nil
}

func (u *VisitUC) GetPatientVisitDetail(ctx context.Context, req model.GetPatientVisitParams) (visitDetail model.GetPatientVisitDetailResponse, err error) {

	userDetail, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return
	}

	req.IDMstInstitution = userDetail.InstitutionID

	g, ctxWithCancel := errgroup.WithContext(ctx)

	g.Go(func() error {
		visit, err := u.PatientDB.GetPatientVisits(ctxWithCancel, req)
		if err != nil {
			return errors.Wrap(err, WrapMsgGetPatientVisits)
		}

		if len(visit) == 0 {
			return nil
		}
		visitDetail.TrxPatientVisit = visit[0].TrxPatientVisit
		visitDetail.VisitSerialNumber = null.NewInt64(visit[0].TrxPatientVisit.VisitSerialNumber.Int64, visit[0].TrxPatientVisit.VisitSerialNumber.Valid)
		visitDetail.TrxPatientVisit.ShortIDMstJourneyPoint = visit[0].MstJourneyPoint.ShortID
		visitDetail.MstPatient = visit[0].MstPatientInstitution
		visitDetail.JourneyPoint = visit[0].MstJourneyPoint
		visitDetail.ServicePoint = visit[0].MstServicePoint
		visitDetail.IDMstJourneyBoard = visit[0].TrxPatientVisit.IDMstJourneyBoard

		return nil
	})

	g.Go(func() error {
		dtlVisit, err := u.PatientDB.GetDtlPatientVisit(ctxWithCancel, model.GetDtlPatientVisitParams{
			IDsTrxPatientVisit: []int64{req.IDPatientVisit},
			IDMstInstitution:   userDetail.InstitutionID,
		})
		if err != nil {
			return errors.Wrap(err, WrapMsgGetPatientVisits)
		}
		visitDetail.DtlPatientVisit = dtlVisit
		return nil
	})

	g.Go(func() error {
		products, err := u.PatientDB.GetTrxVisitProduct(ctxWithCancel, model.GetVisitProductRequest{
			VisitIDs:      []int64{req.IDPatientVisit},
			InstitutionID: userDetail.InstitutionID,
		})
		if err != nil {
			return errors.Wrap(err, WrapMsgGetPatientVisits)
		}
		visitDetail.Products = products
		return nil
	})

	if err = g.Wait(); err != nil {
		err = errors.Wrap(err, WrapMsgGetPatientVisits)
		return
	}

	if visitDetail.ID == 0 {
		visitDetail = model.GetPatientVisitDetailResponse{}
		err = commonerr.Set404()
		return
	}

	instID, vid := userDetail.InstitutionID, visitDetail.ID

	var anamnesaJSON null.JSON
	var diagList []model.DiagnosisResponse
	var procList []model.ProcedureEntry

	eg2, ctx2 := errgroup.WithContext(ctx)
	eg2.Go(func() error {
		row, ok, e := u.AnamnesaDB.GetDetailedByVisitID(ctx2, instID, vid)
		if e != nil {
			return errors.Wrap(e, WrapMsgGetPatientVisits)
		}
		if !ok || row == nil {
			return nil
		}
		var encErr error
		anamnesaJSON, encErr = model.AnamnesaDetailedToNullJSON(row.ToDetailedResponse())
		if encErr != nil {
			return errors.Wrap(encErr, WrapMsgGetPatientVisits)
		}
		return nil
	})
	eg2.Go(func() error {
		rows, e := u.DiagnosisDB.GetActiveByVisitID(ctx2, instID, vid)
		if e != nil {
			return errors.Wrap(e, WrapMsgGetPatientVisits)
		}
		diagList = make([]model.DiagnosisResponse, len(rows))
		for i := range rows {
			diagList[i] = rows[i].ToResponse()
		}
		return nil
	})
	eg2.Go(func() error {
		rows, e := u.ProcedureDB.GetActiveByVisitID(ctx2, instID, vid)
		if e != nil {
			return errors.Wrap(e, WrapMsgGetPatientVisits)
		}
		procList = make([]model.ProcedureEntry, len(rows))
		for i := range rows {
			procList[i] = rows[i].ToResponse()
		}
		return nil
	})
	if err = eg2.Wait(); err != nil {
		return
	}

	visitDetail.Anamnesa = anamnesaJSON
	visitDetail.Diagnoses = diagList
	visitDetail.Procedures = procList

	return
}

// GetPatientVisitDetailBySerial resolves the clinic's serial to a visit id first,
// so nothing else is read for a visit the caller cannot see.
func (u *VisitUC) GetPatientVisitDetailBySerial(ctx context.Context, serial int64) (visitDetail model.GetPatientVisitDetailResponse, err error) {
	userDetail, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return
	}

	// GetPatientVisits skips the serial filter for values <= 0.
	if serial <= 0 {
		err = commonerr.Set404()
		return
	}

	visits, err := u.PatientDB.GetPatientVisits(ctx, model.GetPatientVisitParams{
		IDMstInstitution:  userDetail.InstitutionID,
		VisitSerialNumber: serial,
	})
	if err != nil {
		err = errors.Wrap(err, WrapMsgGetPatientVisits)
		return
	}
	if len(visits) == 0 {
		err = commonerr.Set404()
		return
	}

	return u.GetPatientVisitDetail(ctx, model.GetPatientVisitParams{IDPatientVisit: visits[0].TrxPatientVisit.ID})
}

func (u *VisitUC) ListPatientVisitDetailed(ctx context.Context, req model.GetPatientVisitParams) (visitsDetails []model.GetPatientVisitDetailResponse, err error) {

	if req.CommonRequestPayload.Limit == 0 {
		req.CommonRequestPayload.Limit = defaultLimit
	}

	userDetail, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return
	}

	req.IDMstInstitution = userDetail.InstitutionID

	visitsDetails = []model.GetPatientVisitDetailResponse{}

	visits, err := u.PatientDB.GetPatientVisits(ctx, req)
	if err != nil {
		err = errors.Wrap(err, WrapMsgGetPatientVisits)
		return
	}

	if len(visits) == 0 {
		return
	}

	visitIDs := []int64{}
	for _, visit := range visits {
		visitIDs = append(visitIDs, visit.TrxPatientVisit.ID)
		visitsDetails = append(visitsDetails, model.GetPatientVisitDetailResponse{
			TrxPatientVisit:   visit.TrxPatientVisit,
			VisitSerialNumber: null.NewInt64(visit.TrxPatientVisit.VisitSerialNumber.Int64, visit.TrxPatientVisit.VisitSerialNumber.Valid),
			MstPatient:        visit.MstPatientInstitution,
			JourneyPoint:      visit.MstJourneyPoint,
			ServicePoint:      visit.MstServicePoint,
		})
	}

	dtlVisits, err := u.PatientDB.GetDtlPatientVisit(ctx, model.GetDtlPatientVisitParams{
		IDsTrxPatientVisit: visitIDs,
		IDMstInstitution:   userDetail.InstitutionID,
	})
	if err != nil {
		err = errors.Wrap(err, WrapMsgGetPatientVisits)
		return
	}

	products, err := u.PatientDB.GetTrxVisitProduct(ctx, model.GetVisitProductRequest{
		VisitIDs:      visitIDs,
		InstitutionID: userDetail.InstitutionID,
	})
	if err != nil {
		err = errors.Wrap(err, WrapMsgGetPatientVisits)
		return
	}

	mapVisitIDtoProducts := map[int64][]model.TrxVisitProduct{}
	for _, product := range products {
		if _, ok := mapVisitIDtoProducts[product.IDTrxPatientVisit]; ok {
			listOfProducts := mapVisitIDtoProducts[product.IDTrxPatientVisit]
			listOfProducts = append(listOfProducts, product)
			mapVisitIDtoProducts[product.IDTrxPatientVisit] = listOfProducts
		} else {
			mapVisitIDtoProducts[product.IDTrxPatientVisit] = []model.TrxVisitProduct{
				product,
			}
		}
	}

	mapVisitIDtoDtlVisit := map[int64][]model.DtlPatientVisitWithShortID{}
	for _, detailVisit := range dtlVisits {
		if dtlVisit, ok := mapVisitIDtoDtlVisit[detailVisit.DtlPatientVisit.IDTrxPatientVisit]; ok {
			dtlVisit = append(dtlVisit, detailVisit)
			mapVisitIDtoDtlVisit[detailVisit.DtlPatientVisit.IDTrxPatientVisit] = dtlVisit
		} else {
			mapVisitIDtoDtlVisit[detailVisit.DtlPatientVisit.IDTrxPatientVisit] = []model.DtlPatientVisitWithShortID{
				detailVisit,
			}
		}
	}

	for i, response := range visitsDetails {
		response.DtlPatientVisit = mapVisitIDtoDtlVisit[response.ID]
		response.Products = mapVisitIDtoProducts[response.ID]
		visitsDetails[i] = response
	}

	return
}

func (u *VisitUC) ListPatientVisits(ctx context.Context, req model.GetPatientVisitParams) (visitResponse []model.ListPatientVisitBoards, err error) {

	userDetail, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return
	}

	req.IDMstInstitution = userDetail.InstitutionID
	if !req.ToTime.IsZero() {
		req.ToTime = customtime.Time{
			Time: time.Date(req.ToTime.Year(), req.ToTime.Month(), req.ToTime.Day(), 23, 59, 59, 0, req.ToTime.Location()),
		}
	}
	visits, err := u.PatientDB.GetPatientVisits(ctx, req)
	if err != nil {
		err = errors.Wrap(err, WrapMsgGetPatientVisits)
		return
	}

	for _, visit := range visits {
		visitResponse = append(visitResponse, model.ListPatientVisitBoards{
			ID:                          visit.TrxPatientVisit.ID,
			VisitSerialNumber:           null.NewInt64(visit.TrxPatientVisit.VisitSerialNumber.Int64, visit.TrxPatientVisit.VisitSerialNumber.Valid),
			IDMstJourneyBoard:           visit.TrxPatientVisit.IDMstJourneyBoard,
			ShortIDMstJourneyPoint:      visit.MstJourneyPoint.ShortID,
			IDMstServicePoint:           visit.TrxPatientVisit.IDMstServicePoint,
			NameMstServicePoint:         visit.MstServicePoint.Name,
			Action:                      visit.TrxPatientVisit.Action,
			Status:                      visit.TrxPatientVisit.Status,
			Notes:                       visit.TrxPatientVisit.Notes,
			CreateTime:                  visit.TrxPatientVisit.CreateTime,
			Name:                        visit.MstPatientInstitution.Name,
			UUID:                        visit.MstPatientInstitution.UUID,
			Sex:                         visit.MstPatientInstitution.Sex,
			UpdateTimeMstJourneyPointID: visit.TrxPatientVisit.UpdateTimeMstJourneyPointID,
		})
	}

	return
}

func (u *VisitUC) UpdatePatientVisit(ctx context.Context, req model.UpdatePatientVisitRequest) (err error) {

	userDetail, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return
	}

	req.IDMstInstitution = userDetail.InstitutionID

	if !req.ShortIDMstJourneyPoint.Valid {
		if err = u.rejectIfCompensationLocked(ctx, userDetail.InstitutionID, req.ID); err != nil {
			return
		}
		// rooms and boards only change on column moves
		req.IDMstServicePoint = null.Int64{}
		req.IDMstJourneyBoard = null.Int64{}
		_, err = u.PatientDB.UpdatePatientVisit(ctx, req)
		if err != nil {
			return errors.Wrap(err, WrapMsgUpdatePatientVisit)
		}
		return
	}

	if _, err = u.ValidatePatientVisitExist(ctx, ValidatePatientVisitExistRequest{
		IDTrxPatientVisit: req.ID,
	}); err != nil {
		return
	}

	journeyPoint, err := u.JourneyDB.GetJourneyPointByShortID(ctx, req.ShortIDMstJourneyPoint.String, userDetail.InstitutionID)
	if err != nil {
		if errors.Is(err, constant.ErrorRowNotFound) {
			return commonerr.Set404()
		}
		return errors.Wrap(err, WrapMsgUpdatePatientVisit)
	}
	if journeyPoint == nil || journeyPoint.ID == 0 {
		return commonerr.Set404()
	}

	journeyBoard, err := u.JourneyDB.GetJourneyBoardByJourneyPoint(ctx, *journeyPoint)
	if err != nil {
		if errors.Is(err, constant.ErrorRowNotFound) {
			return commonerr.Set404()
		}
		return errors.Wrap(err, WrapMsgUpdatePatientVisit)
	}
	if err = rejectIfBoardHidden(userDetail, journeyBoard); err != nil {
		return err
	}

	session, err := u.Transaction.Begin(ctx)
	if err != nil {
		return errors.Wrap(err, WrapMsgUpdatePatientVisit)
	}
	defer u.Transaction.Finish(session, &err)
	ctx = xorm.SetDBSession(ctx, session)

	if err = u.PatientDB.LockVisitRow(ctx, userDetail.InstitutionID, req.ID); err != nil {
		return errors.Wrap(err, WrapMsgUpdatePatientVisit)
	}
	if err = u.rejectIfCompensationLocked(ctx, userDetail.InstitutionID, req.ID); err != nil {
		return
	}

	roomID, err := u.resolveStepRoom(ctx, userDetail.InstitutionID, journeyPoint.ID, req.IDMstServicePoint, stepRoomMove)
	if err != nil {
		return err
	}
	req.IDMstJourneyPoint = null.Int64From(journeyPoint.ID)
	req.IDMstJourneyBoard = null.Int64From(journeyBoard.ID)
	req.IDMstServicePoint = null.Int64From(roomID)

	// Every move inserts a step row (BE-7), including a return to an earlier stage and room.
	visitDetail := model.DtlPatientVisit{
		IDTrxPatientVisit: req.ID,
		JourneyPointName:  journeyPoint.Name,
		IDMstJourneyPoint: journeyPoint.ID,
		IDMstServicePoint: roomID,
	}
	visitDetail.AddContributor(userDetail.Email)
	if err = u.PatientDB.InsertDtlPatientVisit(ctx, &visitDetail); err != nil {
		return errors.Wrap(err, WrapMsgUpdatePatientVisit)
	}

	_, err = u.PatientDB.UpdatePatientVisit(ctx, req)
	if err != nil {
		return errors.Wrap(err, WrapMsgUpdatePatientVisit)
	}
	return
}

type ValidatePatientVisitExistRequest struct {
	IDTrxPatientVisit int64
}

func (u *VisitUC) ValidatePatientVisitExist(ctx context.Context, req ValidatePatientVisitExistRequest) (userDetail model.UserJWTPayload, err error) {
	userDetail, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return
	}

	if req.IDTrxPatientVisit <= 0 {
		err = commonerr.Set404()
		return
	}

	visit, err := u.PatientDB.GetPatientVisits(ctx, model.GetPatientVisitParams{
		IDPatientVisit:   req.IDTrxPatientVisit,
		IDMstInstitution: userDetail.InstitutionID,
	})
	if err != nil {
		return
	}
	if len(visit) == 0 {
		err = commonerr.Set404()
		return
	}

	return
}

// rejectIfBoardHidden returns the unknown-column 404 when a caller who is not an
// administrator targets a hidden board.
func rejectIfBoardHidden(userDetail model.UserJWTPayload, board model.MstJourneyBoard) error {
	if !board.HiddenAt.Valid {
		return nil
	}
	userDetail.EnsureAuthSets()
	if userDetail.RolesIDSet[roleconst.Administrator] {
		return nil
	}
	return commonerr.Set404()
}

// RejectIfLocked returns 403 when compensation_locked_at is set.
// A null timestamp leaves the visit writable. The caller's role is not consulted.
func RejectIfLocked(lockedAt sql.NullTime) error {
	if !lockedAt.Valid {
		return nil
	}
	return commonerr.SetNewError(http.StatusForbidden, ErrVisitCompensationLocked, MsgVisitCompensationLocked)
}

func (u *VisitUC) rejectIfCompensationLocked(ctx context.Context, institutionID, visitID int64) error {
	if visitID == 0 {
		return nil
	}
	visit, err := u.PatientDB.GetPatientVisitsByID(ctx, visitID)
	if err != nil {
		return err
	}
	if visit.ID == 0 || visit.IDMstInstitution != institutionID {
		return commonerr.Set404()
	}
	return RejectIfLocked(visit.CompensationLockedAt)
}

// noteForStepRoom returns the latest note for this visit, journey point, and room.
func (u *VisitUC) noteForStepRoom(ctx context.Context, clinicID, visitID, journeyPointID, roomID int64) (*model.DtlPatientVisitWithShortID, error) {
	notes, err := u.PatientDB.GetDtlPatientVisit(ctx, model.GetDtlPatientVisitParams{
		IDsTrxPatientVisit: []int64{visitID},
		IDMstInstitution:   clinicID,
	})
	if err != nil {
		return nil, err
	}
	var latest *model.DtlPatientVisitWithShortID
	for i := range notes {
		note := &notes[i]
		if note.IDMstJourneyPoint != journeyPointID || note.IDMstServicePoint != roomID {
			continue
		}
		if latest == nil || note.ID > latest.ID {
			latest = note
		}
	}
	return latest, nil
}

// notesAreEmpty is true for a nil payload, JSON null, {}, or blocks that are [] or null.
// A missing blocks key, a non-array blocks value, and invalid JSON count as content.
func notesAreEmpty(notes json.RawMessage) bool {
	if len(notes) == 0 {
		return true
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(notes, &obj); err != nil {
		return string(notes) == "null"
	}
	if len(obj) == 0 {
		return true
	}
	for k := range obj {
		if k != "blocks" && k != "time" && k != "version" {
			return false
		}
	}
	blocks, ok := obj["blocks"]
	if !ok {
		return false
	}
	if string(blocks) == "null" {
		return true
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(blocks, &arr); err != nil {
		return false
	}
	return len(arr) == 0
}

func (u *VisitUC) UpsertVisitTouchpoint(ctx context.Context, req model.DtlPatientVisitRequest) (dtlPatientVisit model.DtlPatientVisitWithShortID, err error) {
	if req.ID > 0 {
		return u.UpdateVisitTouchpoint(ctx, req)
	} else {
		return u.InsertVisitTouchpoint(ctx, req)
	}
}

func (u *VisitUC) InsertVisitTouchpoint(ctx context.Context, req model.DtlPatientVisitRequest) (dtlPatientVisit model.DtlPatientVisitWithShortID, err error) {
	session, err := u.Transaction.Begin(ctx)
	if err != nil {
		err = errors.Wrap(err, WrapMsgInsertVisitTouchpoint)
		return
	}
	defer u.Transaction.Finish(session, &err)
	ctx = xorm.SetDBSession(ctx, session)

	userDetail, err := u.ValidatePatientVisitExist(ctx, ValidatePatientVisitExistRequest{
		IDTrxPatientVisit: req.IDTrxPatientVisit,
	})
	if err != nil {
		err = errors.Wrap(err, WrapMsgInsertVisitTouchpoint)
		return
	}
	if err = u.PatientDB.LockVisitRow(ctx, userDetail.InstitutionID, req.IDTrxPatientVisit); err != nil {
		err = errors.Wrap(err, WrapMsgInsertVisitTouchpoint)
		return
	}
	if err = u.rejectIfCompensationLocked(ctx, userDetail.InstitutionID, req.IDTrxPatientVisit); err != nil {
		return
	}

	user, _ := auth.GetUserDetailFromCtx(ctx)
	contributorsSlice := []string{user.Email}
	contributors, err := json.Marshal(contributorsSlice)
	if err != nil {
		return
	}

	mstJourneyPoint, err := u.JourneyDB.GetJourneyPointByShortID(ctx, req.IDMstJourneyPoint, userDetail.InstitutionID)
	if err != nil {
		if errors.Is(err, constant.ErrorRowNotFound) {
			err = commonerr.Set404()
			return
		}
		err = errors.Wrap(err, WrapMsgInsertVisitTouchpoint)
		return
	}
	if mstJourneyPoint == nil || mstJourneyPoint.ID == 0 {
		err = commonerr.Set404()
		return
	}

	roomID, err := u.resolveStepRoom(ctx, userDetail.InstitutionID, mstJourneyPoint.ID, req.IDMstServicePoint, stepRoomNote)
	if err != nil {
		return
	}

	existing, err := u.noteForStepRoom(ctx, userDetail.InstitutionID, req.IDTrxPatientVisit, mstJourneyPoint.ID, roomID)
	if err != nil {
		err = errors.Wrap(err, WrapMsgInsertVisitTouchpoint)
		return
	}
	if existing != nil {
		if !notesAreEmpty(existing.Notes) {
			err = commonerr.NoteExists(existing.ID)
			return
		}
		if _, err = existing.AddContributor(user.Email); err != nil {
			return
		}
		existing.Notes = req.Notes
		if err = u.PatientDB.UpdateDtlPatientVisit(ctx, &existing.DtlPatientVisit); err != nil {
			err = errors.Wrap(err, WrapMsgInsertVisitTouchpoint)
			return
		}
		existing.ShortIDMstJourneyPoint = mstJourneyPoint.ShortID
		return *existing, nil
	}

	dtlPatientVisit = model.DtlPatientVisitWithShortID{
		DtlPatientVisit: model.DtlPatientVisit{
			JourneyPointName:  mstJourneyPoint.Name,
			Notes:             req.Notes,
			IDTrxPatientVisit: req.IDTrxPatientVisit,
			IDMstJourneyPoint: mstJourneyPoint.ID,
			Contributors:      contributors,
			IDMstServicePoint: roomID,
		},
		ShortIDMstJourneyPoint: mstJourneyPoint.ShortID,
	}

	err = u.PatientDB.InsertDtlPatientVisit(ctx, &dtlPatientVisit.DtlPatientVisit)
	if err != nil {
		err = errors.Wrap(err, WrapMsgInsertVisitTouchpoint)
		return
	}

	return
}

func (u *VisitUC) UpdateVisitTouchpoint(ctx context.Context, req model.DtlPatientVisitRequest) (dtlPatientVisit model.DtlPatientVisitWithShortID, err error) {

	session, _ := u.Transaction.Begin(ctx)
	defer u.Transaction.Finish(session, &err)
	ctx = xorm.SetDBSession(ctx, session)

	userDetail, err := u.ValidatePatientVisitExist(ctx, ValidatePatientVisitExistRequest{
		IDTrxPatientVisit: req.IDTrxPatientVisit,
	})
	if err != nil {
		err = errors.Wrap(err, WrapMsgUpdateVisitTouchpoint)
		return
	}
	if err = u.rejectIfCompensationLocked(ctx, userDetail.InstitutionID, req.IDTrxPatientVisit); err != nil {
		return
	}

	queryParams := model.GetDtlPatientVisitParams{IDMstInstitution: userDetail.InstitutionID}

	if req.ID > 0 {
		queryParams.IDs = []int64{req.ID}
	}
	if req.IDTrxPatientVisit > 0 {
		queryParams.IDsTrxPatientVisit = []int64{req.IDTrxPatientVisit}
	}
	if len(req.IDMstJourneyPoint) > 0 {
		queryParams.ShortIDsMstJourneyPoins = []string{req.IDMstJourneyPoint}
	}

	oldPatientVisits, err := u.PatientDB.GetDtlPatientVisit(ctx, queryParams)
	if err != nil {
		err = errors.Wrap(err, WrapMsgUpdateVisitTouchpoint)
		return
	}

	if len(oldPatientVisits) == 0 {
		err = commonerr.Set404()
		return
	}

	oldPatientVisit := oldPatientVisits[0]

	userDetail, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return
	}

	_, err = oldPatientVisit.AddContributor(userDetail.Email)
	if err != nil {
		err = errors.Wrap(err, WrapMsgUpdateVisitTouchpoint)
		return
	}

	oldPatientVisit.Notes = req.Notes

	err = u.PatientDB.UpdateDtlPatientVisit(ctx, &oldPatientVisit.DtlPatientVisit)
	if err != nil {
		err = errors.Wrap(err, WrapMsgUpdateVisitTouchpoint)
		return
	}

	return oldPatientVisit, nil
}

func (u *VisitUC) GetVisitTouchpoint(ctx context.Context, req model.DtlPatientVisitRequest) (dtlVisit []model.DtlPatientVisitWithShortID, err error) {
	// GET /v1/visit-detail omits id_trx_patient_visit as 0. That stays 400.
	// ValidatePatientVisitExist treats id <= 0 as a hidden 404.
	if req.IDTrxPatientVisit <= 0 {
		err = commonerr.SetNewBadRequest("invalid", "no patient visit found")
		return
	}

	userDetail, err := u.ValidatePatientVisitExist(ctx, ValidatePatientVisitExistRequest{
		IDTrxPatientVisit: req.IDTrxPatientVisit,
	})
	if err != nil {
		err = errors.Wrap(err, WrapMsgGetVisitTouchpoint)
		return
	}

	dtlVisit, err = u.PatientDB.GetDtlPatientVisit(ctx, model.GetDtlPatientVisitParams{
		IDs:                []int64{req.ID},
		IDsTrxPatientVisit: []int64{req.IDTrxPatientVisit},
		IDMstInstitution:   userDetail.InstitutionID,
	})
	if err != nil {
		err = errors.Wrap(err, WrapMsgGetVisitTouchpoint)
		return
	}
	return
}

// InsertVisitProduct processes the insertion of products into a patient visit.
// This function handles the complete workflow of adding products to a visit including:
// - User authentication and authorization
// - Visit detail validation
// - Product availability and stock validation
// - Price calculations with discounts
// - Database transaction management
// - Stock reduction
//
// Parameters:
// - ctx: Context for request lifecycle and cancellation
// - req: InsertTrxVisitProductRequest containing visit ID and list of products to add
//
// Returns:
// - error: nil on success, or wrapped error with context on failure
func (u *VisitUC) InsertVisitProduct(ctx context.Context, req model.InsertTrxVisitProductRequest) (err error) {

	// === USER AUTHENTICATION SECTION ===
	// Extract user details from context to ensure the request is authenticated
	// and get the institution ID for data isolation
	userDetail, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return
	}

	// === VISIT DETAIL VALIDATION SECTION ===
	// Validate that the specified patient visit detail exists
	// This ensures we're adding products to a valid visit
	dtlPatientVisit, err := u.PatientDB.GetDtlPatientVisit(ctx, model.GetDtlPatientVisitParams{
		IDs:              []int64{req.IDDtlPatientVisit},
		IDMstInstitution: userDetail.InstitutionID,
	})
	if err != nil {
		err = errors.Wrap(err, WrapMsgInsertVisitProduct)
		return
	}
	if len(dtlPatientVisit) == 0 {
		err = commonerr.Set404()
		return
	}
	if err = u.rejectIfCompensationLocked(ctx, userDetail.InstitutionID, dtlPatientVisit[0].IDTrxPatientVisit); err != nil {
		return
	}

	// === PRODUCT REQUEST PREPARATION SECTION ===
	// Prepare parameters to fetch institution products and create a mapping
	// for quick lookup of requested product details
	requestedTrxInstitutionProducts := model.FindTrxInstitutionProductParams{
		IDMstInstitution: userDetail.InstitutionID,
	}
	// Create a map to quickly access requested product details by product ID
	mapRequestedProductIDToTrxInstitutionProducts := map[int64]model.PurchasedProduct{}
	for _, requestProduct := range req.Products {
		// Collect all requested product IDs for batch fetching
		requestedTrxInstitutionProducts.IDs = append(requestedTrxInstitutionProducts.IDs, requestProduct.IDTrxInstitutionProduct)
		// Map product ID to its request details for later reference
		mapRequestedProductIDToTrxInstitutionProducts[requestProduct.IDTrxInstitutionProduct] = requestProduct
	}

	requestedTrxInstitutionProducts.Limit = len(requestedTrxInstitutionProducts.IDs)

	// === PRODUCT VALIDATION SECTION ===
	// Fetch product details with current stock information from the database
	productItems, err := u.InstitutionRepo.FindTrxInstitutionProductJoinStockByParams(
		ctx, requestedTrxInstitutionProducts,
	)
	if err != nil {
		err = errors.Wrap(err, WrapMsgInsertVisitProduct)
		return
	}

	// Validate that all requested products exist
	if len(productItems) == 0 {
		err = commonerr.SetNewBadRequest("invalid", "item not found")
		return
	}
	// Ensure all requested products were found (no missing products)
	if len(productItems) != len(req.Products) {
		err = commonerr.SetNewBadRequest("item not found", "at least one item is not found")
		return
	}

	// === TRANSACTION PROCESSING SECTION ===
	// Begin database transaction to ensure data consistency
	// All operations will be rolled back if any step fails
	session, err := u.Transaction.Begin(ctx)
	if err != nil {
		err = errors.Wrap(err, WrapMsgInsertVisitProduct)
		return
	}
	defer u.Transaction.Finish(session, &err)
	ctx = xorm.SetDBSession(ctx, session)

	visitID := dtlPatientVisit[0].IDTrxPatientVisit
	if err = u.lockVisitRow(ctx, userDetail.InstitutionID, visitID); err != nil {
		return
	}
	if err = u.rejectIfCompensationLocked(ctx, userDetail.InstitutionID, visitID); err != nil {
		return
	}

	// Process each product item in the request
	for _, productItem := range productItems {

		// Extract product details from the request mapping
		quantity := mapRequestedProductIDToTrxInstitutionProducts[productItem.ID].Quantity
		discountRate := mapRequestedProductIDToTrxInstitutionProducts[productItem.ID].DiscountRate
		discountPrice := mapRequestedProductIDToTrxInstitutionProducts[productItem.ID].DiscountPrice

		// Validate discount bounds before any processing
		if err = validateDiscountBounds(productItem.Price, quantity, discountRate, discountPrice); err != nil {
			return
		}

		// Validate stock availability before processing
		if productItem.Quantity < int64(quantity) {
			err = commonerr.SetNewBadRequest("invalid", "purchase quantity exceeds stock")
			return
		}

		// Calculate total price with discount using decimal precision
		sumPrice := calculateTotalPriceWithDiscount(productItem.Price, quantity, discountRate, discountPrice)

		// Validate adjusted price doesn't exceed calculated total
		requestedAdjustedPrice := mapRequestedProductIDToTrxInstitutionProducts[productItem.ID].AdjustedPrice
		if requestedAdjustedPrice.Valid && requestedAdjustedPrice.Float64 < 0 {
			err = commonerr.SetNewBadRequest("invalid price", "adjusted price cannot be negative")
			return
		}
		if requestedAdjustedPrice.Valid && requestedAdjustedPrice.Float64 > sumPrice {
			err = commonerr.SetNewBadRequest("invalid price", fmt.Sprintf("adjusted price must not exceed total price %v", sumPrice))
			return
		}

		// Convert adjusted_price to nullable: 0 means NULL (use total_price for commission)
		adjustedPriceNull := toNullableFloat64(requestedAdjustedPrice)

		// Insert the visit product record into the database
		err = u.PatientDB.InsertTrxVisitProduct(ctx, &model.TrxVisitProduct{
			IDTrxInstitutionProduct: productItem.ID,
			IDMstInstitution:        userDetail.InstitutionID,
			IDTrxPatientVisit:       dtlPatientVisit[0].DtlPatientVisit.IDTrxPatientVisit,
			IDDtlPatientVisit:       req.IDTrxPatientVisit,
			Quantity:                quantity,
			UnitType:                productItem.UnitType,
			Price:                   productItem.Price,
			DiscountRate:            discountRate,
			DiscountPrice:           discountPrice,
			TotalPrice:              sumPrice,
			AdjustedPrice:           adjustedPriceNull,
		})
		if err != nil {
			err = errors.Wrap(err, WrapMsgInsertVisitProduct)
			return
		}

		// Reduce the product stock atomically for items only (not treatments)
		if productItem.IsItem {
			err = u.InstitutionRepo.AtomicReduceProductStock(ctx, productItem.ID, int64(quantity), productItem.IsItem)
			if err != nil {
				err = errors.Wrap(err, WrapMsgInsertVisitProduct)
				return
			}
		}

	}

	return nil
}

func (u *VisitUC) UpsertVisitProduct(ctx context.Context, req model.UpsertTrxVisitProductRequest) (err error) {
	userDetail, err := u.ValidatePatientVisitExist(ctx, ValidatePatientVisitExistRequest{
		IDTrxPatientVisit: req.IDTrxPatientVisit,
	})
	if err != nil {
		return
	}
	if req.IDDtlPatientVisit > 0 {
		details, detailErr := u.PatientDB.GetDtlPatientVisit(ctx, model.GetDtlPatientVisitParams{
			IDs:                []int64{req.IDDtlPatientVisit},
			IDsTrxPatientVisit: []int64{req.IDTrxPatientVisit},
			IDMstInstitution:   userDetail.InstitutionID,
		})
		if detailErr != nil {
			err = detailErr
			return
		}
		if len(details) == 0 {
			err = commonerr.Set404()
			return
		}
	}
	if err = u.rejectIfCompensationLocked(ctx, userDetail.InstitutionID, req.IDTrxPatientVisit); err != nil {
		return
	}

	// Begin transaction to ensure atomic stock and product updates
	session, err := u.Transaction.Begin(ctx)
	if err != nil {
		return
	}
	defer u.Transaction.Finish(session, &err)
	ctx = xorm.SetDBSession(ctx, session)

	// Lock before reading the lines: stock moves by the difference between the
	// stored and requested quantity, so two saves must not read the same lines.
	if err = u.lockVisitRow(ctx, userDetail.InstitutionID, req.IDTrxPatientVisit); err != nil {
		return
	}
	if err = u.rejectIfCompensationLocked(ctx, userDetail.InstitutionID, req.IDTrxPatientVisit); err != nil {
		return
	}

	// START: fetch existing product (must come first to get IDs for institution product lookup)
	mappedProductVisit, err := u.getMappedOrderedProduct(ctx, model.TrxVisitProduct{
		ID:               req.IDTrxPatientVisit,
		IDMstInstitution: userDetail.InstitutionID,
	})
	if err != nil {
		return
	}
	// END: fetch existing product

	// Extract existing visit product IDs for institution product lookup
	existingProductIDs := make([]int64, 0, len(mappedProductVisit))
	for _, existingProduct := range mappedProductVisit {
		existingProductIDs = append(existingProductIDs, existingProduct.IDTrxInstitutionProduct)
	}

	// START: fetch institution product (includes both requested and existing IDs for proper IsItem lookup on removed items)
	mappedProductInstitution, err := u.getMappedInstitutionProducts(ctx, userDetail.InstitutionID, req.Products, existingProductIDs)
	if err != nil {
		return
	}
	// END: fetch institution product

	// create mapping product id to requested product id
	// compare

	for _, requestedProduct := range req.Products {
		productStock := mappedProductInstitution[requestedProduct.IDTrxInstitutionProduct]

		orderedProduct, found := mappedProductVisit[requestedProduct.IDTrxInstitutionProduct]
		// if not exist then buy anew
		if !found {
			// A repeated removal finds no line left; do not insert an empty one.
			if requestedProduct.Quantity == 0 {
				continue
			}
			err = u.orderProduct(ctx, model.TrxVisitProduct{
				IDTrxInstitutionProduct: requestedProduct.IDTrxInstitutionProduct,
				IDMstInstitution:        userDetail.InstitutionID,
				IDTrxPatientVisit:       req.IDTrxPatientVisit,
				Name:                    productStock.Name,
				IDDtlPatientVisit:       req.IDDtlPatientVisit,
				UnitType:                productStock.UnitType,
				Price:                   productStock.Price,
				DiscountRate:            requestedProduct.DiscountRate,
				DiscountPrice:           requestedProduct.DiscountPrice,
				TotalPrice:              requestedProduct.TotalPrice,
				AdjustedPrice:           toNullableFloat64(requestedProduct.AdjustedPrice),
			},
				productStock,
				requestedProduct)
			if err != nil {
				return
			}
			continue
		}

		// Check if quantity changed OR pricing/discount fields changed
		quantityChanged := requestedProduct.Quantity != orderedProduct.Quantity
		pricingChanged := requestedProduct.DiscountRate != orderedProduct.DiscountRate ||
			requestedProduct.DiscountPrice != orderedProduct.DiscountPrice ||
			toNullableFloat64(requestedProduct.AdjustedPrice) != orderedProduct.AdjustedPrice

		if quantityChanged || pricingChanged {
			err = u.orderProduct(
				ctx,
				orderedProduct,
				productStock,
				requestedProduct)
			if err != nil {
				return
			}
		}
		// If nothing changed, leave the product as-is

		// delete product from mapping
		delete(mappedProductVisit, requestedProduct.IDTrxInstitutionProduct)
	}

	// if exist product from mapping => add product quantity back to stock then delete its visit product record
	for _, remainingProduct := range mappedProductVisit {
		productStock := mappedProductInstitution[remainingProduct.IDTrxInstitutionProduct]
		err = u.voidOrder(ctx, remainingProduct, productStock.IsItem)
		if err != nil {
			return
		}

	}

	return nil
}

func (u *VisitUC) voidOrder(ctx context.Context,
	existingProduct model.TrxVisitProduct,
	isItem bool,
) (err error) {
	// Only restock physical items (is_item = true), not treatments
	if isItem && existingProduct.Quantity > 0 {
		err = u.InstitutionRepo.AtomicRestockProduct(ctx, existingProduct.IDTrxInstitutionProduct, int64(existingProduct.Quantity))
		if err != nil {
			return errors.Wrap(err, "usecase.voidOrder")
		}
	}

	err = u.PatientDB.DeleteTrxVisitProduct(ctx, &existingProduct)
	if err != nil {
		return
	}

	return nil
}

func (u *VisitUC) orderProduct(ctx context.Context,
	existingProduct model.TrxVisitProduct,
	productStock model.GetInstitutionProductResponse,
	productRequest model.PurchasedProduct) (err error) {

	// A removal carries the old discounts and price, which mean nothing at quantity 0.
	if productRequest.Quantity == 0 {
		productRequest.DiscountRate = 0
		productRequest.DiscountPrice = 0
		productRequest.AdjustedPrice = null.Float64{}
	}

	// existingProduct.Price is the price the line was sold at (the current catalog
	// price for a new line), so editing a line never re-prices it.
	// Validate before any stock changes.
	if err = validateDiscountBounds(existingProduct.Price, productRequest.Quantity, productRequest.DiscountRate, productRequest.DiscountPrice); err != nil {
		return err
	}
	if productRequest.AdjustedPrice.Valid && productRequest.AdjustedPrice.Float64 < 0 {
		return commonerr.SetNewBadRequest("invalid price", "adjusted price cannot be negative")
	}

	// quantityDifference: positive means returning stock, negative means consuming stock
	// existing = 2, requested = 5 => diff = -3 (consuming 3 more)
	// existing = 5, requested = 2 => diff = +3 (returning 3)
	quantityDifference := existingProduct.Quantity - productRequest.Quantity

	// Use atomic stock update for items only
	if productStock.IsItem && quantityDifference != 0 {
		// AtomicRestockProduct handles the delta and negative check atomically
		err = u.InstitutionRepo.AtomicRestockProduct(ctx, productStock.ID, int64(quantityDifference))
		if err != nil {
			return errors.Wrap(err, "orderNewProductForVisit")
		}
	}

	existingProduct.Quantity = productRequest.Quantity
	existingProduct.AdjustedPrice = toNullableFloat64(productRequest.AdjustedPrice)
	existingProduct.DiscountPrice = productRequest.DiscountPrice
	existingProduct.DiscountRate = productRequest.DiscountRate

	// Calculate total_price with discounts applied consistently
	existingProduct.TotalPrice = calculateTotalPriceWithDiscount(
		existingProduct.Price,
		existingProduct.Quantity,
		existingProduct.DiscountRate,
		existingProduct.DiscountPrice,
	)

	err = u.PatientDB.UpsertTrxVisitProduct(ctx, &existingProduct)
	if err != nil {
		return errors.Wrap(err, "orderNewProductForVisit")
	}

	return
}

func (u *VisitUC) getMappedInstitutionProducts(
	ctx context.Context,
	institutionID int64,
	requestedProducts []model.PurchasedProduct,
	existingVisitProductIDs []int64,
) (map[int64]model.GetInstitutionProductResponse, error) {

	requestedTrxInstitutionProducts := model.FindTrxInstitutionProductParams{
		IDMstInstitution: institutionID,
	}
	// Create a map to quickly access requested product details by product ID
	mapRequestedProductIDToTrxInstitutionProducts := map[int64]model.PurchasedProduct{}
	// Use a set to deduplicate IDs
	idSet := make(map[int64]struct{})

	for _, requestProduct := range requestedProducts {
		// Collect all requested product IDs for batch fetching
		if _, exists := idSet[requestProduct.IDTrxInstitutionProduct]; !exists {
			requestedTrxInstitutionProducts.IDs = append(requestedTrxInstitutionProducts.IDs, requestProduct.IDTrxInstitutionProduct)
			idSet[requestProduct.IDTrxInstitutionProduct] = struct{}{}
		}
		// Map product ID to its request details for later reference
		mapRequestedProductIDToTrxInstitutionProducts[requestProduct.IDTrxInstitutionProduct] = requestProduct
	}

	// Also include existing visit product IDs to ensure we can look up IsItem for removed items
	for _, existingID := range existingVisitProductIDs {
		if _, exists := idSet[existingID]; !exists {
			requestedTrxInstitutionProducts.IDs = append(requestedTrxInstitutionProducts.IDs, existingID)
			idSet[existingID] = struct{}{}
		}
	}

	// The query defaults to 30 rows; every ID must come back.
	requestedTrxInstitutionProducts.Limit = len(requestedTrxInstitutionProducts.IDs)
	productItems, err := u.InstitutionRepo.FindTrxInstitutionProductJoinStockByParams(
		ctx, requestedTrxInstitutionProducts,
	)
	if err != nil {
		return nil, errors.Wrap(err, WrapMsgInsertVisitProduct)
	}

	// Validate that all requested products exist (only check the requested ones, not existing ones)
	if len(requestedProducts) > 0 && len(productItems) == 0 {
		return nil, commonerr.SetNewBadRequest("invalid", "item not found")
	}
	// Ensure all requested products were found (existing products may have been soft-deleted)
	requestedCount := 0
	for _, item := range productItems {
		if _, isRequested := mapRequestedProductIDToTrxInstitutionProducts[item.ID]; isRequested {
			requestedCount++
		}
	}
	if requestedCount != len(requestedProducts) {
		return nil, commonerr.SetNewBadRequest("item not found", "at least one item is not found")
	}

	// Create the final map of product ID to TrxInstitutionProductJoinStock
	mappedProductItems := make(map[int64]model.GetInstitutionProductResponse)
	for _, item := range productItems {
		mappedProductItems[item.ID] = item
	}

	return mappedProductItems, nil
}

func (u *VisitUC) getMappedOrderedProduct(ctx context.Context, trxVisit model.TrxVisitProduct) (mappedProductVisitByProductID map[int64]model.TrxVisitProduct, err error) {
	orderedProducts, err := u.PatientDB.GetTrxVisitProduct(ctx, model.GetVisitProductRequest{
		VisitID:       trxVisit.ID,
		InstitutionID: trxVisit.IDMstInstitution,
	})
	if err != nil {
		return
	}

	mappedProductVisitByProductID = make(map[int64]model.TrxVisitProduct)
	for _, orderedProduct := range orderedProducts {
		mappedProductVisitByProductID[orderedProduct.IDTrxInstitutionProduct] = orderedProduct
	}

	return
}

func (u *VisitUC) UpdateVisitProduct(ctx context.Context, req model.InsertTrxVisitProductRequest) (err error) {
	userDetail, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return
	}
	if err = u.rejectIfCompensationLocked(ctx, userDetail.InstitutionID, req.IDTrxPatientVisit); err != nil {
		return
	}

	err = u.PatientDB.UpdateDtlPatientVisit(ctx, &model.DtlPatientVisit{
		ID: req.IDDtlPatientVisit,
	})

	return
}

type ProductStockReducerRequest struct {
	ProductID int64
	Quantity  int64
}

func (u *VisitUC) ReduceProductStock(ctx context.Context, params ProductStockReducerRequest) (err error) {
	productStocks, err := u.InstitutionRepo.FindTrxInstitutionProductStockByParams(ctx, model.DtlInstitutionProductStock{
		IDTrxInstitutionProduct: params.ProductID,
	})
	if err != nil {
		return errors.Wrap(err, WrapMsgReduceProductStock)
	}

	if len(productStocks) == 0 {
		return commonerr.SetNewBadRequest("not found", "product not found")
	}

	productStock := productStocks[0]
	productStock.Quantity -= params.Quantity

	err = u.InstitutionRepo.UpdateDtlInstitutionProductStock(ctx, &productStock)
	if err != nil {
		return errors.Wrap(err, WrapMsgReduceProductStock)
	}

	return nil
}

func (u *VisitUC) ListVisitProducts(ctx context.Context, params model.GetVisitProductRequest) (products []model.TrxVisitProduct, err error) {
	userDetail, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return
	}

	params.InstitutionID = userDetail.InstitutionID
	return u.PatientDB.GetTrxVisitProduct(ctx, params)
}

func (u *VisitUC) ArchivePatientVisit(ctx context.Context, req model.ArchivePatientVisitRequest) (err error) {

	// Get user details for institution scoping
	userDetail, err := u.ValidatePatientVisitExist(ctx, ValidatePatientVisitExistRequest{
		IDTrxPatientVisit: req.ID,
	})
	if err != nil {
		err = errors.Wrap(err, WrapMsgUpdateVisitTouchpoint)
		return
	}

	// Begin transaction FIRST to ensure atomic archive + stock return
	// and prevent TOCTOU race conditions with concurrent archive requests
	session, err := u.Transaction.Begin(ctx)
	if err != nil {
		return errors.Wrap(err, WrapMsgUpdateVisitTouchpoint)
	}
	defer u.Transaction.Finish(session, &err)
	ctx = xorm.SetDBSession(ctx, session)

	// Lock the visit row inside transaction to prevent double-archive/double-restock.
	// LockVisitRow uses SELECT FOR UPDATE scoped to id, id_mst_institution, and delete_time IS NULL.
	// Returns error if visit is missing or already soft-deleted, preventing double-restock.
	if err = u.lockVisitRow(ctx, userDetail.InstitutionID, req.ID); err != nil {
		return
	}

	// Check compensation lock INSIDE the transaction after acquiring row lock
	// to prevent TOCTOU where compensation gets locked between check and archive
	if err = u.rejectIfCompensationLocked(ctx, userDetail.InstitutionID, req.ID); err != nil {
		return
	}

	// Fetch all visit products to return stock for items
	products, err := u.PatientDB.GetTrxVisitProduct(ctx, model.GetVisitProductRequest{
		VisitID:       req.ID,
		InstitutionID: userDetail.InstitutionID,
	})
	if err != nil {
		return errors.Wrap(err, WrapMsgUpdateVisitTouchpoint)
	}

	// Collect product IDs to fetch their is_item flag
	if len(products) > 0 {
		productIDs := make([]int64, 0, len(products))
		for _, p := range products {
			productIDs = append(productIDs, p.IDTrxInstitutionProduct)
		}

		// Fetch institution products to know which are items vs treatments
		institutionProducts, fetchErr := u.InstitutionRepo.FindTrxInstitutionProductByParams(ctx, model.FindTrxInstitutionProductParams{
			IDs:              productIDs,
			IDMstInstitution: userDetail.InstitutionID,
		})
		if fetchErr != nil {
			err = errors.Wrap(fetchErr, WrapMsgUpdateVisitTouchpoint)
			return
		}

		// Build map of product ID to is_item flag
		productIsItemMap := make(map[int64]bool, len(institutionProducts))
		for _, ip := range institutionProducts {
			productIsItemMap[ip.ID] = ip.IsItem
		}

		// Return stock for items only (is_item = true), not treatments
		for _, p := range products {
			if isItem, ok := productIsItemMap[p.IDTrxInstitutionProduct]; ok && isItem {
				err = u.InstitutionRepo.AtomicRestockProduct(ctx, p.IDTrxInstitutionProduct, int64(p.Quantity))
				if err != nil {
					return errors.Wrap(err, WrapMsgUpdateVisitTouchpoint)
				}
			}
		}
	}

	err = u.PatientDB.DeletePatientVisit(ctx, &model.TrxPatientVisit{
		ID: req.ID,
	})
	if err != nil {
		return errors.Wrap(err, WrapMsgUpdateVisitTouchpoint)
	}

	return nil
}
