.DEFAULT_GOAL := help

SHELL := /bin/sh

# Command configuration (override with: make MODE=fresh)
GO ?= go
NPM ?= npm
AIR ?= air
BREW ?= brew
COMPOSE ?= docker compose
DOCKER_ENV_FILE ?= .env.docker
DOCKER_COMPOSE = $(COMPOSE) --env-file $(DOCKER_ENV_FILE)
DB_SERVICE ?= $(shell $(BREW) list --formula 2>/dev/null | grep '^postgresql@' | sort -V | tail -1)
DB_SERVICE := $(if $(strip $(DB_SERVICE)),$(DB_SERVICE),postgresql@16)
DB_HOST_NATIVE ?= 127.0.0.1
DB_PORT_NATIVE ?= 5432
DB_NAME_NATIVE ?= mattermost_manager
DB_USER_NATIVE ?= go_app
DB_PASSWORD_NATIVE ?= secret
HTTP_ADDR_NATIVE ?= :8081

# Terminal colors; set NO_COLOR=1 for plain output.
ifeq ($(NO_COLOR),1)
  BOLD :=
  DIM :=
  RED :=
  GREEN :=
  YELLOW :=
  BLUE :=
  CYAN :=
  RESET :=
else
  BOLD := \033[1m
  DIM := \033[2m
  RED := \033[31m
  GREEN := \033[32m
  YELLOW := \033[33m
  BLUE := \033[34m
  CYAN := \033[36m
  RESET := \033[0m
endif

# Every host-side Go command imports .env without replacing an existing file.
GO_ENV = set -a; if [ -f .env ]; then . ./.env; fi; set +a;
GO_NATIVE_ENV = $(GO_ENV) DB_CONNECTION=postgres DB_HOST=$(DB_HOST_NATIVE) DB_PORT=$(DB_PORT_NATIVE) DB_DATABASE=$(DB_NAME_NATIVE) DB_USERNAME=$(DB_USER_NATIVE) DB_PASSWORD=$(DB_PASSWORD_NATIVE) DB_SSLMODE=disable HTTP_ADDR=$(HTTP_ADDR_NATIVE)

.PHONY: help setup env deps tools check \
  dev dev-api dev-worker dev-ingester dev-processor dev-frontend api run run-api worker run-worker ingester processor run-processor cli vite frontend frontend-dev dev-clean \
  air-install db-install db-start db-stop db-restart db-status db-logs db-setup db-verify db-migrate migrate db-seed seed db-reset \
  enqueue-sync enqueue-broadcast diagnostics \
  test race vet fmt lint typecheck check build tidy \
  frontend-build frontend-test docker-config docker-build docker-up docker-down docker-logs docker-ps docker-bootstrap docker-secrets docker-backup docker-restore mattermost-up mattermost-down mattermost-logs mattermost-config

help: ## Show this command menu (default)
	@printf '\n$(CYAN)╔═══════════════════════════════════════════════════════════════════╗$(RESET)\n'
	@printf '$(CYAN)║             Mattermost Manager — Developer Commands              ║$(RESET)\n'
	@printf '$(CYAN)╚═══════════════════════════════════════════════════════════════════╝$(RESET)\n\n'
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_. -]+:.*## / {name=$$1; sub(/ .*/, "", name); printf "  $(CYAN)%-22s$(RESET) %s\n", name, $$2}' $(MAKEFILE_LIST)
	@printf '\n$(DIM)Quick start: make setup deps air-install db-install db-setup && make db-migrate db-seed && make dev$(RESET)\n'

setup: ## Create .env from .env.example only when it does not exist
	@if [ -f .env ]; then printf '$(YELLOW)✓ .env already exists; leaving it unchanged.$(RESET)\n'; else cp .env.example .env && printf '$(GREEN)✓ Created .env from .env.example.$(RESET)\n'; fi

env: setup ## Check local environment file without overwriting it
	@test -f .env && printf '$(GREEN)✓ .env is ready.$(RESET)\n'

deps: ## Install frontend dependencies
	@$(NPM) --prefix frontend install --ignore-scripts

air-install: ## Install Air for Go hot reload
	@$(GO) install github.com/air-verse/air@latest
	@printf '$(GREEN)✓ Air installed. Ensure $$(go env GOPATH)/bin is on PATH.$(RESET)\n'

db-install: ## Install PostgreSQL with Homebrew when it is missing
	@command -v $(BREW) >/dev/null || { printf '$(RED)✗ Homebrew is required. Install it from https://brew.sh.$(RESET)\n'; exit 1; }
	@if $(BREW) list $(DB_SERVICE) >/dev/null 2>&1; then printf '$(GREEN)✓ $(DB_SERVICE) is already installed.$(RESET)\n'; else $(BREW) install postgresql@16; fi

tools: ## Check required and optional developer tools
	@command -v $(GO) >/dev/null || { printf '$(RED)✗ Go is required.$(RESET)\n'; exit 1; }
	@command -v $(NPM) >/dev/null || { printf '$(RED)✗ npm is required.$(RESET)\n'; exit 1; }
	@command -v $(BREW) >/dev/null || { printf '$(YELLOW)! Homebrew not found; PostgreSQL targets will be unavailable.$(RESET)\n'; }
	@command -v $(AIR) >/dev/null || printf '$(YELLOW)! Air not found; install with: go install github.com/air-verse/air@latest$(RESET)\n'
	@printf '$(GREEN)✓ Tool check complete.$(RESET)\n'

check: tools ## Run backend and frontend static checks
	@$(MAKE) vet lint typecheck

# Native local development: PostgreSQL runs through Homebrew, not Docker.
db-start: ## Start native PostgreSQL with Homebrew
	@command -v $(BREW) >/dev/null || { printf '$(RED)✗ Homebrew is required for native PostgreSQL.$(RESET)\n'; exit 1; }
	@$(BREW) services start $(DB_SERVICE)
	@printf '$(GREEN)✓ PostgreSQL service requested on $(DB_HOST_NATIVE):$(DB_PORT_NATIVE).$(RESET)\n'

db-setup: db-start ## Create the local database and application user
	@command -v psql >/dev/null || { printf '$(RED)✗ psql client is missing; run make db-install.$(RESET)\n'; exit 1; }
	@psql -h $(DB_HOST_NATIVE) -p $(DB_PORT_NATIVE) -U $${DB_ADMIN_USER:-$$(whoami)} -d postgres -v ON_ERROR_STOP=1 -c "DO \$$$$ BEGIN IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'go_app') THEN CREATE ROLE go_app LOGIN PASSWORD 'secret'; END IF; END \$$$$;"
	@if ! psql -h $(DB_HOST_NATIVE) -p $(DB_PORT_NATIVE) -U $${DB_ADMIN_USER:-$$(whoami)} -d postgres -Atqc "SELECT 1 FROM pg_database WHERE datname = 'mattermost_manager'" | grep -q 1; then psql -h $(DB_HOST_NATIVE) -p $(DB_PORT_NATIVE) -U $${DB_ADMIN_USER:-$$(whoami)} -d postgres -v ON_ERROR_STOP=1 -c "CREATE DATABASE mattermost_manager OWNER go_app"; fi
	@psql -h $(DB_HOST_NATIVE) -p $(DB_PORT_NATIVE) -U $${DB_ADMIN_USER:-$$(whoami)} -d postgres -v ON_ERROR_STOP=1 -c "ALTER DATABASE mattermost_manager OWNER TO go_app;"
	@psql -h $(DB_HOST_NATIVE) -p $(DB_PORT_NATIVE) -U $${DB_ADMIN_USER:-$$(whoami)} -d mattermost_manager -v ON_ERROR_STOP=1 -c "DO \$$$$ DECLARE object_record record; BEGIN FOR object_record IN SELECT n.nspname AS schema_name, c.relname AS object_name, c.relkind FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace JOIN pg_roles r ON r.oid = c.relowner WHERE r.rolname = current_user AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND c.relkind IN ('r', 'p', 'v', 'm', 'f') LOOP EXECUTE format('ALTER TABLE %I.%I OWNER TO go_app', object_record.schema_name, object_record.object_name); END LOOP; FOR object_record IN SELECT n.nspname AS schema_name, c.relname AS object_name FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace JOIN pg_roles r ON r.oid = c.relowner WHERE r.rolname = current_user AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND c.relkind = 'S' AND NOT EXISTS (SELECT 1 FROM pg_depend d WHERE d.classid = 'pg_class'::regclass AND d.objid = c.oid AND d.deptype = 'a') LOOP EXECUTE format('ALTER SEQUENCE %I.%I OWNER TO go_app', object_record.schema_name, object_record.object_name); END LOOP; END \$$$$; ALTER SCHEMA public OWNER TO go_app; GRANT ALL ON SCHEMA public TO go_app;"
	@printf '$(GREEN)✓ Local database, ownership, and go_app user are ready.$(RESET)\n'

db-stop: ## Stop native PostgreSQL
	@$(BREW) services stop $(DB_SERVICE)

db-restart: ## Restart native PostgreSQL
	@$(BREW) services restart $(DB_SERVICE)

db-status: ## Show PostgreSQL service and application database status
	@$(BREW) services list | grep -E '(^|[[:space:]])$(DB_SERVICE)($|[[:space:]])' || true
	@$(GO_NATIVE_ENV) $(GO) run ./cmd/cli db status

db-logs: ## Tail native PostgreSQL logs when available
	@$(BREW) services info $(DB_SERVICE) 2>/dev/null || true

migrate: db-migrate ## Compatibility alias for database migration

db-migrate: ## Apply the canonical schema to an empty or already-migrated database
	@$(GO_NATIVE_ENV) $(GO) run ./cmd/cli db migrate --mode $${MODE:-fresh}

db-seed: ## Seed local data using BOOTSTRAP_ADMIN_* from .env
	@$(GO_NATIVE_ENV) $(GO) run ./cmd/cli db seed --admin-email "$${BOOTSTRAP_ADMIN_EMAIL}" --admin-password "$${BOOTSTRAP_ADMIN_PASSWORD}"

seed: db-seed ## Compatibility alias for database seed

db-reset: ## Recreate the local public schema; permanently deletes app data (CONFIRM=reset)
	@if [ "$(CONFIRM)" != "reset" ]; then printf '$(RED)✗ Refusing to delete local application data. Re-run with CONFIRM=reset.$(RESET)\n'; exit 1; fi
	@command -v psql >/dev/null || { printf '$(RED)✗ psql client is missing; run make db-install.$(RESET)\n'; exit 1; }
	@printf '$(YELLOW)! Recreating schema public in database $(DB_NAME_NATIVE); all local application data will be deleted.$(RESET)\n'
	@psql -h $(DB_HOST_NATIVE) -p $(DB_PORT_NATIVE) -U $${DB_ADMIN_USER:-$$(whoami)} -d $(DB_NAME_NATIVE) -v ON_ERROR_STOP=1 -c "DROP SCHEMA public CASCADE; CREATE SCHEMA public AUTHORIZATION $(DB_USER_NATIVE); GRANT ALL ON SCHEMA public TO $(DB_USER_NATIVE);"
	@$(MAKE) db-migrate MODE=fresh

db-verify: ## Verify database schema and connectivity
	@$(GO_NATIVE_ENV) $(GO) run ./cmd/cli db verify

dev-api api: ## Run the API with Air
	@command -v $(AIR) >/dev/null || { printf '$(RED)✗ Air is missing; run make air-install.$(RESET)\n'; exit 1; }
	@$(GO_NATIVE_ENV) $(AIR) -c .air.api.toml

run: dev-api ## Compatibility alias for API hot reload

run-api: ## Run the API once without Air
	@$(GO_NATIVE_ENV) $(GO) run ./cmd/api

dev-worker worker: ## Run the worker with Air
	@command -v $(AIR) >/dev/null || { printf '$(RED)✗ Air is missing; run make air-install.$(RESET)\n'; exit 1; }
	@$(GO_NATIVE_ENV) $(AIR) -c .air.worker.toml

run-worker: ## Run the worker once without Air
	@$(GO_NATIVE_ENV) $(GO) run ./cmd/worker

dev-ingester ingester: ## Run the Mattermost WebSocket ingester with Air
	@command -v $(AIR) >/dev/null || { printf '$(RED)✗ Air is missing; run make air-install.$(RESET)\n'; exit 1; }
	@$(GO_NATIVE_ENV) $(AIR) -c .air.ingester.toml

dev-processor processor: ## Run the Mattermost event processor with Air
	@command -v $(AIR) >/dev/null || { printf '$(RED)✗ Air is missing; run make air-install.$(RESET)\n'; exit 1; }
	@$(GO_NATIVE_ENV) $(AIR) -c .air.processor.toml

run-processor: ## Run the Mattermost event processor once without Air
	@$(GO_NATIVE_ENV) $(GO) run ./cmd/processor

cli: ## Run the CLI (ARGS='...')
	@$(GO_NATIVE_ENV) $(GO) run ./cmd/cli $(ARGS)

dev-frontend vite: ## Run the Vite frontend development server
	@$(NPM) --prefix frontend run dev

frontend: dev-frontend ## Compatibility alias for Vite

frontend-dev: dev-frontend ## Compatibility alias for Vite

dev: setup db-setup db-migrate ## Prepare DB, clear stale dev ports, then run all services; Ctrl-C cleans up
	@air_bin=$$(command -v $(AIR) 2>/dev/null || true); \
	if [ -z "$$air_bin" ]; then printf '$(YELLOW)! Air is missing; installing it now.$(RESET)\n'; $(GO) install github.com/air-verse/air@latest || exit 1; air_bin=$$($(GO) env GOPATH)/bin/air; fi; \
	if [ ! -d frontend/node_modules ]; then printf '$(YELLOW)! Frontend dependencies are missing; installing them now.$(RESET)\n'; $(NPM) --prefix frontend install --ignore-scripts || exit 1; fi; \
	for port in 5173 $(patsubst :%,%,$(HTTP_ADDR_NATIVE)); do \
		[ -n "$$port" ] || continue; \
		pids=$$(lsof -tiTCP:$$port -sTCP:LISTEN 2>/dev/null || true); \
		if [ -n "$$pids" ]; then printf '$(YELLOW)! Stopping stale development process on port %s (PID %s).$(RESET)\n' "$$port" "$$pids"; kill -TERM $$pids 2>/dev/null || true; fi; \
	done; \
	sleep 1; \
	api_pid= worker_pid= ingester_pid= processor_pid= vite_pid=; \
	cleanup() { status=$$?; trap - HUP INT TERM EXIT; [ -z "$$api_pid" ] || kill -TERM "$$api_pid" 2>/dev/null || true; [ -z "$$worker_pid" ] || kill -TERM "$$worker_pid" 2>/dev/null || true; [ -z "$$ingester_pid" ] || kill -TERM "$$ingester_pid" 2>/dev/null || true; [ -z "$$processor_pid" ] || kill -TERM "$$processor_pid" 2>/dev/null || true; [ -z "$$vite_pid" ] || kill -TERM "$$vite_pid" 2>/dev/null || true; [ -z "$$api_pid" ] || wait "$$api_pid" 2>/dev/null || true; [ -z "$$worker_pid" ] || wait "$$worker_pid" 2>/dev/null || true; [ -z "$$ingester_pid" ] || wait "$$ingester_pid" 2>/dev/null || true; [ -z "$$processor_pid" ] || wait "$$processor_pid" 2>/dev/null || true; [ -z "$$vite_pid" ] || wait "$$vite_pid" 2>/dev/null || true; exit $$status; }; \
	trap cleanup HUP INT TERM EXIT; \
	$(GO_NATIVE_ENV) "$$air_bin" -c .air.api.toml & api_pid=$$!; \
	$(GO_NATIVE_ENV) "$$air_bin" -c .air.worker.toml & worker_pid=$$!; \
	$(GO_NATIVE_ENV) "$$air_bin" -c .air.ingester.toml & ingester_pid=$$!; \
	$(GO_NATIVE_ENV) "$$air_bin" -c .air.processor.toml & processor_pid=$$!; \
	$(NPM) --prefix frontend run dev & vite_pid=$$!; \
	wait

dev-clean: ## Remove Air build artifacts
	@rm -rf tmp/api tmp/worker tmp/ingester tmp/processor

enqueue-sync: ## Enqueue a synchronization job
	@$(GO_ENV) $(GO) run ./cmd/cli enqueue-sync

enqueue-broadcast: ## Enqueue a broadcast (BROADCAST_ID, TEAM_ID, CHANNEL_NAME, MESSAGE)
	@$(GO_ENV) $(GO) run ./cmd/cli enqueue-broadcast $(BROADCAST_ID) $(TEAM_ID) $(CHANNEL_NAME) "$(MESSAGE)"

diagnostics: ## Print application diagnostics
	@$(GO_ENV) $(GO) run ./cmd/cli diagnostics

test: ## Run Go tests
	@$(GO_ENV) $(GO) test ./...

race: ## Run Go tests with the race detector
	@$(GO_ENV) $(GO) test -race ./...

vet: ## Run Go vet
	@$(GO_ENV) $(GO) vet ./...

fmt: ## Format Go source
	@$(GO) fmt ./...

lint: ## Lint frontend source
	@$(NPM) --prefix frontend run lint

typecheck: ## Typecheck frontend source
	@$(NPM) --prefix frontend run typecheck

build: ## Build all Go binaries
	@$(GO_ENV) $(GO) build ./cmd/api ./cmd/worker ./cmd/ingester ./cmd/processor ./cmd/cli ./cmd/schema-validate

frontend-build: ## Build the frontend
	@$(NPM) --prefix frontend run build

frontend-test: ## Run frontend tests
	@$(NPM) --prefix frontend run test

tidy: ## Tidy Go modules
	@$(GO) mod tidy

# Optional Mattermost stack; the manager remains native and uses PostgreSQL above.
mattermost-up: ## Start optional Mattermost Docker stack
	@docker network inspect mattermost-manager-network >/dev/null 2>&1 || docker network create mattermost-manager-network
	@$(COMPOSE) -f docker-compose-mattermost.yml up -d

mattermost-down: ## Stop optional Mattermost Docker stack
	@$(COMPOSE) -f docker-compose-mattermost.yml down

mattermost-logs: ## Follow optional Mattermost Docker logs
	@$(COMPOSE) -f docker-compose-mattermost.yml logs -f

mattermost-config: ## Validate optional Mattermost Docker configuration
	@$(COMPOSE) -f docker-compose-mattermost.yml config

docker-config: ## Validate the executable Docker Compose configuration
	@test -f $(DOCKER_ENV_FILE) || { printf '$(RED)✗ Missing $(DOCKER_ENV_FILE). Copy .env.docker.example first.$(RESET)\n'; exit 1; }
	@$(DOCKER_COMPOSE) config --quiet

docker-build: ## Build backend and frontend images
	@test -f $(DOCKER_ENV_FILE) || { printf '$(RED)✗ Missing $(DOCKER_ENV_FILE).$(RESET)\n'; exit 1; }
	@$(DOCKER_COMPOSE) build

docker-up: ## Build, migrate, and start the complete executable stack
	@test -f $(DOCKER_ENV_FILE) || { printf '$(RED)✗ Missing $(DOCKER_ENV_FILE).$(RESET)\n'; exit 1; }
	@$(DOCKER_COMPOSE) build
	@$(DOCKER_COMPOSE) up -d postgres
	@$(DOCKER_COMPOSE) run --rm --entrypoint /app/bin/cli api db migrate --mode fresh
	@$(DOCKER_COMPOSE) up -d --remove-orphans api worker ingester processor frontend

docker-down: ## Stop the stack while retaining PostgreSQL data
	@$(DOCKER_COMPOSE) down --remove-orphans

docker-logs: ## Follow runtime logs
	@$(DOCKER_COMPOSE) logs -f --tail=200

docker-ps: ## Show container state
	@$(DOCKER_COMPOSE) ps

docker-bootstrap: ## Create/update the initial administrator
	@$(DOCKER_COMPOSE) --profile bootstrap run --rm bootstrap

docker-secrets: ## Generate JWT keys and application secrets
	@chmod +x scripts/generate-docker-secrets.sh
	@JWT_ACTIVE_KID=$${JWT_ACTIVE_KID:-primary} ./scripts/generate-docker-secrets.sh

docker-backup: ## Create a PostgreSQL backup
	@chmod +x scripts/docker-backup.sh
	@GO_ENV_FILE=$(DOCKER_ENV_FILE) COMPOSE='$(COMPOSE)' ./scripts/docker-backup.sh

docker-restore: ## Restore BACKUP=... with CONFIRM_RESTORE=restore
	@test -n "$(BACKUP)" || { printf '$(RED)✗ BACKUP is required.$(RESET)\n'; exit 1; }
	@chmod +x scripts/docker-restore.sh
	@GO_ENV_FILE=$(DOCKER_ENV_FILE) COMPOSE='$(COMPOSE)' CONFIRM_RESTORE=$${CONFIRM_RESTORE:-} ./scripts/docker-restore.sh "$(BACKUP)"
