# Simple Makefile for a Go project

ATLAS_VERSION ?= v0.35.0
ATLAS ?= atlas
ATLAS_ENV ?= local
# `make migrate-apply` stops before this version until RELEASE_HELD names it (see schema/README.md)
HELD_MIGRATION := 20261231120000

# Build the application
all: build

build:
	@echo "Building..."
	
	@go build -o main cmd/api/main.go

# Run the application
run:
	@go run cmd/api/main.go

app:
	@cp .env-dist .env
	@ISLOCAL=1 GO111MODULE=auto realize start -name=medilink

# Create DB container
docker-run:
	@if docker compose up 2>/dev/null; then \
		: ; \
	else \
		echo "Falling back to Docker Compose V1"; \
		docker-compose up; \
	fi

# Shutdown DB container
docker-down:
	@if docker compose down 2>/dev/null; then \
		: ; \
	else \
		echo "Falling back to Docker Compose V1"; \
		docker-compose down; \
	fi

# Test the application
test:
	@echo "Testing..."
	@go test ./tests -v

# Check model nullability rule (CLAUDE.md "Model nullability"); fails on violations not in tools/nullcheck/baseline.txt
lint-models:
	@go run ./tools/nullcheck

# Clean the binary
clean:
	@echo "Cleaning..."
	@rm -f main

# Live Reload
watch:
	@if command -v air > /dev/null; then \
	    air; \
	    echo "Watching...";\
	else \
	    read -p "Go's 'air' is not installed on your machine. Do you want to install it? [Y/n] " choice; \
	    if [ "$$choice" != "n" ] && [ "$$choice" != "N" ]; then \
	        go install github.com/cosmtrek/air@latest; \
	        air; \
	        echo "Watching...";\
	    else \
	        echo "You chose not to install air. Exiting..."; \
	        exit 1; \
	    fi; \
	fi

# --- Atlas migrations (versioned; never use `atlas schema apply` on prod) ---

# Install pinned Atlas CLI into ~/.local/bin
install-atlas:
	@mkdir -p "$$HOME/.local/bin"
	@ARCH=$$(uname -m); \
	case "$$ARCH" in x86_64) A=amd64;; arm64|aarch64) A=arm64;; *) echo "unsupported arch $$ARCH"; exit 1;; esac; \
	OS=$$(uname -s | tr '[:upper:]' '[:lower:]'); \
	URL="https://release.ariga.io/atlas/atlas-$${OS}-$${A}-$(ATLAS_VERSION)"; \
	echo "Downloading $$URL"; \
	curl -fsSL "$$URL" -o "$$HOME/.local/bin/atlas"; \
	chmod +x "$$HOME/.local/bin/atlas"; \
	"$$HOME/.local/bin/atlas" version

# Generate a migration from schema/schema.sql → schema/migrations/
# Usage: make migrate-diff NAME=add_foo
migrate-diff:
	@test -n "$(NAME)" || (echo "Usage: make migrate-diff NAME=add_foo"; exit 1)
	@$(ATLAS) migrate diff $(NAME) --env $(ATLAS_ENV)

# Apply pending migrations (ATLAS_ENV=local|prod). Optional: BASELINE=20260901120000
# While HELD_MIGRATION is pending, applies only the versions before it, unless
# RELEASE_HELD=<that version> is set. The baseline and versions before it are not counted.
migrate-apply:
	@if [ -n "$(RELEASE_HELD)" ] && [ "$(RELEASE_HELD)" != "$(HELD_MIGRATION)" ]; then \
		echo "RELEASE_HELD=$(RELEASE_HELD) is not the held version $(HELD_MIGRATION). Nothing applied." >&2; \
		exit 1; \
	fi; \
	set -- --env "$(ATLAS_ENV)"; \
	if [ -n "$(BASELINE)" ]; then set -- "$$@" --baseline "$(BASELINE)"; fi; \
	if [ -n "$(RELEASE_HELD)" ]; then exec $(ATLAS) migrate apply "$$@"; fi; \
	pending=$$($(ATLAS) migrate status --env "$(ATLAS_ENV)" --format '{{ range .Pending }}{{ .Version }}{{ "\n" }}{{ end }}') || exit 1; \
	held=; count=0; \
	for version in $$pending; do \
		if [ "$$version" = "$(HELD_MIGRATION)" ]; then held=1; fi; \
		if [ -z "$$held" ]; then count=$$((count + 1)); fi; \
		if [ "$$version" = "$(BASELINE)" ]; then count=0; fi; \
	done; \
	if [ -z "$$held" ]; then exec $(ATLAS) migrate apply "$$@"; fi; \
	if [ "$$count" -gt 0 ]; then $(ATLAS) migrate apply "$$@" "$$count" || exit 1; fi; \
	echo "Migration $(HELD_MIGRATION) is held and was not applied. Read schema/README.md, then release it with:"; \
	echo "  make migrate-apply ATLAS_ENV=$(ATLAS_ENV)$(if $(BASELINE), BASELINE=$(BASELINE)) RELEASE_HELD=$(HELD_MIGRATION)"

migrate-status:
	@$(ATLAS) migrate status --env $(ATLAS_ENV)

migrate-lint:
	@$(ATLAS) migrate lint --env $(ATLAS_ENV) --latest 1

# Record version without executing SQL (local DBs already ahead of baseline).
# Usage: make migrate-set VERSION=20260909120000
migrate-set:
	@test -n "$(VERSION)" || (echo "Usage: make migrate-set VERSION=20260909120000"; exit 1)
	@$(ATLAS) migrate set $(VERSION) --env $(ATLAS_ENV)

migrate-hash:
	@$(ATLAS) migrate hash --env $(ATLAS_ENV)

.PHONY: all build run test lint-models clean install-atlas migrate-diff migrate-apply migrate-status migrate-lint migrate-set migrate-hash
