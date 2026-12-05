# Mattermost Manager

Mattermost Manager is an administration panel for a Mattermost server. Its Vue 3 frontend talks to a Go API, backed by PostgreSQL. Background processes run queued jobs such as synchronization and broadcasts, receive Mattermost WebSocket events, and process those events. The manager connects to Mattermost; it does not replace the Mattermost server.

![Mattermost Manager administration panel](docs/images/mm.png)

## Documentation

- [API Reference (OpenAPI)](docs/api/openapi.yaml) · [Swagger UI viewer](docs/api/index.html)
- [Docker Deployment and Operations](docs/DOCKER.md)
- [GitLab CI Pipeline](docs/GITLAB_CI.md)
- [System Architecture](docs/HLD.md)
- [Notifier Guide](docs/NOTIFIER.md)
- [Real-Time Synchronization Benchmark](docs/REALTIME-SYNCHRONIZATION-BENCHMARK.md)
- [Repository Structure](docs/STRUCTURE.md)

## Application features

Mattermost Manager provides an operations console for teams that use Mattermost as a customer-support, service-desk, or internal operations platform. The following capabilities are available from the web application and its background services.

### Operations dashboard

The dashboard identifies the signed-in agent. Use **System Health** for process heartbeats and queued workloads, or **Analytics** to investigate support performance.

### Mattermost administration

- Configure and test the Mattermost server URL, public URL, credentials, and connectivity from the administration panel.
- Synchronize Mattermost teams, channels, users, and metadata into the manager.
- Create, update, archive, and restore managed channels and teams where the configured Mattermost permissions allow it.
- Create and import users, maintain agent records, update email addresses and passwords, and manage agent status.
- Assign agents to teams and generate team invite links.
- Manage products, roles, organizational tags, permissions, and product tags used by the operational workflows.
- Retry failed channel creation and reconcile local state with Mattermost after a connection or synchronization problem.

### Real-time notifier workspace

- Ingest Mattermost events through the real-time WebSocket pipeline, with durable processing and REST reconciliation support.
- Track operational conversations in a notifier workspace with unread, assigned, acknowledged, archived, and closed states.
- Search and filter notifications by operational dimensions, inspect conversation context, and view related threads for the same user or team.
- Assign conversations to an agent, assign them to yourself, acknowledge or unacknowledge them, archive or restore them, and mark incidents.
- Merge related notifications, add or remove comments, and perform supported bulk actions.
- Link notifier conversations back to their Mattermost threads and preserve processing history for troubleshooting and auditability.
- Configure which Mattermost channels participate in real-time ingestion and inspect their ingestion status.

### Broadcasts and incident communication

- Create broadcasts for active teams and deliver them through queued background jobs.
- Review broadcast history and per-team delivery states.
- Replay known deliveries, retry failed deliveries, and inspect individual broadcast results.
- Configure incident sources, synchronize incidents, and review the update timeline before broadcasting an incident or a follow-up message.

### Analytics and service-level reporting

- View analytics overviews and performance summaries for users, teams, channels, conversations, and ratings.
- Explore time series, dimension breakdowns, rankings, conversation status reports, and user insight reports.
- Review operational analytics, including workloads requiring attention and operational CSAT reporting.
- Configure versioned global SLA targets and compare performance against service-level expectations.
- Queue CSV or XLSX exports, monitor export status, and download completed exports.
- Refresh materialized analytics data through a tracked background job and inspect its status.

### Surveys and customer feedback

- Configure survey delivery settings and verify survey bot readiness and credentials.
- Create reusable survey templates and manage their versions.
- Build conversation CSAT surveys and general survey campaigns.
- Preview and persist campaign audiences, then mark campaigns ready, launch them immediately, or schedule them for later.
- Pause, resume, cancel, and retry campaign deliveries while tracking delivery status and audit entries.
- Search, filter, review, and export survey responses, including response revisions and filter options.
- Send test surveys to available test targets before enabling a production workflow.

### Knowledge and operations tools

- Browse the Knowledge Base for curated links to product documentation and operational references.
- Browse archived records and search operational data using advanced search filters.
- Review in-app notifications, unread counts, and notification delivery state.
- Inspect system health and background workload state, then use supported workload actions to recover stalled or failed work.

### Integrations and security

- Store and test external integrations through encrypted credentials when `INTEGRATION_ENCRYPTION_KEY` is configured.
- Use short-lived access tokens, refresh-token rotation, one-time WebSocket tickets, session revocation, and role-based view and management permissions.
- Protect webhook endpoints with an independent webhook secret when webhook authentication is enabled.
- Separate ingestion, durable event processing, notification delivery, and side effects into independently monitored workers.

Feature availability depends on the signed-in user's permissions, the configured Mattermost token, enabled channels, and the background services that are running. Mattermost Manager does not replace Mattermost; operations that affect Mattermost are performed through its API and are subject to Mattermost permissions and connectivity.

## Getting started

Choose **Docker Compose** to run the full stack without installing Go, Node.js, or PostgreSQL on the host. Choose **native development** on macOS if you want hot reload while editing Go or Vue code. Run the commands below from the repository root.

## Run with Docker Compose

You need Docker with Compose v2, Make, and OpenSSL with Ed25519 support. The frontend uses host networking. On Docker Desktop, enable host networking in a supported version (4.34 or later); on Linux, standard Docker Engine supports it directly.

### 1. Configure the first installation

```sh
cp -n .env.docker.example .env.docker
make docker-secrets
```

The generator writes an Ed25519 key pair under `secrets/jwt/` and prints two secrets. Copy `INTEGRATION_ENCRYPTION_KEY` and `WEBHOOK_SECRET` from that output into `.env.docker`. Replace the remaining `CHANGE_ME` values, including `DB_PASSWORD` and `BOOTSTRAP_ADMIN_PASSWORD`, and set `BOOTSTRAP_ADMIN_EMAIL` to your administrator's email. Keep the default `JWT_ACTIVE_KID=primary` unless you generated keys with a different ID.

Keep the environment file, keys, and printed secrets private. Generate them **once**, not on every start. The encryption key is needed to read stored integration credentials. On Linux, ensure the backend container user (UID `65532` on a non-remapped engine) can read the private key and traverse and read the public-key directory. Use a narrowly scoped ACL rather than making the private key world-readable.

### 2. Start the stack and create the administrator

```sh
make docker-config       # Validate the Compose configuration
make docker-up           # Build images, start PostgreSQL, migrate, start the services
make docker-bootstrap    # Create the initial administrator
```

Open **<http://localhost:8082>** and sign in with the bootstrap email and password. The API is published at <http://localhost:8080>; PostgreSQL is internal to Compose. Keep the default ports unless you also update the frontend proxy and health check. `FRONTEND_PORT` alone does not change the listener.

For subsequent starts, use `make docker-up`. Do not repeat bootstrap as a health check: seeding again updates the password for the supplied email.

## Run natively on macOS

Install Go 1.25, Node.js with npm, Make, Homebrew, and OpenSSL with Ed25519 support. The database targets use Homebrew PostgreSQL; the default new installation is PostgreSQL 16.

### 1. Set up the environment and signing keys

```sh
make setup              # Creates .env only if it does not already exist
make deps
make db-install
JWT_ACTIVE_KID=local-2026-01 sh scripts/generate-docker-secrets.sh "$HOME/.config/mattermost-manager/secrets"
```

In `.env`, set your `BOOTSTRAP_ADMIN_EMAIL` and a strong `BOOTSTRAP_ADMIN_PASSWORD`. Replace the example container key paths with these host settings:

```sh
JWT_ACTIVE_KID=local-2026-01
JWT_PRIVATE_KEY_FILE="$HOME/.config/mattermost-manager/secrets/jwt/private.pem"
JWT_PUBLIC_KEYS_DIR="$HOME/.config/mattermost-manager/secrets/jwt/public"
```

The public key must be named `local-2026-01.pem` for this key ID. Copy the generated `INTEGRATION_ENCRYPTION_KEY` into `.env` if you need external integration credentials. If you enable webhook authentication with `WEBHOOK_SECRET_REQUIRED=true`, set `WEBHOOK_SECRET` as well. The native Make targets source `.env` as shell input, so quote values containing shell metacharacters.

### 2. Prepare the database and start development

Use a **dedicated local development database**: `db-setup` creates the `go_app` role and `mattermost_manager` database if missing and adjusts object ownership. The default local connection is `127.0.0.1:5432`. Make sure `psql` is on your `PATH` before continuing.

```sh
make db-setup
make db-migrate
make db-verify
make db-seed
make dev
```

Open **<http://localhost:5173>** and sign in with the administrator credentials from `.env`. Vite proxies `/api` to `http://127.0.0.1:8081`. `make dev` starts the API, worker, ingester, processor, and Vite, installing Air if needed. Press Ctrl-C to stop them. **Before starting, it terminates existing listeners on the development ports** (by default `5173` and `8081`).

For separate logs, install Air with `make air-install`, put `$(go env GOPATH)/bin` on your `PATH`, and run `make dev-api`, `make dev-worker`, `make dev-ingester`, `make dev-processor`, and `make dev-frontend` in separate terminals. For custom database settings, note that native Make targets override the corresponding `.env` values with Make variables such as `DB_HOST_NATIVE`, `DB_PORT_NATIVE`, and `DB_NAME_NATIVE`. Provision a custom database separately; `db-setup` is for the default development role and database.

## Connect a Mattermost server

Sign in to the manager and configure the Mattermost server URL and access token in the admin panel. Use a URL reachable **from the backend**, not just from your browser. In a backend container, `localhost` refers to that container. Enable the channels you want the ingester to monitor, and keep both the ingester and processor running to receive and process events.

If you do not have a Mattermost server, `make mattermost-up` starts a separate development instance at <http://localhost:8065>. Finish Mattermost's own setup there before connecting the manager. Use `make mattermost-logs` and `make mattermost-down` to inspect or stop it. This optional stack is configured for development, not production.

## Health, maintenance, and troubleshooting

| Task | Command or check |
| --- | --- |
| Check the API | Request `/api/health` or `/api/readiness` on the API port (`8080` in Docker, `8081` natively). |
| Inspect Docker services | `make docker-ps` shows container status; `make docker-logs` follows their logs. |
| Stop the manager | `make docker-down` stops the stack and retains PostgreSQL data. |
| Back up PostgreSQL in Docker | `make docker-backup`. Keep a separate secure backup of the environment and key material. |
| Restore a Docker database | Stop application writers first. Run `make docker-restore BACKUP=path/to/backup CONFIRM_RESTORE=restore` only if you intend to replace the target data. |
| API fails to load JWT keys | Verify the paths, container read permissions, and that the public key filename is `<JWT_ACTIVE_KID>.pem`. |
| Cannot sign in on first start | Migration creates tables, not a login. Check that `make docker-bootstrap` or `make db-seed` succeeded against the intended database. |
| Migration rejects an existing schema | Start with an empty database or one already migrated by this project. Do not reset a populated database to bypass the error. |
| No incoming events | Check the server URL, access token, enabled channels, and ingester and processor logs. `SIDE_EFFECT_FENCE=true` disables background processing. |

## Development and API reference

```sh
make test            # Go tests
make race            # Go tests with the race detector
make frontend-test   # Frontend tests
make check           # Go vet, frontend lint, and TypeScript checks
make build           # Compile Go commands
make frontend-build  # Build the production frontend
make help            # List available Make targets
```

Backend entry points are in [cmd/](cmd/), Go application packages in [internal/](internal/), and the Vue application and Nginx gateway configuration in [frontend/](frontend/). The environment templates for [native development](.env.example) and [Docker](.env.docker.example) list the available settings.
