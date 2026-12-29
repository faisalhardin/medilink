package visit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/faisalhardin/medilink/internal/entity/constant"
	"github.com/faisalhardin/medilink/internal/entity/constant/role"
	"github.com/faisalhardin/medilink/internal/entity/model"
	institutionrepo "github.com/faisalhardin/medilink/internal/entity/repo/institution"
	journeyrepo "github.com/faisalhardin/medilink/internal/entity/repo/journey"
	patientrepo "github.com/faisalhardin/medilink/internal/entity/repo/patient"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
	"github.com/faisalhardin/medilink/internal/library/middlewares/auth"
	"github.com/go-xorm/xorm"
	"github.com/volatiletech/null/v8"
)

type lockPatientDB struct {
	patientrepo.PatientDB
	visit          model.TrxPatientVisit
	updatedVisit   bool
	deletedVisit   bool
	updatedDetail  bool
	insertedDetail bool
	lockedVisitRow bool
}

func (s *lockPatientDB) GetPatientVisitsByID(context.Context, int64) (model.TrxPatientVisit, error) {
	return s.visit, nil
}

func (s *lockPatientDB) GetPatientVisits(_ context.Context, p model.GetPatientVisitParams) ([]model.GetPatientVisitResponse, error) {
	if s.visit.ID == 0 {
		return nil, nil
	}
	if p.IDPatientVisit != 0 && s.visit.ID != p.IDPatientVisit {
		return nil, nil
	}
	if p.IDMstInstitution != 0 && s.visit.IDMstInstitution != p.IDMstInstitution {
		return nil, nil
	}
	return []model.GetPatientVisitResponse{{
		TrxPatientVisit: model.TrxPatientVisit{ID: s.visit.ID, IDMstInstitution: s.visit.IDMstInstitution},
	}}, nil
}

func (s *lockPatientDB) GetDtlPatientVisit(context.Context, model.GetDtlPatientVisitParams) ([]model.DtlPatientVisitWithShortID, error) {
	return []model.DtlPatientVisitWithShortID{{
		DtlPatientVisit: model.DtlPatientVisit{IDTrxPatientVisit: s.visit.ID},
	}}, nil
}

func (s *lockPatientDB) UpdatePatientVisit(context.Context, model.UpdatePatientVisitRequest) (model.TrxPatientVisit, error) {
	s.updatedVisit = true
	return model.TrxPatientVisit{}, nil
}

func (s *lockPatientDB) DeletePatientVisit(context.Context, *model.TrxPatientVisit) error {
	s.deletedVisit = true
	return nil
}

func (s *lockPatientDB) UpdateDtlPatientVisit(context.Context, *model.DtlPatientVisit) error {
	s.updatedDetail = true
	return nil
}

func (s *lockPatientDB) InsertDtlPatientVisit(context.Context, *model.DtlPatientVisit) error {
	s.insertedDetail = true
	return nil
}

func (s *lockPatientDB) LockVisitRow(context.Context, int64, int64) error {
	s.lockedVisitRow = true
	return nil
}

func (s *lockPatientDB) GetTrxVisitProduct(context.Context, model.GetVisitProductRequest) ([]model.TrxVisitProduct, error) {
	return nil, nil
}

type stopInstitution struct {
	institutionrepo.InstitutionDB
}

func (stopInstitution) FindTrxInstitutionProductJoinStockByParams(context.Context, model.FindTrxInstitutionProductParams) ([]model.GetInstitutionProductResponse, error) {
	return nil, errors.New("stop")
}

func (stopInstitution) FindTrxInstitutionProductByParams(context.Context, model.FindTrxInstitutionProductParams) ([]model.TrxInstitutionProduct, error) {
	return nil, nil
}

func (stopInstitution) AtomicRestockProduct(context.Context, int64, int64) error {
	return nil
}

func (stopInstitution) AtomicReduceProductStock(context.Context, int64, int64, bool) error {
	return nil
}

type stopJourney struct {
	journeyrepo.JourneyDB
}

func (stopJourney) GetJourneyPoint(context.Context, model.MstJourneyPoint) (*model.MstJourneyPoint, error) {
	return nil, errors.New("stop")
}

func (stopJourney) GetJourneyPointByShortID(context.Context, string, int64) (*model.MstJourneyPoint, error) {
	return nil, errors.New("stop")
}

type noopTx struct{}

func (noopTx) Begin(context.Context) (*xorm.Session, error) { return nil, nil }
func (noopTx) Finish(*xorm.Session, *error)                 {}

func adminCtx() context.Context {
	return auth.SetUserDetailToCtx(context.Background(), model.UserJWTPayload{
		InstitutionID: testInstitutionID,
		UUID:          testCallerUUID,
		RolesIDSet:    map[string]bool{role.Administrator: true},
	})
}

func lockedVisitRow() model.TrxPatientVisit {
	return model.TrxPatientVisit{
		ID:               testVisitID,
		IDMstInstitution: testInstitutionID,
		CompensationLockedAt: sql.NullTime{
			Time:  time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
			Valid: true,
		},
	}
}

func openVisitRow() model.TrxPatientVisit {
	return model.TrxPatientVisit{ID: testVisitID, IDMstInstitution: testInstitutionID}
}

func assertLockError(t *testing.T, err error) {
	t.Helper()
	var em *commonerr.ErrorMessage
	if !errors.As(err, &em) {
		t.Fatalf("error type %T: %v", err, err)
	}
	if em.Code != 403 || len(em.ErrorList) != 1 || em.ErrorList[0].ErrorName != ErrVisitCompensationLocked {
		t.Fatalf("error %+v", em)
	}
}

func assertNotLockError(t *testing.T, err error) {
	t.Helper()
	var em *commonerr.ErrorMessage
	if errors.As(err, &em) && len(em.ErrorList) > 0 && em.ErrorList[0].ErrorName == ErrVisitCompensationLocked {
		t.Fatal("unlocked visit returned the lock error")
	}
}

func TestUpsertVisitProduct_LockedVisitRejectsAdministrator(t *testing.T) {
	db := &lockPatientDB{visit: lockedVisitRow()}
	uc := &VisitUC{PatientDB: db}
	err := uc.UpsertVisitProduct(adminCtx(), model.UpsertTrxVisitProductRequest{IDTrxPatientVisit: testVisitID})
	assertLockError(t, err)
}

func TestUpsertVisitProduct_UnlockedVisitIsNotLockError(t *testing.T) {
	db := &lockPatientDB{visit: openVisitRow()}
	uc := &VisitUC{PatientDB: db, InstitutionRepo: stopInstitution{}, Transaction: noopTx{}}
	err := uc.UpsertVisitProduct(adminCtx(), model.UpsertTrxVisitProductRequest{IDTrxPatientVisit: testVisitID})
	if err == nil {
		t.Fatal("expected the existing product lookup to fail")
	}
	assertNotLockError(t, err)
}

type foreignDetailDB struct {
	lockPatientDB
	clinic int64
	wrote  bool
}

func (d *foreignDetailDB) GetDtlPatientVisit(_ context.Context, p model.GetDtlPatientVisitParams) ([]model.DtlPatientVisitWithShortID, error) {
	d.clinic = p.IDMstInstitution
	if p.IDMstInstitution != testInstitutionID+1 {
		return nil, nil
	}
	return []model.DtlPatientVisitWithShortID{{
		DtlPatientVisit: model.DtlPatientVisit{ID: 9, IDTrxPatientVisit: testVisitID},
	}}, nil
}

func (d *foreignDetailDB) InsertTrxVisitProduct(context.Context, *model.TrxVisitProduct) error {
	d.wrote = true
	return nil
}

func TestInsertVisitProduct_ForeignTouchpointWritesNothing(t *testing.T) {
	db := &foreignDetailDB{lockPatientDB: lockPatientDB{visit: openVisitRow()}}
	uc := &VisitUC{PatientDB: db}
	err := uc.InsertVisitProduct(adminCtx(), model.InsertTrxVisitProductRequest{IDDtlPatientVisit: 9})
	assertRoomErr(t, err, 404, "404")
	if db.clinic != testInstitutionID {
		t.Fatalf("lookup clinic %d", db.clinic)
	}
	if db.wrote {
		t.Fatal("foreign touchpoint wrote a product")
	}
}

func TestInsertVisitProduct_LockedVisitDoesNotInsert(t *testing.T) {
	db := &lockPatientDB{visit: lockedVisitRow()}
	uc := &VisitUC{PatientDB: db}
	err := uc.InsertVisitProduct(adminCtx(), model.InsertTrxVisitProductRequest{IDDtlPatientVisit: 9})
	assertLockError(t, err)
}

func TestUpdateVisitProduct_LockedAndUnlocked(t *testing.T) {
	lockedDB := &lockPatientDB{visit: lockedVisitRow()}
	uc := &VisitUC{PatientDB: lockedDB}
	err := uc.UpdateVisitProduct(adminCtx(), model.InsertTrxVisitProductRequest{IDTrxPatientVisit: testVisitID})
	assertLockError(t, err)
	if lockedDB.updatedDetail {
		t.Fatal("locked visit updated a visit detail")
	}

	openDB := &lockPatientDB{visit: openVisitRow()}
	uc.PatientDB = openDB
	err = uc.UpdateVisitProduct(adminCtx(), model.InsertTrxVisitProductRequest{IDTrxPatientVisit: testVisitID})
	assertNotLockError(t, err)
	if err != nil {
		t.Fatalf("unlocked update %v", err)
	}
	if !openDB.updatedDetail {
		t.Fatal("unlocked visit did not update the detail")
	}
}

func TestUpsertVisitTouchpoint_LockedVisitRejectsAdministrator(t *testing.T) {
	db := &lockPatientDB{visit: lockedVisitRow()}
	uc := &VisitUC{PatientDB: db, Transaction: noopTx{}}
	_, err := uc.UpsertVisitTouchpoint(adminCtx(), model.DtlPatientVisitRequest{IDTrxPatientVisit: testVisitID})
	assertLockError(t, err)
	if db.insertedDetail {
		t.Fatal("locked visit inserted a touchpoint")
	}

	_, err = uc.UpsertVisitTouchpoint(adminCtx(), model.DtlPatientVisitRequest{ID: 8, IDTrxPatientVisit: testVisitID})
	assertLockError(t, err)
	if db.updatedDetail {
		t.Fatal("locked visit updated a touchpoint")
	}
}

func TestUpsertVisitTouchpoint_UnlockedVisitIsNotLockError(t *testing.T) {
	db := &lockPatientDB{visit: openVisitRow()}
	uc := &VisitUC{PatientDB: db, JourneyDB: stopJourney{}, Transaction: noopTx{}}
	_, err := uc.UpsertVisitTouchpoint(adminCtx(), model.DtlPatientVisitRequest{IDTrxPatientVisit: testVisitID})
	if err == nil {
		t.Fatal("expected the existing journey lookup to fail")
	}
	assertNotLockError(t, err)
	if db.insertedDetail {
		t.Fatal("journey failure still inserted a touchpoint")
	}
}

func TestUpdatePatientVisit_LockedAndUnlocked(t *testing.T) {
	lockedDB := &lockPatientDB{visit: lockedVisitRow()}
	uc := &VisitUC{PatientDB: lockedDB}
	err := uc.UpdatePatientVisit(adminCtx(), model.UpdatePatientVisitRequest{ID: testVisitID})
	assertLockError(t, err)
	if lockedDB.updatedVisit {
		t.Fatal("locked visit updated the visit row")
	}

	openDB := &lockPatientDB{visit: openVisitRow()}
	uc.PatientDB = openDB
	err = uc.UpdatePatientVisit(adminCtx(), model.UpdatePatientVisitRequest{ID: testVisitID})
	assertNotLockError(t, err)
	if err != nil {
		t.Fatalf("unlocked update %v", err)
	}
	if !openDB.updatedVisit {
		t.Fatal("unlocked visit did not update")
	}
}

func TestUpdatePatientVisit_OtherInstitutionStaysOnExistingPath(t *testing.T) {
	other := lockedVisitRow()
	other.IDMstInstitution = testInstitutionID + 1
	db := &lockPatientDB{visit: other}
	uc := &VisitUC{PatientDB: db}
	err := uc.UpdatePatientVisit(adminCtx(), model.UpdatePatientVisitRequest{ID: testVisitID})
	assertRoomErr(t, err, 404, "404")
	if db.updatedVisit {
		t.Fatal("a visit outside the caller institution was updated")
	}
}

func TestRejectIfCompensationLocked_MissingVisitReturns404(t *testing.T) {
	missing := &VisitUC{PatientDB: &lockPatientDB{}}
	assertRoomErr(t, missing.rejectIfCompensationLocked(adminCtx(), testInstitutionID, testVisitID), 404, "404")

	foreign := lockedVisitRow()
	foreign.IDMstInstitution = testInstitutionID + 1
	other := &VisitUC{PatientDB: &lockPatientDB{visit: foreign}}
	assertRoomErr(t, other.rejectIfCompensationLocked(adminCtx(), testInstitutionID, testVisitID), 404, "404")

	own := &VisitUC{PatientDB: &lockPatientDB{visit: openVisitRow()}}
	if err := own.rejectIfCompensationLocked(adminCtx(), testInstitutionID, testVisitID); err != nil {
		t.Fatalf("own unlocked visit returned %v", err)
	}
}

func TestArchivePatientVisit_LockedAndUnlocked(t *testing.T) {
	lockedDB := &lockPatientDB{visit: lockedVisitRow()}
	uc := &VisitUC{PatientDB: lockedDB, Transaction: noopTx{}, InstitutionRepo: stopInstitution{}}
	err := uc.ArchivePatientVisit(adminCtx(), model.ArchivePatientVisitRequest{ID: testVisitID})
	assertLockError(t, err)
	if lockedDB.deletedVisit {
		t.Fatal("locked visit archived the visit")
	}

	openDB := &lockPatientDB{visit: openVisitRow()}
	uc.PatientDB = openDB
	err = uc.ArchivePatientVisit(adminCtx(), model.ArchivePatientVisitRequest{ID: testVisitID})
	assertNotLockError(t, err)
	if err != nil {
		t.Fatalf("unlocked archive %v", err)
	}
	if !openDB.deletedVisit {
		t.Fatal("unlocked visit did not archive")
	}
}

func TestArchivePatientVisit_AcquiresRowLockBeforeArchive(t *testing.T) {
	openDB := &lockPatientDB{visit: openVisitRow()}
	uc := &VisitUC{PatientDB: openDB, Transaction: noopTx{}, InstitutionRepo: stopInstitution{}}

	err := uc.ArchivePatientVisit(adminCtx(), model.ArchivePatientVisitRequest{ID: testVisitID})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Verify row lock was acquired
	if !openDB.lockedVisitRow {
		t.Fatal("ArchivePatientVisit must acquire row lock (FOR UPDATE) inside transaction before archive")
	}

	// Verify the visit was deleted
	if !openDB.deletedVisit {
		t.Fatal("unlocked visit did not archive")
	}
}

func TestRejectIfLocked_Unset(t *testing.T) {
	if err := RejectIfLocked(sql.NullTime{}); err != nil {
		t.Fatalf("unlocked visit returned %v", err)
	}
}

func TestRejectIfLocked_Set(t *testing.T) {
	err := RejectIfLocked(sql.NullTime{Time: time.Now().UTC(), Valid: true})
	if err == nil {
		t.Fatal("expected lock error")
	}
	var em *commonerr.ErrorMessage
	if !errors.As(err, &em) {
		t.Fatalf("error type %T", err)
	}
	if em.Code != 403 {
		t.Fatalf("status %d", em.Code)
	}
	if len(em.ErrorList) != 1 || em.ErrorList[0].ErrorName != ErrVisitCompensationLocked {
		t.Fatalf("error list %+v", em.ErrorList)
	}
	if em.ErrorList[0].ErrorDescription != MsgVisitCompensationLocked {
		t.Fatalf("description %q", em.ErrorList[0].ErrorDescription)
	}
}

const (
	roomLinked   int64 = 11
	roomSecond   int64 = 12
	roomMissing  int64 = 900
	roomForeign  int64 = 901
	roomOrphan   int64 = 902
	roomArchived int64 = 903

	stepVisitSerial int64 = 12
)

type stepEvents struct {
	seq []string
}

func (e *stepEvents) add(name string) {
	e.seq = append(e.seq, name)
}

func (e *stepEvents) has(name string) bool {
	for _, step := range e.seq {
		if step == name {
			return true
		}
	}
	return false
}

func (e *stepEvents) before(earlier, later string) bool {
	ei, li := -1, -1
	for i, step := range e.seq {
		if step == earlier && ei < 0 {
			ei = i
		}
		if step == later && li < 0 {
			li = i
		}
	}
	return ei >= 0 && li >= 0 && ei < li
}

type stepTx struct{ ev *stepEvents }

func (t stepTx) Begin(context.Context) (*xorm.Session, error) {
	t.ev.add("begin")
	return nil, nil
}

func (t stepTx) Finish(*xorm.Session, *error) {}

type stepPatient struct {
	lockPatientDB
	ev         *stepEvents
	recorded   *model.TrxPatientVisit
	detail     *model.DtlPatientVisit
	details    []model.DtlPatientVisitWithShortID
	updated    *model.DtlPatientVisit
	update     model.UpdatePatientVisitRequest
	dtlParams  model.GetDtlPatientVisitParams
	inserts    int
	lockedVisit bool
	serialClinics []int64
	serialErr     error
}

func (p *stepPatient) GetDtlPatientVisit(ctx context.Context, params model.GetDtlPatientVisitParams) ([]model.DtlPatientVisitWithShortID, error) {
	p.ev.add("dtl")
	p.dtlParams = params
	if p.details != nil {
		return p.details, nil
	}
	return p.lockPatientDB.GetDtlPatientVisit(ctx, params)
}

func (p *stepPatient) UpdateDtlPatientVisit(_ context.Context, detail *model.DtlPatientVisit) error {
	p.updatedDetail = true
	copied := *detail
	p.updated = &copied
	return nil
}

func (p *stepPatient) GetPatients(context.Context, model.GetPatientParams) ([]model.MstPatientInstitution, error) {
	return []model.MstPatientInstitution{{ID: 5}}, nil
}

func (p *stepPatient) NextVisitSerialNumber(_ context.Context, clinicID int64) (int64, error) {
	p.ev.add("serial")
	p.serialClinics = append(p.serialClinics, clinicID)
	return stepVisitSerial, p.serialErr
}

func (p *stepPatient) RecordPatientVisit(_ context.Context, visit *model.TrxPatientVisit) error {
	p.ev.add("record")
	copied := *visit
	p.recorded = &copied
	visit.ID = testVisitID
	return nil
}

func (p *stepPatient) LockVisitRow(context.Context, int64, int64) error {
	p.ev.add("visit_lock")
	p.lockedVisit = true
	return nil
}

func (p *stepPatient) InsertDtlPatientVisit(_ context.Context, detail *model.DtlPatientVisit) error {
	p.ev.add("detail")
	p.insertedDetail = true
	p.inserts++
	copied := *detail
	p.detail = &copied
	return nil
}

func (p *stepPatient) UpdatePatientVisit(_ context.Context, req model.UpdatePatientVisitRequest) (model.TrxPatientVisit, error) {
	p.ev.add("update")
	p.updatedVisit = true
	p.update = req
	return model.TrxPatientVisit{}, nil
}

type stepJourney struct {
	journeyrepo.JourneyDB
	ev     *stepEvents
	rooms  []model.PickerRoom
	hidden map[int64]struct{}
	points map[string]*model.MstJourneyPoint
	locks  []int64
	lists  int
	fail   error

	boards   map[string]model.MstJourneyBoard
	boardErr error
}

func (j *stepJourney) ListColumnRooms(context.Context, int64, int64) ([]model.PickerRoom, error) {
	j.lists++
	j.ev.add("list")
	return j.rooms, nil
}

func (j *stepJourney) LockRoomShare(_ context.Context, clinicID, roomID int64) (*model.MstServicePoint, error) {
	j.locks = append(j.locks, roomID)
	j.ev.add("lock")
	if j.fail != nil {
		return nil, j.fail
	}
	if _, hidden := j.hidden[roomID]; hidden {
		return nil, fmt.Errorf("hidden room: %w", constant.ErrorNoAffectedRow)
	}
	return &model.MstServicePoint{ID: roomID, IDMstInstitution: clinicID}, nil
}

func (j *stepJourney) GetJourneyPoint(_ context.Context, point model.MstJourneyPoint) (*model.MstJourneyPoint, error) {
	return j.column(point.ShortID), nil
}

func (j *stepJourney) GetJourneyPointByShortID(_ context.Context, shortID string, institutionID int64) (*model.MstJourneyPoint, error) {
	if point, ok := j.points[shortID]; ok {
		if point.IDMstInstitution != institutionID {
			return nil, constant.ErrorRowNotFound
		}
		return point, nil
	}
	if shortID == "nosuchxx" {
		return nil, constant.ErrorRowNotFound
	}
	return j.column(shortID), nil
}

func (j *stepJourney) GetJourneyBoardByJourneyPoint(_ context.Context, point model.MstJourneyPoint) (model.MstJourneyBoard, error) {
	if j.boardErr != nil {
		return model.MstJourneyBoard{}, j.boardErr
	}
	if board, ok := j.boards[point.ShortID]; ok {
		return board, nil
	}
	return model.MstJourneyBoard{ID: 3}, nil
}

func (j *stepJourney) column(shortID string) *model.MstJourneyPoint {
	if shortID == "" {
		shortID = "jp"
	}
	return &model.MstJourneyPoint{ID: 7, Name: "Start", ShortID: shortID}
}

func newStepUC(rooms []int64) (*VisitUC, *stepPatient, *stepJourney, *stepEvents) {
	ev := &stepEvents{}
	picked := make([]model.PickerRoom, len(rooms))
	for i, id := range rooms {
		picked[i] = model.PickerRoom{ID: id, Name: "R"}
	}
	journey := &stepJourney{
		ev:    ev,
		rooms: picked,
		hidden: map[int64]struct{}{
			roomMissing:  {},
			roomForeign:  {},
			roomOrphan:   {},
			roomArchived: {},
		},
	}
	patient := &stepPatient{lockPatientDB: lockPatientDB{visit: openVisitRow()}, ev: ev}
	uc := &VisitUC{PatientDB: patient, JourneyDB: journey, Transaction: stepTx{ev: ev}}
	return uc, patient, journey, ev
}

func assertRoomErr(t *testing.T, err error, code int, name string) {
	t.Helper()
	var em *commonerr.ErrorMessage
	if !errors.As(err, &em) || em == nil || em.Code != code || len(em.ErrorList) != 1 || em.ErrorList[0].ErrorName != name {
		t.Fatalf("error %v", err)
	}
}

func assertNoStepWrite(t *testing.T, patient *stepPatient) {
	t.Helper()
	if patient.recorded != nil || patient.detail != nil || patient.updatedVisit {
		t.Fatalf("write happened record=%v detail=%v updated=%v", patient.recorded != nil, patient.detail != nil, patient.updatedVisit)
	}
}

func assertLocks(t *testing.T, journey *stepJourney, want ...int64) {
	t.Helper()
	if len(journey.locks) != len(want) {
		t.Fatalf("locks %v want %v", journey.locks, want)
	}
	for i := range want {
		if journey.locks[i] != want[i] {
			t.Fatalf("locks %v want %v", journey.locks, want)
		}
	}
}

func assertDetailRoom(t *testing.T, detail *model.DtlPatientVisit, room int64, notes json.RawMessage) {
	t.Helper()
	if detail == nil {
		t.Fatal("missing step")
	}
	if detail.IDMstServicePoint != room || detail.IDMstJourneyPoint != 7 || detail.JourneyPointName != "Start" || detail.IDTrxPatientVisit != testVisitID {
		t.Fatalf("step %+v", detail)
	}
	if string(detail.Notes) != string(notes) {
		t.Fatalf("notes %s want %s", detail.Notes, notes)
	}
}

type stepRoomCase struct {
	name     string
	rooms    []int64
	room     null.Int64
	notes    json.RawMessage
	wantCode int
	wantName string
	wantRoom int64
	lock     int64
}

func stepRoomCases(notes json.RawMessage) []stepRoomCase {
	return []stepRoomCase{
		{name: "nil notes and zero rooms", wantRoom: 0},
		{name: "nil notes autofills the only room", rooms: []int64{roomLinked}, wantRoom: roomLinked, lock: roomLinked},
		{name: "explicit zero autofills the only room", rooms: []int64{roomLinked}, room: null.Int64From(0), wantRoom: roomLinked, lock: roomLinked},
		{name: "notes stay on the first step", rooms: []int64{roomLinked}, notes: notes, wantRoom: roomLinked, lock: roomLinked},
		{name: "given linked room", rooms: []int64{roomLinked, roomSecond}, room: null.Int64From(roomLinked), wantRoom: roomLinked, lock: roomLinked},
		{name: "two rooms require a pick", rooms: []int64{roomLinked, roomSecond}, wantCode: 400, wantName: "room_required"},
		{name: "zero with two rooms requires a pick", rooms: []int64{roomLinked, roomSecond}, room: null.Int64From(0), wantCode: 400, wantName: "room_required"},
		{name: "in clinic room not linked", rooms: []int64{roomSecond}, room: null.Int64From(roomLinked), wantCode: 400, wantName: "room_not_in_column", lock: roomLinked},
		{name: "missing", room: null.Int64From(roomMissing), wantCode: 404, wantName: "404", lock: roomMissing},
		{name: "other clinic", room: null.Int64From(roomForeign), wantCode: 404, wantName: "404", lock: roomForeign},
		{name: "orphan", room: null.Int64From(roomOrphan), wantCode: 404, wantName: "404", lock: roomOrphan},
		{name: "archived", room: null.Int64From(roomArchived), wantCode: 404, wantName: "404", lock: roomArchived},
	}
}

func TestInsertNewVisit_StoresStepRoom(t *testing.T) {
	notes := json.RawMessage(`{"a":1}`)
	for _, tc := range stepRoomCases(notes) {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			uc, patient, journey, ev := newStepUC(tc.rooms)
			err := uc.InsertNewVisit(adminCtx(), model.InsertNewVisitRequest{
				PatientUUID:         "patient",
				JourneyPointShortID: "jp",
				Notes:               tc.notes,
				ServicePointID:      tc.room,
			})
			if tc.wantName != "" {
				assertRoomErr(t, err, tc.wantCode, tc.wantName)
				assertNoStepWrite(t, patient)
				if tc.lock == 0 {
					assertLocks(t, journey)
				} else {
					assertLocks(t, journey, tc.lock)
				}
				if !ev.has("begin") {
					t.Fatalf("rejected create never opened a transaction: %v", ev.seq)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			assertDetailRoom(t, patient.detail, tc.wantRoom, tc.notes)
			if patient.recorded == nil || patient.recorded.IDMstServicePoint != tc.wantRoom || patient.recorded.IDMstJourneyPoint != 7 {
				t.Fatalf("visit %+v", patient.recorded)
			}
			if tc.lock == 0 {
				assertLocks(t, journey)
			} else {
				assertLocks(t, journey, tc.lock)
			}
			if !ev.before("begin", "record") || !ev.before("record", "detail") {
				t.Fatalf("order %v", ev.seq)
			}
			if tc.lock != 0 && !ev.before("lock", "record") {
				t.Fatalf("lock order %v", ev.seq)
			}
		})
	}
}

func TestUpdatePatientVisit_MoveStoresStepRoom(t *testing.T) {
	for _, tc := range stepRoomCases(nil) {
		tc := tc
		if tc.name == "notes stay on the first step" {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			uc, patient, journey, ev := newStepUC(tc.rooms)
			err := uc.UpdatePatientVisit(adminCtx(), model.UpdatePatientVisitRequest{
				ID:                     testVisitID,
				ShortIDMstJourneyPoint: null.StringFrom("jp"),
				IDMstServicePoint:      tc.room,
			})
			if patient.updatedDetail {
				t.Fatal("older step changed")
			}
			if tc.wantName != "" {
				assertRoomErr(t, err, tc.wantCode, tc.wantName)
				assertNoStepWrite(t, patient)
				if tc.lock == 0 {
					assertLocks(t, journey)
				} else {
					assertLocks(t, journey, tc.lock)
				}
				if !ev.has("begin") {
					t.Fatalf("rejected move never opened a transaction: %v", ev.seq)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			assertDetailRoom(t, patient.detail, tc.wantRoom, nil)
			if !patient.update.IDMstServicePoint.Valid || patient.update.IDMstServicePoint.Int64 != tc.wantRoom {
				t.Fatalf("current room %+v", patient.update.IDMstServicePoint)
			}
			if !patient.update.IDMstJourneyPoint.Valid || patient.update.IDMstJourneyPoint.Int64 != 7 {
				t.Fatalf("column %+v", patient.update.IDMstJourneyPoint)
			}
			if tc.lock == 0 {
				assertLocks(t, journey)
			} else {
				assertLocks(t, journey, tc.lock)
			}
			if !ev.before("begin", "detail") || !ev.before("begin", "update") {
				t.Fatalf("order %v", ev.seq)
			}
			if tc.lock != 0 && !ev.before("lock", "detail") {
				t.Fatalf("lock order %v", ev.seq)
			}
		})
	}
}

func TestUpdatePatientVisit_ReturnMoveInsertsStep(t *testing.T) {
	uc, patient, _, ev := newStepUC([]int64{roomLinked, roomSecond})
	move := func(room int64) {
		t.Helper()
		patient.detail = nil
		patient.insertedDetail = false
		err := uc.UpdatePatientVisit(adminCtx(), model.UpdatePatientVisitRequest{
			ID:                     testVisitID,
			ShortIDMstJourneyPoint: null.StringFrom("jp"),
			IDMstServicePoint:      null.Int64From(room),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !patient.insertedDetail || patient.detail == nil || patient.detail.IDMstServicePoint != room {
			t.Fatalf("move to %d detail=%+v", room, patient.detail)
		}
	}
	move(roomLinked)
	move(roomSecond)
	move(roomLinked)
	if patient.inserts != 3 {
		t.Fatalf("A→B→A inserts %d, want 3", patient.inserts)
	}
	if !ev.before("visit_lock", "detail") {
		t.Fatalf("lock order %v", ev.seq)
	}
}

func TestInsertVisitTouchpoint_FillsEmptyPlaceholder(t *testing.T) {
	uc, patient, _, ev := newStepUC([]int64{roomLinked})
	patient.details = []model.DtlPatientVisitWithShortID{{
		DtlPatientVisit: model.DtlPatientVisit{
			ID: 11, IDTrxPatientVisit: testVisitID, IDMstJourneyPoint: 7, IDMstServicePoint: roomLinked,
			Notes: json.RawMessage(`null`),
		},
	}}
	notes := json.RawMessage(`{"blocks":[{"type":"paragraph","data":{"text":"Nyeri"}}]}`)
	got, err := uc.InsertVisitTouchpoint(adminCtx(), model.DtlPatientVisitRequest{
		IDTrxPatientVisit: testVisitID,
		IDMstJourneyPoint: "jp",
		IDMstServicePoint: null.Int64From(roomLinked),
		Notes:             notes,
	})
	if err != nil {
		t.Fatal(err)
	}
	if patient.insertedDetail || patient.detail != nil {
		t.Fatal("placeholder fill inserted a row")
	}
	if patient.dtlParams.IDMstInstitution != testInstitutionID {
		t.Fatalf("reuse lookup clinic %d", patient.dtlParams.IDMstInstitution)
	}
	if !patient.lockedVisit || !ev.before("visit_lock", "dtl") {
		t.Fatalf("lock order %v", ev.seq)
	}
	if !patient.updatedDetail || patient.updated == nil || patient.updated.ID != 11 || string(patient.updated.Notes) != string(notes) {
		t.Fatalf("updated %+v", patient.updated)
	}
	if got.ID != 11 {
		t.Fatalf("returned id %d", got.ID)
	}
}

func TestInsertVisitTouchpoint_ExistingNotesConflict(t *testing.T) {
	uc, patient, _, _ := newStepUC([]int64{roomLinked})
	kept := json.RawMessage(`{"blocks":[{"type":"paragraph","data":{"text":"Kept"}}]}`)
	patient.details = []model.DtlPatientVisitWithShortID{{
		DtlPatientVisit: model.DtlPatientVisit{
			ID: 11, IDTrxPatientVisit: testVisitID, IDMstJourneyPoint: 7, IDMstServicePoint: roomLinked,
			Notes: kept,
		},
	}}
	_, err := uc.InsertVisitTouchpoint(adminCtx(), model.DtlPatientVisitRequest{
		IDTrxPatientVisit: testVisitID,
		IDMstJourneyPoint: "jp",
		IDMstServicePoint: null.Int64From(roomLinked),
		Notes:             json.RawMessage(`{"blocks":[{"type":"paragraph","data":{"text":"Overwrite"}}]}`),
	})
	assertNoteExists(t, err, 11)
	if patient.updatedDetail || patient.insertedDetail {
		t.Fatal("conflict wrote the note")
	}
	if string(patient.details[0].Notes) != string(kept) {
		t.Fatalf("notes changed to %s", patient.details[0].Notes)
	}
}

func TestInsertVisitTouchpoint_LegacyTextConflicts(t *testing.T) {
	cases := []string{
		`{"text":"legacy"}`,
		`{"text":"x","blocks":null}`,
		`{"text":"x","blocks":[]}`,
	}
	for _, keptStr := range cases {
		keptStr := keptStr
		t.Run(keptStr, func(t *testing.T) {
			uc, patient, _, _ := newStepUC([]int64{roomLinked})
			kept := json.RawMessage(keptStr)
			patient.details = []model.DtlPatientVisitWithShortID{{
				DtlPatientVisit: model.DtlPatientVisit{
					ID: 11, IDTrxPatientVisit: testVisitID, IDMstJourneyPoint: 7, IDMstServicePoint: roomLinked,
					Notes: kept,
				},
			}}
			_, err := uc.InsertVisitTouchpoint(adminCtx(), model.DtlPatientVisitRequest{
				IDTrxPatientVisit: testVisitID,
				IDMstJourneyPoint: "jp",
				IDMstServicePoint: null.Int64From(roomLinked),
				Notes:             json.RawMessage(`{"blocks":[{"type":"paragraph","data":{"text":"Overwrite"}}]}`),
			})
			assertNoteExists(t, err, 11)
			if patient.updatedDetail || patient.insertedDetail {
				t.Fatal("conflict wrote the note")
			}
			if string(patient.details[0].Notes) != string(kept) {
				t.Fatalf("notes changed to %s", patient.details[0].Notes)
			}
		})
	}
}

func TestInsertVisitTouchpoint_NoNotesFieldLeavesContent(t *testing.T) {
	uc, patient, _, _ := newStepUC([]int64{roomLinked})
	kept := json.RawMessage(`{"blocks":[{"type":"paragraph","data":{"text":"Kept"}}]}`)
	patient.details = []model.DtlPatientVisitWithShortID{{
		DtlPatientVisit: model.DtlPatientVisit{
			ID: 11, IDTrxPatientVisit: testVisitID, IDMstJourneyPoint: 7, IDMstServicePoint: roomLinked,
			Notes: kept,
		},
	}}
	_, err := uc.InsertVisitTouchpoint(adminCtx(), model.DtlPatientVisitRequest{
		IDTrxPatientVisit: testVisitID,
		IDMstJourneyPoint: "jp",
		IDMstServicePoint: null.Int64From(roomLinked),
	})
	assertNoteExists(t, err, 11)
	if patient.updatedDetail || patient.insertedDetail {
		t.Fatal("conflict wrote the note")
	}
	if string(patient.details[0].Notes) != string(kept) {
		t.Fatalf("notes changed to %s", patient.details[0].Notes)
	}
}

func assertNoteExists(t *testing.T, err error, wantID int64) {
	t.Helper()
	var em *commonerr.ErrorMessage
	if !errors.As(err, &em) || em.Code != 409 || len(em.ErrorList) == 0 || em.ErrorList[0].ErrorName != "note_exists" {
		t.Fatalf("err %+v", err)
	}
	raw, err := json.Marshal(em.ErrorList[0])
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	if wire["note_id"] != float64(wantID) {
		t.Fatalf("note_id body %s", raw)
	}
}

func TestNotesAreEmpty(t *testing.T) {
	cases := []struct {
		in   string
		want bool
	}{
		{"", true},
		{"null", true},
		{"{}", true},
		{`{"blocks":[]}`, true},
		{`{"blocks": []}`, true},
		{`{"blocks":null}`, true},
		{`{"time":1,"blocks":[],"version":"2.x"}`, true},
		{`{"time":1,"version":"2.x","blocks":[]}`, true},
		{`{"time":1,"version":"2.x"}`, false},
		{`{"text":"legacy"}`, false},
		{`{"text":"x","blocks":null}`, false},
		{`{"text":"x","blocks":[]}`, false},
		{`{"text":"","blocks":[]}`, false},
		{`{"blocks":{"text":"x"}}`, false},
		{`{"blocks":"nope"}`, false},
		{`{"blocks":[{"type":"paragraph","data":{"text":"x"}}]}`, false},
		{`not-json`, false},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.in, func(t *testing.T) {
			var in json.RawMessage
			if tc.in != "" {
				in = json.RawMessage(tc.in)
			}
			if got := notesAreEmpty(in); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestUpdatePatientVisit_StatusDoesNotWriteStep(t *testing.T) {
	uc, patient, journey, ev := newStepUC([]int64{roomLinked, roomSecond})
	err := uc.UpdatePatientVisit(adminCtx(), model.UpdatePatientVisitRequest{
		ID:                testVisitID,
		Status:            null.StringFrom("open"),
		IDMstServicePoint: null.Int64From(roomForeign),
	})
	if err != nil {
		t.Fatal(err)
	}
	if patient.detail != nil || journey.lists != 0 || len(journey.locks) != 0 || ev.has("begin") {
		t.Fatalf("status update entered the move path lists=%d locks=%v seq=%v", journey.lists, journey.locks, ev.seq)
	}
	if !patient.updatedVisit || patient.update.IDMstServicePoint.Valid {
		t.Fatalf("update %+v", patient.update)
	}
}

func TestUpdatePatientVisit_MoveRejectsOtherInstitution(t *testing.T) {
	uc, patient, journey, ev := newStepUC([]int64{roomLinked})
	patient.visit = lockedVisitRow()
	patient.visit.IDMstInstitution = testInstitutionID + 1
	err := uc.UpdatePatientVisit(adminCtx(), model.UpdatePatientVisitRequest{
		ID:                     testVisitID,
		ShortIDMstJourneyPoint: null.StringFrom("jp"),
	})
	assertRoomErr(t, err, 404, "404")
	if patient.detail != nil || patient.updatedVisit || ev.has("begin") || journey.lists != 0 {
		t.Fatalf("other-clinic move wrote history detail=%v updated=%v seq=%v lists=%d", patient.detail != nil, patient.updatedVisit, ev.seq, journey.lists)
	}
}

func TestUpdatePatientVisit_MoveRejectsForeignAndUnknownColumn(t *testing.T) {
	cases := []struct {
		name    string
		shortID string
		points  map[string]*model.MstJourneyPoint
	}{
		{
			name:    "other clinic column",
			shortID: "otherjp1",
			points: map[string]*model.MstJourneyPoint{
				"otherjp1": {ID: 99, Name: "Foreign", ShortID: "otherjp1", IDMstInstitution: testInstitutionID + 1},
			},
		},
		{
			name:    "unknown short_id",
			shortID: "nosuchxx",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			uc, patient, journey, ev := newStepUC([]int64{roomLinked})
			journey.points = tc.points
			err := uc.UpdatePatientVisit(adminCtx(), model.UpdatePatientVisitRequest{
				ID:                     testVisitID,
				ShortIDMstJourneyPoint: null.StringFrom(tc.shortID),
			})
			assertRoomErr(t, err, 404, "404")
			assertNoStepWrite(t, patient)
			if ev.has("begin") {
				t.Fatalf("column reject opened a transaction: %v", ev.seq)
			}
			if patient.updatedVisit || journey.lists != 0 {
				t.Fatalf("column reject wrote visit or listed rooms updated=%v lists=%d", patient.updatedVisit, journey.lists)
			}
		})
	}
}

func TestUpdatePatientVisit_MoveRejectsZeroVisitID(t *testing.T) {
	uc, patient, journey, ev := newStepUC([]int64{roomLinked})
	err := uc.UpdatePatientVisit(adminCtx(), model.UpdatePatientVisitRequest{
		ID:                     0,
		ShortIDMstJourneyPoint: null.StringFrom("jp"),
	})
	assertRoomErr(t, err, 404, "404")
	if patient.detail != nil || patient.updatedVisit || ev.has("begin") || journey.lists != 0 {
		t.Fatalf("zero visit id wrote history detail=%v updated=%v seq=%v lists=%d", patient.detail != nil, patient.updatedVisit, ev.seq, journey.lists)
	}
}

func TestInsertVisitTouchpoint_RevalidatesRoom(t *testing.T) {
	cases := []stepRoomCase{
		{name: "missing", room: null.Int64From(roomMissing), lock: roomMissing},
		{name: "other clinic", room: null.Int64From(roomForeign), lock: roomForeign},
		{name: "orphan", room: null.Int64From(roomOrphan), lock: roomOrphan},
		{name: "archived", room: null.Int64From(roomArchived), lock: roomArchived},
		{name: "not in column", rooms: []int64{roomSecond}, room: null.Int64From(roomLinked), lock: roomLinked},
		{name: "linked room", rooms: []int64{roomLinked}, room: null.Int64From(roomLinked), wantRoom: roomLinked, lock: roomLinked},
		{name: "omit with many rooms", rooms: []int64{roomLinked, roomSecond}},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			uc, patient, journey, ev := newStepUC(tc.rooms)
			_, err := uc.InsertVisitTouchpoint(adminCtx(), model.DtlPatientVisitRequest{
				IDTrxPatientVisit: testVisitID,
				IDMstJourneyPoint: "jp",
				IDMstServicePoint: tc.room,
			})
			if err != nil {
				t.Fatal(err)
			}
			assertDetailRoom(t, patient.detail, tc.wantRoom, nil)
			if patient.updatedVisit || patient.recorded != nil {
				t.Fatal("note save changed the visit pointer")
			}
			if tc.lock == 0 {
				assertLocks(t, journey)
			} else {
				assertLocks(t, journey, tc.lock)
			}
			if !ev.before("begin", "detail") {
				t.Fatalf("order %v", ev.seq)
			}
			if tc.lock != 0 && !ev.before("lock", "detail") {
				t.Fatalf("lock order %v", ev.seq)
			}
		})
	}
}

func TestStepRoom_DatabaseErrorSkipsWrites(t *testing.T) {
	dbDown := errors.New("db down")
	uc, patient, journey, _ := newStepUC([]int64{roomLinked})
	journey.fail = dbDown
	err := uc.InsertNewVisit(adminCtx(), model.InsertNewVisitRequest{
		PatientUUID:         "patient",
		JourneyPointShortID: "jp",
		ServicePointID:      null.Int64From(roomLinked),
	})
	if !errors.Is(err, dbDown) {
		t.Fatalf("create error %v", err)
	}
	assertNoStepWrite(t, patient)

	uc, patient, journey, _ = newStepUC([]int64{roomLinked})
	journey.fail = dbDown
	_, err = uc.InsertVisitTouchpoint(adminCtx(), model.DtlPatientVisitRequest{
		IDTrxPatientVisit: testVisitID,
		IDMstJourneyPoint: "jp",
		IDMstServicePoint: null.Int64From(roomLinked),
	})
	if !errors.Is(err, dbDown) {
		t.Fatalf("note error %v", err)
	}
	assertNoStepWrite(t, patient)
}

type missColumnJourney struct {
	journeyrepo.JourneyDB
	point *model.MstJourneyPoint
	err   error
}

func (j missColumnJourney) GetJourneyPointByShortID(context.Context, string, int64) (*model.MstJourneyPoint, error) {
	return j.point, j.err
}

func (j missColumnJourney) GetJourneyBoardByJourneyPoint(context.Context, model.MstJourneyPoint) (model.MstJourneyBoard, error) {
	return model.MstJourneyBoard{ID: 3}, nil
}

func TestUpdatePatientVisit_MoveRejectsMissingVisit(t *testing.T) {
	uc, patient, _, ev := newStepUC(nil)
	patient.visit = model.TrxPatientVisit{}
	err := uc.UpdatePatientVisit(adminCtx(), model.UpdatePatientVisitRequest{
		ID:                     testVisitID,
		ShortIDMstJourneyPoint: null.StringFrom("jp"),
	})
	assertRoomErr(t, err, 404, "404")
	assertNoStepWrite(t, patient)
	if ev.has("begin") {
		t.Fatalf("missing visit opened a transaction: %v", ev.seq)
	}
}

func TestInsertVisitTouchpoint_HiddenVisitMiss(t *testing.T) {
	cases := []struct {
		name  string
		visit model.TrxPatientVisit
		id    int64
	}{
		{name: "missing", id: testVisitID},
		{name: "other clinic", visit: model.TrxPatientVisit{ID: testVisitID, IDMstInstitution: testInstitutionID + 1}, id: testVisitID},
		{name: "id 0", visit: openVisitRow()},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			uc, patient, _, _ := newStepUC(nil)
			patient.visit = tc.visit
			_, err := uc.InsertVisitTouchpoint(adminCtx(), model.DtlPatientVisitRequest{
				IDTrxPatientVisit: tc.id,
				IDMstJourneyPoint: "jp",
			})
			assertRoomErr(t, err, 404, "404")
			assertNoStepWrite(t, patient)
		})
	}
}

func TestInsertPaths_UnresolvedColumnWritesNothing(t *testing.T) {
	cases := []struct {
		name  string
		point *model.MstJourneyPoint
		err   error
	}{
		{name: "unknown short_id", err: constant.ErrorRowNotFound},
		{name: "nil point"},
		{name: "zero id", point: &model.MstJourneyPoint{ShortID: "deadcol1"}},
	}
	for _, tc := range cases {
		tc := tc
		for _, path := range []string{"create", "touchpoint"} {
			t.Run(path+"/"+tc.name, func(t *testing.T) {
				uc, patient, _, _ := newStepUC(nil)
				uc.JourneyDB = missColumnJourney{point: tc.point, err: tc.err}
				var err error
				if path == "create" {
					err = uc.InsertNewVisit(adminCtx(), model.InsertNewVisitRequest{
						PatientUUID:         "patient",
						JourneyPointShortID: "deadcol1",
					})
				} else {
					_, err = uc.InsertVisitTouchpoint(adminCtx(), model.DtlPatientVisitRequest{
						IDTrxPatientVisit: testVisitID,
						IDMstJourneyPoint: "deadcol1",
					})
				}
				assertRoomErr(t, err, 404, "404")
				assertNoStepWrite(t, patient)
				if patient.recorded != nil && patient.recorded.IDMstJourneyPoint == 0 {
					t.Fatal("wrote a visit at column 0")
				}
				if patient.detail != nil && patient.detail.IDMstJourneyPoint == 0 {
					t.Fatal("wrote a step at column 0")
				}
			})
		}
	}
}

func TestInsertPaths_StepJourneyUnknownShortIDWritesNothing(t *testing.T) {
	for _, path := range []string{"create", "touchpoint"} {
		path := path
		t.Run(path, func(t *testing.T) {
			uc, patient, _, _ := newStepUC(nil)
			var err error
			if path == "create" {
				err = uc.InsertNewVisit(adminCtx(), model.InsertNewVisitRequest{
					PatientUUID:         "patient",
					JourneyPointShortID: "nosuchxx",
				})
			} else {
				_, err = uc.InsertVisitTouchpoint(adminCtx(), model.DtlPatientVisitRequest{
					IDTrxPatientVisit: testVisitID,
					IDMstJourneyPoint: "nosuchxx",
				})
			}
			assertRoomErr(t, err, 404, "404")
			assertNoStepWrite(t, patient)
		})
	}
}
