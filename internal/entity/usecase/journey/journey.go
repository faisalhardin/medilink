package journey

import (
	"context"

	"github.com/faisalhardin/medilink/internal/entity/model"
)

type JourneyUC interface {
	ListJourneyBoard(ctx context.Context, params model.GetJourneyBoardParams) (journeyBoards []model.MstJourneyBoard, err error)
	GetJourneyBoardDetail(ctx context.Context, params model.GetJourneyBoardParams) (resp model.JourneyBoardJoinJourneyPoint, err error)
	UpdateJourneyBoard(ctx context.Context, journeyBoard *model.MstJourneyBoard) (err error)
	ListJourneyBoardV2(ctx context.Context) (list model.JourneyBoardListV2, err error)
	GetJourneyBoardDetailV2(ctx context.Context, id string) (resp model.JourneyBoardDetailV2, err error)

	ListJourneyPoints(ctx context.Context, params model.GetJourneyPointParams) (servicePoint []model.ListJourneyPointResponse, err error)
	InsertNewJourneyPoint(ctx context.Context, journeyPoint *model.MstJourneyPoint) (response model.InsertJourneyPointResponse, err error)
	UpdateJourneyPoint(ctx context.Context, journeyPoint *model.MstJourneyPoint) (err error)
	ArchiveJourneyPoint(ctx context.Context, journeyPoint *model.ArchiveJourneyPointRequest) (err error)

	GetServicePoint(ctx context.Context, servicePointID int64) (servicePoint *model.Room, err error)
	GetRoomJourneyPoints(ctx context.Context, roomID int64) (points model.RoomJourneyPoints, err error)
	ReplaceRoomLinks(ctx context.Context, roomID int64, columnShortIDs []string) (shortIDs []string, err error)
	ReplaceColumnLinks(ctx context.Context, columnShortID string, roomIDs []int64) (ids []int64, err error)
	GetColumnRooms(ctx context.Context, columnShortID string) (rooms model.JourneyPointRooms, err error)
	ListServicePoints(ctx context.Context, params model.GetServicePointParams) (servicePoints []model.Room, err error)
	InsertNewServicePoint(ctx context.Context, req model.CreateRoomRequest) (room *model.Room, err error)
	UpdateServicePoint(ctx context.Context, id int64, req model.RenameRoomRequest) (room *model.Room, err error)
	ArchiveServicePoint(ctx context.Context, roomID int64) (result model.ArchiveRoomResult, err error)
}
