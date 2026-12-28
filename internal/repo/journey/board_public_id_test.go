package journey

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
	"time"

	"github.com/faisalhardin/medilink/internal/library/common/log"
	"github.com/faisalhardin/medilink/internal/library/common/log/logger"
	xormlib "github.com/faisalhardin/medilink/internal/library/db/xorm"
	"github.com/faisalhardin/medilink/internal/library/util/boardid"
	journeyuc "github.com/faisalhardin/medilink/internal/usecase/journey"
	"github.com/go-xorm/xorm"
)

// Throwaway test alphabets. Never use them in a real environment.
const (
	testBoardAlphabet      = "zyxwvutsrqponmlkjihgfedcbaZYXWVUTSRQPONMLKJIHGFEDCBA9876543210"
	otherTestBoardAlphabet = "0123456789zyxwvutsrqponmlkjihgfedcbaZYXWVUTSRQPONMLKJIHGFEDCBA"
)

type boardRow struct {
	ID          int64          `xorm:"'id'"`
	BoardSerial int64          `xorm:"'board_serial'"`
	PublicID    sql.NullString `xorm:"'public_id'"`
	Rest        string         `xorm:"'rest'"` // every column except public_id
}

func readBoards(t *testing.T, session *xorm.Session) map[int64]boardRow {
	t.Helper()
	var rows []boardRow
	if err := session.SQL(`SELECT id, board_serial, public_id, (to_jsonb(b) - 'public_id')::text AS rest
		FROM mdl_mst_journey_board b`).Find(&rows); err != nil {
		t.Fatalf("read boards: %v", err)
	}
	boards := map[int64]boardRow{}
	for _, row := range rows {
		boards[row.ID] = row
	}
	return boards
}

// The job covers every board in the database, so it runs in a transaction that is always rolled back.
func TestBoardPublicIDJob_Postgres(t *testing.T) {
	db := openJourneyTestDB(t)

	var columns int
	if _, err := db.DB.MasterDB.SQL(`SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema()
		  AND table_name = 'mdl_mst_journey_board'
		  AND column_name IN ('board_serial', 'public_id')`).Get(&columns); err != nil {
		t.Fatalf("look up board columns: %v", err)
	}
	if columns != 2 {
		t.Skip("mdl_mst_journey_board.board_serial or public_id is absent; apply schema/migrations first")
	}

	session := db.DB.MasterDB.NewSession()
	defer session.Close()
	if err := session.Begin(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := session.Rollback(); err != nil {
			t.Errorf("rollback: %v", err)
		}
	}()
	// Other packages' tests insert boards concurrently; keep them out until the rollback.
	if _, err := session.Exec(`LOCK TABLE mdl_mst_journey_board IN SHARE ROW EXCLUSIVE MODE`); err != nil {
		t.Fatalf("lock boards: %v", err)
	}
	ctx := xormlib.SetDBSession(context.Background(), session)

	insert := func(name string, deleteTime, publicID interface{}) (id int64) {
		t.Helper()
		if _, err := session.SQL(`INSERT INTO mdl_mst_journey_board
			(name, id_mst_institution, create_time, update_time, delete_time, public_id)
			VALUES (?, ?, '2020-01-01', '2020-01-02', ?, ?) RETURNING id`,
			name, time.Now().UnixNano(), deleteTime, publicID).Get(&id); err != nil {
			t.Fatalf("insert %s: %v", name, err)
		}
		return id
	}
	run := func(alphabet string) (*boardid.Encoder, int) {
		t.Helper()
		encoder, err := boardid.New(alphabet)
		if err != nil {
			t.Fatal(err)
		}
		filled := -1
		defer log.SetTestLogHook(func(_, _ string, fields logger.KV) {
			if n, ok := fields["filled"].(int); ok {
				filled = n
			}
		})()
		if err := journeyuc.NewBoardPublicIDJob(db, encoder).Run(ctx); err != nil {
			t.Fatalf("run: %v", err)
		}
		return encoder, filled
	}
	// check compares every board with its state before a run.
	check := func(before map[int64]boardRow, encoder *boardid.Encoder, filled int) map[int64]boardRow {
		t.Helper()
		after := readBoards(t, session)
		if len(after) != len(before) {
			t.Fatalf("%d boards, want %d", len(after), len(before))
		}
		seen := map[string]bool{}
		wantFilled := 0
		for id, was := range before {
			now := after[id]
			if now.Rest != was.Rest {
				t.Errorf("board %d changed from %s to %s", id, was.Rest, now.Rest)
			}
			if !now.PublicID.Valid || seen[now.PublicID.String] {
				t.Errorf("board %d: public_id %+v is null or repeated", id, now.PublicID)
			}
			seen[now.PublicID.String] = true
			if was.PublicID.Valid {
				if now.PublicID != was.PublicID {
					t.Errorf("board %d: public_id changed from %q to %q", id, was.PublicID.String, now.PublicID.String)
				}
				continue
			}
			wantFilled++
			if serial, err := encoder.Decode(now.PublicID.String); err != nil || serial != now.BoardSerial {
				t.Errorf("board %d: decode %q = %d, %v, want %d", id, now.PublicID.String, serial, err, now.BoardSerial)
			}
		}
		if filled != wantFilled {
			t.Errorf("filled = %d, want %d", filled, wantFilled)
		}
		return after
	}

	insert("live", nil, nil)
	insert("soft-deleted", "2020-01-03", nil)
	kept := insert("existing public_id", nil, "keep-this-id")
	before := readBoards(t, session)
	encoder, filled := run(testBoardAlphabet)
	after := check(before, encoder, filled)
	if got := after[kept].PublicID.String; got != "keep-this-id" {
		t.Fatalf("existing public_id = %q", got)
	}

	insert("created after the first run", nil, nil)
	before = readBoards(t, session)
	encoder, filled = run(otherTestBoardAlphabet)
	if filled != 1 {
		t.Errorf("run with another alphabet filled %d boards, want 1", filled)
	}
	after = check(before, encoder, filled)

	_, filled = run(otherTestBoardAlphabet)
	if filled != 0 {
		t.Errorf("repeated run filled %d boards, want 0", filled)
	}
	if again := readBoards(t, session); !reflect.DeepEqual(again, after) {
		t.Errorf("repeated run changed boards from %+v to %+v", after, again)
	}
}
