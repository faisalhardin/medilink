package journey

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/faisalhardin/medilink/internal/entity/constant"
	"github.com/faisalhardin/medilink/internal/entity/model"
	"github.com/pkg/errors"
)

func TestJourneyBoardReads_Postgres(t *testing.T) {
	db := openJourneyTestDB(t)
	master := db.DB.MasterDB
	var columns int
	if _, err := master.SQL(`SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema()
		  AND table_name = 'mdl_mst_journey_board'
		  AND column_name IN ('hidden_at', 'public_id')`).Get(&columns); err != nil {
		t.Fatalf("look up board columns: %v", err)
	}
	if columns != 2 {
		t.Skip("mdl_mst_journey_board.hidden_at or public_id is absent; apply schema/migrations first")
	}

	ctx := context.Background()
	clinicA := time.Now().UnixNano()
	clinicB := clinicA + 1
	hiddenAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	t.Cleanup(func() {
		if _, err := master.Exec("DELETE FROM mdl_mst_journey_board WHERE id_mst_institution IN (?, ?)", clinicA, clinicB); err != nil {
			t.Errorf("delete test boards: %v", err)
		}
	})
	insert := func(prefix string, clinic int64, deleteTime interface{}) (id int64, publicID string) {
		t.Helper()
		publicID = fmt.Sprintf("%s%d", prefix, clinicA%1_000_000_000_000)
		if _, err := master.SQL(`INSERT INTO mdl_mst_journey_board
			(name, id_mst_institution, create_time, update_time, delete_time, hidden_at, public_id)
			VALUES (?, ?, now(), now(), ?, ?, ?) RETURNING id`,
			prefix, clinic, deleteTime, hiddenAt, publicID).Get(&id); err != nil {
			t.Fatalf("insert %s: %v", prefix, err)
		}
		return id, publicID
	}
	liveID, livePublicID := insert("lv", clinicA, nil)
	archivedID, archivedPublicID := insert("ar", clinicA, hiddenAt)
	foreignID, foreignPublicID := insert("fo", clinicB, nil)

	board, err := db.GetJourneyBoardByPublicID(ctx, livePublicID, clinicA)
	if err != nil || board.ID != liveID || board.PublicID.String != livePublicID || !board.HiddenAt.Valid {
		t.Fatalf("live board: %+v, %v", board, err)
	}
	for name, lookup := range map[string]func() (model.MstJourneyBoard, error){
		"archived public id": func() (model.MstJourneyBoard, error) {
			return db.GetJourneyBoardByPublicID(ctx, archivedPublicID, clinicA)
		},
		"foreign public id": func() (model.MstJourneyBoard, error) {
			return db.GetJourneyBoardByPublicID(ctx, foreignPublicID, clinicA)
		},
		"public id without clinic": func() (model.MstJourneyBoard, error) {
			return db.GetJourneyBoardByPublicID(ctx, livePublicID, 0)
		},
		"unknown public id": func() (model.MstJourneyBoard, error) {
			return db.GetJourneyBoardByPublicID(ctx, "a public id that is longer than the column", clinicA)
		},
		"archived table id": func() (model.MstJourneyBoard, error) {
			return db.GetJourneyBoardByParams(ctx, model.MstJourneyBoard{ID: archivedID, IDMstInstitution: clinicA})
		},
		"foreign table id": func() (model.MstJourneyBoard, error) {
			return db.GetJourneyBoardByParams(ctx, model.MstJourneyBoard{ID: foreignID, IDMstInstitution: clinicA})
		},
	} {
		if got, err := lookup(); !errors.Is(err, constant.ErrorNoAffectedRow) {
			t.Errorf("%s: %+v, %v, want ErrorNoAffectedRow", name, got, err)
		}
	}

	boards, err := db.ListJourneyBoard(ctx, model.GetJourneyBoardParams{IDMstInstitution: clinicA})
	if err != nil || len(boards) != 1 || boards[0].ID != liveID || boards[0].PublicID.String != livePublicID {
		t.Fatalf("list: %+v, %v", boards, err)
	}

	for name, update := range map[string]model.MstJourneyBoard{
		"renamed": {},
		"overwritten": {
			PublicID: sql.NullString{String: "client-set", Valid: true},
			HiddenAt: sql.NullTime{Time: hiddenAt.AddDate(0, 1, 0), Valid: true},
		},
	} {
		update.ID, update.IDMstInstitution, update.Name = liveID, clinicA, name
		if err := db.UpdateJourneyBoard(ctx, &update); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got, err := db.GetJourneyBoardByPublicID(ctx, livePublicID, clinicA)
		if err != nil || got.Name != name || !got.HiddenAt.Valid || !got.HiddenAt.Time.Equal(hiddenAt) {
			t.Fatalf("%s: %+v, %v", name, got, err)
		}
	}
}
