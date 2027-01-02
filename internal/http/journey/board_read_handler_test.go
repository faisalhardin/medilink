package journey

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/faisalhardin/medilink/internal/entity/constant"
	roleconst "github.com/faisalhardin/medilink/internal/entity/constant/role"
	"github.com/faisalhardin/medilink/internal/entity/model"
	journeyRepo "github.com/faisalhardin/medilink/internal/entity/repo/journey"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
	commonwriter "github.com/faisalhardin/medilink/internal/library/common/writer"
	"github.com/faisalhardin/medilink/internal/library/middlewares/auth"
	"github.com/faisalhardin/medilink/internal/repo/journey/customerjourney"
	journeyusecase "github.com/faisalhardin/medilink/internal/usecase/journey"
	"github.com/go-chi/chi/v5"
	"github.com/pkg/errors"
)

var boardTime = time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)

// boardDB holds the live boards of every clinic. Like the real repo, it skips
// the clinic filter for clinic 0 and fails on values Postgres cannot compare.
type boardDB struct {
	journeyRepo.JourneyDB
	boards []model.MstJourneyBoard
	err    error
}

func (d boardDB) ListJourneyBoard(_ context.Context, params model.GetJourneyBoardParams) (boards []model.MstJourneyBoard, err error) {
	for _, board := range d.boards {
		if params.IDMstInstitution > 0 && board.IDMstInstitution != params.IDMstInstitution {
			continue
		}
		if len(params.ID) > 0 && params.ID[0] != board.ID {
			continue
		}
		if len(params.Name) > 0 && params.Name[0] != board.Name {
			continue
		}
		boards = append(boards, board)
	}
	return boards, d.err
}

func (d boardDB) GetJourneyBoardByParams(_ context.Context, params model.MstJourneyBoard) (model.MstJourneyBoard, error) {
	if params.ID > math.MaxInt32 {
		return model.MstJourneyBoard{}, errors.New("integer out of range")
	}
	return d.find(func(board model.MstJourneyBoard) bool {
		return board.ID == params.ID && (params.IDMstInstitution <= 0 || board.IDMstInstitution == params.IDMstInstitution)
	})
}

func (d boardDB) GetJourneyBoardByPublicID(_ context.Context, publicID string, clinic int64) (model.MstJourneyBoard, error) {
	if !utf8.ValidString(publicID) || strings.ContainsRune(publicID, 0) {
		return model.MstJourneyBoard{}, errors.New("invalid byte sequence for encoding")
	}
	return d.find(func(board model.MstJourneyBoard) bool {
		return board.PublicID.Valid && board.PublicID.String == publicID && board.IDMstInstitution == clinic
	})
}

func (d boardDB) find(match func(model.MstJourneyBoard) bool) (model.MstJourneyBoard, error) {
	if d.err != nil {
		return model.MstJourneyBoard{}, d.err
	}
	for _, board := range d.boards {
		if match(board) {
			return board, nil
		}
	}
	return model.MstJourneyBoard{}, errors.Wrap(constant.ErrorNoAffectedRow, "no board")
}

func (d boardDB) ListJourneyPoints(_ context.Context, params model.GetJourneyPointParams) ([]model.ListJourneyPointResponse, int64, error) {
	return []model.ListJourneyPointResponse{{MstJourneyPoint: model.MstJourneyPoint{
		ShortID: "col1", Name: "Waiting", Position: 100, IDMstJourneyBoard: params.IDMstBoard, CreateTime: boardTime, UpdateTime: boardTime,
	}}}, 1, nil
}

func testBoard(id, clinic int64, name, publicID string, hidden bool) model.MstJourneyBoard {
	return model.MstJourneyBoard{
		ID: id, Name: name, IDMstInstitution: clinic, CreateTime: boardTime, UpdateTime: boardTime,
		PublicID: sql.NullString{String: publicID, Valid: publicID != ""},
		HiddenAt: sql.NullTime{Time: boardTime, Valid: hidden},
	}
}

// Clinic 7 owns boards 12 to 14, and clinic 8 owns board 20.
func testBoards() []model.MstJourneyBoard {
	return []model.MstJourneyBoard{
		testBoard(12, 7, "Main", "aB3dE9xZ", false),
		testBoard(13, 7, "Unfilled", "", false),
		testBoard(14, 7, "Hidden", "hIdDeN99", true),
		testBoard(20, 8, "Foreign", "fOrEiGn8", false),
	}
}

func boardUser(clinic int64, role string) model.UserJWTPayload {
	return model.UserJWTPayload{UserID: 1, InstitutionID: clinic, Roles: []model.UserRoleJWTDetail{{Name: role}}}
}

var (
	boardAdmin = boardUser(7, roleconst.Administrator)
	boardNurse = boardUser(7, roleconst.Nurse)
)

// getBoards runs the real handlers, usecase and clinic wrapper over db.
func getBoards(db boardDB, user model.UserJWTPayload, path string) *httptest.ResponseRecorder {
	h := &JourneyHandler{JourneyUC: &journeyusecase.JourneyUC{
		JourneyDB:          &customerjourney.UserJourneyDB{JourneyDB: db},
		MaxBoardsPerClinic: 5,
	}}
	r := chi.NewRouter()
	r.Get("/v1/journey/board", h.ListJourneyBoard)
	r.Get("/v1/journey/board/{id}", h.GetJourneyBoard)
	r.Get("/v2/journey/board", h.ListJourneyBoardV2)
	r.Get("/v2/journey/board/{id}", h.GetJourneyBoardV2)
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req.WithContext(auth.SetUserDetailToCtx(req.Context(), user)))
	return rec
}

func assertBody(t *testing.T, rec *httptest.ResponseRecorder, want string) {
	t.Helper()
	if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != want {
		t.Fatalf("status %d\ngot  %s\nwant %s", rec.Code, got, want)
	}
}

func assertShared404(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	want := httptest.NewRecorder()
	if err := commonwriter.SetError(context.Background(), want, commonerr.Set404()); err != nil {
		t.Fatal(err)
	}
	if rec.Code != http.StatusNotFound || !bytes.Equal(rec.Body.Bytes(), want.Body.Bytes()) {
		t.Fatalf("got %d %s want 404 %s", rec.Code, rec.Body.Bytes(), want.Body.Bytes())
	}
}

func TestListJourneyBoardV2(t *testing.T) {
	const visible = `{"id":12,"name":"Main","public_id":"aB3dE9xZ","hidden":false},{"id":13,"name":"Unfilled","public_id":null,"hidden":false}`
	const quota = `"journey_board_limit":5,"journey_board_count":3`
	hiddenOnly := boardDB{boards: []model.MstJourneyBoard{testBoard(14, 7, "Hidden", "hIdDeN99", true)}}
	for _, tc := range []struct {
		name, path string
		db         boardDB
		user       model.UserJWTPayload
		want       string
	}{
		{"non-administrator", "/v2/journey/board", boardDB{boards: testBoards()}, boardNurse,
			`{"data":{"boards":[` + visible + `],` + quota + `}}`},
		{"administrator", "/v2/journey/board", boardDB{boards: testBoards()}, boardAdmin,
			`{"data":{"boards":[` + visible + `,{"id":14,"name":"Hidden","public_id":"hIdDeN99","hidden":true}],` + quota + `}}`},
		{"query parameters are ignored", "/v2/journey/board?id=12&id=x&name=Main", boardDB{boards: testBoards()}, boardNurse,
			`{"data":{"boards":[` + visible + `],` + quota + `}}`},
		{"every board hidden", "/v2/journey/board", hiddenOnly, boardNurse,
			`{"data":{"boards":[],"journey_board_limit":5,"journey_board_count":1}}`},
		{"no boards", "/v2/journey/board", boardDB{}, boardAdmin,
			`{"data":{"boards":[],"journey_board_limit":5,"journey_board_count":0}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertBody(t, getBoards(tc.db, tc.user, tc.path), tc.want)
		})
	}
}

func TestGetJourneyBoardV2MatchesV1(t *testing.T) {
	db := boardDB{boards: testBoards()}
	byPublicID := getBoards(db, boardNurse, "/v2/journey/board/aB3dE9xZ")
	assertBody(t, byPublicID, `{"data":{"id":12,"name":"Main","create_time":"2026-12-27T00:00:00Z","update_time":"2026-12-27T00:00:00Z",`+
		`"journey_points":[{"id":"col1","name":"Waiting","position":100,"board_id":12,"create_time":"2026-12-27T00:00:00Z","update_time":"2026-12-27T00:00:00Z","is_owned":null}],`+
		`"public_id":"aB3dE9xZ","hidden":false}}`)
	assertBody(t, getBoards(db, boardNurse, "/v2/journey/board/12"), strings.TrimSpace(byPublicID.Body.String()))

	decode := func(rec *httptest.ResponseRecorder) map[string]interface{} {
		t.Helper()
		var body struct {
			Data map[string]interface{} `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Data
	}
	v2 := decode(byPublicID)
	delete(v2, "public_id")
	delete(v2, "hidden")
	if v1 := decode(getBoards(db, boardNurse, "/v1/journey/board/12")); !reflect.DeepEqual(v1, v2) {
		t.Fatalf("v1 %v\nv2 %v", v1, v2)
	}
}

func TestGetJourneyBoardV2PrefersPublicID(t *testing.T) {
	db := boardDB{boards: []model.MstJourneyBoard{
		testBoard(12345678, 7, "Table id", "aB3dE9xZ", false),
		testBoard(13, 7, "Public id", "12345678", false),
	}}
	rec := getBoards(db, boardNurse, "/v2/journey/board/12345678")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"Public id"`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body.Bytes())
	}
}

func TestGetJourneyBoardV2UnfilledPublicIDIsNull(t *testing.T) {
	rec := getBoards(boardDB{boards: testBoards()}, boardNurse, "/v2/journey/board/13")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"public_id":null,"hidden":false`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body.Bytes())
	}
}

// An archived board is absent from the repo result, so it is an unknown id here.
// TestJourneyBoardReads_Postgres covers the delete_time filter.
func TestGetJourneyBoardV2MissesShare404(t *testing.T) {
	db := boardDB{boards: testBoards()}
	for name, id := range map[string]string{
		"unknown public id":   "uNkNoWn1",
		"unknown table id":    "99",
		"foreign public id":   "fOrEiGn8",
		"foreign table id":    "20",
		"wrong case":          "AB3DE9XZ",
		"zero":                "0",
		"negative":            "-1",
		"signed":              "+12",
		"over int4":           "9999999999",
		"over int8":           "99999999999999999999",
		"over-long":           strings.Repeat("a", 100),
		"NUL":                 "%00",
		"invalid UTF-8":       "%ff",
		"invalid UTF-8 upper": "%FF",
		"hidden by public id": "hIdDeN99",
		"hidden by table id":  "14",
	} {
		t.Run(name, func(t *testing.T) {
			assertShared404(t, getBoards(db, boardNurse, "/v2/journey/board/"+id))
		})
	}
}

func TestGetJourneyBoardV2HiddenForAdministrator(t *testing.T) {
	for _, id := range []string{"hIdDeN99", "14"} {
		rec := getBoards(boardDB{boards: testBoards()}, boardAdmin, "/v2/journey/board/"+id)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"public_id":"hIdDeN99","hidden":true`) {
			t.Fatalf("%s: got %d %s", id, rec.Code, rec.Body.Bytes())
		}
	}
}

func TestJourneyBoardReadsWithoutClinicShare404(t *testing.T) {
	db := boardDB{boards: testBoards()}
	for _, path := range []string{"/v2/journey/board", "/v2/journey/board/aB3dE9xZ", "/v2/journey/board/12", "/v1/journey/board/12"} {
		t.Run(path, func(t *testing.T) {
			assertShared404(t, getBoards(db, boardUser(0, roleconst.Administrator), path))
		})
	}
}

func TestListJourneyBoardV1HidesHiddenBoards(t *testing.T) {
	const (
		times    = `"create_time":"2026-12-27T00:00:00Z","update_time":"2026-12-27T00:00:00Z"}`
		main     = `{"id":12,"name":"Main",` + times
		unfilled = `{"id":13,"name":"Unfilled",` + times
		hidden   = `{"id":14,"name":"Hidden",` + times
	)
	for _, tc := range []struct {
		name, query string
		user        model.UserJWTPayload
		want        string
	}{
		{"non-administrator", "", boardNurse, `{"data":[` + main + `,` + unfilled + `]}`},
		{"non-administrator by id", "?id=14", boardNurse, `{"data":null}`},
		{"non-administrator by name", "?name=Hidden", boardNurse, `{"data":null}`},
		{"administrator", "", boardAdmin, `{"data":[` + main + `,` + unfilled + `,` + hidden + `]}`},
		{"administrator by id", "?id=14", boardAdmin, `{"data":[` + hidden + `]}`},
		{"no match", "?id=99", boardAdmin, `{"data":null}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertBody(t, getBoards(boardDB{boards: testBoards()}, tc.user, "/v1/journey/board"+tc.query), tc.want)
		})
	}
}

func TestGetJourneyBoardV1MissesShare404(t *testing.T) {
	for _, id := range []string{"99", "20", "0", "-1", "9999999999", "14"} {
		t.Run(id, func(t *testing.T) {
			assertShared404(t, getBoards(boardDB{boards: testBoards()}, boardNurse, "/v1/journey/board/"+id))
		})
	}
}

func TestGetJourneyBoardV1KeepsItsKeys(t *testing.T) {
	rec := getBoards(boardDB{boards: testBoards()}, boardAdmin, "/v1/journey/board/14")
	assertBody(t, rec, `{"data":{"id":14,"name":"Hidden","create_time":"2026-12-27T00:00:00Z","update_time":"2026-12-27T00:00:00Z",`+
		`"journey_points":[{"id":"col1","name":"Waiting","position":100,"board_id":14,"create_time":"2026-12-27T00:00:00Z","update_time":"2026-12-27T00:00:00Z","is_owned":null}]}}`)
}

func TestGetJourneyBoardV1InvalidIDIs400(t *testing.T) {
	for _, id := range []string{"abc", "99999999999999999999"} {
		rec := getBoards(boardDB{}, boardNurse, "/v1/journey/board/"+id)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Invalid Board ID") {
			t.Fatalf("%s: got %d %s", id, rec.Code, rec.Body.Bytes())
		}
	}
}

func TestJourneyBoardReadsKeepOtherErrorsAs500(t *testing.T) {
	db := boardDB{boards: testBoards(), err: errors.New("connection refused")}
	for _, path := range []string{"/v1/journey/board/12", "/v2/journey/board/12", "/v2/journey/board/aB3dE9xZ", "/v2/journey/board"} {
		if rec := getBoards(db, boardNurse, path); rec.Code != http.StatusInternalServerError {
			t.Fatalf("%s: got %d %s", path, rec.Code, rec.Body.Bytes())
		}
	}
}
