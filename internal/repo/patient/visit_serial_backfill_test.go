package patient

import (
	"database/sql"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"
)

const visitSerialBackfillFile = "../../../schema/migrations/20261227130000_backfill_visit_serial_numbers.sql"

// Runs the migration file in its own schema, inside one transaction that is
// always rolled back, so public is never touched and the schema never outlives the test.
func TestVisitSerialBackfillMigration(t *testing.T) {
	migration, err := os.ReadFile(visitSerialBackfillFile)
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		dsn = "postgresql://postgres@127.0.0.1:5432/postgres?sslmode=disable&timezone=UTC"
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Skipf("postgres open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Ping(); err != nil {
		t.Skipf("postgres ping: %v", err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })

	exec := func(query string) {
		t.Helper()
		if _, err := tx.Exec(query); err != nil {
			t.Fatalf("exec: %v\n%s", err, query)
		}
	}
	// ctid changes on every row update, so equal dumps also mean no row was rewritten.
	visitRows := func() []string {
		t.Helper()
		return queryStrings(t, tx, `SELECT ctid::text || ' ' || v::text FROM mdl_trx_patient_visit v ORDER BY id`)
	}
	counterRows := func() []string {
		t.Helper()
		return queryStrings(t, tx, `SELECT ctid::text || ' ' || s::text FROM mdl_mst_visit_serial s ORDER BY id`)
	}
	otherVisitColumns := func() []string {
		t.Helper()
		return queryStrings(t, tx, `SELECT (to_jsonb(v) - 'visit_serial_number')::text FROM mdl_trx_patient_visit v ORDER BY id`)
	}
	// Each entry is "clinic: visit ids in serial order, as id=serial".
	serials := func() []string {
		t.Helper()
		return queryStrings(t, tx, `
			SELECT id_mst_institution || ': ' ||
			       string_agg(id || '=' || COALESCE(visit_serial_number::text, 'null'), ' ' ORDER BY visit_serial_number, id)
			FROM mdl_trx_patient_visit GROUP BY id_mst_institution ORDER BY id_mst_institution`)
	}
	counters := func() []string {
		t.Helper()
		return queryStrings(t, tx, `
			SELECT id_mst_institution || ': ' || next_visit_serial_number
			FROM mdl_mst_visit_serial ORDER BY id_mst_institution`)
	}

	schema := fmt.Sprintf("visit_serial_backfill_%d", time.Now().UnixNano())
	exec("CREATE SCHEMA " + schema)
	exec("SET LOCAL search_path TO " + schema)
	exec(`
		CREATE TABLE mdl_trx_patient_visit (
			id int8 PRIMARY KEY,
			create_time timestamptz NULL,
			update_time timestamptz NULL,
			delete_time timestamptz NULL,
			id_mst_institution int8 DEFAULT 0 NOT NULL,
			visit_serial_number int8 NULL
		);
		CREATE TABLE mdl_mst_visit_serial (
			id serial4 PRIMARY KEY,
			id_mst_institution int8 NOT NULL,
			next_visit_serial_number int8 NOT NULL DEFAULT 1
		);
		CREATE UNIQUE INDEX ux_visit_serial_institution ON mdl_mst_visit_serial (id_mst_institution);`)

	// Clinics 1 to 3 with interleaved ids: clinic 1 has tied and null
	// create_time values, clinic 2 a soft-deleted visit first.
	exec(`
		INSERT INTO mdl_trx_patient_visit (id, id_mst_institution, create_time, update_time, delete_time) VALUES
			(1, 1, NULL,         '2026-02-01', NULL),
			(2, 2, '2026-01-05', '2026-02-01', NULL),
			(3, 1, '2026-01-03', '2026-02-01', NULL),
			(4, 3, '2026-01-01', NULL,         NULL),
			(5, 2, '2026-01-01', '2026-02-01', '2026-02-02'),
			(6, 1, '2026-01-03', '2026-02-01', NULL),
			(7, 1, '2026-01-01', '2026-02-01', NULL),
			(8, 1, NULL,         '2026-02-01', NULL)`)

	before := otherVisitColumns()
	exec(string(migration))
	assertRows(t, "first run serials", serials(), []string{"1: 7=1 3=2 6=3 1=4 8=5", "2: 5=1 2=2", "3: 4=1"})
	assertRows(t, "first run counters", counters(), []string{"1: 6", "2: 3", "3: 2"})
	assertRows(t, "first run other visit columns", otherVisitColumns(), before)

	visitsBefore, countersBefore := visitRows(), counterRows()
	exec(string(migration))
	assertRows(t, "re-run visits", visitRows(), visitsBefore)
	assertRows(t, "re-run counters", counterRows(), countersBefore)

	// Clinic 1 gets late visits, one older than all its others. Clinic 2's
	// counter was raised to 10, clinic 3's is too low, and clinic 4's is
	// already ahead with no new visits.
	exec(`
		INSERT INTO mdl_trx_patient_visit (id, id_mst_institution, create_time, visit_serial_number) VALUES
			(9,  1, '2026-03-01', NULL),
			(10, 1, '2025-01-01', NULL),
			(11, 2, '2026-03-01', NULL),
			(12, 3, '2026-03-01', NULL),
			(13, 4, '2026-01-01', 1);
		UPDATE mdl_mst_visit_serial SET next_visit_serial_number = 10 WHERE id_mst_institution = 2;
		UPDATE mdl_mst_visit_serial SET next_visit_serial_number = 1 WHERE id_mst_institution = 3;
		INSERT INTO mdl_mst_visit_serial (id_mst_institution, next_visit_serial_number) VALUES (4, 7)`)
	before = otherVisitColumns()
	exec(string(migration))
	assertRows(t, "later run serials", serials(), []string{
		"1: 7=1 3=2 6=3 1=4 8=5 10=6 9=7", "2: 5=1 2=2 11=10", "3: 4=1 12=2", "4: 13=1",
	})
	assertRows(t, "later run counters", counters(), []string{"1: 8", "2: 11", "3: 3", "4: 7"})
	assertRows(t, "later run other visit columns", otherVisitColumns(), before)

	// A counter that is too low is raised even without new visits.
	exec(`UPDATE mdl_mst_visit_serial SET next_visit_serial_number = 1 WHERE id_mst_institution = 1`)
	visitsBefore = visitRows()
	exec(string(migration))
	assertRows(t, "counter-only run visits", visitRows(), visitsBefore)
	assertRows(t, "counter-only run counters", counters(), []string{"1: 8", "2: 11", "3: 3", "4: 7"})
}

func queryStrings(t *testing.T, tx *sql.Tx, query string) []string {
	t.Helper()
	rows, err := tx.Query(query)
	if err != nil {
		t.Fatalf("query: %v\n%s", err, query)
	}
	defer rows.Close()
	var out []string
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

func assertRows(t *testing.T, name string, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s:\n got %q\nwant %q", name, got, want)
	}
}
