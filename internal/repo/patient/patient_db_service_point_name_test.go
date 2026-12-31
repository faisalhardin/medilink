package patient

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/faisalhardin/medilink/internal/entity/constant/database"
	"github.com/faisalhardin/medilink/internal/entity/model"
	xormlib "github.com/faisalhardin/medilink/internal/library/db/xorm"
	"github.com/go-xorm/xorm"
)

func TestServicePointNameJoinCond(t *testing.T) {
	if !strings.Contains(dtlServicePointJoinCond, "sp.id = mdpv.id_mst_service_point") {
		t.Errorf("join does not use the note's own room: %s", dtlServicePointJoinCond)
	}
	if !strings.Contains(dtlServicePointJoinCond, "sp.id_mst_institution = ?") {
		t.Errorf("join does not bind the caller clinic: %s", dtlServicePointJoinCond)
	}
	if strings.Contains(dtlServicePointJoinCond, "delete_time") {
		t.Errorf("join filters archived rooms out: %s", dtlServicePointJoinCond)
	}
}

func TestServicePointNameMarshalsNull(t *testing.T) {
	raw, err := json.Marshal(model.DtlPatientVisitWithShortID{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"service_point_name":null`) {
		t.Fatalf("missing json null: %s", raw)
	}
}

func TestGetDtlPatientVisitServicePointName(t *testing.T) {
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		dsn = "postgresql://postgres@127.0.0.1:5432/postgres?sslmode=disable&timezone=UTC"
	}
	eng, err := xorm.NewEngine("postgres", dsn)
	if err != nil {
		t.Skipf("postgres engine: %v", err)
	}
	if err := eng.Ping(); err != nil {
		t.Skipf("postgres ping: %v", err)
	}
	db := &Conn{DB: &xormlib.DBConnect{MasterDB: eng, SlaveDB: eng}}
	suffix := fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000_000)

	inst := model.Institution{Name: "be90-room-" + suffix, StaffNumber: 1, MaxStaff: 10}
	if _, err := eng.Table("mdl_mst_institution").Insert(&inst); err != nil {
		t.Fatalf("insert clinic: %v", err)
	}
	otherInst := model.Institution{Name: "be90-other-" + suffix, StaffNumber: 1, MaxStaff: 10}
	if _, err := eng.Table("mdl_mst_institution").Insert(&otherInst); err != nil {
		t.Fatalf("insert other clinic: %v", err)
	}
	visit := model.TrxPatientVisit{IDMstPatient: 1, IDMstInstitution: inst.ID, IDMstJourneyBoard: 1, ProductCart: []byte("[]"), VisitSerialNumber: sql.NullInt64{Int64: 1, Valid: true}}
	if _, err := eng.Table(model.TrxPatientVisitTableName).Insert(&visit); err != nil {
		t.Fatalf("insert visit: %v", err)
	}

	activeRoom := model.MstServicePoint{Name: "be90-active-" + suffix, IDMstInstitution: inst.ID}
	archivedRoom := model.MstServicePoint{Name: "be90-archived-" + suffix, IDMstInstitution: inst.ID}
	otherRoom := model.MstServicePoint{Name: "be90-foreign-" + suffix, IDMstInstitution: otherInst.ID}
	for _, room := range []*model.MstServicePoint{&activeRoom, &archivedRoom, &otherRoom} {
		if _, err := eng.Table(database.MstServicePointTable).Insert(room); err != nil {
			t.Fatalf("insert room: %v", err)
		}
	}
	if _, err := eng.Exec("UPDATE mdl_mst_service_point SET delete_time = now() WHERE id = ?", archivedRoom.ID); err != nil {
		t.Fatalf("archive room: %v", err)
	}

	t.Cleanup(func() {
		_, _ = eng.Exec("DELETE FROM mdl_dtl_patient_visit WHERE id_trx_patient_visit = ?", visit.ID)
		_, _ = eng.Exec("DELETE FROM mdl_trx_patient_visit WHERE id = ?", visit.ID)
		_, _ = eng.Exec("DELETE FROM mdl_mst_service_point WHERE id = ANY(ARRAY[?,?,?])", activeRoom.ID, archivedRoom.ID, otherRoom.ID)
		_, _ = eng.Exec("DELETE FROM mdl_mst_institution WHERE id = ANY(ARRAY[?,?])", inst.ID, otherInst.ID)
	})

	notes := map[string]*model.DtlPatientVisit{
		"active":   {IDMstServicePoint: activeRoom.ID},
		"archived": {IDMstServicePoint: archivedRoom.ID},
		"foreign":  {IDMstServicePoint: otherRoom.ID},
		"noroom":   {IDMstServicePoint: 0},
	}
	for name, note := range notes {
		note.IDTrxPatientVisit = visit.ID
		note.ActionBy = 1
		note.Notes = []byte("null")
		note.Contributors = []byte("null")
		if _, err := eng.Table(model.DtlPatientVisitTableName).Insert(note); err != nil {
			t.Fatalf("insert note %s: %v", name, err)
		}
	}

	got, err := db.GetDtlPatientVisit(context.Background(), model.GetDtlPatientVisitParams{
		IDsTrxPatientVisit: []int64{visit.ID},
		IDMstInstitution:   inst.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(notes) {
		t.Fatalf("want %d notes, got %d: %+v", len(notes), len(got), got)
	}
	byID := map[int64]model.DtlPatientVisitWithShortID{}
	for _, row := range got {
		byID[row.ID] = row
	}

	for _, tc := range []struct {
		name string
		want string
	}{
		{"active", activeRoom.Name},
		{"archived", archivedRoom.Name},
		{"foreign", ""},
		{"noroom", ""},
	} {
		row, ok := byID[notes[tc.name].ID]
		if !ok {
			t.Fatalf("note %s missing from result", tc.name)
		}
		if tc.want == "" {
			if row.ServicePointName.Valid {
				t.Errorf("note %s: want null, got %q", tc.name, row.ServicePointName.String)
			}
			continue
		}
		if row.ServicePointName.String != tc.want {
			t.Errorf("note %s: want %q, got %q (valid=%t)", tc.name, tc.want, row.ServicePointName.String, row.ServicePointName.Valid)
		}
	}
}
