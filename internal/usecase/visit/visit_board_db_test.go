package visit

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	"github.com/faisalhardin/medilink/internal/entity/model"
	xormlib "github.com/faisalhardin/medilink/internal/library/db/xorm"
	journeyrepo "github.com/faisalhardin/medilink/internal/repo/journey"
	"github.com/volatiletech/null/v8"
)

const boardVisitID int64 = 500

// newBoardDB adds board 1 (column 11 "cola") and board 2 (column 21 "colb") to
// the throwaway schema, with a visit of patient 101 on board 1. The usecase runs
// on the real patient and journey repos, except for the fixed patient lookup.
func newBoardDB(t *testing.T) (*serialDB, *journeyrepo.JourneyDB, *VisitUC) {
	t.Helper()
	d := newSerialDB(t)
	if _, err := d.eng.DB().DB.Exec(`INSERT INTO mdl_mst_journey_board (id, "name", id_mst_institution, create_time, update_time)
		VALUES (1, 'A', $1::int8, now(), now()), (2, 'B', $1::int8, now(), now())`, testInstitutionID); err != nil {
		t.Fatalf("insert boards: %v", err)
	}
	if _, err := d.eng.DB().DB.Exec(`INSERT INTO mdl_trx_patient_visit (id, id_mst_patient, id_mst_institution, id_mst_journey_board, id_mst_journey_point, create_time, update_time)
		VALUES ($1, 101, $2, 1, 11, now(), now())`, boardVisitID, testInstitutionID); err != nil {
		t.Fatalf("insert visit: %v", err)
	}
	d.exec(t, `
		INSERT INTO mdl_mst_journey_point (id, "name", short_id, id_mst_journey_board) VALUES (11, 'Col A', 'cola', 1), (21, 'Col B', 'colb', 2);
		INSERT INTO mdl_mst_patient_institution (id, "uuid", "name", sex) VALUES (101, 'patient', 'P', 'male')`)
	journey := journeyrepo.NewJourneyDB(&journeyrepo.JourneyDB{DB: d.conn})
	return d, journey, &VisitUC{
		PatientDB:   &createPatientDB{Conn: d.repo, patientID: 102},
		JourneyDB:   journey,
		AnamnesaDB:  readAnamnesa{},
		DiagnosisDB: readDiagnosis{},
		ProcedureDB: readProcedure{},
		Transaction: xormlib.NewTransaction(d.conn),
	}
}

// boardVisits returns every visit as "patient:column/board".
func (d *serialDB) boardVisits(t *testing.T) []string {
	t.Helper()
	return d.rows(t, `SELECT id_mst_patient || ':' || id_mst_journey_point || '/' || id_mst_journey_board
		FROM mdl_trx_patient_visit ORDER BY id_mst_patient`)
}

// written returns every row of the tables a create or move writes to.
func (d *serialDB) written(t *testing.T) []string {
	t.Helper()
	return d.rows(t, `
		SELECT 'visit ' || v::text FROM mdl_trx_patient_visit v
		UNION ALL SELECT 'touchpoint ' || p::text FROM mdl_dtl_patient_visit p
		UNION ALL SELECT 'counter ' || s::text FROM mdl_mst_visit_serial s
		ORDER BY 1`)
}

func TestVisitBoardDB_MoveUpdatesBoard(t *testing.T) {
	for name, clientBoard := range map[string]null.Int64{"no board_id": {}, "wrong board_id": null.Int64From(99)} {
		clientBoard := clientBoard
		t.Run(name, func(t *testing.T) {
			d, _, uc := newBoardDB(t)
			err := uc.UpdatePatientVisit(staffCtx(), model.UpdatePatientVisitRequest{
				ID:                     boardVisitID,
				IDMstJourneyBoard:      clientBoard,
				ShortIDMstJourneyPoint: null.StringFrom("colb"),
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := d.boardVisits(t); !reflect.DeepEqual(got, []string{"101:21/2"}) {
				t.Fatalf("visits %q", got)
			}
		})
	}
}

func TestVisitBoardDB_BoardIDWithoutMoveKeepsBoard(t *testing.T) {
	d, _, uc := newBoardDB(t)
	err := uc.UpdatePatientVisit(staffCtx(), model.UpdatePatientVisitRequest{ID: boardVisitID, IDMstJourneyBoard: null.Int64From(2)})
	if err != nil {
		t.Fatal(err)
	}
	if got := d.boardVisits(t); !reflect.DeepEqual(got, []string{"101:11/1"}) {
		t.Fatalf("visits %q", got)
	}
}

func TestVisitBoardDB_HiddenTarget(t *testing.T) {
	d, _, uc := newBoardDB(t)
	d.exec(t, fmt.Sprintf(`
		UPDATE mdl_mst_journey_board SET hidden_at = now() WHERE id = 2;
		INSERT INTO mdl_mst_visit_serial (id_mst_institution, next_visit_serial_number) VALUES (%d, 8)`, testInstitutionID))
	create := func(ctx context.Context) error {
		return uc.InsertNewVisit(ctx, model.InsertNewVisitRequest{PatientUUID: "patient", JourneyPointShortID: "colb"})
	}
	move := func(ctx context.Context) error {
		return uc.UpdatePatientVisit(ctx, model.UpdatePatientVisitRequest{ID: boardVisitID, ShortIDMstJourneyPoint: null.StringFrom("colb")})
	}

	before := d.written(t)
	assertRoomErr(t, create(staffCtx()), 404, "404")
	assertRoomErr(t, move(staffCtx()), 404, "404")
	if after := d.written(t); len(before) != 2 || !reflect.DeepEqual(before, after) {
		t.Fatalf("before %q after %q", before, after)
	}

	if err := create(adminCtx()); err != nil {
		t.Fatalf("administrator create: %v", err)
	}
	if err := move(adminCtx()); err != nil {
		t.Fatalf("administrator move: %v", err)
	}
	if got := d.boardVisits(t); !reflect.DeepEqual(got, []string{"101:21/2", "102:21/2"}) {
		t.Fatalf("visits %q", got)
	}
}

func TestVisitBoardDB_HistoryOnHiddenBoardStaysReadable(t *testing.T) {
	d, _, uc := newBoardDB(t)
	d.exec(t, `UPDATE mdl_mst_journey_board SET hidden_at = now() WHERE id = 1`)

	visits, err := uc.ListPatientVisits(staffCtx(), model.GetPatientVisitParams{PatientUUID: "patient"})
	if err != nil {
		t.Fatal(err)
	}
	if len(visits) != 1 || visits[0].ID != boardVisitID || visits[0].IDMstJourneyBoard != 1 {
		t.Fatalf("history %+v", visits)
	}
	detail, err := uc.GetPatientVisitDetail(staffCtx(), model.GetPatientVisitParams{IDPatientVisit: boardVisitID})
	if err != nil {
		t.Fatal(err)
	}
	if detail.ID != boardVisitID || detail.IDMstJourneyBoard != 1 {
		t.Fatalf("detail %+v", detail)
	}
}

func TestVisitBoardDB_RenameKeepsBoardHidden(t *testing.T) {
	d, journey, _ := newBoardDB(t)
	d.exec(t, `UPDATE mdl_mst_journey_board SET hidden_at = '2026-12-01T00:00:00Z' WHERE id = 1`)
	const query = `SELECT "name" || '=' || COALESCE((hidden_at = '2026-12-01T00:00:00Z')::text, 'null') FROM mdl_mst_journey_board WHERE id = 1`

	err := journey.UpdateJourneyBoard(context.Background(), &model.MstJourneyBoard{ID: 1, Name: "Renamed", IDMstInstitution: testInstitutionID})
	if err != nil {
		t.Fatal(err)
	}
	if got := d.rows(t, query); !reflect.DeepEqual(got, []string{"Renamed=true"}) {
		t.Fatalf("board %q", got)
	}
}
