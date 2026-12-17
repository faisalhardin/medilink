package satusehat

import (
	"database/sql"
	"encoding/json"
	"time"
)

const SATUSEHAT_CREDENTIAL_TABLE = "mdl_satusehat_credential"

// SatuSehatCredential is one clinic's SATUSEHAT organization credentials.
// DeleteTime is set when the clinic clears credentials. ClientSecretEnc is
// ciphertext, never a plaintext secret.
type SatuSehatCredential struct {
	ID                    int64           `xorm:"'id' pk autoincr" json:"id"`
	IDMstInstitution      int64           `xorm:"'id_mst_institution'" json:"id_mst_institution"`
	OrganizationID        string          `xorm:"'organization_id'" json:"organization_id"`
	ClientID              string          `xorm:"'client_id'" json:"client_id"`
	ClientSecretEnc       []byte          `xorm:"'client_secret_enc'" json:"-"`
	KeyVersion            int             `xorm:"'key_version'" json:"key_version"`
	SendingEnabled        bool            `xorm:"'sending_enabled'" json:"sending_enabled"`
	LastTestedAt          sql.NullTime    `xorm:"'last_tested_at' null" json:"last_tested_at"`
	LastTestStatus        sql.NullString  `xorm:"'last_test_status' null" json:"last_test_status"`
	UpdatedBy             int64           `xorm:"'updated_by'" json:"updated_by"`
	UpdatedAt             time.Time       `xorm:"'updated_at'" json:"updated_at"`
	SendingChangedBy      sql.NullInt64   `xorm:"'sending_changed_by' null" json:"sending_changed_by"`
	SendingChangedAt      sql.NullTime    `xorm:"'sending_changed_at' null" json:"sending_changed_at"`
	Clearing              bool            `xorm:"'clearing'" json:"clearing"`
	PortalList            json.RawMessage `xorm:"'portal_list' null" json:"portal_list"`
	PortalListDismissedBy sql.NullInt64   `xorm:"'portal_list_dismissed_by' null" json:"portal_list_dismissed_by"`
	PortalListDismissedAt sql.NullTime    `xorm:"'portal_list_dismissed_at' null" json:"portal_list_dismissed_at"`
	CreateTime            time.Time       `xorm:"'create_time' created" json:"create_time"`
	UpdateTime            time.Time       `xorm:"'update_time' updated" json:"update_time"`
	DeleteTime            *time.Time      `xorm:"'delete_time' deleted" json:"-"`
}
