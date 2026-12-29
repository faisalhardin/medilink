package patient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/faisalhardin/medilink/internal/entity/model"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
	visituc "github.com/faisalhardin/medilink/internal/usecase/visit"
	"github.com/go-chi/chi/v5"
)

type serialSpy struct {
	visituc.VisitUC
	serials []int64
}

func (s *serialSpy) GetPatientVisitDetailBySerial(_ context.Context, serial int64) (model.GetPatientVisitDetailResponse, error) {
	s.serials = append(s.serials, serial)
	return model.GetPatientVisitDetailResponse{TrxPatientVisit: model.TrxPatientVisit{ID: 77}}, nil
}

func getBySerial(h *PatientHandler, serial, query string) *httptest.ResponseRecorder {
	req := wireReq(http.MethodGet, "/v1/visit/serial/"+serial+query, "", "")
	chi.RouteContext(req.Context()).URLParams.Add("serial", serial)
	rec := httptest.NewRecorder()
	h.GetPatientVisitBySerial(rec, req)
	return rec
}

func TestGetPatientVisitBySerial_RejectsInput(t *testing.T) {
	invalid := commonerr.SetNewBadRequest("invalid", "Invalid Visit Serial Number")
	for serial, want := range map[string]error{
		"abc":                 invalid,
		"9223372036854775808": invalid,
		"0":                   commonerr.Set404(),
		"-5":                  commonerr.Set404(),
	} {
		spy := &serialSpy{}
		rec := getBySerial(&PatientHandler{VisitUC: spy}, serial, "")
		printWire(t, "GET /v1/visit/serial/"+serial, rec, want)
		if len(spy.serials) != 0 {
			t.Fatalf("serial %s called the usecase with %v", serial, spy.serials)
		}
	}
}

func TestGetPatientVisitBySerial_UnknownIsStandard404(t *testing.T) {
	rec := getBySerial(&PatientHandler{VisitUC: wireUC(&wireVisitDB{}, nil)}, "999", "")
	printWire(t, "GET /v1/visit/serial/999", rec, commonerr.Set404())
}

func TestGetPatientVisitBySerial_IgnoresQuery(t *testing.T) {
	// The last query fails to bind, so a handler that reads the query returns an error.
	for _, query := range []string{"", "?visit_id=99&patient_uuid=x&offset=1&limit=1", "?visit_id=notanumber"} {
		spy := &serialSpy{}
		rec := getBySerial(&PatientHandler{VisitUC: spy}, "7", query)
		if rec.Code != http.StatusOK || !reflect.DeepEqual(spy.serials, []int64{7}) {
			t.Fatalf("query %q status %d serials %v", query, rec.Code, spy.serials)
		}
		var payload struct {
			Data struct {
				ID int64 `json:"id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Data.ID != 77 {
			t.Fatalf("body %s", rec.Body.Bytes())
		}
	}
}

func TestGetPatientVisitParams_SerialIsNotBindable(t *testing.T) {
	params := model.GetPatientVisitParams{}
	req := httptest.NewRequest(http.MethodGet, "/v1/visit?visit_id=99&visit_serial_number=7&VisitSerialNumber=7&-=7", nil)
	if err := bindingBind(req, &params); err != nil {
		t.Fatal(err)
	}
	if params.IDPatientVisit != 99 || params.VisitSerialNumber != 0 {
		t.Fatalf("params %+v", params)
	}
}
