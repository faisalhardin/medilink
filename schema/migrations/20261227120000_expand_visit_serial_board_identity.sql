-- Stage 1 of visit serials and board identity: additive columns only.
--
-- Written by hand: `atlas migrate diff` rejects a nullable column with a
-- nextval default ("NOT NULL constraint is required for bigserial column").
-- With the ::text cast used below it accepts the column but omits the sequence.
--
-- Order and the single transaction matter. The first ALTER TABLE locks
-- mdl_mst_journey_board until commit, so no board can be created between the
-- backfill, the setval and the new default. Keep Atlas's default transaction
-- mode; without it a board could end up with a null or duplicate serial.

ALTER TABLE mdl_mst_journey_board
    ADD COLUMN board_serial int8 NULL,
    ADD COLUMN public_id varchar(16) NULL,
    ADD COLUMN hidden_at timestamptz NULL;

-- Soft-deleted boards are numbered too.
UPDATE mdl_mst_journey_board AS b
SET board_serial = ranked.n
FROM (
    SELECT id, row_number() OVER (ORDER BY id) AS n
    FROM mdl_mst_journey_board
) AS ranked
WHERE b.id = ranked.id;

CREATE SEQUENCE mdl_mst_journey_board_board_serial_seq
    OWNED BY mdl_mst_journey_board.board_serial;

-- is_called = false: the next nextval returns exactly this value.
SELECT setval(
    'mdl_mst_journey_board_board_serial_seq',
    (SELECT COALESCE(MAX(board_serial), 0) + 1 FROM mdl_mst_journey_board),
    false
);

-- Keep the ::text cast. Without it Atlas reads the column as bigserial, and
-- `make migrate-diff` and `make migrate-lint` fail for every later change.
-- The sequence is looked up by name on each insert, so do not rename it alone.
ALTER TABLE mdl_mst_journey_board
    ALTER COLUMN board_serial SET DEFAULT nextval('mdl_mst_journey_board_board_serial_seq'::text::regclass);

CREATE UNIQUE INDEX ux_journey_board_board_serial
    ON mdl_mst_journey_board (board_serial);

CREATE UNIQUE INDEX ux_journey_board_public_id
    ON mdl_mst_journey_board (public_id);

CREATE TABLE mdl_mst_visit_serial (
    id serial4 NOT NULL,
    id_mst_institution int8 NOT NULL,
    next_visit_serial_number int8 NOT NULL DEFAULT 1,
    CONSTRAINT mdl_mst_visit_serial_pkey PRIMARY KEY (id)
);

CREATE UNIQUE INDEX ux_visit_serial_institution
    ON mdl_mst_visit_serial (id_mst_institution);

ALTER TABLE mdl_trx_patient_visit
    ADD COLUMN visit_serial_number int8 NULL;
