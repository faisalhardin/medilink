package satusehat

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/volatiletech/null/v8"
)

const (
	TRX_SATUSEHAT_QUEUE_TABLE = "mdl_trx_satusehat_queue"

	EventTypeDiagnosisSave      = "diagnosis_save"
	EventTypeAnamnesaSave       = "anamnesa_save"
	EventTypeLocationCreate     = "location_create"
	EventTypeLocationUpdate     = "location_update"
	EventTypeLocationInactivate = "location_inactivate"

	QueueStatusPending    = "pending"
	QueueStatusProcessing = "processing"
	QueueStatusDone       = "done"
	QueueStatusFailed     = "failed"
	QueueStatusCancelled  = "cancelled"
)

// SatuSehatQueueEntry is a row in the transactional outbox table.
// It is written inside the same DB transaction as the primary data (diagnosis/anamnesa)
// and processed asynchronously by the background worker.
type SatuSehatQueueEntry struct {
	ID             string          `xorm:"'id' pk" json:"id"`
	VisitID        sql.NullInt64   `xorm:"'visit_id' null" json:"visit_id"`
	InstitutionID  int64           `xorm:"'institution_id'" json:"-"`
	EventType      string          `xorm:"'event_type'" json:"event_type"`
	Payload        json.RawMessage `xorm:"'payload'" json:"payload"`
	Status         string          `xorm:"'status'" json:"status"`
	Attempts       int16           `xorm:"'attempts'" json:"attempts"`
	LastError      null.String     `xorm:"'last_error' null" json:"last_error"`
	ProcessAfter   time.Time       `xorm:"'process_after'" json:"process_after"`
	CreatedAt      time.Time       `xorm:"'created_at' created" json:"created_at"`
	UpdatedAt      time.Time       `xorm:"'updated_at' updated" json:"updated_at"`
	ServicePointID sql.NullInt64   `xorm:"'service_point_id' null" json:"service_point_id"`
	FromClear      bool            `xorm:"'from_clear'" json:"from_clear"`
}
