package satusehat

import (
	"context"

	satusehatmodel "github.com/faisalhardin/medilink/internal/entity/model/satusehat"
	satusehatrepo "github.com/faisalhardin/medilink/internal/entity/repo/satusehat"
	xormlib "github.com/faisalhardin/medilink/internal/library/db/xorm"
	"github.com/pkg/errors"
)

const (
	wrapMsgLocationInsert = "SatuSehatLocationDB.Insert"
	wrapMsgLocationGet    = "SatuSehatLocationDB.GetByServicePointID"
	wrapMsgLocationList   = "SatuSehatLocationDB.ListByInstitutionID"
)

type locationConn struct {
	DB *xormlib.DBConnect
}

// NewLocationDB returns a LocationDB bound to the xorm connection.
func NewLocationDB(db *xormlib.DBConnect) satusehatrepo.LocationDB {
	return &locationConn{DB: db}
}

func (c *locationConn) Insert(ctx context.Context, row *satusehatmodel.SatuSehatLocation) error {
	if row == nil {
		return errors.New(wrapMsgLocationInsert + ": nil row")
	}
	if row.SyncStatus == "" {
		row.SyncStatus = "pending"
	}

	const sql = `
		INSERT INTO mdl_satusehat_location (
			id_mst_service_point, id_mst_institution, location_id, sync_status,
			last_error, attempt_count, last_attempt_at, last_job_type,
			synced_name, from_clear, failure_kind, next_attempt_at
		) VALUES (
			?, ?, ?, ?,
			?, ?, ?, ?,
			?, ?, ?, ?
		)
		RETURNING id, create_time, update_time
	`

	res, err := dbSession(ctx, c.DB).SQL(sql,
		row.IDMstServicePoint,
		row.IDMstInstitution,
		nullStringArg(row.LocationID),
		row.SyncStatus,
		nullStringArg(row.LastError),
		row.AttemptCount,
		nullTimeArg(row.LastAttemptAt),
		nullStringArg(row.LastJobType),
		nullStringArg(row.SyncedName),
		row.FromClear,
		nullStringArg(row.FailureKind),
		nullTimeArg(row.NextAttemptAt),
	).QueryInterface()
	if err != nil {
		return errors.Wrap(err, wrapMsgLocationInsert)
	}
	if len(res) > 0 {
		r := res[0]
		row.ID = toInt64(r["id"])
		row.CreateTime = toTime(r["create_time"])
		row.UpdateTime = toTime(r["update_time"])
	}
	return nil
}

func (c *locationConn) GetByServicePointID(ctx context.Context, servicePointID int64) (satusehatmodel.SatuSehatLocation, bool, error) {
	const sql = `
		SELECT id, id_mst_service_point, id_mst_institution, location_id, sync_status,
		       last_error, attempt_count, last_attempt_at, last_job_type, synced_name,
		       from_clear, failure_kind, next_attempt_at, create_time, update_time
		FROM mdl_satusehat_location
		WHERE id_mst_service_point = ?
	`
	var row satusehatmodel.SatuSehatLocation
	has, err := dbSession(ctx, c.DB).SQL(sql, servicePointID).Get(&row)
	if err != nil {
		return satusehatmodel.SatuSehatLocation{}, false, errors.Wrap(err, wrapMsgLocationGet)
	}
	return row, has, nil
}

func (c *locationConn) ListByInstitutionID(ctx context.Context, institutionID int64) ([]satusehatmodel.SatuSehatLocation, error) {
	const sql = `
		SELECT id, id_mst_service_point, id_mst_institution, location_id, sync_status,
		       last_error, attempt_count, last_attempt_at, last_job_type, synced_name,
		       from_clear, failure_kind, next_attempt_at, create_time, update_time
		FROM mdl_satusehat_location
		WHERE id_mst_institution = ?
	`
	var rows []satusehatmodel.SatuSehatLocation
	err := dbSession(ctx, c.DB).SQL(sql, institutionID).Find(&rows)
	if err != nil {
		return nil, errors.Wrap(err, wrapMsgLocationList)
	}
	return rows, nil
}
