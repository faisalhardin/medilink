package satusehat

import (
	"context"

	satusehatmodel "github.com/faisalhardin/medilink/internal/entity/model/satusehat"
)

// LocationDB reads and writes mdl_satusehat_location.
type LocationDB interface {
	Insert(ctx context.Context, row *satusehatmodel.SatuSehatLocation) error
	GetByServicePointID(ctx context.Context, servicePointID int64) (satusehatmodel.SatuSehatLocation, bool, error)
	ListByInstitutionID(ctx context.Context, institutionID int64) ([]satusehatmodel.SatuSehatLocation, error)
}
