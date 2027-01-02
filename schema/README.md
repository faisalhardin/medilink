# Database schema (Atlas)

Medianne uses **Atlas versioned migrations**. Desired DDL lives in `schema.sql`; apply history lives in `migrations/`. Historical dated SQL is frozen under `archive/medianne/` (do not add new files there).

**Never** run `atlas schema apply` against production. Use `make migrate-apply`, which stops before a [held version](#releasing-the-visit-serial-contract-migration). Running `atlas migrate apply` directly bypasses that hold.

## Layout

```
schema/
  schema.sql                 # desired-state DDL (source for migrate diff)
  migrations/                # versioned SQL + atlas.sum
  archive/medianne/          # frozen pre-Atlas dated SQL
  README.md                  # this runbook
```

Config: [`../atlas.hcl`](../atlas.hcl). Makefile targets from `backend/`.

## Install Atlas (once)

```bash
cd backend
make install-atlas          # pins ATLAS_VERSION (default v0.35.0) into ~/.local/bin
export PATH="$HOME/.local/bin:$PATH"
atlas version
```

## Day-to-day workflow

1. Edit DDL in `schema/schema.sql` (not a new dated file under archive).
2. Generate a migration (needs Docker for the Atlas dev DB):

   ```bash
   make migrate-diff NAME=add_foo
   ```

3. Review `schema/migrations/*_add_foo.sql`. For `CREATE INDEX CONCURRENTLY`, put this at the top **followed by two blank lines** (required for Atlas to parse the directive):

   ```sql
   -- atlas:txmode none


   CREATE INDEX CONCURRENTLY ...
   ```

4. After any hand-edit of migration SQL:

   ```bash
   make migrate-hash
   ```

5. Apply locally:

   ```bash
   make migrate-status
   make migrate-apply       # stops before a held version
   ```

`make migrate-diff` cannot generate a nullable column with a `nextval` default (it fails with `NOT NULL constraint is required for bigserial column`). Write that SQL by hand in `schema/migrations/`, including the `CREATE SEQUENCE`, keep `schema.sql` matching, and run `make migrate-hash`.

Write the default as `nextval('<sequence>'::text::regclass)`, as `mdl_mst_journey_board.board_serial` does. Without the `::text` cast, `make migrate-diff` and `make migrate-lint` fail for every later change. With it, `migrate-diff` accepts the column but leaves out the sequence.

Do **not** rewrite migration files that are already recorded in `atlas.sum` and applied to shared environments. Add a new version instead.

## Local environments

### Empty database

```bash
make docker-run             # Timescale/Postgres on :5432
make migrate-apply          # applies baseline + follow-ups, up to a held version
```

### Database already fully ahead of Atlas (all follow-ups already applied manually)

Record the latest version without re-running SQL:

```bash
make migrate-status
make migrate-set VERSION=20260909130000
```

### Database at production lag (through compensation tables only)

Same as prod first cutover: mark baseline, then apply pending versions up to a held one:

```bash
make migrate-apply BASELINE=20260901120000
```

## Production cutover

Production is at `20260901_add_compensation_tables` (Atlas baseline `20260901120000`). Pending versions after baseline:

| Version | Purpose |
|---------|---------|
| `20260902120000` | `idx_trx_visit_product_visit` (CONCURRENTLY) |
| `20260907120000` | `uidx_mst_staff_uuid` |
| `20260907130000` | `idx_trx_patient_visit_institution_create_time` |
| `20260908120000` | procedure `doctor_id`/`nurse_id` → UUID (+ index) |
| `20260909120000` | `approved_at` on visit commission |
| `20260909130000` | compensation permission seed |

Steps:

1. Start Cloud SQL Proxy: `./start-cloud-sql-proxy.sh` (TCP `127.0.0.1:5433`).
2. Set URL:

   ```bash
   export DATABASE_URL='postgres://medianne-user:PASSWORD@127.0.0.1:5433/medianne?sslmode=disable'
   ```

3. Dry status:

   ```bash
   make migrate-status ATLAS_ENV=prod
   ```

4. **First cutover only** — mark baseline applied, then run pending versions up to a held one:

   ```bash
   BASELINE=20260901120000 ./run-migrations-simple.sh
   # or: make migrate-apply ATLAS_ENV=prod BASELINE=20260901120000
   ```

5. Later deploys (no baseline flag). This also stops before a held version:

   ```bash
   ./run-migrations-simple.sh
   ```

6. Confirm: `make migrate-status ATLAS_ENV=prod`

Before `20260908120000`, if `doctor_id`/`nurse_id` are still varchar, fix invalid UUID strings (see comments in that migration).

## Re-running the visit serial backfill

Apply migrations `20261227120000` and `20261227130000` before deploying the application version that assigns visit serials. Without the first, creating and reading visits fails. The application also reads `hidden_at` from that migration, so listing boards fails without it.

`20261227130000_backfill_visit_serial_numbers.sql` numbers the visits that exist when it runs. Visits created after that, but before the application assigns serials itself, stay unnumbered. Re-running the file once that application code is live is optional. It gives late visits their numbers before the [contract migration](#releasing-the-visit-serial-contract-migration), which numbers any that remain:

```bash
psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -f schema/migrations/20261227130000_backfill_visit_serial_numbers.sql
```

- Use `psql`: Atlas does not re-run a version it has recorded. Do not edit Atlas's history to force it.
- It prints how many visits and counter rows it wrote. Assigned numbers never change, and a run with nothing new reports 0 for both.
- Visit writes wait while it runs. Plain reads do not.

## Releasing the visit serial contract migration

`20261231120000_contract_visit_serial_numbers.sql` numbers any remaining visits, then makes the visit number required and unique per clinic. It is held: in every `ATLAS_ENV`, `make migrate-apply` and `./run-migrations-simple.sh` apply only the versions before it and print the command that releases it. Versions later than the held one also wait until it is released.

1. Apply expand and backfill (`20261227120000`, `20261227130000`) with the normal command. The held migration stays pending:

   ```bash
   ./run-migrations-simple.sh
   ```

2. Deploy the API.
3. Wait 2 to 3 clean days.
4. Take an on-demand Cloud SQL backup.
5. Check that the held version is pending, then apply it:

   ```bash
   make migrate-status ATLAS_ENV=prod
   make migrate-apply ATLAS_ENV=prod RELEASE_HELD=20261231120000
   # or: RELEASE_HELD=20261231120000 ./run-migrations-simple.sh
   ```

- After the migration, do not roll the API back below a build that includes BE-3 (`86bb736`, PR #99). Older builds cannot create visits.
- Visit reads and writes wait while it runs, so run it at a quiet time.
- If it stops on duplicate numbers, nothing has changed. A person must resolve them before running it again.
- Running `atlas migrate apply` directly bypasses the hold. Do not do that in production.

## Optional: polish `schema.sql` from a live DB

The checked-in `schema.sql` is an assembled starting point (IF NOT EXISTS style). For a clean inspect dump after migrations are applied:

```bash
./scripts/atlas_inspect_schema.sh
# writes schema/schema.sql from DATABASE_URL (default local)
make migrate-hash   # only if you also changed migrations/
```

## Helpers

| Command | Role |
|---------|------|
| `make install-atlas` | Pin/install Atlas CLI |
| `make migrate-diff NAME=…` | Generate migration from `schema.sql` |
| `make migrate-hash` | Refresh `atlas.sum` |
| `make migrate-status` | Show applied / pending |
| `make migrate-apply` | Apply pending, up to the held version (`BASELINE=`, `RELEASE_HELD=` optional) |
| `make migrate-set VERSION=…` | Record version without SQL |
| `make migrate-lint` | Lint latest migration |
| `./scripts/migrate.sh` | Local apply wrapper (same hold) |
| `./run-migrations-simple.sh` | Prod apply (proxy + `DATABASE_URL`, same hold) |
| `./scripts/build_atlas_baseline.sh` | Rebuild baseline concat from archive (rare) |
| `./scripts/atlas_inspect_schema.sh` | Regenerate `schema.sql` from a DB |

Deprecated (exit 1 with pointer here): `./run-migrations.sh`, `./manual-migrations.sh`.
