package model

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/volatiletech/null/v8"
)

func TestDtlPatientVisitWithShortIDServicePointName(t *testing.T) {
	resp := GetPatientVisitDetailResponse{
		DtlPatientVisit: []DtlPatientVisitWithShortID{
			{
				DtlPatientVisit:  DtlPatientVisit{ID: 1, IDMstServicePoint: 12},
				ServicePointName: null.StringFrom("Room 12"),
			},
			{
				DtlPatientVisit: DtlPatientVisit{ID: 2},
			},
		},
	}

	raw, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"service_point_name":"Room 12"`) {
		t.Fatalf("named room missing from %s", raw)
	}
	if !strings.Contains(string(raw), `"service_point_name":null`) {
		t.Fatalf("unmatched room is not JSON null in %s", raw)
	}

	var payload struct {
		Points []map[string]json.RawMessage `json:"patient_journeypoints"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Points) != 2 {
		t.Fatalf("notes %d in %s", len(payload.Points), raw)
	}
	for i, want := range []string{`"Room 12"`, `null`} {
		got, ok := payload.Points[i]["service_point_name"]
		if !ok {
			t.Fatalf("note %d has no service_point_name key: %s", i, raw)
		}
		if string(got) != want {
			t.Fatalf("note %d service_point_name = %s, want %s", i, got, want)
		}
	}
}
