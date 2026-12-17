package satusehat

import (
	"context"
	"encoding/json"
	"time"

	satusehatmodel "github.com/faisalhardin/medilink/internal/entity/model/satusehat"
	satusehatrepo "github.com/faisalhardin/medilink/internal/entity/repo/satusehat"
	xormlib "github.com/faisalhardin/medilink/internal/library/db/xorm"
	"github.com/pkg/errors"
)

const (
	wrapMsgCredentialInsert = "SatuSehatCredentialDB.Insert"
	wrapMsgCredentialGet    = "SatuSehatCredentialDB.GetByInstitutionID"
)

type credentialConn struct {
	DB *xormlib.DBConnect
}

// NewCredentialDB returns a CredentialDB bound to the xorm connection.
func NewCredentialDB(db *xormlib.DBConnect) satusehatrepo.CredentialDB {
	return &credentialConn{DB: db}
}

func (c *credentialConn) Insert(ctx context.Context, row *satusehatmodel.SatuSehatCredential) error {
	if row == nil {
		return errors.New(wrapMsgCredentialInsert + ": nil row")
	}
	if row.UpdatedAt.IsZero() {
		row.UpdatedAt = time.Now().UTC()
	}

	const sql = `
		INSERT INTO mdl_satusehat_credential (
			id_mst_institution, organization_id, client_id, client_secret_enc,
			key_version, sending_enabled, last_tested_at, last_test_status,
			updated_by, updated_at, sending_changed_by, sending_changed_at,
			clearing, portal_list, portal_list_dismissed_by, portal_list_dismissed_at
		) VALUES (
			?, ?, ?, ?,
			?, ?, ?, ?,
			?, ?, ?, ?,
			?, ?::jsonb, ?, ?
		)
		RETURNING id, create_time, update_time, updated_at
	`

	res, err := dbSession(ctx, c.DB).SQL(sql,
		row.IDMstInstitution,
		row.OrganizationID,
		row.ClientID,
		row.ClientSecretEnc,
		row.KeyVersion,
		row.SendingEnabled,
		nullTimeArg(row.LastTestedAt),
		nullStringArg(row.LastTestStatus),
		row.UpdatedBy,
		row.UpdatedAt,
		nullInt64Arg(row.SendingChangedBy),
		nullTimeArg(row.SendingChangedAt),
		row.Clearing,
		jsonbParam(row.PortalList),
		nullInt64Arg(row.PortalListDismissedBy),
		nullTimeArg(row.PortalListDismissedAt),
	).QueryInterface()
	if err != nil {
		return errors.Wrap(err, wrapMsgCredentialInsert)
	}
	if len(res) > 0 {
		r := res[0]
		row.ID = toInt64(r["id"])
		row.CreateTime = toTime(r["create_time"])
		row.UpdateTime = toTime(r["update_time"])
		row.UpdatedAt = toTime(r["updated_at"])
	}
	return nil
}

func (c *credentialConn) GetByInstitutionID(ctx context.Context, institutionID int64) (satusehatmodel.SatuSehatCredential, bool, error) {
	const sql = `
		SELECT id, id_mst_institution, organization_id, client_id, client_secret_enc,
		       key_version, sending_enabled, last_tested_at, last_test_status,
		       updated_by, updated_at, sending_changed_by, sending_changed_at,
		       clearing, portal_list, portal_list_dismissed_by, portal_list_dismissed_at,
		       create_time, update_time, delete_time
		FROM mdl_satusehat_credential
		WHERE id_mst_institution = ?
		  AND delete_time IS NULL
	`
	var row satusehatmodel.SatuSehatCredential
	has, err := dbSession(ctx, c.DB).SQL(sql, institutionID).Get(&row)
	if err != nil {
		return satusehatmodel.SatuSehatCredential{}, false, errors.Wrap(err, wrapMsgCredentialGet)
	}
	return row, has, nil
}

func jsonbParam(raw json.RawMessage) interface{} {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}
