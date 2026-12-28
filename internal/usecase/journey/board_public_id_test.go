package journey

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"

	"github.com/faisalhardin/medilink/internal/entity/model"
	"github.com/faisalhardin/medilink/internal/library/common/log"
	"github.com/faisalhardin/medilink/internal/library/common/log/logger"
	"github.com/faisalhardin/medilink/internal/library/util/boardid"
)

// Throwaway test alphabet. Never use it in a real environment.
const testBoardAlphabet = "zyxwvutsrqponmlkjihgfedcbaZYXWVUTSRQPONMLKJIHGFEDCBA9876543210"

type fakeBoardDB struct {
	boards   []model.JourneyBoardSerial
	deleted  map[int64]bool
	taken    map[int64]bool // filled by someone else after the list query
	writeErr map[int64]error
	listErr  error
	countErr error
	filled   map[int64]string
}

func (d *fakeBoardDB) ListBoardsWithoutPublicID(context.Context) ([]model.JourneyBoardSerial, error) {
	return d.boards, d.listErr
}

func (d *fakeBoardDB) FillBoardPublicID(_ context.Context, boardID int64, publicID string) (bool, error) {
	if err := d.writeErr[boardID]; err != nil {
		return false, err
	}
	if d.taken[boardID] {
		return false, nil
	}
	if d.filled == nil {
		d.filled = map[int64]string{}
	}
	d.filled[boardID] = publicID
	return true, nil
}

func (d *fakeBoardDB) CountBoardsWithoutPublicID(context.Context) (count model.MissingPublicIDCount, err error) {
	for _, board := range d.boards {
		if d.filled[board.ID] != "" || d.taken[board.ID] {
			continue
		}
		count.Total++
		if !d.deleted[board.ID] {
			count.Live++
		}
	}
	return count, d.countErr
}

func boardWithSerial(id, serial int64) model.JourneyBoardSerial {
	return model.JourneyBoardSerial{ID: id, BoardSerial: sql.NullInt64{Int64: serial, Valid: true}}
}

func TestBoardPublicIDJob(t *testing.T) {
	encoder, err := boardid.New(testBoardAlphabet)
	if err != nil {
		t.Fatal(err)
	}
	dbErr := errors.New("db failed")

	for name, tc := range map[string]struct {
		db         *fakeBoardDB
		wantFilled map[int64]int64 // board id -> serial its public_id decodes to
		wantFailed []int64         // boards logged as failed
		wantCounts logger.KV       // nil when the summary is not reached
		wantErr    bool
	}{
		"fills every board": {
			db:         &fakeBoardDB{boards: []model.JourneyBoardSerial{boardWithSerial(1, 11), boardWithSerial(2, 12)}, deleted: map[int64]bool{2: true}},
			wantFilled: map[int64]int64{1: 11, 2: 12},
			wantCounts: logger.KV{"filled": 2, "failed": 0, "missing_live": int64(0), "missing_total": int64(0)},
		},
		"nothing to fill": {
			db:         &fakeBoardDB{},
			wantFilled: map[int64]int64{},
			wantCounts: logger.KV{"filled": 0, "failed": 0, "missing_live": int64(0), "missing_total": int64(0)},
		},
		"no serial": {
			db:         &fakeBoardDB{boards: []model.JourneyBoardSerial{{ID: 1}, boardWithSerial(2, 12)}},
			wantFilled: map[int64]int64{2: 12},
			wantFailed: []int64{1},
			wantCounts: logger.KV{"filled": 1, "failed": 1, "missing_live": int64(1), "missing_total": int64(1)},
			wantErr:    true,
		},
		"encoding error on a deleted board": {
			db:         &fakeBoardDB{boards: []model.JourneyBoardSerial{boardWithSerial(1, 0), boardWithSerial(2, 12)}, deleted: map[int64]bool{1: true}},
			wantFilled: map[int64]int64{2: 12},
			wantFailed: []int64{1},
			wantCounts: logger.KV{"filled": 1, "failed": 1, "missing_live": int64(0), "missing_total": int64(1)},
			wantErr:    true,
		},
		"write error": {
			db:         &fakeBoardDB{boards: []model.JourneyBoardSerial{boardWithSerial(1, 11), boardWithSerial(2, 12)}, writeErr: map[int64]error{1: dbErr}},
			wantFilled: map[int64]int64{2: 12},
			wantFailed: []int64{1},
			wantCounts: logger.KV{"filled": 1, "failed": 1, "missing_live": int64(1), "missing_total": int64(1)},
			wantErr:    true,
		},
		"filled by another run": {
			db:         &fakeBoardDB{boards: []model.JourneyBoardSerial{boardWithSerial(1, 11), boardWithSerial(2, 12)}, taken: map[int64]bool{1: true}},
			wantFilled: map[int64]int64{2: 12},
			wantCounts: logger.KV{"filled": 1, "failed": 0, "missing_live": int64(0), "missing_total": int64(0)},
		},
		"list error": {
			db:         &fakeBoardDB{listErr: dbErr},
			wantFilled: map[int64]int64{},
			wantErr:    true,
		},
		"count error": {
			db:         &fakeBoardDB{boards: []model.JourneyBoardSerial{boardWithSerial(1, 11)}, countErr: dbErr},
			wantFilled: map[int64]int64{1: 11},
			wantErr:    true,
		},
	} {
		t.Run(name, func(t *testing.T) {
			var failed []int64
			var counts logger.KV
			defer log.SetTestLogHook(func(level, msg string, fields logger.KV) {
				if level == "error" {
					failed = append(failed, fields["board_id"].(int64))
				} else if msg == "board public_id job finished" {
					counts = fields
				}
			})()

			err := NewBoardPublicIDJob(tc.db, encoder).Run(context.Background())
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %v", err, tc.wantErr)
			}
			got := map[int64]int64{}
			for id, publicID := range tc.db.filled {
				if got[id], err = encoder.Decode(publicID); err != nil {
					t.Fatalf("board %d: decode %q: %v", id, publicID, err)
				}
			}
			if !reflect.DeepEqual(got, tc.wantFilled) {
				t.Errorf("filled = %v, want %v", got, tc.wantFilled)
			}
			if !reflect.DeepEqual(failed, tc.wantFailed) {
				t.Errorf("failed boards = %v, want %v", failed, tc.wantFailed)
			}
			if !reflect.DeepEqual(counts, tc.wantCounts) {
				t.Errorf("summary = %v, want %v", counts, tc.wantCounts)
			}
		})
	}
}

// lateBoardDB reports a live board created after the list query.
type lateBoardDB struct{ fakeBoardDB }

func (d *lateBoardDB) CountBoardsWithoutPublicID(context.Context) (model.MissingPublicIDCount, error) {
	return model.MissingPublicIDCount{Live: 1, Total: 1}, nil
}

func TestBoardPublicIDJob_LiveBoardStillMissing(t *testing.T) {
	encoder, err := boardid.New(testBoardAlphabet)
	if err != nil {
		t.Fatal(err)
	}
	db := &lateBoardDB{fakeBoardDB{boards: []model.JourneyBoardSerial{boardWithSerial(1, 11)}}}
	if err := NewBoardPublicIDJob(db, encoder).Run(context.Background()); err == nil {
		t.Fatal("want an error while a live board has no public_id")
	}
	if len(db.filled) != 1 {
		t.Fatalf("filled = %v, want board 1", db.filled)
	}
}
