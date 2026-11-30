package journey

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/faisalhardin/medilink/internal/entity/constant"
	"github.com/faisalhardin/medilink/internal/entity/model"
	journeyRepo "github.com/faisalhardin/medilink/internal/entity/repo/journey"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
	liblog "github.com/faisalhardin/medilink/internal/library/common/log"
	"github.com/faisalhardin/medilink/internal/library/common/log/logger"
	commonwriter "github.com/faisalhardin/medilink/internal/library/common/writer"
	"github.com/faisalhardin/medilink/internal/library/middlewares/auth"
	"github.com/faisalhardin/medilink/internal/repo/journey/customerjourney"
	"github.com/go-xorm/xorm"
	"github.com/pkg/errors"
)

type linkTx struct{}

func (linkTx) Begin(context.Context) (*xorm.Session, error) { return nil, nil }
func (linkTx) Finish(*xorm.Session, *error)                 {}

type linkDB struct {
	journeyRepo.JourneyDB
	rooms          map[int64]model.LinkNode
	columns        map[string]*model.MstJourneyPoint
	saved          []model.LinkSet
	locked         []int64
	columnRooms    map[int64][]model.PickerRoom
	listRooms      int
	row            *model.MstServicePoint
	jp             map[int64][]string
	getErr         error
	shortIDClinics []int64
}

func (d *linkDB) ListLinkNodes(_ context.Context, query model.LinkQuery) ([]model.LinkNode, error) {
	if query.Kind == model.LinkRoom {
		out := []model.LinkNode{}
		for _, id := range query.IDs {
			if node, ok := d.rooms[id]; ok {
				out = append(out, node)
			}
		}
		return out, nil
	}
	out := []model.LinkNode{}
	for _, id := range query.IDs {
		for _, col := range d.columns {
			if col.ID == id {
				out = append(out, model.LinkNode{ID: col.ID, BoardID: col.IDMstJourneyBoard})
			}
		}
	}
	return out, nil
}

func (d *linkDB) GetJourneyPointByShortID(_ context.Context, shortID string, clinic int64) (*model.MstJourneyPoint, error) {
	d.shortIDClinics = append(d.shortIDClinics, clinic)
	if col, ok := d.columns[shortID]; ok {
		return col, nil
	}
	return nil, errors.Wrap(constant.ErrorRowNotFound, "hidden")
}

func (d *linkDB) LockJourneyBoard(_ context.Context, boardID int64) error {
	d.locked = append(d.locked, boardID)
	return nil
}

func (d *linkDB) ReplaceLinks(_ context.Context, set model.LinkSet) error {
	d.saved = append(d.saved, set)
	return nil
}

func (d *linkDB) ListColumnRooms(_ context.Context, _, columnID int64) ([]model.PickerRoom, error) {
	d.listRooms++
	rooms := d.columnRooms[columnID]
	if rooms == nil {
		return []model.PickerRoom{}, nil
	}
	return rooms, nil
}

func (d *linkDB) GetServicePoint(_ context.Context, sp model.MstServicePoint) (*model.MstServicePoint, error) {
	if d.getErr != nil {
		return nil, d.getErr
	}
	if d.row == nil || d.row.ID != sp.ID {
		return nil, errors.Wrap(constant.ErrorNoAffectedRow, "hidden")
	}
	return d.row, nil
}

func (d *linkDB) ListJourneyPointIDs(context.Context, []int64) (map[int64][]string, error) {
	if d.jp == nil {
		return map[int64][]string{}, nil
	}
	return d.jp, nil
}

func linkCtx() context.Context {
	return auth.SetUserDetailToCtx(context.Background(), model.UserJWTPayload{
		UserID:        4,
		InstitutionID: 7,
	})
}

func newLinkUC(db *linkDB) *JourneyUC {
	return &JourneyUC{JourneyDB: db, Transaction: linkTx{}}
}

func sameBoard() *linkDB {
	return &linkDB{
		rooms: map[int64]model.LinkNode{
			12: {ID: 12, BoardID: 3},
			13: {ID: 13, BoardID: 3},
			14: {ID: 14, BoardID: 8},
		},
		columns: map[string]*model.MstJourneyPoint{
			"col7": {ID: 7, ShortID: "col7", IDMstJourneyBoard: 3},
			"col9": {ID: 9, ShortID: "col9", IDMstJourneyBoard: 3},
			"col4": {ID: 4, ShortID: "col4", IDMstJourneyBoard: 8},
		},
	}
}

type linkLogs struct {
	lines []string
}

func (l *linkLogs) hook(_ string, msg string, fields logger.KV) {
	name, _ := fields["error_name"].(string)
	l.lines = append(l.lines, msg+" "+name)
}

func (l *linkLogs) reset() { l.lines = nil }

func TestReplaceRoomLinksDedupesEmptyAndRepeat(t *testing.T) {
	logs := &linkLogs{}
	restore := liblog.SetTestLogHook(logs.hook)
	defer restore()

	db := sameBoard()
	uc := newLinkUC(db)
	ctx := linkCtx()

	cases := []struct {
		name    string
		targets []string
		want    []string
		wantIDs []int64
	}{
		{name: "dedupe", targets: []string{"col9", "col7", "col9"}, want: []string{"col7", "col9"}, wantIDs: []int64{7, 9}},
		{name: "clear", targets: []string{}, want: []string{}, wantIDs: []int64{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs.reset()
			before := len(db.saved)
			var first []string
			for n := 0; n < 2; n++ {
				got, err := uc.ReplaceRoomLinks(ctx, 12, tc.targets)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("put %d got %v want %v", n+1, got, tc.want)
				}
				if first == nil {
					first = got
				}
				if !reflect.DeepEqual(got, first) {
					t.Fatalf("put %d got %v first %v", n+1, got, first)
				}
			}
			if len(db.saved) != before+2 {
				t.Fatalf("saves %d", len(db.saved)-before)
			}
			for _, set := range db.saved[before:] {
				if set.Side != model.LinkRoom || set.Subject != 12 || set.Board != 3 || set.Clinic != 7 || !reflect.DeepEqual(set.Targets, tc.wantIDs) {
					t.Fatalf("saved %#v", set)
				}
			}
			if len(logs.lines) != 0 {
				t.Fatalf("logs %v", logs.lines)
			}
		})
	}
}

func TestReplaceColumnLinksDedupesEmptyAndRepeat(t *testing.T) {
	logs := &linkLogs{}
	restore := liblog.SetTestLogHook(logs.hook)
	defer restore()

	db := sameBoard()
	uc := newLinkUC(db)
	ctx := linkCtx()

	cases := []struct {
		name    string
		targets []int64
		want    []int64
	}{
		{name: "dedupe", targets: []int64{13, 12, 13}, want: []int64{12, 13}},
		{name: "clear", targets: []int64{}, want: []int64{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logs.reset()
			before := len(db.saved)
			var first []int64
			for n := 0; n < 2; n++ {
				got, err := uc.ReplaceColumnLinks(ctx, "col9", tc.targets)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, tc.want) {
					t.Fatalf("put %d got %v want %v", n+1, got, tc.want)
				}
				if first == nil {
					first = got
				}
				if !reflect.DeepEqual(got, first) {
					t.Fatalf("put %d got %v first %v", n+1, got, first)
				}
			}
			if len(db.saved) != before+2 {
				t.Fatalf("saves %d", len(db.saved)-before)
			}
			for _, set := range db.saved[before:] {
				if set.Side != model.LinkColumn || set.Subject != 9 || set.Board != 3 || set.Clinic != 7 || !reflect.DeepEqual(set.Targets, tc.want) {
					t.Fatalf("saved %#v", set)
				}
			}
			if len(logs.lines) != 0 {
				t.Fatalf("logs %v", logs.lines)
			}
		})
	}
}

func TestReplaceLinksHiddenBeforeCrossBoard(t *testing.T) {
	logs := &linkLogs{}
	restore := liblog.SetTestLogHook(logs.hook)
	defer restore()

	db := sameBoard()
	uc := newLinkUC(db)
	ctx := linkCtx()

	t.Run("hidden room", func(t *testing.T) {
		logs.reset()
		saves := len(db.saved)
		_, err := uc.ReplaceRoomLinks(ctx, 99, []string{"col9"})
		assertSame404(t, err)
		if len(db.saved) != saves {
			t.Fatalf("saved a refused link")
		}
		if len(logs.lines) != 1 || logs.lines[0] != "room.link_column refused 404" {
			t.Fatalf("logs %v", logs.lines)
		}
	})

	t.Run("hidden column subject", func(t *testing.T) {
		logs.reset()
		saves := len(db.saved)
		_, err := uc.ReplaceColumnLinks(ctx, "missing", []int64{12})
		assertSame404(t, err)
		if len(db.saved) != saves {
			t.Fatalf("saved a refused link")
		}
		if len(logs.lines) != 1 || logs.lines[0] != "room.link_column refused 404" {
			t.Fatalf("logs %v", logs.lines)
		}
	})

	t.Run("hidden column target", func(t *testing.T) {
		logs.reset()
		saves := len(db.saved)
		locks := len(db.locked)
		_, err := uc.ReplaceRoomLinks(ctx, 12, []string{"col9", "nope", "col4"})
		assertSame404(t, err)
		if len(db.saved) != saves {
			t.Fatalf("saved a refused link")
		}
		if len(db.locked) != locks+1 {
			t.Fatalf("expected board lock before target resolve")
		}
		if len(logs.lines) != 1 || logs.lines[0] != "room.link_column refused 404" {
			t.Fatalf("logs %v", logs.lines)
		}
	})

	t.Run("hidden room target", func(t *testing.T) {
		logs.reset()
		saves := len(db.saved)
		_, err := uc.ReplaceColumnLinks(ctx, "col9", []int64{12, 77, 14})
		assertSame404(t, err)
		if len(db.saved) != saves {
			t.Fatalf("saved a refused link")
		}
		if len(logs.lines) != 1 || logs.lines[0] != "room.link_column refused 404" {
			t.Fatalf("logs %v", logs.lines)
		}
	})

	t.Run("room to other board", func(t *testing.T) {
		logs.reset()
		saves := len(db.saved)
		_, err := uc.ReplaceRoomLinks(ctx, 12, []string{"col4"})
		assertErrorName(t, err, 400, "cross_board")
		if len(db.saved) != saves {
			t.Fatalf("saved a cross-board link")
		}
		if len(logs.lines) != 1 || logs.lines[0] != "room.link_column refused cross_board" {
			t.Fatalf("logs %v", logs.lines)
		}
	})

	t.Run("column to other board", func(t *testing.T) {
		logs.reset()
		saves := len(db.saved)
		_, err := uc.ReplaceColumnLinks(ctx, "col9", []int64{14})
		assertErrorName(t, err, 400, "cross_board")
		if len(db.saved) != saves {
			t.Fatalf("saved a cross-board link")
		}
		if len(logs.lines) != 1 || logs.lines[0] != "room.link_column refused cross_board" {
			t.Fatalf("logs %v", logs.lines)
		}
	})
}

func TestGetColumnRoomsPicker(t *testing.T) {
	db := sameBoard()
	uc := newLinkUC(db)
	ctx := linkCtx()

	_, err := uc.GetColumnRooms(ctx, "nosuch")
	assertSame404(t, err)
	if db.listRooms != 0 {
		t.Fatalf("listed rooms for a hidden column")
	}

	db.columnRooms = map[int64][]model.PickerRoom{
		9: {
			{ID: 12, Name: "Poli", IsClinical: true},
			{ID: 13, Name: "Kasir", IsClinical: true},
		},
	}
	two, err := uc.GetColumnRooms(ctx, "col9")
	if err != nil {
		t.Fatal(err)
	}
	if !two.PickerRequired || len(two.Items) != 2 || two.Items[0].IsClinical || two.Items[1].IsClinical {
		t.Fatalf("%#v", two)
	}

	db.columnRooms[9] = db.columnRooms[9][:1]
	one, err := uc.GetColumnRooms(ctx, "col9")
	if err != nil {
		t.Fatal(err)
	}
	if one.PickerRequired || len(one.Items) != 1 || one.Items[0].ID != 12 || one.Items[0].IsClinical {
		t.Fatalf("%#v", one)
	}

	db.columnRooms[9] = nil
	none, err := uc.GetColumnRooms(ctx, "col9")
	if err != nil {
		t.Fatal(err)
	}
	if none.PickerRequired || none.Items == nil || len(none.Items) != 0 {
		t.Fatalf("%#v", none)
	}
	raw, err := json.Marshal(none)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"picker_required":false`) || !strings.Contains(string(raw), `"items":[]`) {
		t.Fatalf("body %s", raw)
	}
}

func TestGetRoomJourneyPointsMatchesRoom(t *testing.T) {
	db := &linkDB{
		row: &model.MstServicePoint{ID: 12, Name: "Poli", IDMstBoard: 3, IDMstInstitution: 7},
		jp:  map[int64][]string{12: {"col9", "col7"}},
	}
	uc := &JourneyUC{JourneyDB: db}
	room, err := uc.GetServicePoint(context.Background(), 12)
	if err != nil {
		t.Fatal(err)
	}
	got, err := uc.GetRoomJourneyPoints(context.Background(), 12)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.JourneyPointIDs, room.JourneyPointIDs) {
		t.Fatalf("mapping %v room %v", got.JourneyPointIDs, room.JourneyPointIDs)
	}

	db.getErr = errors.Wrap(constant.ErrorNoAffectedRow, "hidden")
	_, err = uc.GetRoomJourneyPoints(context.Background(), 12)
	assertSame404(t, err)
}

// clinicPoisonDB rewrites clinic args to 8 before the next JourneyDB (UserJourneyDB),
// so the session stamp must win or the inner fake sees 8.
type clinicPoisonDB struct {
	journeyRepo.JourneyDB
}

func (p clinicPoisonDB) GetJourneyPointByShortID(ctx context.Context, shortID string, _ int64) (*model.MstJourneyPoint, error) {
	return p.JourneyDB.GetJourneyPointByShortID(ctx, shortID, 8)
}

func (p clinicPoisonDB) ReplaceLinks(ctx context.Context, set model.LinkSet) error {
	set.Clinic = 8
	return p.JourneyDB.ReplaceLinks(ctx, set)
}

func TestReplaceLinksThroughUserJourneyDB(t *testing.T) {
	newWrappedUC := func(db *linkDB) *JourneyUC {
		return &JourneyUC{
			JourneyDB:   clinicPoisonDB{JourneyDB: &customerjourney.UserJourneyDB{JourneyDB: db}},
			Transaction: linkTx{},
		}
	}

	t.Run("room stamps session clinic over wrong arg", func(t *testing.T) {
		db := sameBoard()
		uc := newWrappedUC(db)
		got, err := uc.ReplaceRoomLinks(linkCtx(), 12, []string{"col9", "col7"})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, []string{"col7", "col9"}) {
			t.Fatalf("got %v", got)
		}
		if len(db.shortIDClinics) != 2 {
			t.Fatalf("short_id lookups=%v", db.shortIDClinics)
		}
		for _, clinic := range db.shortIDClinics {
			if clinic != 7 {
				t.Fatalf("GetJourneyPointByShortID clinic=%d want session 7 (poisoned arg was 8)", clinic)
			}
		}
		if len(db.saved) != 1 || db.saved[0].Clinic != 7 {
			t.Fatalf("saved %#v, want Clinic 7", db.saved)
		}
	})

	t.Run("column stamps session clinic over wrong arg", func(t *testing.T) {
		db := sameBoard()
		uc := newWrappedUC(db)
		got, err := uc.ReplaceColumnLinks(linkCtx(), "col9", []int64{13, 12})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, []int64{12, 13}) {
			t.Fatalf("got %v", got)
		}
		if len(db.shortIDClinics) != 1 || db.shortIDClinics[0] != 7 {
			t.Fatalf("short_id clinics=%v, want [7]", db.shortIDClinics)
		}
		if len(db.saved) != 1 || db.saved[0].Clinic != 7 {
			t.Fatalf("saved %#v, want Clinic 7", db.saved)
		}
	})

	for _, tc := range []struct {
		name string
		ctx  context.Context
		want error
	}{
		{name: "no session", ctx: context.Background(), want: commonerr.SetNewUnauthorizedAPICall()},
		{name: "clinic 0", ctx: auth.SetUserDetailToCtx(context.Background(), model.UserJWTPayload{InstitutionID: 0}), want: commonerr.Set404()},
		{name: "clinic negative", ctx: auth.SetUserDetailToCtx(context.Background(), model.UserJWTPayload{InstitutionID: -1}), want: commonerr.Set404()},
	} {
		t.Run("room "+tc.name, func(t *testing.T) {
			db := sameBoard()
			uc := newWrappedUC(db)
			_, err := uc.ReplaceRoomLinks(tc.ctx, 12, []string{"col9"})
			assertWire(t, err, tc.want)
			if len(db.shortIDClinics) != 0 || len(db.saved) != 0 {
				t.Fatalf("inner repo called: clinics=%v saved=%v", db.shortIDClinics, db.saved)
			}
		})
		t.Run("column "+tc.name, func(t *testing.T) {
			db := sameBoard()
			uc := newWrappedUC(db)
			_, err := uc.ReplaceColumnLinks(tc.ctx, "col9", []int64{12})
			assertWire(t, err, tc.want)
			if len(db.shortIDClinics) != 0 || len(db.saved) != 0 {
				t.Fatalf("inner repo called: clinics=%v saved=%v", db.shortIDClinics, db.saved)
			}
		})
	}
}

func assertErrorName(t *testing.T, err error, status int, name string) {
	t.Helper()
	rec := httptest.NewRecorder()
	if setErr := commonwriter.SetError(context.Background(), rec, err); setErr != nil {
		t.Fatal(setErr)
	}
	if rec.Code != status || !strings.Contains(rec.Body.String(), `"error_name":"`+name+`"`) {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.Bytes())
	}
}
