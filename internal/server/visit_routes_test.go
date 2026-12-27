package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/faisalhardin/medilink/internal/config"
	handlers "github.com/faisalhardin/medilink/internal/entity/http"
	"github.com/faisalhardin/medilink/internal/entity/model"
	authuc "github.com/faisalhardin/medilink/internal/entity/usecase/auth"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
	authmodule "github.com/faisalhardin/medilink/internal/library/middlewares/auth"
	"github.com/go-chi/chi/v5"
)

const validToken = "valid"

type tokenAuth struct{ authuc.AuthUC }

func (tokenAuth) HandleAuthMiddleware(_ context.Context, token string) (model.UserJWTPayload, error) {
	if token != validToken {
		return model.UserJWTPayload{}, commonerr.SetNewUnauthorizedAPICall()
	}
	return model.UserJWTPayload{UserID: 1, InstitutionID: 1}, nil
}

type visitRouteSpy struct {
	handlers.PatientHandler
	hits []string
}

func (s *visitRouteSpy) GetPatientVisits(_ http.ResponseWriter, r *http.Request) {
	s.hits = append(s.hits, "id="+chi.URLParam(r, "id"))
}

func (s *visitRouteSpy) GetPatientVisitBySerial(_ http.ResponseWriter, r *http.Request) {
	s.hits = append(s.hits, "serial="+chi.URLParam(r, "serial"))
}

// stubHandlers fills every handler, because RegisterRoutes panics on a nil one.
func stubHandlers(patient handlers.PatientHandler) *handlers.Handlers {
	return &handlers.Handlers{
		PatientHandler:      patient,
		InstitutionHandler:  struct{ handlers.InstitutionHandler }{},
		AuthHandler:         struct{ handlers.AuthHandler }{},
		ProductHandler:      struct{ handlers.ProductHandler }{},
		JourneyHandler:      struct{ handlers.JourneyHandler }{},
		OdontogramHandler:   struct{ handlers.OdontogramHandler }{},
		RecallHandler:       struct{ handlers.RecallHandler }{},
		ICD10Handler:        struct{ handlers.ICD10Handler }{},
		PractitionerHandler: struct{ handlers.PractitionerHandler }{},
		DiagnosisHandler:    struct{ handlers.DiagnosisHandler }{},
		AnamnesaHandler:     struct{ handlers.AnamnesaHandler }{},
		StaffHandler:        struct{ handlers.StaffHandler }{},
		ProcedureHandler:    struct{ handlers.ProcedureHandler }{},
		CompensationPeriodHandler: struct {
			handlers.CompensationPeriodHandler
		}{},
		WorksheetHandler: struct{ handlers.WorksheetHandler }{},
		VisitCommissionHandler: struct {
			handlers.VisitCommissionHandler
		}{},
		VisitContributorHandler: struct {
			handlers.VisitContributorHandler
		}{},
		WageHandler:         struct{ handlers.WageHandler }{},
		WageSnapshotHandler: struct{ handlers.WageSnapshotHandler }{},
	}
}

func TestVisitRoutes_SerialAndID(t *testing.T) {
	for _, tc := range []struct {
		name, path, authorization string
		wantCode                  int
		wantHits                  []string
	}{
		{name: "serial", path: "/v1/visit/serial/7", authorization: "Bearer " + validToken, wantCode: http.StatusOK, wantHits: []string{"serial=7"}},
		{name: "id", path: "/v1/visit/7", authorization: "Bearer " + validToken, wantCode: http.StatusOK, wantHits: []string{"id=7"}},
		{name: "serial without token", path: "/v1/visit/serial/7", wantCode: http.StatusUnauthorized},
		{name: "serial with invalid token", path: "/v1/visit/serial/7", authorization: "Bearer nope", wantCode: http.StatusUnauthorized},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			spy := &visitRouteSpy{}
			mw := authmodule.NewMiddlewareModule(&authmodule.Module{Cfg: &config.Config{}, AuthUC: tokenAuth{}})
			router := RegisterRoutes(LoadModules(&config.Config{}, stubHandlers(spy), mw))
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			if tc.authorization != "" {
				req.Header.Set("Authorization", tc.authorization)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode || !reflect.DeepEqual(spy.hits, tc.wantHits) {
				t.Fatalf("status %d hits %v body %s", rec.Code, spy.hits, rec.Body.Bytes())
			}
		})
	}
}
