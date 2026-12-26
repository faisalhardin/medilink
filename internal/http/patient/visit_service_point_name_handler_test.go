package patient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/faisalhardin/medilink/internal/entity/model"
	"github.com/volatiletech/null/v8"
)

// roomNameVisitDB returns one note whose room resolved to a name and one whose
// room did not resolve, mirroring what the room-name join produces.
type roomNameVisitDB struct {
	*wireVisitDB
}

func (d *roomNameVisitDB) GetDtlPatientVisit(_ context.Context, p model.GetDtlPatientVisitParams) ([]model.DtlPatientVisitWithShortID, error) {
	d.detailClinic = p.IDMstInstitution
	if p.IDMstInstitution != d.visit.IDMstInstitution {
		return nil, nil
	}
	return []model.DtlPatientVisitWithShortID{
		{
			DtlPatientVisit: model.DtlPatientVisit{
				ID: 1, IDTrxPatientVisit: d.visit.ID, IDMstJourneyPoint: 7, IDMstServicePoint: 12,
			},
			ShortIDMstJourneyPoint: "jp",
			ServicePointName:       null.StringFrom("Room 12"),
		},
		{
			DtlPatientVisit: model.DtlPatientVisit{
				ID: 2, IDTrxPatientVisit: d.visit.ID, IDMstJourneyPoint: 7,
			},
			ShortIDMstJourneyPoint: "jp",
		},
	}, nil
}

func TestVisitDetailServicePointNameWire(t *testing.T) {
	base := &wireVisitDB{visit: ownVisit(), touchpointID: 1}
	uc := wireUC(base, nil)
	uc.PatientDB = &roomNameVisitDB{wireVisitDB: base}
	h := &PatientHandler{VisitUC: uc}

	rec := httptest.NewRecorder()
	h.GetPatientVisits(rec, wireReq(http.MethodGet, "/v1/visit/100", "", "100"))
	fmt.Printf("WIRE GET /v1/visit/100 service_point_name status=%d body=%s\n", rec.Code, rec.Body.Bytes())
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
	if len(payload.Data.Points) != 2 {
		t.Fatalf("notes %d body %s", len(payload.Data.Points), rec.Body.Bytes())
	}
	for i, want := range []string{`"Room 12"`, `null`} {
		got, ok := payload.Data.Points[i]["service_point_name"]
		if !ok {
			t.Fatalf("note %d has no service_point_name key: %s", i, rec.Body.Bytes())
		}
		if string(got) != want {
			t.Fatalf("note %d service_point_name = %s, want %s", i, got, want)
		}
	}
}
