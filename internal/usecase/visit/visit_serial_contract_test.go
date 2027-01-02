package visit

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

const (
	serialExpandFile   = "20261227120000_expand_visit_serial_board_identity.sql"
	serialBackfillFile = "20261227130000_backfill_visit_serial_numbers.sql"
	serialContractFile = "20261231120000_contract_visit_serial_numbers.sql"
)

// migrate runs a real migration file in the throwaway schema.
func (d *serialDB) migrate(t *testing.T, file string) error {
	t.Helper()
	migration, err := os.ReadFile("../../../schema/migrations/" + file)
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	_, err = d.eng.DB().Exec(string(migration))
	return err
}

func (d *serialDB) mustMigrate(t *testing.T, file string) {
	t.Helper()
	if err := d.migrate(t, file); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
}

// newBackfilledDB takes the tables back to before the expand migration, adds
// visits in four clinics, then runs expand and backfill.
func newBackfilledDB(t *testing.T) *serialDB {
	t.Helper()
	d := newSerialDB(t)
	d.exec(t, `
		DROP TABLE mdl_mst_visit_serial;
		ALTER TABLE mdl_trx_patient_visit DROP COLUMN visit_serial_number;
		ALTER TABLE mdl_mst_journey_board DROP COLUMN hidden_at, DROP COLUMN public_id;
		INSERT INTO mdl_trx_patient_visit (id_mst_patient, id_mst_institution, id_mst_journey_board, create_time, update_time, delete_time) VALUES
			(101, 1, 3, '2026-01-03', '2026-02-01', NULL),
			(102, 1, 3, '2026-01-01', '2026-02-01', NULL),
			(103, 1, 3, NULL,         '2026-02-01', NULL),
			(201, 2, 3, '2026-01-01', '2026-02-01', '2026-02-02'),
			(202, 2, 3, '2026-01-02', '2026-02-01', NULL),
			(301, 3, 3, '2026-01-01', '2026-02-01', NULL),
			(401, 4, 3, '2026-01-01', '2026-02-01', NULL)`)
	d.mustMigrate(t, serialExpandFile)
	d.mustMigrate(t, serialBackfillFile)
	d.assertVisits(t, "1/101=2", "1/102=1", "1/103=3", "2/201=1", "2/202=2", "3/301=1", "4/401=1")
	d.assertCounters(t, "1=4", "2=3", "3=2", "4=2")
	return d
}

// serialRows dumps visits and counters. ctid changes on every row update, so
// equal dumps also mean no row was rewritten.
func (d *serialDB) serialRows(t *testing.T) []string {
	t.Helper()
	return append(
		d.rows(t, `SELECT ctid::text || ' ' || v::text FROM mdl_trx_patient_visit v ORDER BY id`),
		d.rows(t, `SELECT ctid::text || ' ' || s::text FROM mdl_mst_visit_serial s ORDER BY id`)...)
}

// serialRules dumps column nullability and indexes.
func (d *serialDB) serialRules(t *testing.T) []string {
	t.Helper()
	return append(
		d.rows(t, `
			SELECT table_name || '.' || column_name || ' ' || is_nullable FROM information_schema.columns
			WHERE table_schema = $1 ORDER BY table_name, ordinal_position`, d.name),
		d.rows(t, `SELECT indexdef FROM pg_indexes WHERE schemaname = $1 ORDER BY indexname`, d.name)...)
}

func (d *serialDB) otherVisitColumns(t *testing.T) []string {
	t.Helper()
	return d.rows(t, `SELECT (to_jsonb(v) - 'visit_serial_number')::text FROM mdl_trx_patient_visit v ORDER BY id`)
}

func assertSame(t *testing.T, name string, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s:\n got %q\nwant %q", name, got, want)
	}
}

func TestVisitSerialContract_NumbersRemainingVisitsAndAddsRules(t *testing.T) {
	d := newBackfilledDB(t)
	d.mustCreate(t, 1, 104)
	d.mustCreate(t, 2, 203)
	d.mustCreate(t, 5, 501)

	// Late visits without a number. Clinic 3's counter is ahead, clinic 4's is
	// behind, and clinic 6 has no counter yet.
	d.exec(t, `
		INSERT INTO mdl_trx_patient_visit (id_mst_patient, id_mst_institution, id_mst_journey_board, create_time, update_time, delete_time) VALUES
			(105, 1, 3, '2026-03-01', '2026-03-01', NULL),
			(106, 1, 3, '2025-01-01', '2026-03-01', '2026-03-02'),
			(204, 2, 3, NULL,         '2026-03-01', NULL),
			(205, 2, 3, '2026-03-01', '2026-03-01', NULL),
			(302, 3, 3, '2026-03-01', '2026-03-01', NULL),
			(402, 4, 3, '2026-03-01', '2026-03-01', NULL),
			(601, 6, 3, '2026-03-01', '2026-03-01', NULL);
		UPDATE mdl_mst_visit_serial SET next_visit_serial_number = 10 WHERE id_mst_institution = 3;
		UPDATE mdl_mst_visit_serial SET next_visit_serial_number = 1 WHERE id_mst_institution = 4`)

	other := d.otherVisitColumns(t)
	d.mustMigrate(t, serialContractFile)
	d.assertVisits(t,
		"1/101=2", "1/102=1", "1/103=3", "1/104=4", "1/105=6", "1/106=5",
		"2/201=1", "2/202=2", "2/203=3", "2/204=5", "2/205=4",
		"3/301=1", "3/302=10",
		"4/401=1", "4/402=2",
		"5/501=1",
		"6/601=1")
	d.assertCounters(t, "1=7", "2=6", "3=11", "4=3", "5=2", "6=2")
	assertSame(t, "other visit columns", d.otherVisitColumns(t), other)

	rows, rules := d.serialRows(t), d.serialRules(t)
	d.mustMigrate(t, serialContractFile)
	assertSame(t, "re-run rows", d.serialRows(t), rows)
	assertSame(t, "re-run rules", d.serialRules(t), rules)

	d.mustCreate(t, 1, 107)
	d.mustCreate(t, 3, 303)
	d.mustCreate(t, 4, 403)
	created := d.rows(t, `
		SELECT id_mst_patient || '=' || visit_serial_number FROM mdl_trx_patient_visit
		WHERE id_mst_patient IN (107, 303, 403) ORDER BY id_mst_patient`)
	assertSame(t, "visits created after the contract", created, []string{"107=7", "303=11", "403=3"})

	insert := func(clinicID int64, serial interface{}) error {
		_, err := d.eng.DB().DB.Exec(`
			INSERT INTO mdl_trx_patient_visit (id_mst_patient, id_mst_institution, id_mst_journey_board, visit_serial_number)
			VALUES (999, $1, 3, $2)`, clinicID, serial)
		return err
	}
	for _, tc := range []struct {
		name     string
		clinicID int64
		serial   interface{}
		want     string
	}{
		{"missing number", 1, nil, `null value in column "visit_serial_number"`},
		{"number in use", 2, 2, "ux_patient_visit_institution_serial"},
		{"number of a soft-deleted visit", 2, 1, "ux_patient_visit_institution_serial"},
	} {
		if err := insert(tc.clinicID, tc.serial); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: got %v want %q", tc.name, err, tc.want)
		}
	}
	if err := insert(6, 7); err != nil {
		t.Fatalf("number of another clinic: %v", err)
	}
}

func TestVisitSerialContract_DuplicatesChangeNothing(t *testing.T) {
	d := newBackfilledDB(t)
	// Two duplicated pairs, one with a soft-deleted visit, an unnumbered visit,
	// and a counter that a successful run would raise.
	d.exec(t, `
		INSERT INTO mdl_trx_patient_visit (id_mst_patient, id_mst_institution, id_mst_journey_board, create_time, visit_serial_number) VALUES
			(104, 1, 3, '2026-03-01', 3),
			(203, 2, 3, '2026-03-01', 1),
			(302, 3, 3, '2026-03-01', NULL);
		UPDATE mdl_mst_visit_serial SET next_visit_serial_number = 1 WHERE id_mst_institution = 4`)

	rows, rules := d.serialRows(t), d.serialRules(t)
	err := d.migrate(t, serialContractFile)
	want := "duplicate visit serial numbers: 2 clinic and number pairs, for example clinic 1 number 3"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v want %q", err, want)
	}
	assertSame(t, "rows", d.serialRows(t), rows)
	assertSame(t, "rules", d.serialRules(t), rules)
}
