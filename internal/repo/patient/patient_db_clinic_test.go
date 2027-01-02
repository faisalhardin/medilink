package patient

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/faisalhardin/medilink/internal/entity/model"
	xormlib "github.com/faisalhardin/medilink/internal/library/db/xorm"
	"github.com/go-xorm/xorm"
)

func TestGetDtlPatientVisit_RequiresClinic(t *testing.T) {
	_, err := (&Conn{}).GetDtlPatientVisit(context.Background(), model.GetDtlPatientVisitParams{})
	if err == nil {
		t.Fatal("clinic id 0 returned rows")
	}
}

func TestGetDtlPatientVisit_TouchpointWithoutJourneyPoint(t *testing.T) {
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

	inst := model.Institution{Name: "be7-dtl-" + suffix, StaffNumber: 1, MaxStaff: 10}
	if _, err := eng.Table("mdl_mst_institution").Insert(&inst); err != nil {
		t.Fatalf("insert clinic: %v", err)
	}
	visit := model.TrxPatientVisit{IDMstPatient: 1, IDMstInstitution: inst.ID, IDMstJourneyBoard: 1, ProductCart: []byte("[]"), VisitSerialNumber: sql.NullInt64{Int64: 1, Valid: true}}
	if _, err := eng.Table(model.TrxPatientVisitTableName).Insert(&visit); err != nil {
		t.Fatalf("insert visit: %v", err)
	}
	t.Cleanup(func() {
		_, _ = eng.Exec("DELETE FROM mdl_dtl_patient_visit WHERE id_trx_patient_visit = ?", visit.ID)
		_, _ = eng.Exec("DELETE FROM mdl_trx_patient_visit WHERE id = ?", visit.ID)
		_, _ = eng.Exec("DELETE FROM mdl_mst_institution WHERE id = ?", inst.ID)
	})
	detail := model.DtlPatientVisit{
		IDTrxPatientVisit: visit.ID,
		IDMstJourneyPoint: 0,
		ActionBy:          1,
		Notes:             []byte("null"),
		Contributors:      []byte("null"),
	}
	if _, err := eng.Table(model.DtlPatientVisitTableName).Insert(&detail); err != nil {
		t.Fatalf("insert touchpoint: %v", err)
	}
	got, err := db.GetDtlPatientVisit(context.Background(), model.GetDtlPatientVisitParams{
		IDs:                []int64{detail.ID},
		IDsTrxPatientVisit: []int64{visit.ID},
		IDMstInstitution:   inst.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != detail.ID {
		t.Fatalf("own clinic touchpoint without journey point: %+v", got)
	}

	foreign, err := db.GetDtlPatientVisit(context.Background(), model.GetDtlPatientVisitParams{
		IDs:                []int64{detail.ID},
		IDsTrxPatientVisit: []int64{visit.ID},
		IDMstInstitution:   inst.ID + 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(foreign) != 0 {
		t.Fatalf("other clinic saw touchpoint: %+v", foreign)
	}
}
