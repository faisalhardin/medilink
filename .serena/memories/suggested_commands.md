# Suggested commands (from `backend/`)

## App
- `make run` / `go run cmd/api/main.go` — API
- `make build` — binary `./main`
- `make watch` — air live reload (prompts install if missing)
- `make app` — `.env-dist`→`.env`, realize start `medilink` (ISLOCAL=1)
- `go run cmd/job/main.go` / `go run cmd/cleanup/main.go` — workers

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