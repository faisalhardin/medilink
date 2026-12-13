package journey

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/faisalhardin/medilink/internal/entity/constant"
	"github.com/faisalhardin/medilink/internal/entity/model"
	"github.com/pkg/errors"
)

func TestListServicePointsOmitsRoomOnArchivedBoard(t *testing.T) {
	db := openJourneyTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	suffix := fmt.Sprintf("%d", now.UnixNano()%1_000_000_000)

	inst := model.Institution{Name: "arch-board-rooms-" + suffix, StaffNumber: 1, MaxStaff: 10}
	if _, err := db.DB.MasterDB.Table("mdl_mst_institution").Insert(&inst); err != nil {
		t.Fatalf("insert clinic: %v", err)
	}
	liveBoard := model.MstJourneyBoard{Name: "board-live", IDMstInstitution: inst.ID}
	archBoard := model.MstJourneyBoard{Name: "board-archived", IDMstInstitution: inst.ID}
	if _, err := db.DB.MasterDB.Table("mdl_mst_journey_board").Insert(&liveBoard, &archBoard); err != nil {
		t.Fatalf("insert boards: %v", err)
	}
	archivedAt := now
	archBoard.DeleteTime = &archivedAt
	if _, err := db.DB.MasterDB.Table("mdl_mst_journey_board").ID(archBoard.ID).Unscoped().Cols("delete_time").Update(&archBoard); err != nil {
		t.Fatalf("archive board: %v", err)
	}

	livePoint := model.MstJourneyPoint{
		Name: "col-live", ShortID: ("l" + suffix)[:8], Position: 1,
		IDMstJourneyBoard: liveBoard.ID, IDMstInstitution: inst.ID,
	}
	archPoint := model.MstJourneyPoint{
		Name: "col-archived-board", ShortID: ("h" + suffix)[:8], Position: 1,
		IDMstJourneyBoard: archBoard.ID, IDMstInstitution: inst.ID,
	}
	if _, err := db.DB.MasterDB.Table("mdl_mst_journey_point").Insert(&livePoint, &archPoint); err != nil {
		t.Fatalf("insert columns: %v", err)
	}

	liveRoom := model.MstServicePoint{Name: "room-live", IDMstBoard: liveBoard.ID, IDMstInstitution: inst.ID}
	archRoom := model.MstServicePoint{Name: "room-archived-board", IDMstBoard: archBoard.ID, IDMstInstitution: inst.ID}
	if _, err := db.DB.MasterDB.Table("mdl_mst_service_point").Insert(&liveRoom, &archRoom); err != nil {
		t.Fatalf("insert rooms: %v", err)
	}
	if _, err := db.DB.MasterDB.Table("mdl_map_service_point_journey_point").Insert(
		&model.MapServicePointJourneyPoint{IDMstServicePoint: liveRoom.ID, IDMstJourneyPoint: livePoint.ID},
		&model.MapServicePointJourneyPoint{IDMstServicePoint: archRoom.ID, IDMstJourneyPoint: archPoint.ID},
	); err != nil {
		t.Fatalf("insert room columns: %v", err)
	}
	t.Cleanup(func() {
		_, _ = db.DB.MasterDB.Exec("DELETE FROM mdl_map_service_point_journey_point WHERE id_mst_service_point IN (?, ?)", liveRoom.ID, archRoom.ID)
		_, _ = db.DB.MasterDB.Exec("DELETE FROM mdl_mst_service_point WHERE id IN (?, ?)", liveRoom.ID, archRoom.ID)
		_, _ = db.DB.MasterDB.Exec("DELETE FROM mdl_mst_journey_point WHERE id IN (?, ?)", livePoint.ID, archPoint.ID)
		_, _ = db.DB.MasterDB.Exec("DELETE FROM mdl_mst_journey_board WHERE id IN (?, ?)", liveBoard.ID, archBoard.ID)
		_, _ = db.DB.MasterDB.Exec("DELETE FROM mdl_mst_institution WHERE id = ?", inst.ID)
	})

	var storedClinic int64
	has, err := db.DB.MasterDB.SQL(
		"SELECT id_mst_institution FROM mdl_mst_service_point WHERE id = ?", archRoom.ID,
	).Get(&storedClinic)
	if err != nil || !has || storedClinic != inst.ID {
		t.Fatalf("archived-board room clinic: has=%v clinic=%d want=%d err=%v", has, storedClinic, inst.ID, err)
	}

	rows, err := db.ListServicePoints(ctx, model.GetServicePointParams{IDMstInstitution: inst.ID})
	if err != nil {
		t.Fatalf("default list: %v", err)
	}
	if !servicePointMatches(rows, liveRoom.ID, "room-live", liveBoard.ID) {
		t.Fatalf("default list missing live room: %+v", rows)
	}
	if servicePointID(rows, archRoom.ID) {
		t.Fatalf("default list included archived-board room: %+v", rows)
	}

	rows, err = db.ListServicePoints(ctx, model.GetServicePointParams{
		IDMstInstitution: inst.ID,
		IncludeArchived:  true,
	})
	if err != nil {
		t.Fatalf("include_archived list: %v", err)
	}
	if !servicePointMatches(rows, archRoom.ID, "room-archived-board", archBoard.ID) {
		t.Fatalf("include_archived list missing archived-board room: %+v", rows)
	}
	if !servicePointMatches(rows, liveRoom.ID, "room-live", liveBoard.ID) {
		t.Fatalf("include_archived list missing live room: %+v", rows)
	}

	got, err := db.GetServicePoint(ctx, model.MstServicePoint{ID: archRoom.ID, IDMstInstitution: inst.ID})
	if !errors.Is(err, constant.ErrorNoAffectedRow) {
		t.Fatalf("get archived-board room: err=%v got=%+v", err, got)
	}
	got, err = db.GetServicePoint(ctx, model.MstServicePoint{ID: liveRoom.ID, IDMstInstitution: inst.ID})
	if err != nil || got == nil || got.ID != liveRoom.ID || got.Name != "room-live" || got.IDMstBoard != liveBoard.ID {
		t.Fatalf("get live room: err=%v got=%+v", err, got)
	}

	livePicker, err := db.ListColumnRooms(ctx, inst.ID, livePoint.ID)
	if err != nil {
		t.Fatalf("list live column rooms: %v", err)
	}
	if !pickerMatches(livePicker, liveRoom.ID, "room-live") {
		t.Fatalf("live column rooms: %+v", livePicker)
	}
	archPicker, err := db.ListColumnRooms(ctx, inst.ID, archPoint.ID)
	if err != nil {
		t.Fatalf("list archived-board column rooms: %v", err)
	}
	if pickerMatches(archPicker, archRoom.ID, "room-archived-board") {
		t.Fatalf("archived-board column included room: %+v", archPicker)
	}
}

func servicePointMatches(rows []model.MstServicePoint, id int64, name string, board int64) bool {
	for _, row := range rows {
		if row.ID == id && row.Name == name && row.IDMstBoard == board {
			return true
		}
	}
	return false
}

func servicePointID(rows []model.MstServicePoint, id int64) bool {
	for _, row := range rows {
		if row.ID == id {
			return true
		}
	}
	return false
}

func pickerMatches(rooms []model.PickerRoom, id int64, name string) bool {
	for _, room := range rooms {
		if room.ID == id && room.Name == name {
			return true
		}
	}
	return false
}
