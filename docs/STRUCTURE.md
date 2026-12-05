# Backend and repository structure

Use this guide to locate the code that owns a request, a queued delivery, or an incoming Mattermost event. For system-wide design decisions and failure behavior, see the [high-level design](HLD.md). For setup commands, see the [README](../README.md).

## Executable entry points

| Entry point | What runs there | Where to follow the work |
| --- | --- | --- |
| [cmd/api](../cmd/api/) | Opens the database, wires services, starts HTTP and the in-process browser WebSocket hub, and runs the realtime outbox dispatcher. | [Router](../internal/httpapi/router.go), [dispatcher](../internal/httpapi/realtime_dispatcher.go) |
| [cmd/worker](../cmd/worker/) | Claims and executes general background jobs, including broadcasts, survey work, and notification synchronization. | [Queue](../internal/queue/), [job handlers](../internal/jobs/) |
| [cmd/ingester](../cmd/ingester/) | Supervises the upstream WebSocket, reloads active connection and channel settings, filters events, and writes the durable inbox. | [Mattermost adapters](../internal/mattermost/), [event repository](../internal/repository/mattermost_events.go) |
| [cmd/processor](../cmd/processor/) | Claims inbox events concurrently and schedules failed work for retry. | [Notifier event processor](../internal/service/mattermost_event_processor.go) |
| [cmd/cli](../cmd/cli/) | Runs administrative commands: migrations, schema status and verification, seed, diagnostics, and manual enqueue. | [Migration runner](../internal/migrations/migrations.go) |
| [cmd/schema-validate](../cmd/schema-validate/) | Checks a target database schema without applying application migrations. | [Schema validator](../internal/schemavalidate/) |

## Source map

| Directory | Responsibility |
| --- | --- |
| [internal/httpapi](../internal/httpapi/) | Gin routes and HTTP handlers, request authentication and permission checks, browser WebSocket subscriptions, and event dispatch. Some handlers use `net/http` adapters or access SQL directly. |
| [internal/auth](../internal/auth/) | Access and refresh token handling, JWT signing/verification, and short-lived browser realtime tickets. |
| [internal/service](../internal/service/) | Agent and team provisioning, catalog reconciliation, ingestion selection, and transactional notifier event processing. |
| [internal/domain](../internal/domain/) and [internal/repository](../internal/repository/) | Domain types, persistence interfaces, SQL implementations, and durable inbox/outbox claim and status queries. |
| [internal/mattermost](../internal/mattermost/) | REST v4 operations, upstream WebSocket client, and a provider that resolves and caches the active database-backed configuration. |
| [internal/jobs](../internal/jobs/) and [internal/queue](../internal/queue/) | Job handlers and the infrastructure for claiming, leasing, retrying, and tracking queued work. |
| [internal/broadcast](../internal/broadcast/), [internal/incidents](../internal/incidents/), [internal/surveys](../internal/surveys/) | Domain-specific delivery, incident, and campaign workflows. |
| [internal/analytics](../internal/analytics/), [internal/integrations](../internal/integrations/) | Analytics and external integration logic. |
| [internal/runtimehealth](../internal/runtimehealth/), [internal/workloadrecovery](../internal/workloadrecovery/) | Runtime heartbeats, health reporting, and workload recovery operations. |
| [internal/config](../internal/config/), [internal/database](../internal/database/), [internal/migrations](../internal/migrations/) | Runtime configuration, PostgreSQL connections, embedded SQL and the migration ledger. |
| [frontend/src](../frontend/src/) | Vue application: feature views, routing, authentication, shared API client, and browser realtime client. |
| [scripts](../scripts/) and [docs](./) | Operational helpers and documentation, including the [API contract](api/openapi.yaml), [Docker guide](DOCKER.md), and [CI guide](GITLAB_CI.md). |

## Trace a workflow

**An HTTP request.** Start in the [router](../internal/httpapi/router.go) to determine the exact route, handler, and access checks. Follow the handler into an application service or feature package, then into its SQL queries or Mattermost adapter. The browser uses bearer tokens; the upstream Mattermost token belongs to the backend and is not the browser's credential.

**A live notification.** The ingester resolves the active configuration, subscribes to Mattermost, and inserts accepted events into `mattermost_events` with an idempotency key. The processor claims an event and commits the message change, notification state, realtime outbox entry, and inbox success marker together. The API dispatcher claims the outbox entry and publishes to its local subscribers. Investigate these boundaries in order: upstream connection and channel selection, committed inbox record, processor result, outbox, then browser subscription. See [Notifier workflows](NOTIFIER.md) for the application behavior.

**A broadcast.** The API records a broadcast and queues target deliveries. The [worker handlers](../internal/jobs/jobs.go) claim a delivery, resolve the destination channel, post to Mattermost, and update the target and aggregate status. Local database IDs and opaque Mattermost IDs are distinct. Verify which ID each query or adapter expects when diagnosing a missing channel. A local retry is not evidence that a previous remote post failed.

**Catalog reconciliation.** The [reconciler](../internal/service/mattermost_reconciliation.go) discovers remote teams, channels, and members before it applies the snapshot in a database transaction. A transaction-scoped advisory lock serializes changes. Missing records can be marked stale rather than removed; operators should review the resulting ingestion selection when new channels appear.

**Polling synchronization.** The `sync_notifications` job takes a distributed lock, reads configured channels, fetches posts since their checkpoints, and records the applicable messages. It coexists with the WebSocket path. When comparing histories, check checkpoint overlap, customer filtering, and local/remote ID mapping before treating counts from the two paths as equivalent.

## Database and deployment boundaries

The shared PostgreSQL database is also the job queue, inbox, realtime outbox, lease coordinator, migration ledger, and catalog lock manager. Consumers use row locking and `SKIP LOCKED` to claim work. Preserve unique keys when changing producers: checking for duplicates in Go before inserting is not a substitute for a database constraint when multiple processes are active.

The embedded [baseline](../internal/migrations/sql/0000_baseline_v1.sql) is checksum-validated. The runner supports a fresh empty database and recognizes a specific completed legacy migration chain. `adopt` is not a general upgrade path. Do not edit deployed baseline history or reset production data to resolve a checksum error.

The [Makefile](../Makefile) runs API, worker, ingester, processor, and Vite for local development; native database helpers target Homebrew PostgreSQL. The [main Compose file](../docker-compose.yml) runs all four Go runtimes plus PostgreSQL and the Nginx frontend. The backend image also contains the CLI and schema validator. The [optional Mattermost stack](../docker-compose-mattermost.yml) is separate. Consult the [pipeline configuration](../.gitlab-ci.yml) for the checks and build jobs actually enabled in CI.

## Engineering notes and review priorities

- **Lease ownership and shutdown:** The event repository tracks lease ownership, but the processor passes an event ID and payload to its transactional service. Do not infer end-to-end stale-owner fencing from the claim query alone. Review the success marker and owner checks together before changing concurrency. In-flight handling uses a background context; test shutdown with slow database operations, not just idle workers.
- **External side effects:** Agent/team creation, remote channel changes, and outbound delivery cross systems. A local transaction cannot roll back a successful remote write. Track partial success explicitly and prefer idempotent retry or reconciliation over blind replay.
- **Credential handling:** Review agent provisioning defaults and bulk-create responses before automating onboarding. Use individually assigned strong credentials and exclude passwords, bearer tokens, integration keys, and Mattermost API tokens from logs and exports. Treat browser token storage as sensitive.
- **Realtime topology:** Run a single API hub/dispatcher instance until fan-out is shared. Multiple ingesters may increase upstream connections and duplicate insert attempts; uniqueness in the inbox does not provide active/passive election.
- **Capacity and visibility:** Reconciliation pages through a potentially large remote catalog and builds a snapshot. Monitor duration, database lock waits, backlog age, retry counts, processor latency, and per-process heartbeats. Separate queue delay from external API latency when diagnosing slow delivery.
- **Production operations:** Exercise backup and restore, set explicit retention and alert thresholds, and decide how TLS termination, secrets, database HA, and recovery are managed. A successful Compose start confirms neither failover behavior nor delivery guarantees.
