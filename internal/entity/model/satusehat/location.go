package satusehat

import (
	"database/sql"
	"time"
)

const SATUSEHAT_LOCATION_TABLE = "mdl_satusehat_location"

// SatuSehatLocation is the sync row for one room (service point).
type SatuSehatLocation struct {
	ID                int64          `xorm:"'id' pk autoincr" json:"id"`
	IDMstServicePoint int64          `xorm:"'id_mst_service_point'" json:"id_mst_service_point"`
	IDMstInstitution  int64          `xorm:"'id_mst_institution'" json:"id_mst_institution"`
	LocationID        sql.NullString `xorm:"'location_id' null" json:"location_id"`
	SyncStatus        string         `xorm:"'sync_status'" json:"sync_status"`
	LastError         sql.NullString `xorm:"'last_error' null" json:"last_error"`
	AttemptCount      int            `xorm:"'attempt_count'" json:"attempt_count"`
	LastAttemptAt     sql.NullTime   `xorm:"'last_attempt_at' null" json:"last_attempt_at"`
	LastJobType       sql.NullString `xorm:"'last_job_type' null" json:"last_job_type"`
	SyncedName        sql.NullString `xorm:"'synced_name' null" json:"synced_name"`
	FromClear         bool           `xorm:"'from_clear'" json:"from_clear"`
	FailureKind       sql.NullString `xorm:"'failure_kind' null" json:"failure_kind"`
	NextAttemptAt     sql.NullTime   `xorm:"'next_attempt_at' null" json:"next_attempt_at"`
	CreateTime        time.Time      `xorm:"'create_time' created" json:"create_time"`
	UpdateTime        time.Time      `xorm:"'update_time' updated" json:"update_time"`
}
