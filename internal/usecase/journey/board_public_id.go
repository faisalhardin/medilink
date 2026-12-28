package journey

import (
	"context"

	"github.com/faisalhardin/medilink/internal/entity/model"
	journeyRepo "github.com/faisalhardin/medilink/internal/entity/repo/journey"
	"github.com/faisalhardin/medilink/internal/library/common/log"
	"github.com/faisalhardin/medilink/internal/library/common/log/logger"
	"github.com/faisalhardin/medilink/internal/library/util/boardid"
	"github.com/pkg/errors"
)

const WrapMsgBoardPublicIDJob = "BoardPublicIDJob.Run"

// BoardPublicIDJob gives every board without a public_id the one encoded from its
// board_serial, soft-deleted boards included. An existing public_id never changes.
type BoardPublicIDJob struct {
	db      journeyRepo.BoardPublicIDDB
	encoder *boardid.Encoder
}

func NewBoardPublicIDJob(db journeyRepo.BoardPublicIDDB, encoder *boardid.Encoder) *BoardPublicIDJob {
	return &BoardPublicIDJob{db: db, encoder: encoder}
}

// Run continues past a failing board, and returns an error if any board failed
// or any live board still has no public_id.
func (j *BoardPublicIDJob) Run(ctx context.Context) error {
	boards, err := j.db.ListBoardsWithoutPublicID(ctx)
	if err != nil {
		return errors.Wrap(err, WrapMsgBoardPublicIDJob)
	}

	var filled, failed int
	for _, board := range boards {
		ok, err := j.fill(ctx, board)
		if err != nil {
			failed++
			log.ErrorWithFields("failed to fill board public_id", logger.KV{"board_id": board.ID, "error": err.Error()})
			continue
		}
		if ok {
			filled++
		}
	}

	missing, err := j.db.CountBoardsWithoutPublicID(ctx)
	if err != nil {
		log.InfoWithFields("board public_id job could not count the remaining boards", logger.KV{"filled": filled, "failed": failed})
		return errors.Wrap(err, WrapMsgBoardPublicIDJob)
	}
	log.InfoWithFields("board public_id job finished", logger.KV{
		"filled":        filled,
		"failed":        failed,
		"missing_live":  missing.Live,
		"missing_total": missing.Total,
	})

	if failed > 0 || missing.Live > 0 {
		return errors.Errorf("%s: %d boards failed, %d live boards still have no public_id", WrapMsgBoardPublicIDJob, failed, missing.Live)
	}
	return nil
}

func (j *BoardPublicIDJob) fill(ctx context.Context, board model.JourneyBoardSerial) (bool, error) {
	if !board.BoardSerial.Valid {
		return false, errors.New("board has no board_serial")
	}
	publicID, err := j.encoder.Encode(board.BoardSerial.Int64)
	if err != nil {
		return false, err
	}
	return j.db.FillBoardPublicID(ctx, board.ID, publicID)
}
