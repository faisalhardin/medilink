package visit

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/faisalhardin/medilink/internal/entity/constant/role"
	"github.com/faisalhardin/medilink/internal/entity/model"
	xormlib "github.com/faisalhardin/medilink/internal/library/db/xorm"
	"github.com/faisalhardin/medilink/internal/library/middlewares/auth"
	patientrepo "github.com/faisalhardin/medilink/internal/repo/patient"
	"github.com/go-xorm/xorm"
	"github.com/volatiletech/null/v8"
)

const (
	serialClinicA int64 = 1
	serialClinicB int64 = 2
)

// serialDB is a throwaway schema with the visit tables. Every connection has
// only that schema in its search_path, so public is out of reach.
type serialDB struct {
	name string
	eng  *xorm.Engine
	conn *xormlib.DBConnect
	repo *patientrepo.Conn
}

func newSerialDB(t *testing.T) *serialDB {
	t.Helper()
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		dsn = "postgresql://postgres@127.0.0.1:5432/postgres?sslmode=disable&timezone=UTC"
	}
	admin, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Skipf("postgres open: %v", err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	if err := admin.Ping(); err != nil {
		t.Skipf("postgres ping: %v", err)
	}
	name := fmt.Sprintf("visit_serial_create_%d", time.Now().UnixNano())
	if _, err := admin.Exec("CREATE SCHEMA " + name); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP SCHEMA " + name + " CASCADE"); err != nil {
			t.Errorf("drop schema: %v", err)
		}
	})

	eng, err := xorm.NewEngine("postgres", schemaDSN(t, dsn, name))
	if err != nil {
		t.Fatalf("postgres engine: %v", err)
	}
	t.Cleanup(func() { _ = eng.Close() })
	conn := &xormlib.DBConnect{MasterDB: eng, SlaveDB: eng}
	d := &serialDB{name: name, eng: eng, conn: conn, repo: patientrepo.NewPatientDB(&patientrepo.Conn{DB: conn})}
	if got := d.rows(t, "SHOW search_path"); !reflect.DeepEqual(got, []string{name}) {
		t.Fatalf("search_path %q", got)
	}
	d.exec(t, `
		CREATE TABLE mdl_trx_patient_visit (
			id serial4 PRIMARY KEY,
			id_mst_patient int8 NOT NULL,
			"action" varchar NULL,
			status varchar NULL,
			notes varchar NULL,
			create_time timestamptz NULL,
			update_time timestamptz NULL,
			delete_time timestamptz NULL,
			id_mst_institution int8 DEFAULT 0 NOT NULL,
			id_mst_journey_board int8 NOT NULL,
			id_mst_journey_point int8 NULL,
			id_mst_service_point int8 NULL,
			mst_journey_point_id_update_unix_time int8 DEFAULT EXTRACT(epoch FROM now()) NOT NULL,
			product_cart jsonb DEFAULT '[]'::jsonb NULL,
			compensation_period_id int8 NULL,
			compensation_locked_at timestamptz NULL,
			worksheet_id int8 NULL,
			visit_serial_number int8 NULL
		);
		CREATE TABLE mdl_dtl_patient_visit (
			id serial4 PRIMARY KEY,
			id_trx_patient_visit int8 NOT NULL,
			name_mst_journey_point varchar NULL,
			create_time timestamptz NOT NULL,
			update_time timestamptz NOT NULL,
			delete_time timestamptz NULL,
			id_mst_journey_point int8 DEFAULT 0 NOT NULL,
			action_by_id_mst_staff int8 NOT NULL,
			notes jsonb NULL,
			contributors jsonb NULL,
			id_mst_service_point int8 NULL
		);
		CREATE TABLE mdl_mst_visit_serial (
			id serial4 PRIMARY KEY,
			id_mst_institution int8 NOT NULL,
			next_visit_serial_number int8 NOT NULL DEFAULT 1
		);
		CREATE UNIQUE INDEX ux_visit_serial_institution ON mdl_mst_visit_serial (id_mst_institution);
		CREATE TABLE mdl_mst_patient_institution (id serial4 PRIMARY KEY, "uuid" varchar, "name" varchar, sex varchar, delete_time timestamptz NULL);
		CREATE TABLE mdl_mst_service_point (
			id serial4 PRIMARY KEY,
			"name" varchar,
			id_mst_journey_board int8 NULL,
			id_mst_institution int8 NULL,
			delete_time timestamptz NULL
		);
		CREATE TABLE mdl_mst_journey_point (
			id serial4 PRIMARY KEY,
			"name" varchar,
			short_id varchar,
			"position" int4 NULL,
			id_mst_journey_board int8 DEFAULT 0 NOT NULL,
			id_mst_institution int8 DEFAULT 0 NOT NULL,
			create_time timestamptz NULL,
			update_time timestamptz NULL,
			delete_time timestamptz NULL
		);
		CREATE TABLE mdl_map_service_point_journey_point (id_mst_service_point int8 NOT NULL, id_mst_journey_point int8 NOT NULL);
		CREATE TABLE mdl_mst_journey_board (
			id serial4 PRIMARY KEY,
			"name" varchar NOT NULL,
			id_mst_institution int8 NOT NULL,
			create_time timestamptz NOT NULL,
			update_time timestamptz NOT NULL,
			delete_time timestamptz NULL,
			hidden_at timestamptz NULL,
			public_id varchar(16) NULL
		);
		CREATE TABLE mdl_trx_visit_product (
			id serial4 PRIMARY KEY,
			id_trx_institution_product int8 NOT NULL,
			id_trx_patient_visit int8 NOT NULL,
			quantity int4 NOT NULL,
			unit_type varchar NOT NULL,
			price numeric NOT NULL,
			discount_rate numeric DEFAULT 0 NOT NULL,
			discount_price numeric DEFAULT 0 NOT NULL,
			total_price numeric NOT NULL,
			adjusted_price numeric NULL,
			create_time timestamptz NOT NULL,
			update_time timestamptz NOT NULL,
			delete_time timestamptz NULL,
			id_mst_institution int8 DEFAULT 0 NOT NULL,
			id_dtl_patient_visit int8 DEFAULT 0 NOT NULL,
			"name" varchar NULL
		);`)
	return d
}

// schemaDSN makes every connection use the schema and carry its name as application_name.
func schemaDSN(t *testing.T, dsn, schema string) string {
	t.Helper()
	if !strings.Contains(dsn, "://") {
		return fmt.Sprintf("%s search_path=%s application_name=%s", dsn, schema, schema)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse TEST_DSN: %v", err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	q.Set("application_name", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

func (d *serialDB) exec(t *testing.T, query string) {
	t.Helper()
	if _, err := d.eng.DB().Exec(query); err != nil {
		t.Fatalf("exec: %v\n%s", err, query)
	}
}

func (d *serialDB) rows(t *testing.T, query string, args ...interface{}) []string {
	t.Helper()
	rows, err := d.eng.DB().DB.Query(query, args...)
	if err != nil {
		t.Fatalf("query: %v\n%s", err, query)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	return out
}

// assertVisits compares every visit, archived ones included, as "clinic/patient=serial".
func (d *serialDB) assertVisits(t *testing.T, want ...string) {
	t.Helper()
	got := d.rows(t, `
		SELECT id_mst_institution || '/' || id_mst_patient || '=' || COALESCE(visit_serial_number::text, 'null')
		FROM mdl_trx_patient_visit ORDER BY id_mst_institution, id_mst_patient`)
	if !reflect.DeepEqual(got, append([]string{}, want...)) {
		t.Fatalf("visits %q want %q", got, want)
	}
}

// assertCounters compares every counter row, as "clinic=next".
func (d *serialDB) assertCounters(t *testing.T, want ...string) {
	t.Helper()
	got := d.rows(t, `
		SELECT id_mst_institution || '=' || next_visit_serial_number
		FROM mdl_mst_visit_serial ORDER BY id_mst_institution`)
	if !reflect.DeepEqual(got, append([]string{}, want...)) {
		t.Fatalf("counters %q want %q", got, want)
	}
}

// createPatientDB is the real repo with a fixed patient lookup. beforeRecord
// runs once the number is taken and before the visit is inserted.
type createPatientDB struct {
	*patientrepo.Conn
	patientID    int64
	beforeRecord func()
}

func (p *createPatientDB) GetPatients(context.Context, model.GetPatientParams) ([]model.MstPatientInstitution, error) {
	return []model.MstPatientInstitution{{ID: p.patientID}}, nil
}

func (p *createPatientDB) RecordPatientVisit(ctx context.Context, visit *model.TrxPatientVisit) error {
	if p.beforeRecord != nil {
		p.beforeRecord()
	}
	return p.Conn.RecordPatientVisit(ctx, visit)
}

func (d *serialDB) create(clinicID, patientID int64, notes string, beforeRecord func()) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	ctx = auth.SetUserDetailToCtx(ctx, model.UserJWTPayload{
		InstitutionID: clinicID,
		UUID:          testCallerUUID,
		RolesIDSet:    map[string]bool{role.Administrator: true},
	})
	uc := &VisitUC{
		PatientDB:   &createPatientDB{Conn: d.repo, patientID: patientID, beforeRecord: beforeRecord},
		JourneyDB:   &stepJourney{ev: &stepEvents{}},
		Transaction: xormlib.NewTransaction(d.conn),
	}
	return uc.InsertNewVisit(ctx, model.InsertNewVisitRequest{
		PatientUUID:         "patient",
		JourneyPointShortID: "jp",
		Notes:               json.RawMessage(notes),
	})
}

func (d *serialDB) mustCreate(t *testing.T, clinicID, patientID int64) {
	t.Helper()
	if err := d.create(clinicID, patientID, `{}`, nil); err != nil {
		t.Fatalf("create visit: %v", err)
	}
}

func (d *serialDB) visitID(t *testing.T, patientID int64) int64 {
	t.Helper()
	var id int64
	if err := d.eng.DB().DB.QueryRow(`SELECT id FROM mdl_trx_patient_visit WHERE id_mst_patient = $1`, patientID).Scan(&id); err != nil {
		t.Fatalf("visit of patient %d: %v", patientID, err)
	}
	return id
}

// waitForCounterLock returns once a connection of this test waits on a lock in a counter query.
func (d *serialDB) waitForCounterLock(second <-chan error) error {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-second:
			return fmt.Errorf("second create finished without waiting: %v", err)
		default:
		}
		var waiting int
		err := d.eng.DB().DB.QueryRow(`
			SELECT count(*) FROM pg_stat_activity
			WHERE application_name = $1 AND wait_event_type = 'Lock' AND query LIKE '%mdl_mst_visit_serial%'`, d.name).Scan(&waiting)
		if err != nil {
			return err
		}
		if waiting == 1 {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return fmt.Errorf("second create never waited on the counter lock")
}

func TestVisitSerialDB_ConcurrentFirstVisits(t *testing.T) {
	d := newSerialDB(t)
	taken, release := make(chan struct{}), make(chan struct{})
	first, second := make(chan error, 1), make(chan error, 1)

	go func() {
		first <- d.create(serialClinicA, 101, `{}`, func() {
			close(taken)
			<-release
		})
	}()
	select {
	case <-taken:
	case err := <-first:
		t.Fatalf("first create ended before the visit insert: %v", err)
	}
	go func() { second <- d.create(serialClinicA, 102, `{}`, nil) }()

	waitErr := d.waitForCounterLock(second)
	close(release)
	if err := <-first; err != nil {
		t.Fatalf("first create: %v", err)
	}
	if waitErr != nil {
		t.Fatal(waitErr)
	}
	if err := <-second; err != nil {
		t.Fatalf("second create: %v", err)
	}
	d.assertVisits(t, "1/101=1", "1/102=2")
	d.assertCounters(t, "1=3")

	d.mustCreate(t, serialClinicB, 201)
	d.assertVisits(t, "1/101=1", "1/102=2", "2/201=1")
	d.assertCounters(t, "1=3", "2=2")
}

func TestVisitSerialDB_ArchiveKeepsNumber(t *testing.T) {
	d := newSerialDB(t)
	d.mustCreate(t, serialClinicA, 101)
	if err := d.repo.DeletePatientVisit(context.Background(), &model.TrxPatientVisit{ID: d.visitID(t, 101)}); err != nil {
		t.Fatalf("archive: %v", err)
	}
	archived := d.rows(t, `SELECT id_mst_patient FROM mdl_trx_patient_visit WHERE delete_time IS NOT NULL`)
	if !reflect.DeepEqual(archived, []string{"101"}) {
		t.Fatalf("archived visits %q", archived)
	}
	d.assertCounters(t, "1=2")

	d.mustCreate(t, serialClinicA, 102)
	d.assertVisits(t, "1/101=1", "1/102=2")
	d.assertCounters(t, "1=3")
}

func TestVisitSerialDB_FailedCreateChangesNothing(t *testing.T) {
	d := newSerialDB(t)
	// Postgres rejects the invalid JSON, so the touchpoint insert itself fails.
	failCreate := func(clinicID, patientID int64) {
		t.Helper()
		recorded := false
		err := d.create(clinicID, patientID, `{`, func() { recorded = true })
		if err == nil || !recorded || !strings.Contains(err.Error(), patientrepo.WrapMsgInsertDtlPatientVisit) {
			t.Fatalf("create did not fail at the touchpoint: recorded=%v err=%v", recorded, err)
		}
	}
	touchpoints := func(want string) {
		t.Helper()
		if got := d.rows(t, `SELECT count(*) FROM mdl_dtl_patient_visit`); got[0] != want {
			t.Fatalf("touchpoints %s want %s", got[0], want)
		}
	}

	failCreate(serialClinicA, 101)
	d.assertVisits(t)
	d.assertCounters(t)
	touchpoints("0")

	d.mustCreate(t, serialClinicA, 102)
	failCreate(serialClinicA, 103)
	d.assertVisits(t, "1/102=1")
	d.assertCounters(t, "1=2")
	touchpoints("1")

	d.mustCreate(t, serialClinicA, 104)
	d.assertVisits(t, "1/102=1", "1/104=2")
	d.assertCounters(t, "1=3")
	touchpoints("2")
}

func TestVisitSerialDB_UpdatesKeepNumberAndReadsReturnIt(t *testing.T) {
	d := newSerialDB(t)
	ctx := context.Background()
	d.mustCreate(t, serialClinicA, 101)
	d.exec(t, `
		INSERT INTO mdl_mst_patient_institution (id, "uuid", "name", sex) VALUES (101, 'a', 'A', 'male'), (102, 'b', 'B', 'male');
		INSERT INTO mdl_mst_service_point (id, "name") VALUES (6, 'Room');
		INSERT INTO mdl_mst_journey_point (id, "name", short_id) VALUES (7, 'Start', 'jp'), (8, 'Next', 'jp2');
		INSERT INTO mdl_trx_patient_visit (id_mst_patient, id_mst_institution, id_mst_journey_board, id_mst_journey_point, id_mst_service_point, create_time, update_time)
		VALUES (102, 1, 3, 7, 6, now(), now())`)
	numbered := d.visitID(t, 101)

	update := func(req model.UpdatePatientVisitRequest) {
		t.Helper()
		req.ID, req.IDMstInstitution = numbered, serialClinicA
		if _, err := d.repo.UpdatePatientVisit(ctx, req); err != nil {
			t.Fatalf("update: %v", err)
		}
		d.assertVisits(t, "1/101=1", "1/102=null")
	}
	update(model.UpdatePatientVisitRequest{Status: null.StringFrom("done")})
	update(model.UpdatePatientVisitRequest{IDMstJourneyPoint: null.Int64From(8), IDMstServicePoint: null.Int64From(6)})
	moved := d.rows(t, `SELECT id_mst_journey_point || '/' || id_mst_service_point FROM mdl_trx_patient_visit WHERE id = $1`, numbered)
	if !reflect.DeepEqual(moved, []string{"8/6"}) {
		t.Fatalf("moved visit %q", moved)
	}

	for patientID, want := range map[int64]sql.NullInt64{101: {Int64: 1, Valid: true}, 102: {}} {
		visits, err := d.repo.GetPatientVisits(ctx, model.GetPatientVisitParams{IDMstInstitution: serialClinicA, PatientID: patientID})
		if err != nil {
			t.Fatalf("read visits: %v", err)
		}
		if len(visits) != 1 || visits[0].TrxPatientVisit.VisitSerialNumber != want {
			t.Fatalf("patient %d visits %+v want serial %+v", patientID, visits, want)
		}
	}
}
