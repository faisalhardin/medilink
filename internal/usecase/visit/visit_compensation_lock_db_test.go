package visit

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/faisalhardin/medilink/internal/entity/constant/role"
	"github.com/faisalhardin/medilink/internal/entity/model"
	"github.com/faisalhardin/medilink/internal/library/middlewares/auth"
	patientrepo "github.com/faisalhardin/medilink/internal/repo/patient"
	"github.com/volatiletech/null/v8"
)

// compensation reads worksheet, period and lock time (unix seconds) of a visit.
func (d *serialDB) compensation(t *testing.T, visitID int64) []string {
	t.Helper()
	return d.rows(t, `
		SELECT COALESCE(worksheet_id::text, 'null') || '/' || COALESCE(compensation_period_id::text, 'null') || '/' ||
			COALESCE(EXTRACT(epoch FROM compensation_locked_at)::int8::text, 'null')
		FROM mdl_trx_patient_visit WHERE id = $1`, visitID)
}

func TestVisitCompensationLockDB_UpdatesKeepLock(t *testing.T) {
	d := newSerialDB(t)
	d.mustCreate(t, serialClinicA, 101)
	visitID := d.visitID(t, 101)
	d.exec(t, `UPDATE mdl_trx_patient_visit SET worksheet_id = 41, compensation_period_id = 51, compensation_locked_at = to_timestamp(1700000000)`)
	want := []string{"41/51/1700000000"}
	if got := d.compensation(t, visitID); !reflect.DeepEqual(got, want) {
		t.Fatalf("compensation before updates %q want %q", got, want)
	}

	update := func(t *testing.T, req model.UpdatePatientVisitRequest) {
		t.Helper()
		req.ID, req.IDMstInstitution = visitID, serialClinicA
		if _, err := d.repo.UpdatePatientVisit(context.Background(), req); err != nil {
			t.Fatalf("update: %v", err)
		}
		if got := d.compensation(t, visitID); !reflect.DeepEqual(got, want) {
			t.Fatalf("compensation %q want %q", got, want)
		}
	}
	t.Run("status only", func(t *testing.T) {
		update(t, model.UpdatePatientVisitRequest{Status: null.StringFrom("done")})
	})
	t.Run("column move", func(t *testing.T) {
		update(t, model.UpdatePatientVisitRequest{IDMstJourneyPoint: null.Int64From(8), IDMstServicePoint: null.Int64From(6)})
		moved := d.rows(t, `SELECT id_mst_journey_point || '/' || id_mst_service_point FROM mdl_trx_patient_visit WHERE id = $1`, visitID)
		if !reflect.DeepEqual(moved, []string{"8/6"}) {
			t.Fatalf("moved visit %q", moved)
		}
	})
}

// lockBeforeUpdateDB is the real repo with a worksheet finalized just before the visit update is written.
type lockBeforeUpdateDB struct {
	*patientrepo.Conn
	worksheetID int64
	lockedAt    time.Time
}

func (p *lockBeforeUpdateDB) UpdatePatientVisit(ctx context.Context, req model.UpdatePatientVisitRequest) (model.TrxPatientVisit, error) {
	locked, err := p.Conn.LockVisits(ctx, p.worksheetID, []int64{req.ID}, p.lockedAt)
	if err != nil {
		return model.TrxPatientVisit{}, err
	}
	if locked != 1 {
		return model.TrxPatientVisit{}, fmt.Errorf("locked %d visits", locked)
	}
	return p.Conn.UpdatePatientVisit(ctx, req)
}

func TestVisitCompensationLockDB_LockSetMidUpdateSurvives(t *testing.T) {
	d := newSerialDB(t)
	d.mustCreate(t, serialClinicA, 101)
	visitID := d.visitID(t, 101)
	board := func() []string {
		t.Helper()
		return d.rows(t, `SELECT id_mst_journey_board FROM mdl_trx_patient_visit WHERE id = $1`, visitID)
	}
	boardBefore := board()

	ctx := auth.SetUserDetailToCtx(context.Background(), model.UserJWTPayload{
		InstitutionID: serialClinicA,
		UUID:          testCallerUUID,
		RolesIDSet:    map[string]bool{role.Administrator: true},
	})
	uc := &VisitUC{PatientDB: &lockBeforeUpdateDB{Conn: d.repo, worksheetID: 41, lockedAt: time.Unix(1700000000, 0).UTC()}}
	if err := uc.UpdatePatientVisit(ctx, model.UpdatePatientVisitRequest{ID: visitID, IDMstJourneyBoard: null.Int64From(99)}); err != nil {
		t.Fatalf("update: %v", err)
	}

	if got, want := d.compensation(t, visitID), []string{"41/null/1700000000"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("compensation %q want %q", got, want)
	}
	if got := board(); !reflect.DeepEqual(got, boardBefore) {
		t.Fatalf("board %q want %q", got, boardBefore)
	}
}
