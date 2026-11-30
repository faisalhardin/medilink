package journey

import (
	"context"
	"sort"

	"github.com/faisalhardin/medilink/internal/entity/constant"
	"github.com/faisalhardin/medilink/internal/entity/model"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
	"github.com/faisalhardin/medilink/internal/library/db/xorm"
	"github.com/faisalhardin/medilink/internal/library/middlewares/auth"
)

func (u *JourneyUC) GetRoomJourneyPoints(ctx context.Context, roomID int64) (model.RoomJourneyPoints, error) {
	room, err := u.GetServicePoint(ctx, roomID)
	if err != nil {
		return model.RoomJourneyPoints{}, err
	}
	ids := room.JourneyPointIDs
	if ids == nil {
		ids = []string{}
	}
	return model.RoomJourneyPoints{JourneyPointIDs: ids}, nil
}

func (u *JourneyUC) ReplaceRoomLinks(ctx context.Context, roomID int64, columnShortIDs []string) (shortIDs []string, err error) {
	shortIDs = uniqueStrings(columnShortIDs)
	var board int64
	defer func() {
		if err == nil {
			return
		}
		logged := commonerr.RoomIDs{Board: board, Room: roomID}
		if user, ok := auth.GetUserDetailFromCtx(ctx); ok {
			logged.Institution = user.InstitutionID
		}
		commonerr.LogRoom(commonerr.RoomOpLinkColumn, logged, err)
	}()

	user, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return nil, err
	}

	session, err := u.Transaction.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer u.Transaction.Finish(session, &err)
	ctx = xorm.SetDBSession(ctx, session)

	subject, err := u.JourneyDB.ListLinkNodes(ctx, model.LinkQuery{Kind: model.LinkRoom, IDs: []int64{roomID}})
	if err != nil {
		return nil, err
	}
	if node, ok := nodeByID(subject, roomID); ok {
		board = node.BoardID
		if err = u.JourneyDB.LockJourneyBoard(ctx, board); err != nil {
			err = roomLookupErr(err)
			return nil, err
		}
	}

	targets, err := u.resolveColumnNodes(ctx, user.InstitutionID, shortIDs)
	if err != nil {
		return nil, err
	}
	targetIDs := nodeIDs(targets)
	if err = checkLinkTargets(roomID, subject, targetIDs, targets); err != nil {
		return nil, err
	}

	err = u.JourneyDB.ReplaceLinks(ctx, model.LinkSet{
		Side:    model.LinkRoom,
		Clinic:  user.InstitutionID,
		Board:   board,
		Subject: roomID,
		Targets: targetIDs,
	})
	if err != nil {
		return nil, err
	}
	return shortIDs, nil
}

func (u *JourneyUC) ReplaceColumnLinks(ctx context.Context, columnShortID string, roomIDs []int64) (ids []int64, err error) {
	ids = uniqueIDs(roomIDs)
	var board, columnID int64
	defer func() {
		if err == nil {
			return
		}
		logged := commonerr.RoomIDs{Board: board, Column: columnID}
		if user, ok := auth.GetUserDetailFromCtx(ctx); ok {
			logged.Institution = user.InstitutionID
		}
		commonerr.LogRoom(commonerr.RoomOpLinkColumn, logged, err)
	}()

	user, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		err = commonerr.SetNewUnauthorizedAPICall()
		return nil, err
	}

	session, err := u.Transaction.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer u.Transaction.Finish(session, &err)
	ctx = xorm.SetDBSession(ctx, session)

	column, err := u.resolveColumn(ctx, user.InstitutionID, columnShortID)
	if err != nil {
		return nil, err
	}
	columnID = column.ID
	board = column.IDMstJourneyBoard
	subject := []model.LinkNode{{ID: column.ID, BoardID: column.IDMstJourneyBoard}}

	if err = u.JourneyDB.LockJourneyBoard(ctx, board); err != nil {
		err = roomLookupErr(err)
		return nil, err
	}

	foundNodes, err := u.JourneyDB.ListLinkNodes(ctx, model.LinkQuery{Kind: model.LinkRoom, IDs: ids})
	if err != nil {
		return nil, err
	}
	if err = checkLinkTargets(columnID, subject, ids, foundNodes); err != nil {
		return nil, err
	}

	err = u.JourneyDB.ReplaceLinks(ctx, model.LinkSet{
		Side:    model.LinkColumn,
		Clinic:  user.InstitutionID,
		Board:   board,
		Subject: columnID,
		Targets: ids,
	})
	if err != nil {
		return nil, err
	}
	return ids, nil
}

func (u *JourneyUC) GetColumnRooms(ctx context.Context, columnShortID string) (model.JourneyPointRooms, error) {
	user, found := auth.GetUserDetailFromCtx(ctx)
	if !found {
		return model.JourneyPointRooms{}, commonerr.SetNewUnauthorizedAPICall()
	}
	column, err := u.resolveColumn(ctx, user.InstitutionID, columnShortID)
	if err != nil {
		return model.JourneyPointRooms{}, err
	}
	rooms, err := u.JourneyDB.ListColumnRooms(ctx, 0, column.ID)
	if err != nil {
		return model.JourneyPointRooms{}, err
	}
	return newJourneyPointRooms(rooms), nil
}

func (u *JourneyUC) resolveColumn(ctx context.Context, clinic int64, shortID string) (*model.MstJourneyPoint, error) {
	jp, err := u.JourneyDB.GetJourneyPointByShortID(ctx, shortID, clinic)
	if err != nil {
		return nil, roomLookupErr(err)
	}
	if jp == nil || jp.ID == 0 {
		return nil, commonerr.Set404()
	}
	return jp, nil
}

func (u *JourneyUC) resolveColumnNodes(ctx context.Context, clinic int64, shortIDs []string) ([]model.LinkNode, error) {
	nodes := make([]model.LinkNode, 0, len(shortIDs))
	for _, shortID := range shortIDs {
		jp, err := u.resolveColumn(ctx, clinic, shortID)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, model.LinkNode{ID: jp.ID, BoardID: jp.IDMstJourneyBoard})
	}
	return nodes, nil
}

func uniqueIDs(ids []int64) []int64 {
	seen := make(map[int64]struct{}, len(ids))
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func uniqueStrings(ids []string) []string {
	seen := make(map[string]struct{}, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func nodeByID(nodes []model.LinkNode, id int64) (model.LinkNode, bool) {
	for _, node := range nodes {
		if node.ID == id {
			return node, true
		}
	}
	return model.LinkNode{}, false
}

func nodeIDs(nodes []model.LinkNode) []int64 {
	out := make([]int64, len(nodes))
	for i, node := range nodes {
		out[i] = node.ID
	}
	return out
}

func checkLinkTargets(subjectID int64, subject []model.LinkNode, want []int64, targets []model.LinkNode) error {
	sub, ok := nodeByID(subject, subjectID)
	if !ok {
		return roomLookupErr(constant.ErrorNoAffectedRow)
	}
	byID := make(map[int64]model.LinkNode, len(targets))
	for _, node := range targets {
		byID[node.ID] = node
	}
	for _, id := range want {
		if _, found := byID[id]; !found {
			return roomLookupErr(constant.ErrorNoAffectedRow)
		}
	}
	for _, id := range want {
		if byID[id].BoardID != sub.BoardID {
			return commonerr.RoomCrossBoard()
		}
	}
	return nil
}

func newJourneyPointRooms(rooms []model.PickerRoom) model.JourneyPointRooms {
	items := make([]model.PickerRoom, 0, len(rooms))
	for _, room := range rooms {
		room.IsClinical = false
		items = append(items, room)
	}
	return model.JourneyPointRooms{
		PickerRequired: len(items) > 1,
		Items:          items,
	}
}
