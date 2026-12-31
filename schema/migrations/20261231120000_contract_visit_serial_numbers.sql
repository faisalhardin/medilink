-- Numbers every remaining visit, then makes visit_serial_number required and
-- unique per clinic. Soft-deleted visits count too.
--
-- Held: `make migrate-apply` stops before this version until it is released.
-- See schema/README.md. API builds older than BE-3 cannot create visits after it.
--
-- One DO block, so it is atomic in any Atlas transaction mode: if a check
-- fails, nothing changes.
--
-- Lock order: the counter table, then visits, as when a visit is created.
-- Visits are locked in ACCESS EXCLUSIVE mode from the start, because upgrading
-- to it later can deadlock with a transaction that has already read visits.
-- Visit reads and writes wait until it commits.
--
-- Can be re-run: assigned numbers never change, counters never go down, and
-- with nothing new to number it writes 0 rows.

DO $$
DECLARE
    duplicated_pairs bigint;
    example_clinic bigint;
    example_number bigint;
    visits_updated bigint;
    counters_written bigint;
    visits_unnumbered bigint;
BEGIN
    LOCK TABLE mdl_mst_visit_serial IN EXCLUSIVE MODE;
    LOCK TABLE mdl_trx_patient_visit IN ACCESS EXCLUSIVE MODE;

    SELECT id_mst_institution, visit_serial_number, count(*) OVER ()
    INTO example_clinic, example_number, duplicated_pairs
    FROM mdl_trx_patient_visit
    WHERE visit_serial_number IS NOT NULL
    GROUP BY id_mst_institution, visit_serial_number
    HAVING count(*) > 1
    ORDER BY id_mst_institution, visit_serial_number
    LIMIT 1;
    IF duplicated_pairs > 0 THEN
        RAISE EXCEPTION 'duplicate visit serial numbers: % clinic and number pairs, for example clinic % number %',
            duplicated_pairs, example_clinic, example_number;
    END IF;

    -- Same numbering and counter rules as 20261227130000_backfill_visit_serial_numbers.sql.
    WITH last_used AS (
        SELECT v.id_mst_institution,
               GREATEST(
                   COALESCE(MAX(v.visit_serial_number), 0),
                   COALESCE(MAX(s.next_visit_serial_number) - 1, 0)
               ) AS n
        FROM mdl_trx_patient_visit AS v
        LEFT JOIN mdl_mst_visit_serial AS s
            ON s.id_mst_institution = v.id_mst_institution
        GROUP BY v.id_mst_institution
    ), numbered AS (
        SELECT v.id,
               l.n + row_number() OVER (
                   PARTITION BY v.id_mst_institution
                   ORDER BY v.create_time ASC NULLS LAST, v.id ASC
               ) AS serial
        FROM mdl_trx_patient_visit AS v
        JOIN last_used AS l
            ON l.id_mst_institution = v.id_mst_institution
        WHERE v.visit_serial_number IS NULL
    )
    UPDATE mdl_trx_patient_visit AS v
    SET visit_serial_number = numbered.serial
    FROM numbered
    WHERE v.id = numbered.id;
    GET DIAGNOSTICS visits_updated = ROW_COUNT;

    INSERT INTO mdl_mst_visit_serial AS s (id_mst_institution, next_visit_serial_number)
    SELECT id_mst_institution, MAX(visit_serial_number) + 1
    FROM mdl_trx_patient_visit
    GROUP BY id_mst_institution
    ORDER BY id_mst_institution
    ON CONFLICT (id_mst_institution) DO UPDATE
    SET next_visit_serial_number = EXCLUDED.next_visit_serial_number
    WHERE s.next_visit_serial_number < EXCLUDED.next_visit_serial_number;
    GET DIAGNOSTICS counters_written = ROW_COUNT;

    SELECT count(*) INTO visits_unnumbered
    FROM mdl_trx_patient_visit
    WHERE visit_serial_number IS NULL;
    IF visits_unnumbered > 0 THEN
        RAISE EXCEPTION 'visits still without a serial number: %', visits_unnumbered;
    END IF;

    ALTER TABLE mdl_trx_patient_visit
        ALTER COLUMN visit_serial_number SET NOT NULL;

    CREATE UNIQUE INDEX IF NOT EXISTS ux_patient_visit_institution_serial
        ON mdl_trx_patient_visit (id_mst_institution, visit_serial_number);

    RAISE NOTICE 'visits updated: %', visits_updated;
    RAISE NOTICE 'counter rows written: %', counters_written;
END
$$;
