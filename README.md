# Project github.com/faisalhardin/medilink

One Paragraph of project description goes here

## Getting Started

These instructions will get you a copy of the project up and running on your local machine for development and testing purposes. See deployment for notes on how to deploy the project on a live system.

## MakeFile

run all make commands with clean tests

```bash
make all build
```

build the application

```bash
make build
```

run the application

```bash
make run
```

Create DB container

```bash
make docker-run
```

Shutdown DB container

```bash
make docker-down
```

## Database migrations (Atlas)

Schema is managed with **Atlas versioned migrations** (not ad-hoc `psql` of dated files).

| Path | Role |
|------|------|
| `schema/schema.sql` | Desired-state DDL |
| `schema/migrations/` | Versioned SQL + `atlas.sum` |
| `schema/archive/medianne/` | Frozen pre-Atlas history |
| `atlas.hcl` | Local / prod env config |

Full runbook: [`schema/README.md`](schema/README.md).

```bash
make install-atlas                    # once; pins CLI to ~/.local/bin
export PATH="$HOME/.local/bin:$PATH"

make docker-run                       # local Postgres
make migrate-status
make migrate-apply                    # empty local DB: baseline + follow-ups, up to a held version

# Change schema going forward:
#   1. edit schema/schema.sql
#   2. make migrate-diff NAME=add_foo
#   3. review schema/migrations/, then make migrate-apply
```

**Production** (Cloud SQL Proxy on `:5433`):

```bash
export DATABASE_URL='postgres://medianne-user:PASSWORD@127.0.0.1:5433/medianne?sslmode=disable'
# First cutover only (DB already at compensation tables baseline):
BASELINE=20260901120000 ./run-migrations-simple.sh
# Later:
./run-migrations-simple.sh
```

Both `make migrate-apply` and the script stop before a held version until it is released. See [the visit serial contract release](schema/README.md#releasing-the-visit-serial-contract-migration).

Never run `atlas schema apply` against prod — only `make migrate-apply` or the script, because `atlas migrate apply` bypasses the hold.

live reload the application

```bash
make watch
```

run the test suite

```bash
make test
```

clean up binary from the last build

```bash
make clean
```

## Startup config check

At startup the API logs one warning that lists every missing or empty setting in `files/etc/medilink/medilink.<ENVIRONMENT>.yaml` and `files/etc/configuration/medilink.<ENVIRONMENT>.json`. It names the setting, the file and the problem, never a value. Defaults still apply.

- **Missing:** the key, or a section containing it, is not in the file. A section set to null counts as not in the file.
- **Empty:** the key is there, but its value is null, blank text or the number 0. `false` is not empty.

Two exceptions are not reported:

- Everything under `satusehat_config` and `data.satusehat_auth`, unless `satusehat_config.enabled` is true.
- `data.redis_credentials.auth_key`.

The settings come from the structs in `internal/config/config.go`, so a new field is checked without extra code.

Right after the warning, the API stops with exit code 1 if any of these settings in `files/etc/configuration/medilink.<ENVIRONMENT>.json` is missing or empty:

- `data.journey_board.sqids_alphabet`
- `data.db_master.dsn`
- `data.db_slave.dsn`
- `data.google_auth.client_id`
- `data.google_auth.client_secret`
- `data.google_auth.key`

One fatal error names all of them that are blank. This applies in every environment, including development. Every other setting only causes the warning.

`medilink.development.json.example` leaves all of these blank except the alphabet, which has a placeholder that the API rejects. Fill in all six in your own `medilink.development.json` before you start the API.

## Journey board public ids

Each journey board has a `public_id`: its `board_serial` encoded with [Sqids](https://sqids.org) and a private alphabet.

| Setting | File | Meaning |
|---------|------|---------|
| `journey_board.max_per_clinic` | `files/etc/medilink/medilink.<ENVIRONMENT>.yaml` | Maximum boards per clinic, returned as `journey_board_limit`. Missing, zero or negative means 3. Still not enforced. |
| `data.journey_board.sqids_alphabet` | `files/etc/configuration/medilink.<ENVIRONMENT>.json` (secrets) | Private, shuffled set of unique ASCII letters and digits (at least 3; use all 62) |

- **Set the alphabet before you deploy.** The API does not start without a valid one, so add it to the production secrets JSON before deploying this version. For local development, replace the placeholder from `medilink.development.json.example` in your own `medilink.development.json`.
- **Never change an environment's alphabet, and keep it out of git.** This repository is public. Stored ids are not rewritten, so after a change they no longer decode.

Two reads return public ids. Both cover only the live boards of the caller's clinic:

- `GET /v2/journey/board` returns `boards` (`id`, `name`, `public_id`, `hidden`), `journey_board_limit` and `journey_board_count`. The count includes hidden boards for every role. It takes no query parameters.
- `GET /v2/journey/board/{id}` returns the v1 board body plus `public_id` and `hidden`. It looks the id up as a stored `public_id` first, then as a numeric table id.

`public_id` is `null` until the job below fills it. Only administrators see hidden boards, on v1 and v2. A board that is missing, malformed, archived, hidden from the caller or in another clinic always gets the same `404`, and so does a session without a clinic. One exception: v1 get answers `400` to an id that is not a 64-bit integer.

On `/v1/journey/board`:

- `POST` and `DELETE` are refused with `405`. No API can create a board until `POST /v2/journey/board` ships.
- `PATCH` is for administrators only. Others get `403`.
- `GET` leaves hidden boards out for non-administrators. Its response has no `public_id` or `hidden`.

Boards without a `public_id`, including soft-deleted ones, are filled by a one-shot job. It is not in the Docker image. Run it from a source checkout, at the repo root, with the target environment's YAML and JSON files under `files/etc/` and the same alphabet as that environment's API:

```bash
# ENVIRONMENT selects medilink.<ENVIRONMENT>.yaml and .json; it defaults to development.
ENVIRONMENT=production go run cmd/job/main.go encode-board-public-ids
```

The job never changes an existing `public_id`, so it is safe to run again. It logs how many boards it filled and how many still have none, and exits non-zero if a board failed or a live board is still missing its id.
