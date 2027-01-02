package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/faisalhardin/medilink/internal/config"
	roleconst "github.com/faisalhardin/medilink/internal/entity/constant/role"
	handlers "github.com/faisalhardin/medilink/internal/entity/http"
	"github.com/faisalhardin/medilink/internal/entity/model"
	authuc "github.com/faisalhardin/medilink/internal/entity/usecase/auth"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
	authmodule "github.com/faisalhardin/medilink/internal/library/middlewares/auth"
	"github.com/go-chi/chi/v5"
)

// roleAuth accepts a role name as the token and signs the caller in with it.
type roleAuth struct{ authuc.AuthUC }

func (roleAuth) HandleAuthMiddleware(_ context.Context, token string) (model.UserJWTPayload, error) {
	if token != roleconst.Administrator && token != roleconst.Nurse {
		return model.UserJWTPayload{}, commonerr.SetNewUnauthorizedAPICall()
	}
	return model.UserJWTPayload{
		UserID: 1, InstitutionID: 1,
		Roles:       []model.UserRoleJWTDetail{{Name: token}},
		Permissions: []string{"staff.create", "compensation.finalize", roleconst.Administrator},
	}, nil
}

// boardRouteSpy panics on every handler it does not override.
type boardRouteSpy struct {
	handlers.JourneyHandler
	hits []string
}

func (s *boardRouteSpy) ListJourneyBoardV2(http.ResponseWriter, *http.Request) {
	s.hits = append(s.hits, "v2 list")
}

func (s *boardRouteSpy) GetJourneyBoardV2(_ http.ResponseWriter, r *http.Request) {
	s.hits = append(s.hits, "v2 get "+chi.URLParam(r, "id"))
}

func (s *boardRouteSpy) UpdateJourneyBoard(http.ResponseWriter, *http.Request) {
	s.hits = append(s.hits, "v1 patch")
}

func TestJourneyBoardRoutes(t *testing.T) {
	const (
		v1    = "/v1/journey/board"
		v2    = "/v2/journey/board"
		admin = roleconst.Administrator
		nurse = roleconst.Nurse
	)
	for _, tc := range []struct {
		method, path, token string
		wantCode            int
		wantHits            []string
	}{
		{http.MethodGet, v2, nurse, http.StatusOK, []string{"v2 list"}},
		{http.MethodGet, v2 + "/aB3dE9xZ", nurse, http.StatusOK, []string{"v2 get aB3dE9xZ"}},
		{http.MethodGet, v2, "", http.StatusUnauthorized, nil},
		{http.MethodGet, v2 + "/aB3dE9xZ", "", http.StatusUnauthorized, nil},
		{http.MethodPost, v2, admin, http.StatusMethodNotAllowed, nil},
		{http.MethodPatch, v2, admin, http.StatusMethodNotAllowed, nil},
		{http.MethodDelete, v2, admin, http.StatusMethodNotAllowed, nil},
		{http.MethodPost, v1, admin, http.StatusMethodNotAllowed, nil},
		{http.MethodPost, v1, nurse, http.StatusMethodNotAllowed, nil},
		{http.MethodDelete, v1, admin, http.StatusMethodNotAllowed, nil},
		{http.MethodDelete, v1, nurse, http.StatusMethodNotAllowed, nil},
		{http.MethodPatch, v1, admin, http.StatusOK, []string{"v1 patch"}},
		{http.MethodPatch, v1, nurse, http.StatusForbidden, nil},
		{http.MethodPatch, v1, "", http.StatusUnauthorized, nil},
	} {
		tc := tc
		t.Run(tc.method+" "+tc.path+" as "+tc.token, func(t *testing.T) {
			spy := &boardRouteSpy{}
			h := stubHandlers(struct{ handlers.PatientHandler }{})
			h.JourneyHandler = spy
			mw := authmodule.NewMiddlewareModule(&authmodule.Module{Cfg: &config.Config{}, AuthUC: roleAuth{}})
			router := RegisterRoutes(LoadModules(&config.Config{}, h, mw))
			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader("not json"))
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.wantCode || !reflect.DeepEqual(spy.hits, tc.wantHits) {
				t.Fatalf("status %d hits %v body %s", rec.Code, spy.hits, rec.Body.Bytes())
			}
			if tc.wantCode == http.StatusForbidden && !strings.Contains(rec.Body.String(), `"error_name":"insufficient_permissions"`) {
				t.Fatalf("body %s", rec.Body.Bytes())
			}
		})
	}
}
