package satusehat

import (
	"context"

	satusehatmodel "github.com/faisalhardin/medilink/internal/entity/model/satusehat"
)

// CredentialDB reads and writes mdl_satusehat_credential.
// GetByInstitutionID returns the live row (delete_time IS NULL).
type CredentialDB interface {
	Insert(ctx context.Context, row *satusehatmodel.SatuSehatCredential) error
	GetByInstitutionID(ctx context.Context, institutionID int64) (satusehatmodel.SatuSehatCredential, bool, error)
}
