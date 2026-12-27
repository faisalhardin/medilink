package visit

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/faisalhardin/medilink/internal/entity/model"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
	"github.com/faisalhardin/medilink/internal/library/middlewares/auth"
)

const (
	otherClinicID       = testInstitutionID + 1
	otherVisitID  int64 = 600
)

// newBySerialDB gives the visit of newBoardDB serial 1, next to a newer visit
// with serial 2. The other clinic has visits with serials 1 and 3. Every visit
// has one note and one product, named after the visit id.
func newBySerialDB(t *testing.T) (*serialDB, *VisitUC) {
	t.Helper()
	d, _, uc := newBoardDB(t)
	d.exec(t, fmt.Sprintf(`
		UPDATE mdl_trx_patient_visit SET visit_serial_number = 1 WHERE id = %[1]d;
		INSERT INTO mdl_mst_patient_institution (id, "uuid", "name", sex) VALUES (201, 'other', 'O', 'female');
		INSERT INTO mdl_trx_patient_visit (id, id_mst_patient, id_mst_institution, id_mst_journey_board, id_mst_journey_point, create_time, update_time, visit_serial_number) VALUES
			(501, 101, %[2]d, 1, 11, now() + interval '1 hour', now(), 2),
			(%[4]d, 201, %[3]d, 9, 91, now() + interval '2 hours', now(), 1),
			(601, 201, %[3]d, 9, 91, now() + interval '3 hours', now(), 3);
		INSERT INTO mdl_dtl_patient_visit (id_trx_patient_visit, create_time, update_time, action_by_id_mst_staff, notes)
			SELECT id, now(), now(), 1, jsonb_build_object('text', 'note-' || id) FROM mdl_trx_patient_visit;
		INSERT INTO mdl_trx_visit_product (id_trx_institution_product, id_trx_patient_visit, quantity, unit_type, price, total_price, adjusted_price, create_time, update_time, id_mst_institution, "name")
			SELECT 1, id, 1, 'pcs', 1, 1, 1, now(), now(), id_mst_institution, 'product-' || id FROM mdl_trx_patient_visit`,
		boardVisitID, testInstitutionID, otherClinicID, otherVisitID))
	return d, uc
}

func otherClinicCtx() context.Context {
	return auth.SetUserDetailToCtx(context.Background(), model.UserJWTPayload{
		InstitutionID: otherClinicID,
		UUID:          testCallerUUID,
	})
}

func assertSerialVisit(t *testing.T, uc *VisitUC, ctx context.Context, serial, wantID int64) model.GetPatientVisitDetailResponse {
	t.Helper()
	got, err := uc.GetPatientVisitDetailBySerial(ctx, serial)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != wantID || got.VisitSerialNumber.Int64 != serial {
		t.Fatalf("visit %d serial %+v want visit %d serial %d", got.ID, got.VisitSerialNumber, wantID, serial)
	}
	if len(got.DtlPatientVisit) != 1 || string(got.DtlPatientVisit[0].Notes) != fmt.Sprintf(`{"text": "note-%d"}`, wantID) {
		t.Fatalf("notes %+v", got.DtlPatientVisit)
	}
	if len(got.Products) != 1 || got.Products[0].Name != fmt.Sprintf("product-%d", wantID) {
		t.Fatalf("products %+v", got.Products)
	}
	return got
}

// assertSerialMiss requires the plain 404, so no miss can be told from another.
func assertSerialMiss(t *testing.T, uc *VisitUC, ctx context.Context, serial int64) {
	t.Helper()
	got, err := uc.GetPatientVisitDetailBySerial(ctx, serial)
	if !reflect.DeepEqual(err, error(commonerr.Set404())) {
		t.Fatalf("serial %d error %v", serial, err)
	}
	if !reflect.DeepEqual(got, model.GetPatientVisitDetailResponse{}) {
		t.Fatalf("serial %d returned %+v", serial, got)
	}
}

func TestVisitBySerialDB_SamePayloadAsByID(t *testing.T) {
	_, uc := newBySerialDB(t)
	bySerial, err := json.Marshal(assertSerialVisit(t, uc, staffCtx(), 1, boardVisitID))
	if err != nil {
		t.Fatal(err)
	}
	detail, err := uc.GetPatientVisitDetail(staffCtx(), model.GetPatientVisitParams{IDPatientVisit: boardVisitID})
	if err != nil {
		t.Fatal(err)
	}
	byID, err := json.Marshal(detail)
	if err != nil {
		t.Fatal(err)
	}
	if string(bySerial) != string(byID) {
		t.Fatalf("by serial %s\nby id %s", bySerial, byID)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(bySerial, &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["id"]) != fmt.Sprint(boardVisitID) || string(fields["visit_serial_number"]) != "1" {
		t.Fatalf("payload %s", bySerial)
	}
}

func TestVisitBySerialDB_ClinicsSeeOnlyTheirOwn(t *testing.T) {
	_, uc := newBySerialDB(t)
	assertSerialVisit(t, uc, staffCtx(), 1, boardVisitID)
	assertSerialVisit(t, uc, otherClinicCtx(), 1, otherVisitID)

	assertSerialVisit(t, uc, otherClinicCtx(), 3, 601)
	assertSerialMiss(t, uc, staffCtx(), 3)
	assertSerialMiss(t, uc, staffCtx(), 999)
}

func TestVisitBySerialDB_Archived(t *testing.T) {
	d, uc := newBySerialDB(t)
	assertSerialVisit(t, uc, staffCtx(), 1, boardVisitID)
	d.exec(t, fmt.Sprintf(`UPDATE mdl_trx_patient_visit SET delete_time = now() WHERE id = %d`, boardVisitID))
	assertSerialMiss(t, uc, staffCtx(), 1)
}

func TestVisitBySerialDB_HiddenBoard(t *testing.T) {
	d, uc := newBySerialDB(t)
	d.exec(t, `UPDATE mdl_mst_journey_board SET hidden_at = now() WHERE id = 1`)
	assertSerialVisit(t, uc, staffCtx(), 1, boardVisitID)
}

func TestVisitBySerialDB_DeletedPatient(t *testing.T) {
	d, uc := newBySerialDB(t)
	assertSerialVisit(t, uc, staffCtx(), 1, boardVisitID)
	d.exec(t, `UPDATE mdl_mst_patient_institution SET delete_time = now() WHERE id = 101`)
	assertSerialMiss(t, uc, staffCtx(), 1)
}
