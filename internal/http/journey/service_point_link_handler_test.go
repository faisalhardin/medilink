package journey

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/faisalhardin/medilink/internal/entity/model"
	journeyUC "github.com/faisalhardin/medilink/internal/entity/usecase/journey"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
	commonwriter "github.com/faisalhardin/medilink/internal/library/common/writer"
	"github.com/go-chi/chi/v5"
)

type linkHandlerUC struct {
	journeyUC.JourneyUC
	calls          int
	roomSubject    int64
	columnSubject  string
	columnShortIDs []string
	roomTargets    []int64
	knownColumns   map[string]bool
}

func (u *linkHandlerUC) ReplaceRoomLinks(_ context.Context, roomID int64, columnShortIDs []string) ([]string, error) {
	u.calls++
	u.roomSubject = roomID
	u.columnShortIDs = append([]string{}, columnShortIDs...)
	return columnShortIDs, nil
}

func (u *linkHandlerUC) ReplaceColumnLinks(_ context.Context, columnShortID string, roomIDs []int64) ([]int64, error) {
	if !u.knownColumns[columnShortID] {
		return nil, commonerr.Set404()
	}
	u.calls++
	u.columnSubject = columnShortID
	u.roomTargets = append([]int64{}, roomIDs...)
	return roomIDs, nil
}

func (u *linkHandlerUC) GetRoomJourneyPoints(context.Context, int64) (model.RoomJourneyPoints, error) {
	return model.RoomJourneyPoints{JourneyPointIDs: []string{"col7"}}, nil
}

func (u *linkHandlerUC) GetColumnRooms(_ context.Context, columnShortID string) (model.JourneyPointRooms, error) {
	if !u.knownColumns[columnShortID] {
		return model.JourneyPointRooms{}, commonerr.Set404()
	}
	return model.JourneyPointRooms{Items: []model.PickerRoom{}}, nil
}

func callLink(method, id, body string, h http.HandlerFunc) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/", strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rec := httptest.NewRecorder()
	h(rec, req)
	return rec
}

func assertHandler404(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	want := httptest.NewRecorder()
	if err := commonwriter.SetError(context.Background(), want, commonerr.Set404()); err != nil {
		t.Fatal(err)
	}
	if rec.Code != want.Code || !bytes.Equal(rec.Body.Bytes(), want.Body.Bytes()) {
		t.Fatalf("got %d %s want %d %s", rec.Code, rec.Body.Bytes(), want.Code, want.Body.Bytes())
	}
}

func TestLinkHandlersRejectBadIDAndMissingKey(t *testing.T) {
	uc := &linkHandlerUC{knownColumns: map[string]bool{"col9": true}}
	h := &JourneyHandler{JourneyUC: uc}

	roomBad := callLink(http.MethodPut, "x", `{"journey_point_ids":[]}`, h.PutRoomJourneyPoints)
	if roomBad.Code != http.StatusBadRequest || uc.calls != 0 {
		t.Fatalf("room bad id: status %d calls %d body %s", roomBad.Code, uc.calls, roomBad.Body.Bytes())
	}
	roomGetBad := callLink(http.MethodGet, "x", "", h.GetRoomJourneyPoints)
	if roomGetBad.Code != http.StatusBadRequest || uc.calls != 0 {
		t.Fatalf("room get bad id: status %d calls %d", roomGetBad.Code, uc.calls)
	}

	roomMiss := callLink(http.MethodPut, "12", `{}`, h.PutRoomJourneyPoints)
	columnMiss := callLink(http.MethodPut, "col9", `{}`, h.PutColumnRooms)
	if roomMiss.Code != http.StatusBadRequest || columnMiss.Code != http.StatusBadRequest || uc.calls != 0 {
		t.Fatalf("missing key room %d column %d calls %d", roomMiss.Code, columnMiss.Code, uc.calls)
	}

	roomPut := callLink(http.MethodPut, "12", `{"journey_point_ids":["col9","col7"]}`, h.PutRoomJourneyPoints)
	if roomPut.Code != http.StatusOK || uc.calls != 1 || uc.roomSubject != 12 || len(uc.columnShortIDs) != 2 {
		t.Fatalf("room put status %d calls %d subject %d targets %#v body %s", roomPut.Code, uc.calls, uc.roomSubject, uc.columnShortIDs, roomPut.Body.Bytes())
	}
	if !strings.Contains(roomPut.Body.String(), `"journey_point_ids":["col9","col7"]`) {
		t.Fatalf("room put body %s", roomPut.Body.Bytes())
	}

	roomClear := callLink(http.MethodPut, "12", `{"journey_point_ids":[]}`, h.PutRoomJourneyPoints)
	if roomClear.Code != http.StatusOK || uc.calls != 2 || uc.roomSubject != 12 || uc.columnShortIDs == nil || len(uc.columnShortIDs) != 0 {
		t.Fatalf("room clear status %d calls %d subject %d targets %#v body %s", roomClear.Code, uc.calls, uc.roomSubject, uc.columnShortIDs, roomClear.Body.Bytes())
	}
	if !strings.Contains(roomClear.Body.String(), `"journey_point_ids":[]`) {
		t.Fatalf("room clear body %s", roomClear.Body.Bytes())
	}

	columnClear := callLink(http.MethodPut, "col9", `{"service_point_ids":[]}`, h.PutColumnRooms)
	if columnClear.Code != http.StatusOK || uc.calls != 3 || uc.columnSubject != "col9" || len(uc.roomTargets) != 0 {
		t.Fatalf("column clear status %d calls %d subject %s body %s", columnClear.Code, uc.calls, uc.columnSubject, columnClear.Body.Bytes())
	}
	if !strings.Contains(columnClear.Body.String(), `"service_point_ids":[]`) {
		t.Fatalf("column clear body %s", columnClear.Body.Bytes())
	}

	roomGet := callLink(http.MethodGet, "12", "", h.GetRoomJourneyPoints)
	columnGet := callLink(http.MethodGet, "col9", "", h.GetColumnRooms)
	if roomGet.Code != http.StatusOK || !strings.Contains(roomGet.Body.String(), `"journey_point_ids":["col7"]`) {
		t.Fatalf("room get %d %s", roomGet.Code, roomGet.Body.Bytes())
	}
	if columnGet.Code != http.StatusOK || !strings.Contains(columnGet.Body.String(), `"items":[]`) || !strings.Contains(columnGet.Body.String(), `"picker_required":false`) {
		t.Fatalf("column get %d %s", columnGet.Code, columnGet.Body.Bytes())
	}
}

func TestColumnHandlersNumericIDIsShared404(t *testing.T) {
	uc := &linkHandlerUC{knownColumns: map[string]bool{"col9": true}}
	h := &JourneyHandler{JourneyUC: uc}

	getRec := callLink(http.MethodGet, "9", "", h.GetColumnRooms)
	assertHandler404(t, getRec)

	putRec := callLink(http.MethodPut, "9", `{"service_point_ids":[]}`, h.PutColumnRooms)
	assertHandler404(t, putRec)

	if uc.calls != 0 {
		t.Fatalf("usecase should not treat numeric PK as a short_id success, calls=%d", uc.calls)
	}
}
