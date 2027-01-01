package journey

import (
	"context"

	"github.com/faisalhardin/medilink/internal/entity/constant/database"
	"github.com/faisalhardin/medilink/internal/entity/model"
	"github.com/pkg/errors"
)

const (
	WrapMsgListBoardsWithoutPublicID  = WrapMsgPrefix + "ListBoardsWithoutPublicID"
	WrapMsgFillBoardPublicID          = WrapMsgPrefix + "FillBoardPublicID"
	WrapMsgCountBoardsWithoutPublicID = WrapMsgPrefix + "CountBoardsWithoutPublicID"
)

// The queries below are raw SQL because model.MstJourneyBoard would skip
// soft-deleted boards and change update_time.

func (c *JourneyDB) ListBoardsWithoutPublicID(ctx context.Context) (boards []model.JourneyBoardSerial, err error) {
	err = c.session(ctx).SQL(
		`SELECT id, board_serial FROM ` + database.MstJourneyBoardTable + ` WHERE public_id IS NULL ORDER BY id`,
	).Find(&boards)
	if err != nil {
		return nil, errors.Wrap(err, WrapMsgListBoardsWithoutPublicID)
	}
	return boards, nil
}

func (c *JourneyDB) FillBoardPublicID(ctx context.Context, boardID int64, publicID string) (filled bool, err error) {
	res, err := c.session(ctx).Exec(
		`UPDATE `+database.MstJourneyBoardTable+` SET public_id = ? WHERE id = ? AND public_id IS NULL`,
		publicID, boardID,
	)
	if err != nil {
		return false, errors.Wrap(err, WrapMsgFillBoardPublicID)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, errors.Wrap(err, WrapMsgFillBoardPublicID)
	}
	return affected > 0, nil
}

func (c *JourneyDB) CountBoardsWithoutPublicID(ctx context.Context) (count model.MissingPublicIDCount, err error) {
	_, err = c.session(ctx).SQL(
		`SELECT count(*) FILTER (WHERE delete_time IS NULL) AS live, count(*) AS total
		 FROM ` + database.MstJourneyBoardTable + ` WHERE public_id IS NULL`,
	).Get(&count)
	if err != nil {
		return model.MissingPublicIDCount{}, errors.Wrap(err, WrapMsgCountBoardsWithoutPublicID)
	}
	return count, nil
}
