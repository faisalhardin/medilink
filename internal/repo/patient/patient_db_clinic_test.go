package patient

import (
	"context"
	"testing"

	"github.com/faisalhardin/medilink/internal/entity/model"
)

func TestGetDtlPatientVisit_RequiresClinic(t *testing.T) {
	_, err := (&Conn{}).GetDtlPatientVisit(context.Background(), model.GetDtlPatientVisitParams{})
	if err == nil {
		t.Fatal("clinic id 0 returned rows")
	}
}
