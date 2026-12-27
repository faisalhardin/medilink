-- Numbers every visit without a serial, per clinic, and seeds each clinic's
-- next number. Soft-deleted visits are numbered too. Data only, no DDL.
--
-- One DO block, so it is atomic and can take table locks in any Atlas
-- transaction mode. Visit writes wait until it commits; plain reads do not.
--
-- Lock order: the counter table, then visits. EXCLUSIVE also blocks
-- SELECT ... FOR UPDATE, which could otherwise deadlock with the backfill.
--
-- Can be re-run (see schema/README.md): assigned numbers never change, counters
-- never go down, and with nothing new to number it writes 0 rows.

DO $$
DECLARE
    visits_updated bigint;
    counters_written bigint;
BEGIN
    LOCK TABLE mdl_mst_visit_serial IN EXCLUSIVE MODE;
    LOCK TABLE mdl_trx_patient_visit IN EXCLUSIVE MODE;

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

    RAISE NOTICE 'visits updated: %', visits_updated;
    RAISE NOTICE 'counter rows written: %', counters_written;
END
$$;
