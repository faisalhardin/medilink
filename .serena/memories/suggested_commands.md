# Suggested commands (from `backend/`)

## App
- `make run` / `go run cmd/api/main.go` — API
- `make build` — binary `./main`
- `make watch` — air live reload (prompts install if missing)
- `make app` — `.env-dist`→`.env`, realize start `medilink` (ISLOCAL=1)
- `go run cmd/job/main.go` / `go run cmd/cleanup/main.go` — workers (job without argument = odontogram job)
- `go run cmd/job/main.go encode-board-public-ids` — fill null board `public_id` from `board_serial`; safe to rerun; needs the target env's alphabet

## Deps
- `go mod tidy` from backend root (module medilink, not workspace root)

## DB / infra (Darwin)
- `make docker-run` / `make docker-down` — Timescale/Postgres compose
- Redis: `./setup-redis.sh` if needed
- Migrations (Atlas): `make install-atlas`, `make migrate-diff NAME=…`, `make migrate-hash`, `make migrate-status`, `make migrate-apply` — see `schema/README.md`
- Local apply: `./scripts/migrate.sh` or `make migrate-apply`
- Prod apply: Cloud SQL Proxy + `DATABASE_URL` + `./run-migrations-simple.sh` (first cutover: `BASELINE=20260901120000`)
- Both applies stop before the held version (`HELD_MIGRATION` in `Makefile`) until `RELEASE_HELD=<version>` is set
- Status: `./check_migrations.sh` → `atlas migrate status`
- Cloud SQL: `./start-cloud-sql-proxy.sh`

## Config
- Copy `files/etc/medilink/medilink.development.yaml.example` → `medilink.development.yaml` (gitignored)
- Default API `127.0.0.1:8080`; frontend callback often `http://127.0.0.1:5173`
- Secrets JSON: copy `files/etc/configuration/medilink.development.json.example` → `medilink.development.json` (gitignored). API and `encode-board-public-ids` need `data.journey_board.sqids_alphabet` there: private shuffled unique ASCII letters/digits, never committed, never changed per env. The example placeholder is rejected.
- General settings such as `journey_board.max_per_clinic` go in the YAML, secrets in the JSON; no env vars for business config.
- API startup logs one warning listing missing or empty settings in both files (names only, never values), then exits 1 if any of these in the secrets JSON is blank, in every env: `data.journey_board.sqids_alphabet`, `data.db_master.dsn`, `data.db_slave.dsn`, `data.google_auth.client_id`, `data.google_auth.client_secret`, `data.google_auth.key`. Other settings only cause the warning. Rules: README "Startup config check".

## Test / clean
- `make test` → `go test ./tests -v` only
- Broader: `go test ./...`
- Compensation UC: `go test ./internal/usecase/compensation/...`
- Compensation curl: `TOKEN=... ./test_compensation_period_staff.sh` (optional `PERIOD_UUID` `STAFF_ID` `CREATE_PERIOD=1` `SKIP_GENERATE=1`)
- Postman: import `docs/api/compensation-period.postman_collection.json` (`base_url`, `token`)
- `make clean` — remove `main`

## Deploy
- `./deploy.sh` — build/push Cloud Run (needs gcloud)

Darwin: prefer `docker compose`; Makefile falls back to `docker-compose`.

Done gates: `mem:task_completion`.