package journey

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/faisalhardin/medilink/internal/entity/model"
)

func TestInsertNewJourneyBoard_AssignsBoardSerial(t *testing.T) {
	db := openJourneyTestDB(t)
	ctx := context.Background()

	var hasColumn bool
	if _, err := db.DB.MasterDB.SQL(`SELECT EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema()
		  AND table_name = 'mdl_mst_journey_board'
		  AND column_name = 'board_serial'
	)`).Get(&hasColumn); err != nil {
		t.Fatalf("look up board_serial column: %v", err)
	}
	if !hasColumn {
		t.Skip("mdl_mst_journey_board.board_serial is absent; apply schema/migrations first")
	}

	institutionID := time.Now().UTC().UnixNano()
	var serials [2]sql.NullInt64
	for i := range serials {
		board := model.MstJourneyBoard{Name: fmt.Sprintf("board-serial-%d", i), IDMstInstitution: institutionID}
		if err := db.InsertNewJourneyBoard(ctx, &board); err != nil {
			t.Fatalf("insert board %d: %v", i, err)
		}
		t.Cleanup(func() {
			_, _ = db.DB.MasterDB.Exec("DELETE FROM mdl_mst_journey_board WHERE id = ?", board.ID)
		})
		if _, err := db.DB.MasterDB.SQL("SELECT board_serial FROM mdl_mst_journey_board WHERE id = ?", board.ID).Get(&serials[i]); err != nil {
			t.Fatalf("read serial of board %d: %v", i, err)
		}
		if !serials[i].Valid {
			t.Fatalf("board %d has a null board_serial", i)
		}
	}
	if serials[1].Int64 <= serials[0].Int64 {
		t.Fatalf("second board_serial = %d, want greater than %d", serials[1].Int64, serials[0].Int64)
	}
}
