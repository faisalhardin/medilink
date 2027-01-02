package journey

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/faisalhardin/medilink/internal/entity/constant"
	roleconst "github.com/faisalhardin/medilink/internal/entity/constant/role"
	"github.com/faisalhardin/medilink/internal/entity/model"
	journeyRepo "github.com/faisalhardin/medilink/internal/entity/repo/journey"
	"github.com/faisalhardin/medilink/internal/library/middlewares/auth"
	"github.com/pkg/errors"
)

func TestRejectIfBoardHidden(t *testing.T) {
	hidden := model.MstJourneyBoard{HiddenAt: sql.NullTime{Time: time.Now(), Valid: true}}
	admin := model.UserJWTPayload{Roles: []model.UserRoleJWTDetail{{Name: roleconst.Administrator}}}
	nurse := model.UserJWTPayload{Roles: []model.UserRoleJWTDetail{{Name: roleconst.Nurse}}}

	assertSet404Wire(t, "nurse", RejectIfBoardHidden(nurse, hidden))
	assertSet404Wire(t, "no role", RejectIfBoardHidden(model.UserJWTPayload{}, hidden))
	if err := RejectIfBoardHidden(admin, hidden); err != nil {
		t.Fatalf("administrator: %v", err)
	}
	if err := RejectIfBoardHidden(nurse, model.MstJourneyBoard{}); err != nil {
		t.Fatalf("visible board: %v", err)
	}
}

// The nil JourneyDB panics on any query.
func TestBoardReadsWithoutClinicSkipTheRepo(t *testing.T) {
	uc := &JourneyUC{}
	for _, clinic := range []int64{0, -1} {
		ctx := auth.SetUserDetailToCtx(context.Background(), model.UserJWTPayload{InstitutionID: clinic})
		_, err := uc.ListJourneyBoardV2(ctx)
		assertSet404Wire(t, "v2 list", err)
		_, err = uc.GetJourneyBoardDetailV2(ctx, "aB3dE9xZ")
		assertSet404Wire(t, "v2 get", err)
		_, err = uc.GetJourneyBoardDetail(ctx, model.GetJourneyBoardParams{ID: []int64{12}})
		assertSet404Wire(t, "v1 get", err)
	}
}

func TestBoardReadsSkipTheRepoForImpossibleIDs(t *testing.T) {
	uc := &JourneyUC{}
	ctx := auth.SetUserDetailToCtx(context.Background(), model.UserJWTPayload{InstitutionID: 7})
	for _, id := range []int64{0, -1, 2147483648} {
		_, err := uc.GetJourneyBoardDetail(ctx, model.GetJourneyBoardParams{ID: []int64{id}})
		assertSet404Wire(t, "v1 get", err)
	}
	for _, id := range []string{"\x00", "a\x00b", "\xff"} {
		_, err := uc.GetJourneyBoardDetailV2(ctx, id)
		assertSet404Wire(t, "v2 get", err)
	}
}

// ownershipDB answers only the board lookup that column writes make.
type ownershipDB struct {
	journeyRepo.JourneyDB
	board model.MstJourneyBoard
	err   error
}

func (d ownershipDB) GetJourneyBoardByParams(context.Context, model.MstJourneyBoard) (model.MstJourneyBoard, error) {
	return d.board, d.err
}

func TestColumnOwnershipCheckIgnoresBoardReadRules(t *testing.T) {
	user := model.UserJWTPayload{InstitutionID: 7}
	hidden := model.MstJourneyBoard{ID: 3, IDMstInstitution: 7, HiddenAt: sql.NullTime{Time: time.Now(), Valid: true}}
	if err := (&JourneyUC{JourneyDB: ownershipDB{board: hidden}}).validateJourneyBoardOwnership(context.Background(), user, 3); err != nil {
		t.Fatalf("hidden board: %v", err)
	}
	missing := ownershipDB{err: errors.Wrap(constant.ErrorNoAffectedRow, "missing")}
	if err := (&JourneyUC{JourneyDB: missing}).validateJourneyBoardOwnership(context.Background(), user, 3); !errors.Is(err, constant.ErrorNoAffectedRow) {
		t.Fatalf("missing board: %v, want ErrorNoAffectedRow", err)
	}
}
