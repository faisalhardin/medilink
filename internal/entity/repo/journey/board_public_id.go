package journey

import (
	"context"

	"github.com/faisalhardin/medilink/internal/entity/model"
)

// BoardPublicIDDB is what the board public_id job needs. All methods include soft-deleted boards.
type BoardPublicIDDB interface {
	ListBoardsWithoutPublicID(ctx context.Context) (boards []model.JourneyBoardSerial, err error)
	// FillBoardPublicID reports false when the board already has a public_id or no longer exists.
	FillBoardPublicID(ctx context.Context, boardID int64, publicID string) (filled bool, err error)
	CountBoardsWithoutPublicID(ctx context.Context) (count model.MissingPublicIDCount, err error)
}
