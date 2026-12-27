package visit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/faisalhardin/medilink/internal/entity/model"
	anamnesarepo "github.com/faisalhardin/medilink/internal/entity/repo/anamnesa"
	diagnosisrepo "github.com/faisalhardin/medilink/internal/entity/repo/diagnosis"
	procedurerepo "github.com/faisalhardin/medilink/internal/entity/repo/procedure"
)

func TestInsertNewVisit_AssignsSerial(t *testing.T) {
	for _, tc := range stepRoomCases(json.RawMessage(`{"a":1}`)) {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			uc, patient, _, ev := newStepUC(tc.rooms)
			err := uc.InsertNewVisit(adminCtx(), model.InsertNewVisitRequest{
				PatientUUID:         "patient",
				JourneyPointShortID: "jp",
				Notes:               tc.notes,
				ServicePointID:      tc.room,
			})
			if tc.wantName != "" {
				assertRoomErr(t, err, tc.wantCode, tc.wantName)
				assertNoSerial(t, ev)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(patient.serialClinics, []int64{testInstitutionID}) {
				t.Fatalf("serial taken for clinics %v", patient.serialClinics)
			}
			if !ev.before("serial", "record") || (tc.lock != 0 && !ev.before("lock", "serial")) {
				t.Fatalf("order %v", ev.seq)
			}
			if want := (sql.NullInt64{Int64: stepVisitSerial, Valid: true}); patient.recorded.VisitSerialNumber != want {
				t.Fatalf("recorded serial %+v", patient.recorded.VisitSerialNumber)
			}
		})
	}
}

type noPatientDB struct{ *stepPatient }

func (noPatientDB) GetPatients(context.Context, model.GetPatientParams) ([]model.MstPatientInstitution, error) {
	return nil, nil
}

func TestInsertNewVisit_RejectedCreateSkipsSerial(t *testing.T) {
	t.Run("unknown patient", func(t *testing.T) {
		uc, patient, _, ev := newStepUC(nil)
		uc.PatientDB = noPatientDB{patient}
		err := uc.InsertNewVisit(adminCtx(), model.InsertNewVisitRequest{PatientUUID: "nobody", JourneyPointShortID: "jp"})
		assertRoomErr(t, err, 400, "patient is not found")
		assertNoStepWrite(t, patient)
		assertNoSerial(t, ev)
	})
	t.Run("unknown column", func(t *testing.T) {
		uc, patient, _, ev := newStepUC(nil)
		err := uc.InsertNewVisit(adminCtx(), model.InsertNewVisitRequest{PatientUUID: "patient", JourneyPointShortID: "nosuchxx"})
		assertRoomErr(t, err, 404, "404")
		assertNoStepWrite(t, patient)
		assertNoSerial(t, ev)
	})
}

func TestInsertNewVisit_SerialErrorSkipsWrites(t *testing.T) {
	uc, patient, _, _ := newStepUC(nil)
	patient.serialErr = errors.New("counter down")
	err := uc.InsertNewVisit(adminCtx(), model.InsertNewVisitRequest{PatientUUID: "patient", JourneyPointShortID: "jp"})
	if !errors.Is(err, patient.serialErr) {
		t.Fatalf("error %v", err)
	}
	if len(patient.serialClinics) != 1 {
		t.Fatalf("serial taken %d times", len(patient.serialClinics))
	}
	assertNoStepWrite(t, patient)
}

func assertNoSerial(t *testing.T, ev *stepEvents) {
	t.Helper()
	if ev.has("serial") {
		t.Fatalf("rejected create took a serial: %v", ev.seq)
	}
}

type readPatientDB struct {
	lockPatientDB
	serial sql.NullInt64
}

func (d *readPatientDB) GetPatientVisits(context.Context, model.GetPatientVisitParams) ([]model.GetPatientVisitResponse, error) {
	visit := openVisitRow()
	visit.VisitSerialNumber = d.serial
	return []model.GetPatientVisitResponse{{TrxPatientVisit: visit}}, nil
}

func (d *readPatientDB) GetTrxVisitProduct(context.Context, model.GetVisitProductRequest) ([]model.TrxVisitProduct, error) {
	return nil, nil
}

type readAnamnesa struct{ anamnesarepo.AnamnesaDB }

func (readAnamnesa) GetDetailedByVisitID(context.Context, int64, int64) (*model.TrxAnamnesaDetailRow, bool, error) {
	return nil, false, nil
}

type readDiagnosis struct{ diagnosisrepo.DiagnosisDB }

func (readDiagnosis) GetActiveByVisitID(context.Context, int64, int64) ([]model.TrxDiagnosisWithDoctor, error) {
	return nil, nil
}

type readProcedure struct{ procedurerepo.ProcedureDB }

func (readProcedure) GetActiveByVisitID(context.Context, int64, int64) ([]model.TrxVisitProcedure, error) {
	return nil, nil
}

func TestVisitReads_ReturnSerial(t *testing.T) {
	reads := map[string]func(*VisitUC) (interface{}, error){
		"list": func(uc *VisitUC) (interface{}, error) {
			visits, err := uc.ListPatientVisits(adminCtx(), model.GetPatientVisitParams{})
			if len(visits) != 1 {
				return nil, errors.New("want one visit")
			}
			return visits[0], err
		},
		"detail": func(uc *VisitUC) (interface{}, error) {
			return uc.GetPatientVisitDetail(adminCtx(), model.GetPatientVisitParams{IDPatientVisit: testVisitID})
		},
		"detailed list": func(uc *VisitUC) (interface{}, error) {
			visits, err := uc.ListPatientVisitDetailed(adminCtx(), model.GetPatientVisitParams{})
			if len(visits) != 1 {
				return nil, errors.New("want one visit")
			}
			return visits[0], err
		},
	}
	cases := []struct {
		name   string
		serial sql.NullInt64
		want   string
	}{
		{name: "numbered", serial: sql.NullInt64{Int64: 12, Valid: true}, want: "12"},
		{name: "unnumbered", want: "null"},
	}
	for read, call := range reads {
		for _, tc := range cases {
			call, tc := call, tc
			t.Run(read+"/"+tc.name, func(t *testing.T) {
				uc := &VisitUC{
					PatientDB:   &readPatientDB{serial: tc.serial},
					AnamnesaDB:  readAnamnesa{},
					DiagnosisDB: readDiagnosis{},
					ProcedureDB: readProcedure{},
				}
				got, err := call(uc)
				if err != nil {
					t.Fatal(err)
				}
				body, err := json.Marshal(got)
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(body, &fields); err != nil {
					t.Fatal(err)
				}
				if string(fields["visit_serial_number"]) != tc.want || string(fields["id"]) != "100" {
					t.Fatalf("want serial %s in %s", tc.want, body)
				}
			})
		}
	}
}
