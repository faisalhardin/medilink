package visit

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/faisalhardin/medilink/internal/entity/constant"
	"github.com/faisalhardin/medilink/internal/entity/model"
	"github.com/faisalhardin/medilink/internal/library/middlewares/auth"
	"github.com/volatiletech/null/v8"
)

const (
	visibleBoard int64 = 4
	hiddenBoard  int64 = 5
)

func staffCtx() context.Context {
	return auth.SetUserDetailToCtx(context.Background(), model.UserJWTPayload{
		InstitutionID: testInstitutionID,
		UUID:          testCallerUUID,
		Roles:         []model.UserRoleJWTDetail{{Name: "doctor"}},
	})
}

// newBoardUC has column "open" on a visible board and columns "hid1" and "hid2" on a hidden one.
func newBoardUC(rooms ...int64) (*VisitUC, *stepPatient, *stepJourney, *stepEvents) {
	uc, patient, journey, ev := newStepUC(rooms)
	hidden := model.MstJourneyBoard{ID: hiddenBoard, HiddenAt: sql.NullTime{Time: time.Now(), Valid: true}}
	journey.boards = map[string]model.MstJourneyBoard{
		"open": {ID: visibleBoard},
		"hid1": hidden,
		"hid2": hidden,
	}
	return uc, patient, journey, ev
}

func moveTo(column string) model.UpdatePatientVisitRequest {
	return model.UpdatePatientVisitRequest{ID: testVisitID, ShortIDMstJourneyPoint: null.StringFrom(column)}
}

func TestUpdatePatientVisit_MoveSetsColumnBoard(t *testing.T) {
	for name, clientBoard := range map[string]null.Int64{"no board_id": {}, "wrong board_id": null.Int64From(99)} {
		clientBoard := clientBoard
		t.Run(name, func(t *testing.T) {
			uc, patient, _, _ := newBoardUC()
			req := moveTo("open")
			req.IDMstJourneyBoard = clientBoard
			if err := uc.UpdatePatientVisit(staffCtx(), req); err != nil {
				t.Fatal(err)
			}
			if patient.update.IDMstJourneyBoard != null.Int64From(visibleBoard) {
				t.Fatalf("board %+v", patient.update.IDMstJourneyBoard)
			}
		})
	}
}

func TestUpdatePatientVisit_MoveBoardLookupErrors(t *testing.T) {
	uc, patient, journey, ev := newBoardUC()
	journey.boardErr = constant.ErrorRowNotFound
	assertRoomErr(t, uc.UpdatePatientVisit(adminCtx(), moveTo("open")), 404, "404")
	assertNoStepWrite(t, patient)

	journey.boardErr = errors.New("db down")
	if err := uc.UpdatePatientVisit(adminCtx(), moveTo("open")); !errors.Is(err, journey.boardErr) {
		t.Fatalf("error %v", err)
	}
	assertNoStepWrite(t, patient)
	if ev.has("begin") {
		t.Fatalf("failed board lookup opened a transaction: %v", ev.seq)
	}
}

func TestUpdatePatientVisit_BoardIDWithoutMoveIsIgnored(t *testing.T) {
	cart := &[]model.PurchasedProduct{{IDTrxInstitutionProduct: 1, Quantity: 2}}
	for name, req := range map[string]model.UpdatePatientVisitRequest{
		"board_id alone":    {},
		"with status":       {Status: null.StringFrom("done")},
		"with product_cart": {ProductCart: cart},
	} {
		req := req
		t.Run(name, func(t *testing.T) {
			uc, patient, _, _ := newBoardUC()
			req.ID, req.IDMstJourneyBoard = testVisitID, null.Int64From(99)
			if err := uc.UpdatePatientVisit(staffCtx(), req); err != nil {
				t.Fatal(err)
			}
			if !patient.updatedVisit || patient.update.IDMstJourneyBoard.Valid {
				t.Fatalf("updated=%v board %+v", patient.updatedVisit, patient.update.IDMstJourneyBoard)
			}
			if patient.update.Status != req.Status || patient.update.ProductCart != req.ProductCart {
				t.Fatalf("update %+v", patient.update)
			}
		})
	}
}

func TestHiddenBoard_TargetRejectsNonAdministrator(t *testing.T) {
	// Two rooms and no pick would be a 400, and the locked visit a 403, if the board were checked later.
	uc, patient, journey, ev := newBoardUC(roomLinked, roomSecond)
	patient.visit = lockedVisitRow()
	patient.visit.IDMstJourneyBoard = hiddenBoard
	assertRoomErr(t, uc.UpdatePatientVisit(staffCtx(), moveTo("hid2")), 404, "404")
	if ev.has("begin") {
		t.Fatalf("hidden move opened a transaction: %v", ev.seq)
	}

	err := uc.InsertNewVisit(staffCtx(), model.InsertNewVisitRequest{PatientUUID: "patient", JourneyPointShortID: "hid1"})
	assertRoomErr(t, err, 404, "404")
	assertNoSerial(t, ev)
	assertNoStepWrite(t, patient)
	if journey.lists != 0 {
		t.Fatalf("hidden column listed rooms %d times", journey.lists)
	}
}

func TestHiddenBoard_CurrentBoardIsNotChecked(t *testing.T) {
	uc, patient, _, _ := newBoardUC()
	patient.visit.IDMstJourneyBoard = hiddenBoard
	err := uc.UpdatePatientVisit(staffCtx(), model.UpdatePatientVisitRequest{ID: testVisitID, Status: null.StringFrom("done")})
	if err != nil || !patient.updatedVisit {
		t.Fatalf("status update err=%v updated=%v", err, patient.updatedVisit)
	}

	if err := uc.UpdatePatientVisit(staffCtx(), moveTo("open")); err != nil {
		t.Fatalf("move to a visible board: %v", err)
	}
	if patient.update.IDMstJourneyBoard != null.Int64From(visibleBoard) {
		t.Fatalf("board %+v", patient.update.IDMstJourneyBoard)
	}
}
