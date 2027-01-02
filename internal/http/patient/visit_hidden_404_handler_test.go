package patient

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/faisalhardin/medilink/internal/entity/constant"
	"github.com/faisalhardin/medilink/internal/entity/model"
	anamnesarepo "github.com/faisalhardin/medilink/internal/entity/repo/anamnesa"
	diagnosisrepo "github.com/faisalhardin/medilink/internal/entity/repo/diagnosis"
	institutionrepo "github.com/faisalhardin/medilink/internal/entity/repo/institution"
	journeyrepo "github.com/faisalhardin/medilink/internal/entity/repo/journey"
	patientrepo "github.com/faisalhardin/medilink/internal/entity/repo/patient"
	procedurerepo "github.com/faisalhardin/medilink/internal/entity/repo/procedure"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
	commonwriter "github.com/faisalhardin/medilink/internal/library/common/writer"
	"github.com/faisalhardin/medilink/internal/library/middlewares/auth"
	visituc "github.com/faisalhardin/medilink/internal/usecase/visit"
	"github.com/go-chi/chi/v5"
	"github.com/go-xorm/xorm"
)

const (
	wireClinicID int64 = 42
	wireVisitID  int64 = 100
)

type latestVisitSpy struct {
	visituc.VisitUC
	called bool
}

func (s *latestVisitSpy) GetPatientVisitDetail(context.Context, model.GetPatientVisitParams) (model.GetPatientVisitDetailResponse, error) {
	s.called = true
	return model.GetPatientVisitDetailResponse{
		TrxPatientVisit: model.TrxPatientVisit{ID: 77},
	}, nil
}

type wireTx struct{}

func (wireTx) Begin(context.Context) (*xorm.Session, error) { return nil, nil }
func (wireTx) Finish(*xorm.Session, *error)                 {}

type wireVisitDB struct {
	patientrepo.PatientDB
	visit         model.TrxPatientVisit
	recorded      *model.TrxPatientVisit
	detail        *model.DtlPatientVisit
	detailClinic  int64
	foreignNotes  bool
	touchpointID  int64
	noJourney     bool
	productWrites int
	stock         int64
}

func (d *wireVisitDB) LockVisitRow(context.Context, int64, int64) error { return nil }

func (d *wireVisitDB) GetPatients(context.Context, model.GetPatientParams) ([]model.MstPatientInstitution, error) {
	return []model.MstPatientInstitution{{ID: 5}}, nil
}

func (d *wireVisitDB) GetPatientVisitsByID(context.Context, int64) (model.TrxPatientVisit, error) {
	return d.visit, nil
}

func (d *wireVisitDB) GetPatientVisits(_ context.Context, p model.GetPatientVisitParams) ([]model.GetPatientVisitResponse, error) {
	if d.visit.ID == 0 || p.IDPatientVisit != d.visit.ID || p.IDMstInstitution != d.visit.IDMstInstitution {
		return nil, nil
	}
	return []model.GetPatientVisitResponse{{TrxPatientVisit: d.visit}}, nil
}

func (d *wireVisitDB) NextVisitSerialNumber(context.Context, int64) (int64, error) { return 1, nil }

func (d *wireVisitDB) RecordPatientVisit(_ context.Context, visit *model.TrxPatientVisit) error {
	copied := *visit
	d.recorded = &copied
	return nil
}

func (d *wireVisitDB) InsertDtlPatientVisit(_ context.Context, detail *model.DtlPatientVisit) error {
	copied := *detail
	d.detail = &copied
	return nil
}

func (d *wireVisitDB) GetDtlPatientVisit(_ context.Context, p model.GetDtlPatientVisitParams) ([]model.DtlPatientVisitWithShortID, error) {
	d.detailClinic = p.IDMstInstitution
	if p.IDMstInstitution != d.visit.IDMstInstitution {
		return nil, nil
	}
	if len(p.IDs) > 0 && (d.touchpointID == 0 || p.IDs[0] != d.touchpointID) {
		return nil, nil
	}
	if len(p.IDsTrxPatientVisit) > 0 && p.IDsTrxPatientVisit[0] != d.visit.ID {
		return nil, nil
	}
	d.foreignNotes = d.visit.IDMstInstitution != wireClinicID
	row := model.DtlPatientVisit{
		ID:                d.touchpointID,
		IDTrxPatientVisit: d.visit.ID,
		IDMstJourneyPoint: 7,
		Notes:             []byte(`{"secret":"foreign-notes"}`),
	}
	shortID := "jp"
	if d.noJourney {
		row.IDMstJourneyPoint = 0
		shortID = ""
	}
	return []model.DtlPatientVisitWithShortID{{DtlPatientVisit: row, ShortIDMstJourneyPoint: shortID}}, nil
}

type wireAnamnesa struct{ anamnesarepo.AnamnesaDB }

func (wireAnamnesa) GetDetailedByVisitID(context.Context, int64, int64) (*model.TrxAnamnesaDetailRow, bool, error) {
	return nil, false, nil
}

type wireDiagnosis struct{ diagnosisrepo.DiagnosisDB }

func (wireDiagnosis) GetActiveByVisitID(context.Context, int64, int64) ([]model.TrxDiagnosisWithDoctor, error) {
	return nil, nil
}

type wireProcedure struct{ procedurerepo.ProcedureDB }

func (wireProcedure) GetActiveByVisitID(context.Context, int64, int64) ([]model.TrxVisitProcedure, error) {
	return nil, nil
}

func (d *wireVisitDB) GetTrxVisitProduct(context.Context, model.GetVisitProductRequest) ([]model.TrxVisitProduct, error) {
	return nil, nil
}

func (d *wireVisitDB) UpsertTrxVisitProduct(context.Context, *model.TrxVisitProduct) error {
	d.productWrites++
	return nil
}

func (d *wireVisitDB) InsertTrxVisitProduct(context.Context, *model.TrxVisitProduct) error {
	d.productWrites++
	return nil
}

type wireInstitution struct {
	institutionrepo.InstitutionDB
	db *wireVisitDB
}

func (w wireInstitution) FindTrxInstitutionProductJoinStockByParams(context.Context, model.FindTrxInstitutionProductParams) ([]model.GetInstitutionProductResponse, error) {
	return []model.GetInstitutionProductResponse{{ID: 1, Name: "gauze", Quantity: w.db.stock, IsItem: true, Price: 1, UnitType: "pcs"}}, nil
}

func (w wireInstitution) UpdateDtlInstitutionProductStock(_ context.Context, stock *model.DtlInstitutionProductStock) error {
	w.db.stock = stock.Quantity
	return nil
}

func (w wireInstitution) AtomicRestockProduct(_ context.Context, productID int64, delta int64) error {
	w.db.stock += delta
	return nil
}

func (w wireInstitution) AtomicReduceProductStock(_ context.Context, productID int64, quantity int64, isItem bool) error {
	if isItem {
		w.db.stock -= quantity
	}
	return nil
}

type wireJourney struct {
	journeyrepo.JourneyDB
	miss  map[string]struct{}
	rooms []model.PickerRoom
	// hiddenBoards are the short ids of columns on a hidden board.
	hiddenBoards map[string]struct{}
}

func (j wireJourney) GetJourneyPointByShortID(_ context.Context, shortID string, institutionID int64) (*model.MstJourneyPoint, error) {
	if _, hidden := j.miss[shortID]; hidden {
		return nil, constant.ErrorRowNotFound
	}
	return &model.MstJourneyPoint{
		ID: 7, Name: "Start", ShortID: shortID,
		IDMstInstitution: institutionID, IDMstJourneyBoard: 3,
	}, nil
}

func (j wireJourney) GetJourneyBoardByJourneyPoint(_ context.Context, point model.MstJourneyPoint) (model.MstJourneyBoard, error) {
	_, hidden := j.hiddenBoards[point.ShortID]
	return model.MstJourneyBoard{ID: 3, HiddenAt: sql.NullTime{Time: time.Now(), Valid: hidden}}, nil
}

func (j wireJourney) ListColumnRooms(context.Context, int64, int64) ([]model.PickerRoom, error) {
	return j.rooms, nil
}

func (j wireJourney) LockRoomShare(_ context.Context, clinicID, roomID int64) (*model.MstServicePoint, error) {
	return &model.MstServicePoint{ID: roomID, IDMstInstitution: clinicID}, nil
}

func wireUC(db *wireVisitDB, rooms []model.PickerRoom) *visituc.VisitUC {
	return &visituc.VisitUC{
		PatientDB:       db,
		JourneyDB:       wireJourney{miss: map[string]struct{}{"nosuchxx": {}}, rooms: rooms, hiddenBoards: map[string]struct{}{"hiddenjp": {}}},
		InstitutionRepo: wireInstitution{db: db},
		AnamnesaDB:      wireAnamnesa{},
		DiagnosisDB:     wireDiagnosis{},
		ProcedureDB:     wireProcedure{},
		Transaction:     wireTx{},
	}
}

func ownVisit() model.TrxPatientVisit {
	return model.TrxPatientVisit{ID: wireVisitID, IDMstInstitution: wireClinicID}
}

func wireReq(method, target, body, id string) *http.Request {
	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	var req *http.Request
	if reader == nil {
		req = httptest.NewRequest(method, target, nil)
	} else {
		req = httptest.NewRequest(method, target, reader)
	}
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
	}
	rctx := chi.NewRouteContext()
	if id != "" {
		rctx.URLParams.Add("id", id)
	}
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	ctx = auth.SetUserDetailToCtx(ctx, model.UserJWTPayload{
		InstitutionID: wireClinicID,
		Email:         "caller@clinic.test",
	})
	return req.WithContext(ctx)
}

func printWire(t *testing.T, name string, rec *httptest.ResponseRecorder, want error) {
	t.Helper()
	fmt.Printf("WIRE %s status=%d body=%s\n", name, rec.Code, rec.Body.Bytes())
	got := httptest.NewRecorder()
	if err := commonwriter.SetError(context.Background(), got, want); err != nil {
		t.Fatal(err)
	}
	if rec.Code != got.Code || !bytes.Equal(rec.Body.Bytes(), got.Body.Bytes()) {
		t.Fatalf("got %d %s want %d %s", rec.Code, rec.Body.Bytes(), got.Code, got.Body.Bytes())
	}
}

func assertNoColumnWrite(t *testing.T, db *wireVisitDB) {
	t.Helper()
	if db.recorded != nil {
		t.Fatalf("wrote visit column %d", db.recorded.IDMstJourneyPoint)
	}
	if db.detail != nil {
		t.Fatalf("wrote step column %d", db.detail.IDMstJourneyPoint)
	}
}

func TestHiddenVisit404Wire(t *testing.T) {
	notFound := commonerr.Set404()
	missBody := commonerr.SetNewBadRequest("invalid", "no patient visit found")

	t.Run("GET /v1/visit/0", func(t *testing.T) {
		spy := &latestVisitSpy{}
		h := &PatientHandler{VisitUC: spy}
		rec := httptest.NewRecorder()
		h.GetPatientVisits(rec, wireReq(http.MethodGet, "/v1/visit/0", "", "0"))
		printWire(t, "GET /v1/visit/0", rec, notFound)
		if spy.called {
			t.Fatal("GET /v1/visit/0 looked up a visit")
		}
	})

	t.Run("GET /v1/visit/-5", func(t *testing.T) {
		spy := &latestVisitSpy{}
		h := &PatientHandler{VisitUC: spy}
		rec := httptest.NewRecorder()
		h.GetPatientVisits(rec, wireReq(http.MethodGet, "/v1/visit/-5", "", "-5"))
		printWire(t, "GET /v1/visit/-5", rec, notFound)
		if spy.called {
			t.Fatal("GET /v1/visit/-5 looked up a visit")
		}
	})

	t.Run("move other clinic", func(t *testing.T) {
		db := &wireVisitDB{visit: model.TrxPatientVisit{ID: wireVisitID, IDMstInstitution: wireClinicID + 1}}
		h := &PatientHandler{VisitUC: wireUC(db, nil)}
		rec := httptest.NewRecorder()
		h.UpdatePatientVisit(rec, wireReq(http.MethodPut, "/v1/visit/100", `{"journey_point_id":"jp"}`, "100"))
		printWire(t, "PUT /v1/visit/100 other clinic", rec, notFound)
		assertNoColumnWrite(t, db)
	})

	t.Run("touchpoint other clinic", func(t *testing.T) {
		db := &wireVisitDB{visit: model.TrxPatientVisit{ID: wireVisitID, IDMstInstitution: wireClinicID + 1}}
		h := &PatientHandler{VisitUC: wireUC(db, nil)}
		rec := httptest.NewRecorder()
		body := `{"id_trx_patient_visit":100,"id_mst_journey_point":"jp"}`
		h.UpsertVisitTouchpoint(rec, wireReq(http.MethodPost, "/v1/visit-detail", body, ""))
		printWire(t, "POST /v1/visit-detail other clinic", rec, notFound)
		assertNoColumnWrite(t, db)
	})

	t.Run("move missing", func(t *testing.T) {
		db := &wireVisitDB{}
		h := &PatientHandler{VisitUC: wireUC(db, nil)}
		rec := httptest.NewRecorder()
		h.UpdatePatientVisit(rec, wireReq(http.MethodPut, "/v1/visit/100", `{"journey_point_id":"jp"}`, "100"))
		printWire(t, "PUT /v1/visit/100 missing", rec, notFound)
		assertNoColumnWrite(t, db)
	})

	t.Run("touchpoint missing", func(t *testing.T) {
		db := &wireVisitDB{}
		h := &PatientHandler{VisitUC: wireUC(db, nil)}
		rec := httptest.NewRecorder()
		body := `{"id_trx_patient_visit":100,"id_mst_journey_point":"jp"}`
		h.UpsertVisitTouchpoint(rec, wireReq(http.MethodPost, "/v1/visit-detail", body, ""))
		printWire(t, "POST /v1/visit-detail missing", rec, notFound)
		assertNoColumnWrite(t, db)
	})

	t.Run("create unknown short_id", func(t *testing.T) {
		db := &wireVisitDB{visit: ownVisit()}
		h := &PatientHandler{VisitUC: wireUC(db, nil)}
		rec := httptest.NewRecorder()
		h.InsertNewVisit(rec, wireReq(http.MethodPost, "/v1/visit", `{"patient_uuid":"p","journey_point_id":"nosuchxx"}`, ""))
		printWire(t, "POST /v1/visit unknown short_id", rec, notFound)
		assertNoColumnWrite(t, db)
	})

	t.Run("touchpoint unknown short_id", func(t *testing.T) {
		db := &wireVisitDB{visit: ownVisit()}
		h := &PatientHandler{VisitUC: wireUC(db, nil)}
		rec := httptest.NewRecorder()
		body := `{"id_trx_patient_visit":100,"id_mst_journey_point":"nosuchxx"}`
		h.UpsertVisitTouchpoint(rec, wireReq(http.MethodPost, "/v1/visit-detail", body, ""))
		printWire(t, "POST /v1/visit-detail unknown short_id", rec, notFound)
		assertNoColumnWrite(t, db)
	})

	t.Run("move unknown column", func(t *testing.T) {
		db := &wireVisitDB{visit: ownVisit()}
		h := &PatientHandler{VisitUC: wireUC(db, nil)}
		rec := httptest.NewRecorder()
		h.UpdatePatientVisit(rec, wireReq(http.MethodPut, "/v1/visit/100", `{"journey_point_id":"nosuchxx"}`, "100"))
		printWire(t, "PUT /v1/visit/100 unknown column", rec, notFound)
		assertNoColumnWrite(t, db)
	})

	t.Run("GET other clinic", func(t *testing.T) {
		db := &wireVisitDB{visit: model.TrxPatientVisit{ID: wireVisitID, IDMstInstitution: wireClinicID + 1}}
		h := &PatientHandler{VisitUC: wireUC(db, nil)}
		rec := httptest.NewRecorder()
		h.GetPatientVisits(rec, wireReq(http.MethodGet, "/v1/visit/100", "", "100"))
		printWire(t, "GET /v1/visit/100 other clinic", rec, notFound)
		if db.detailClinic != wireClinicID {
			t.Fatalf("touchpoint lookup clinic %d", db.detailClinic)
		}
		if db.foreignNotes || bytes.Contains(rec.Body.Bytes(), []byte("foreign-notes")) {
			t.Fatal("other clinic touchpoints leaked")
		}
	})

	t.Run("GET missing", func(t *testing.T) {
		db := &wireVisitDB{visit: ownVisit()}
		h := &PatientHandler{VisitUC: wireUC(db, nil)}
		rec := httptest.NewRecorder()
		h.GetPatientVisits(rec, wireReq(http.MethodGet, "/v1/visit/999", "", "999"))
		printWire(t, "GET /v1/visit/999 missing", rec, notFound)
	})

	t.Run("GET /v1/visit-detail without visit id", func(t *testing.T) {
		db := &wireVisitDB{visit: ownVisit()}
		h := &PatientHandler{VisitUC: wireUC(db, nil)}
		rec := httptest.NewRecorder()
		h.GetVisitTouchpoint(rec, wireReq(http.MethodGet, "/v1/visit-detail/4", "", "4"))
		printWire(t, "GET /v1/visit-detail/4 without id_trx_patient_visit", rec, missBody)
		if bytes.Equal(rec.Body.Bytes(), mustWire(t, notFound)) {
			t.Fatal("missing visit id on GET /v1/visit-detail returned 404")
		}
	})

	t.Run("product other clinic visit", func(t *testing.T) {
		db := &wireVisitDB{
			visit:        model.TrxPatientVisit{ID: wireVisitID, IDMstInstitution: wireClinicID + 1},
			touchpointID: 9,
			stock:        10,
		}
		h := &PatientHandler{VisitUC: wireUC(db, nil)}
		rec := httptest.NewRecorder()
		body := `{"visit_id":100,"patient_visit_detail":9,"products":[{"id":1,"quantity":2}]}`
		h.InsertVisitProduct(rec, wireReq(http.MethodPost, "/v1/visit/product", body, ""))
		printWire(t, "POST /v1/visit/product other clinic visit", rec, notFound)
		if db.productWrites != 0 || db.stock != 10 {
			t.Fatalf("foreign visit wrote products=%d stock=%d", db.productWrites, db.stock)
		}
	})

	t.Run("product other clinic touchpoint", func(t *testing.T) {
		db := &wireVisitDB{visit: ownVisit(), touchpointID: 9, stock: 10}
		h := &PatientHandler{VisitUC: wireUC(db, nil)}
		rec := httptest.NewRecorder()
		body := `{"visit_id":100,"patient_visit_detail":88,"products":[{"id":1,"quantity":2}]}`
		h.InsertVisitProduct(rec, wireReq(http.MethodPost, "/v1/visit/product", body, ""))
		printWire(t, "POST /v1/visit/product other clinic touchpoint", rec, notFound)
		if db.productWrites != 0 || db.stock != 10 {
			t.Fatalf("foreign touchpoint wrote products=%d stock=%d", db.productWrites, db.stock)
		}
	})

	t.Run("GET own clinic touchpoint without journey point", func(t *testing.T) {
		db := &wireVisitDB{visit: ownVisit(), touchpointID: 9, noJourney: true}
		h := &PatientHandler{VisitUC: wireUC(db, nil)}
		rec := httptest.NewRecorder()
		h.GetPatientVisits(rec, wireReq(http.MethodGet, "/v1/visit/100", "", "100"))
		fmt.Printf("WIRE GET /v1/visit/100 own clinic touchpoint without journey point status=%d body=%s\n", rec.Code, rec.Body.Bytes())
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d body %s", rec.Code, rec.Body.Bytes())
		}
		var payload struct {
			Data struct {
				Points []map[string]json.RawMessage `json:"patient_journeypoints"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.Data.Points) != 1 {
			t.Fatalf("touchpoints %d body %s", len(payload.Data.Points), rec.Body.Bytes())
		}
		got, ok := payload.Data.Points[0]["journey_point_id"]
		if !ok || string(got) != `""` {
			t.Fatalf("journey_point_id %s", got)
		}
	})

	t.Run("product own clinic touchpoint without journey point", func(t *testing.T) {
		db := &wireVisitDB{visit: ownVisit(), touchpointID: 9, noJourney: true, stock: 10}
		h := &PatientHandler{VisitUC: wireUC(db, nil)}
		rec := httptest.NewRecorder()
		body := `{"visit_id":100,"patient_visit_detail":9,"products":[{"id":1,"quantity":2}]}`
		h.InsertVisitProduct(rec, wireReq(http.MethodPost, "/v1/visit/product", body, ""))
		fmt.Printf("WIRE POST /v1/visit/product own clinic touchpoint without journey point status=%d body=%s\n", rec.Code, rec.Body.Bytes())
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d body %s", rec.Code, rec.Body.Bytes())
		}
		if db.productWrites != 1 {
			t.Fatalf("product writes %d", db.productWrites)
		}
	})

	t.Run("move room_required", func(t *testing.T) {
		db := &wireVisitDB{visit: ownVisit()}
		rooms := []model.PickerRoom{{ID: 11, Name: "A"}, {ID: 12, Name: "B"}}
		h := &PatientHandler{VisitUC: wireUC(db, rooms)}
		rec := httptest.NewRecorder()
		h.UpdatePatientVisit(rec, wireReq(http.MethodPut, "/v1/visit/100", `{"journey_point_id":"jp"}`, "100"))
		printWire(t, "PUT /v1/visit/100 room_required", rec, commonerr.RoomRequired())
		assertNoColumnWrite(t, db)
	})

	t.Run("move room_not_in_column", func(t *testing.T) {
		db := &wireVisitDB{visit: ownVisit()}
		rooms := []model.PickerRoom{{ID: 12, Name: "B"}}
		h := &PatientHandler{VisitUC: wireUC(db, rooms)}
		rec := httptest.NewRecorder()
		h.UpdatePatientVisit(rec, wireReq(http.MethodPut, "/v1/visit/100", `{"journey_point_id":"jp","service_point_id":11}`, "100"))
		printWire(t, "PUT /v1/visit/100 room_not_in_column", rec, commonerr.RoomNotInColumn())
		assertNoColumnWrite(t, db)
	})
}

func TestHiddenBoard404Wire(t *testing.T) {
	rooms := []model.PickerRoom{{ID: 11, Name: "A"}, {ID: 12, Name: "B"}}
	locked := ownVisit()
	locked.CompensationLockedAt = sql.NullTime{Time: time.Now(), Valid: true}
	create := func(h *PatientHandler, column string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.InsertNewVisit(rec, wireReq(http.MethodPost, "/v1/visit", `{"patient_uuid":"p","journey_point_id":"`+column+`"}`, ""))
		return rec
	}
	move := func(h *PatientHandler, column string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.UpdatePatientVisit(rec, wireReq(http.MethodPatch, "/v1/visit/100", `{"journey_point_id":"`+column+`"}`, "100"))
		return rec
	}
	for _, tc := range []struct {
		name  string
		send  func(*PatientHandler, string) *httptest.ResponseRecorder
		visit model.TrxPatientVisit
		rooms []model.PickerRoom
	}{
		{name: "POST /v1/visit", send: create, visit: ownVisit()},
		{name: "POST /v1/visit several rooms", send: create, visit: ownVisit(), rooms: rooms},
		{name: "PATCH /v1/visit/100", send: move, visit: ownVisit()},
		{name: "PATCH /v1/visit/100 several rooms", send: move, visit: ownVisit(), rooms: rooms},
		{name: "PATCH /v1/visit/100 locked visit", send: move, visit: locked},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			db := &wireVisitDB{visit: tc.visit}
			h := &PatientHandler{VisitUC: wireUC(db, tc.rooms)}
			unknown, hidden := tc.send(h, "nosuchxx"), tc.send(h, "hiddenjp")
			printWire(t, tc.name+" hidden board", hidden, commonerr.Set404())
			if hidden.Code != unknown.Code || !bytes.Equal(hidden.Body.Bytes(), unknown.Body.Bytes()) {
				t.Fatalf("hidden %d %s unknown %d %s", hidden.Code, hidden.Body.Bytes(), unknown.Code, unknown.Body.Bytes())
			}
			assertNoColumnWrite(t, db)
		})
	}
}

func mustWire(t *testing.T, err error) []byte {
	t.Helper()
	rec := httptest.NewRecorder()
	if writeErr := commonwriter.SetError(context.Background(), rec, err); writeErr != nil {
		t.Fatal(writeErr)
	}
	return rec.Body.Bytes()
}
