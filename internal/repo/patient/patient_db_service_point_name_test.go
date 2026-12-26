package patient

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/faisalhardin/medilink/internal/entity/model"
	xormlib "github.com/faisalhardin/medilink/internal/library/db/xorm"
	"github.com/go-xorm/xorm"
)

func TestGetDtlPatientVisit_ServicePointName(t *testing.T) {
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

	clinicA := model.Institution{Name: "be91-a-" + suffix, StaffNumber: 1, MaxStaff: 10}
	if _, err := eng.Table("mdl_mst_institution").Insert(&clinicA); err != nil {
		t.Fatalf("insert clinic A: %v", err)
	}
	clinicB := model.Institution{Name: "be91-b-" + suffix, StaffNumber: 1, MaxStaff: 10}
	if _, err := eng.Table("mdl_mst_institution").Insert(&clinicB); err != nil {
		t.Fatalf("insert clinic B: %v", err)
	}

	activeName := "be91-active-" + suffix
	archivedName := "be91-archived-" + suffix
	otherClinicName := "be91-other-clinic-" + suffix
	orphanName := "be91-orphan-" + suffix
	roomActive := model.MstServicePoint{Name: activeName, IDMstInstitution: clinicA.ID}
	roomArchived := model.MstServicePoint{Name: archivedName, IDMstInstitution: clinicA.ID}
	roomOtherClinic := model.MstServicePoint{Name: otherClinicName, IDMstInstitution: clinicB.ID}
	// An unresolved orphan: a room left on clinic 0 by the migration note in schema.sql.
	roomOrphan := model.MstServicePoint{Name: orphanName}
	for _, room := range []*model.MstServicePoint{&roomActive, &roomArchived, &roomOtherClinic, &roomOrphan} {
		if _, err := eng.Table("mdl_mst_service_point").Insert(room); err != nil {
			t.Fatalf("insert room %s: %v", room.Name, err)
		}
	}
	if _, err := eng.Exec("UPDATE mdl_mst_service_point SET delete_time = now() WHERE id = ?", roomArchived.ID); err != nil {
		t.Fatalf("archive room: %v", err)
	}

	var missingRoomID int64
	if _, err := eng.SQL("SELECT COALESCE(MAX(id), 0) + 1000 FROM mdl_mst_service_point").Get(&missingRoomID); err != nil {
		t.Fatalf("free room id: %v", err)
	}

	visit := model.TrxPatientVisit{IDMstPatient: 1, IDMstInstitution: clinicA.ID, IDMstJourneyBoard: 1, ProductCart: []byte("[]")}
	if _, err := eng.Table(model.TrxPatientVisitTableName).Insert(&visit); err != nil {
		t.Fatalf("insert visit: %v", err)
	}
	t.Cleanup(func() {
		_, _ = eng.Exec("DELETE FROM mdl_dtl_patient_visit WHERE id_trx_patient_visit = ?", visit.ID)
		_, _ = eng.Exec("DELETE FROM mdl_trx_patient_visit WHERE id = ?", visit.ID)
		_, _ = eng.Exec("DELETE FROM mdl_mst_service_point WHERE id = any(array[?, ?, ?, ?])", roomActive.ID, roomArchived.ID, roomOtherClinic.ID, roomOrphan.ID)
		_, _ = eng.Exec("DELETE FROM mdl_mst_institution WHERE id = any(array[?, ?])", clinicA.ID, clinicB.ID)
	})

	notes := map[string]*model.DtlPatientVisit{
		"active room":       {IDMstServicePoint: roomActive.ID},
		"archived room":     {IDMstServicePoint: roomArchived.ID},
		"other clinic room": {IDMstServicePoint: roomOtherClinic.ID},
		"orphan room":       {IDMstServicePoint: roomOrphan.ID},
		"missing room":      {IDMstServicePoint: missingRoomID},
		"no room":           {},
	}
	for name, note := range notes {
		note.IDTrxPatientVisit = visit.ID
		note.ActionBy = 1
		note.Notes = []byte("null")
		note.Contributors = []byte("null")
		if _, err := eng.Table(model.DtlPatientVisitTableName).Insert(note); err != nil {
			t.Fatalf("insert note %q: %v", name, err)
		}
	}
	// xorm omits the zero service point id, so "no room" lands as NULL. Add the
	// explicit 0 variant the column also allows.
	var zeroRoomNoteID int64
	if _, err := eng.SQL(`INSERT INTO mdl_dtl_patient_visit
		(id_trx_patient_visit, create_time, update_time, id_mst_journey_point, action_by_id_mst_staff, notes, contributors, id_mst_service_point)
		VALUES (?, now(), now(), 0, 1, 'null', 'null', 0) RETURNING id`, visit.ID).Get(&zeroRoomNoteID); err != nil {
		t.Fatalf("insert zero room note: %v", err)
	}

	got, err := db.GetDtlPatientVisit(context.Background(), model.GetDtlPatientVisitParams{
		IDsTrxPatientVisit: []int64{visit.ID},
		IDMstInstitution:   clinicA.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[int64]model.DtlPatientVisitWithShortID, len(got))
	for _, row := range got {
		byID[row.ID] = row
		if row.ServicePointName.String == otherClinicName || row.ServicePointName.String == orphanName {
			t.Fatalf("room name %q leaked on note %d", row.ServicePointName.String, row.ID)
		}
	}
	if len(got) != len(notes)+1 {
		t.Fatalf("rows %d, want %d: %+v", len(got), len(notes)+1, got)
	}

	for _, tc := range []struct {
		name    string
		noteID  int64
		want    string
		isValid bool
	}{
		{name: "active room resolves", noteID: notes["active room"].ID, want: activeName, isValid: true},
		{name: "archived room still resolves", noteID: notes["archived room"].ID, want: archivedName, isValid: true},
		{name: "other clinic room is null", noteID: notes["other clinic room"].ID},
		{name: "orphan clinic 0 room is null", noteID: notes["orphan room"].ID},
		{name: "missing room is null", noteID: notes["missing room"].ID},
		{name: "no room is null", noteID: notes["no room"].ID},
		{name: "zero room is null", noteID: zeroRoomNoteID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row, ok := byID[tc.noteID]
			if !ok {
				t.Fatalf("note %d dropped by the join", tc.noteID)
			}
			if row.ServicePointName.Valid != tc.isValid {
				t.Fatalf("note %d service_point_name valid=%v (%q), want valid=%v",
					tc.noteID, row.ServicePointName.Valid, row.ServicePointName.String, tc.isValid)
			}
			if tc.isValid && row.ServicePointName.String != tc.want {
				t.Fatalf("note %d service_point_name = %q, want %q", tc.noteID, row.ServicePointName.String, tc.want)
			}
		})
	}
}
