package visit

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"

	"github.com/faisalhardin/medilink/internal/entity/model"
	anamnesarepo "github.com/faisalhardin/medilink/internal/entity/repo/anamnesa"
	diagnosisrepo "github.com/faisalhardin/medilink/internal/entity/repo/diagnosis"
	patientrepo "github.com/faisalhardin/medilink/internal/entity/repo/patient"
	procedurerepo "github.com/faisalhardin/medilink/internal/entity/repo/procedure"
	"github.com/faisalhardin/medilink/internal/library/common/commonerr"
)

const knownSerial int64 = 7

// serialReads records the lookups and which visit ids each other read got.
type serialReads struct {
	mu        sync.Mutex
	lookups   []model.GetPatientVisitParams
	reads     map[string][]int64
	lookupErr error
}

func (r *serialReads) read(name string, visitIDs ...int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reads[name] = append(r.reads[name], visitIDs...)
}

type serialReadPatient struct {
	patientrepo.PatientDB
	*serialReads
}

func (p serialReadPatient) GetPatientVisits(_ context.Context, params model.GetPatientVisitParams) ([]model.GetPatientVisitResponse, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lookups = append(p.lookups, params)
	if p.lookupErr != nil {
		return nil, p.lookupErr
	}
	if params.VisitSerialNumber != knownSerial && params.IDPatientVisit != testVisitID {
		return nil, nil
	}
	return []model.GetPatientVisitResponse{{TrxPatientVisit: openVisitRow()}}, nil
}

func (p serialReadPatient) GetDtlPatientVisit(_ context.Context, params model.GetDtlPatientVisitParams) ([]model.DtlPatientVisitWithShortID, error) {
	p.read("notes", params.IDsTrxPatientVisit...)
	return nil, nil
}

func (p serialReadPatient) GetTrxVisitProduct(_ context.Context, params model.GetVisitProductRequest) ([]model.TrxVisitProduct, error) {
	p.read("products", params.VisitIDs...)
	return nil, nil
}

type serialReadAnamnesa struct {
	anamnesarepo.AnamnesaDB
	*serialReads
}

func (a serialReadAnamnesa) GetDetailedByVisitID(_ context.Context, _, visitID int64) (*model.TrxAnamnesaDetailRow, bool, error) {
	a.read("anamnesa", visitID)
	return nil, false, nil
}

type serialReadDiagnosis struct {
	diagnosisrepo.DiagnosisDB
	*serialReads
}

func (d serialReadDiagnosis) GetActiveByVisitID(_ context.Context, _, visitID int64) ([]model.TrxDiagnosisWithDoctor, error) {
	d.read("diagnosis", visitID)
	return nil, nil
}

type serialReadProcedure struct {
	procedurerepo.ProcedureDB
	*serialReads
}

func (p serialReadProcedure) GetActiveByVisitID(_ context.Context, _, visitID int64) ([]model.TrxVisitProcedure, error) {
	p.read("procedure", visitID)
	return nil, nil
}

func newSerialReadUC() (*VisitUC, *serialReads) {
	r := &serialReads{reads: map[string][]int64{}}
	return &VisitUC{
		PatientDB:   serialReadPatient{serialReads: r},
		AnamnesaDB:  serialReadAnamnesa{serialReads: r},
		DiagnosisDB: serialReadDiagnosis{serialReads: r},
		ProcedureDB: serialReadProcedure{serialReads: r},
	}, r
}

func TestGetPatientVisitDetailBySerial_ResolvesFirst(t *testing.T) {
	uc, r := newSerialReadUC()
	visit, err := uc.GetPatientVisitDetailBySerial(staffCtx(), knownSerial)
	if err != nil {
		t.Fatal(err)
	}
	if visit.ID != testVisitID {
		t.Fatalf("visit %d", visit.ID)
	}
	wantLookups := []model.GetPatientVisitParams{
		{IDMstInstitution: testInstitutionID, VisitSerialNumber: knownSerial},
		{IDMstInstitution: testInstitutionID, IDPatientVisit: testVisitID},
	}
	if !reflect.DeepEqual(r.lookups, wantLookups) {
		t.Fatalf("lookups %+v", r.lookups)
	}
	id := []int64{testVisitID}
	wantReads := map[string][]int64{"notes": id, "products": id, "anamnesa": id, "diagnosis": id, "procedure": id}
	if !reflect.DeepEqual(r.reads, wantReads) {
		t.Fatalf("reads %v", r.reads)
	}
}

func TestGetPatientVisitDetailBySerial_Miss(t *testing.T) {
	for serial, wantLookups := range map[int64]int{8: 1, 0: 0, -5: 0} {
		uc, r := newSerialReadUC()
		assertSerialMiss(t, uc, staffCtx(), serial)
		if len(r.lookups) != wantLookups || len(r.reads) != 0 {
			t.Fatalf("serial %d lookups %+v reads %v", serial, r.lookups, r.reads)
		}
	}
}

func TestGetPatientVisitDetailBySerial_NoSession(t *testing.T) {
	uc, r := newSerialReadUC()
	_, err := uc.GetPatientVisitDetailBySerial(context.Background(), knownSerial)
	if !reflect.DeepEqual(err, error(commonerr.SetNewUnauthorizedAPICall())) {
		t.Fatalf("error %v", err)
	}
	if len(r.lookups) != 0 || len(r.reads) != 0 {
		t.Fatalf("lookups %+v reads %v", r.lookups, r.reads)
	}
}

func TestGetPatientVisitDetailBySerial_LookupError(t *testing.T) {
	uc, r := newSerialReadUC()
	r.lookupErr = errors.New("db down")
	_, err := uc.GetPatientVisitDetailBySerial(staffCtx(), knownSerial)
	if !errors.Is(err, r.lookupErr) || len(r.reads) != 0 {
		t.Fatalf("error %v reads %v", err, r.reads)
	}
}
