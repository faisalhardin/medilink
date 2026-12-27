package patient

import (
	"context"
	"time"

	"github.com/faisalhardin/medilink/internal/entity/model"
)

type PatientDB interface {
	RegisterNewPatient(ctx context.Context, patient *model.MstPatientInstitution) (err error)
	// NextVisitSerialNumber takes the clinic's next visit number and holds its counter row until the caller's transaction ends.
	NextVisitSerialNumber(ctx context.Context, clinicID int64) (int64, error)
	RecordPatientVisit(ctx context.Context, request *model.TrxPatientVisit) (err error)
	GetPatientVisitsRecordByPatientID(ctx context.Context, patientID int64) (mstPatientVisits []model.TrxPatientVisit, err error)
	GetPatientVisitsByID(ctx context.Context, visitID int64) (mstPatientVisits model.TrxPatientVisit, err error)
	// LockVisitRow takes FOR UPDATE on the clinic-scoped visit so note lookup+insert serializes.
	LockVisitRow(ctx context.Context, clinicID, visitID int64) error
	GetPatientByID(ctx context.Context, patientID int64) (patient model.MstPatientInstitution, err error)
	GetPatientByParams(ctx context.Context, patientParam model.MstPatientInstitution) (patient model.MstPatientInstitution, err error)
	GetPatients(ctx context.Context, params model.GetPatientParams) (patients []model.MstPatientInstitution, err error)
	UpdatePatient(ctx context.Context, request *model.UpdatePatientRequest) (err error)
	GetPatientVisits(ctx context.Context, params model.GetPatientVisitParams) (trxPatientVisit []model.GetPatientVisitResponse, err error)
	UpdatePatientVisit(ctx context.Context, updateRequest model.UpdatePatientVisitRequest) (trxVisit model.TrxPatientVisit, err error)
	DeletePatientVisit(ctx context.Context, request *model.TrxPatientVisit) (err error)
	InsertDtlPatientVisit(ctx context.Context, request *model.DtlPatientVisit) (err error)
	UpdateDtlPatientVisit(ctx context.Context, request *model.DtlPatientVisit) (err error)
	GetDtlPatientVisit(ctx context.Context, params model.GetDtlPatientVisitParams) (dtlPatientVisit []model.DtlPatientVisitWithShortID, err error)
	GetDtlPatientVisitByID(ctx context.Context, id int64) (dtlPatientVisit model.DtlPatientVisit, err error)
	InsertTrxVisitProduct(ctx context.Context, request *model.TrxVisitProduct) (err error)
	UpdateTrxVisitProduct(ctx context.Context, request *model.TrxVisitProduct) (err error)
	UpsertTrxVisitProduct(ctx context.Context, request *model.TrxVisitProduct) (err error)
	DeleteTrxVisitProduct(ctx context.Context, request *model.TrxVisitProduct) (err error)
	GetTrxVisitProduct(ctx context.Context, params model.GetVisitProductRequest) (trxVisitProduct []model.TrxVisitProduct, err error)
	ListDtlPatientVisitWithOdontogram(ctx context.Context, limit, offset int) (dtlPatientVisit []model.DtlPatientVisit, err error)
	LockVisits(ctx context.Context, periodID int64, visitIDs []int64, lockedAt time.Time) (int64, error)
	CountOpenVisitsByRoom(ctx context.Context, clinicID, roomID int64) (int, error)
}
