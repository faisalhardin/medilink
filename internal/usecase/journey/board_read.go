package journey

import (
	"context"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/faisalhardin/medilink/internal/entity/constant"
	roleconst "github.com/faisalhardin/medilink/internal/entity/constant/role"
	"github.com/faisalhardin/medilink/internal/entity/model"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
	"github.com/faisalhardin/medilink/internal/library/middlewares/auth"
	"github.com/pkg/errors"
	"github.com/volatiletech/null/v8"
)

const (
	WrapMsgListJourneyBoardV2      = WrapMsgPrefix + "ListJourneyBoardV2"
	WrapMsgGetJourneyBoardDetailV2 = WrapMsgPrefix + "GetJourneyBoardDetailV2"
)

// RejectIfBoardHidden returns the shared 404 when a caller who is not an
// administrator reads or targets a hidden board.
func RejectIfBoardHidden(userDetail model.UserJWTPayload, board model.MstJourneyBoard) error {
	if !board.HiddenAt.Valid {
		return nil
	}
	userDetail.EnsureAuthSets()
	if userDetail.RolesIDSet[roleconst.Administrator] {
		return nil
	}
	return commonerr.Set404()
}

// boardReader returns the caller. A session with no clinic gets the shared 404,
// because the board queries skip the clinic filter when the clinic is 0.
func boardReader(ctx context.Context) (model.UserJWTPayload, error) {
	userDetail, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		return userDetail, commonerr.SetNewUnauthorizedAPICall()
	}
	if userDetail.InstitutionID <= 0 {
		return userDetail, commonerr.Set404()
	}
	return userDetail, nil
}

func (u *JourneyUC) ListJourneyBoard(ctx context.Context, params model.GetJourneyBoardParams) (journeyBoards []model.MstJourneyBoard, err error) {
	boards, err := u.JourneyDB.ListJourneyBoard(ctx, params)
	if err != nil {
		err = errors.Wrap(err, WrapMsgListJourneyBoard)
		return
	}

	// With no visible board the result stays nil, which v1 clients receive as null.
	userDetail, _ := auth.GetUserDetailFromCtx(ctx)
	for _, board := range boards {
		if RejectIfBoardHidden(userDetail, board) == nil {
			journeyBoards = append(journeyBoards, board)
		}
	}

	return
}

func (u *JourneyUC) ListJourneyBoardV2(ctx context.Context) (list model.JourneyBoardListV2, err error) {
	userDetail, err := boardReader(ctx)
	if err != nil {
		err = errors.Wrap(err, WrapMsgListJourneyBoardV2)
		return
	}

	boards, err := u.JourneyDB.ListJourneyBoard(ctx, model.GetJourneyBoardParams{})
	if err != nil {
		err = errors.Wrap(err, WrapMsgListJourneyBoardV2)
		return
	}

	list.Boards = []model.JourneyBoardSummary{}
	list.Limit = u.MaxBoardsPerClinic
	list.Count = len(boards)
	for _, board := range boards {
		if RejectIfBoardHidden(userDetail, board) != nil {
			continue
		}
		list.Boards = append(list.Boards, model.JourneyBoardSummary{
			ID:       board.ID,
			Name:     board.Name,
			PublicID: null.NewString(board.PublicID.String, board.PublicID.Valid),
			Hidden:   board.HiddenAt.Valid,
		})
	}

	return
}

func (u *JourneyUC) GetJourneyBoardDetail(ctx context.Context, params model.GetJourneyBoardParams) (journeyBoardDetail model.JourneyBoardJoinJourneyPoint, err error) {
	if len(params.ID) == 0 {
		err = errors.New("missing board id")
		return
	}

	journeyBoardDetail, err = u.visibleBoard(ctx, func() (model.MstJourneyBoard, error) {
		return u.boardByTableID(ctx, params.ID[0])
	})
	if err != nil {
		err = errors.Wrap(err, WrapMsgGetJourneyBoardDetail)
	}
	return
}

// GetJourneyBoardDetailV2 takes a public id or a table id.
func (u *JourneyUC) GetJourneyBoardDetailV2(ctx context.Context, id string) (resp model.JourneyBoardDetailV2, err error) {
	detail, err := u.visibleBoard(ctx, func() (model.MstJourneyBoard, error) {
		return u.boardByPublicOrTableID(ctx, id)
	})
	if err != nil {
		err = errors.Wrap(err, WrapMsgGetJourneyBoardDetailV2)
		return
	}

	resp.JourneyBoardJoinJourneyPoint = detail
	resp.PublicID = null.NewString(detail.MstJourneyBoard.PublicID.String, detail.MstJourneyBoard.PublicID.Valid)
	resp.Hidden = detail.HiddenAt.Valid
	return
}

// visibleBoard returns the board that find resolves, with its columns. Every
// miss, and a hidden board for a caller who may not see it, is the same 404.
func (u *JourneyUC) visibleBoard(ctx context.Context, find func() (model.MstJourneyBoard, error)) (detail model.JourneyBoardJoinJourneyPoint, err error) {
	userDetail, err := boardReader(ctx)
	if err != nil {
		return
	}

	board, err := find()
	if err != nil {
		err = roomLookupErr(err)
		return
	}
	if err = RejectIfBoardHidden(userDetail, board); err != nil {
		return
	}

	points, _, err := u.JourneyDB.ListJourneyPoints(ctx, model.GetJourneyPointParams{
		IDMstBoard: board.ID,
	})
	if err != nil {
		return
	}

	detail.MstJourneyBoard = board
	detail.JourneyPoints = points
	return
}

// boardByTableID misses without a query when the id cannot be a serial4 value:
// Postgres answers an oversized one with an error, not an empty result.
func (u *JourneyUC) boardByTableID(ctx context.Context, id int64) (model.MstJourneyBoard, error) {
	if id <= 0 || id > math.MaxInt32 {
		return model.MstJourneyBoard{}, constant.ErrorNoAffectedRow
	}
	return u.JourneyDB.GetJourneyBoardByParams(ctx, model.MstJourneyBoard{ID: id})
}

// boardByPublicOrTableID tries the public id first, because a public id may
// consist only of digits.
func (u *JourneyUC) boardByPublicOrTableID(ctx context.Context, id string) (model.MstJourneyBoard, error) {
	// Postgres rejects text with these bytes, which would surface as a 500.
	if !utf8.ValidString(id) || strings.ContainsRune(id, 0) {
		return model.MstJourneyBoard{}, constant.ErrorNoAffectedRow
	}

	board, err := u.JourneyDB.GetJourneyBoardByPublicID(ctx, id, 0)
	if !errors.Is(err, constant.ErrorNoAffectedRow) {
		return board, err
	}

	// ParseUint refuses a sign, and 31 bits is the positive serial4 range.
	tableID, parseErr := strconv.ParseUint(id, 10, 31)
	if parseErr != nil {
		return board, err
	}
	return u.boardByTableID(ctx, int64(tableID))
}
