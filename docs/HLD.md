# Mattermost Manager: high-level design

Mattermost Manager gives operators a workspace for managing a Mattermost installation and responding to activity in selected channels. Mattermost remains authoritative for its teams, channels, memberships, and posts. The manager owns the local agent identities and permissions, catalog metadata, notification workflows, and delivery records that its operators use.

This document explains runtime boundaries and design trade-offs. For implementation entry points, see the [backend structure guide](STRUCTURE.md). For exact request and response contracts, use the [OpenAPI specification](api/openapi.yaml).

## System context

```mermaid
flowchart LR
    Browser[Browser: Vue SPA] <-->|REST and WebSocket| API[Go API and browser hub]
    API <--> DB[(PostgreSQL)]
    API <-->|REST v4| MM[Mattermost]
    MM -->|Upstream WebSocket| I[Ingester]
    I -->|Durable inbox| DB
    P[Event processor] <-->|Claim events and commit results| DB
    W[General worker] <-->|Claim jobs and record delivery| DB
    W <-->|REST v4| MM
```

This is one codebase with multiple independently running processes, not a set of independently owned databases. PostgreSQL stores both application data and work in flight. Keeping job claims and domain writes close to their data reduces infrastructure dependencies, but queue contention, connection use, or a database outage can affect the entire application.

| Component | Responsibility | Deployment consideration |
| --- | --- | --- |
| Vue SPA | Renders the dashboard, catalog, notifier, broadcasts, analytics, surveys, incidents, and settings. Uses REST for authoritative state and subscribes to relevant change events. | Vite serves local development; Nginx serves the built application. |
| API | Authenticates users, checks permissions, handles HTTP requests, and dispatches committed outbox records to its browser WebSocket hub. | Keep one API replica while the dispatcher publishes only to process-local clients. |
| Ingester | Maintains the upstream Mattermost WebSocket, filters events against the active configuration and channel selection, and inserts accepted events in the inbox. | Run one active connection owner per configuration. Duplicate suppression is not leader election. |
| Processor | Claims durable inbox events, applies notifier changes, and emits browser updates. | Concurrency, poll interval, lease duration, and retries affect throughput and recovery. |
| Worker | Executes queued work, including broadcast and survey delivery and notification synchronization. | Multiple workers can claim distinct eligible jobs; external API limits still apply. |
| CLI and schema validator | Run migrations, bootstrap an administrator, inspect the schema, enqueue supported work, and diagnose configuration. | They are administrative commands, not continuously running services. |

## User access and the browser boundary

The Vue Router guards and Pinia auth store determine which pages a user sees. They do **not** authorize API calls. The backend checks the authenticated agent's permissions, including applicable role assignments and super-administrator access.

1. The user signs in against the manager's own credentials. The API issues an Ed25519-signed access token and a refresh token. This is separate from authentication to the upstream Mattermost server.
2. The browser's shared HTTP client sends the access token as a bearer token. The frontend token manager supports refresh and coordinates token changes across tabs. The tokens are stored in browser local storage; protecting the origin against script injection is important.
3. For live updates, the browser obtains a short-lived, single-use ticket from `/api/v1/auth/realtime-ticket`, opens `/api/v1/realtime` on the same origin, and subscribes to topics. The browser does not need to put a long-lived access token in the socket URL.
4. A change event tells an interested view to update or reload relevant data. A disconnected browser should recover authoritative state over REST; the socket is not a permanent per-user event log.

Webhook authentication is a separate boundary. Configure its shared secret independently of JWT signing keys and the active Mattermost API token. Use TLS in front of the browser gateway, restrict operational endpoints, keep PostgreSQL private, and never put tokens or credentials in logs. The external integrations encryption key protects integration credentials; do not assume that it encrypts every database field.

## Data flows

### From a Mattermost post to an operator's screen

```mermaid
sequenceDiagram
    participant M as Mattermost
    participant I as Ingester
    participant D as PostgreSQL
    participant P as Processor
    participant A as API dispatcher
    participant B as Browser
    M->>I: Post event over WebSocket
    I->>D: Store accepted event with idempotency key
    P->>D: Claim a batch using a lease
    P->>D: In one transaction, update message and notification, write outbox, complete inbox event
    A->>D: Claim committed realtime update
    A-->>B: Publish to subscribed clients
    B->>A: Fetch updated data as needed
```

Storing the upstream event before processing decouples the WebSocket lifecycle from notifier work. The processor distinguishes new customer messages from edits, deletions, system messages, and manager-generated traffic. An edit does not by itself mean that a new customer request has arrived. The notifier transaction prevents a committed state change with a missing corresponding outbox write. See [Notifier workflows](NOTIFIER.md) for the operator-facing behavior.

Database durability begins **after** the inbox insert commits: it does not guarantee receipt of events missed while the upstream socket was offline. The separate `sync_notifications` job polls configured channels using checkpoints and an overlap window. Treat polling as a distinct recovery/compatibility path; it is not proof of gap-free WebSocket delivery.

### Broadcasts and other outbound work

A broadcast records its targets locally, then workers claim delivery jobs, resolve the destination channel, post to Mattermost, and update delivery status. Per-target records allow the operator to distinguish sent, skipped, and failed deliveries. Origin metadata distinguishes manager-generated broadcasts from incoming customer messages.

The Mattermost REST call and the local database update are not one transaction. If a post succeeds remotely but the worker exits before recording it, the local state can be ambiguous. Check the remote outcome before replaying a delivery. Agent and team provisioning cross the same boundary: a failed request need not mean that no remote change occurred.

### Catalog reconciliation

The reconciler discovers teams, memberships, and channels through paginated Mattermost REST calls. It then applies the snapshot under a PostgreSQL transaction-scoped advisory lock. Local records are updated, and missing remote items can be marked stale rather than deleted, preserving history. The lock serializes local updates; it does not freeze the remote catalog during discovery. On large installations, budget for network time, in-memory snapshot size, and the final transaction.

## Data model and coordination

| Area | Stored state and purpose |
| --- | --- |
| Identity | Agents, permissions, role/tag relationships, and authentication records. |
| Catalog | Active Mattermost configuration, local and remote team/channel identifiers, ingestion selection, and synchronization checkpoints. |
| Notifier | Messages, conversations, assignments, acknowledgments, workflow state, notes, archive state, and history. |
| Outbound operations | Broadcasts, per-target delivery records, survey campaigns, and aggregate status. |
| Durable processing | Inbox events, queued jobs, realtime outbox, idempotency keys, lease metadata, attempts, and retry times. |
| Operations | Runtime heartbeats, recovery state, and migration history. |

PostgreSQL uniqueness constraints identify duplicate work; row locks and `FOR UPDATE SKIP LOCKED` let consumers claim independent work without blocking on the first busy row. Leases make abandoned work eligible for recovery. Neither a lease nor a unique local record guarantees exactly-once execution of a remote action. Budget database connections across **all** processes, not per binary in isolation.

The schema is embedded in the Go binaries. The current fresh path applies the baseline to an empty database or validates recorded history. There is a dedicated promotion path for an exact, recognized legacy ledger; arbitrary schema adoption is unsupported. Treat checksum mismatches as evidence to investigate, not a reason to reset a populated database.

## Deployment and configuration

Native development runs Vite and four Go runtimes against PostgreSQL. Docker Compose includes the same four runtimes, a PostgreSQL 16 database, and an Nginx gateway. A separate optional Compose project can supply a development Mattermost server. The manager also works with an existing server reachable from its backend. See [installation](../README.md) and [Docker operations](DOCKER.md) for executable instructions.

Runtime settings cover database connections and pool sizes, JWT keys and token lifetimes, webhook authentication, worker/processor concurrency and lease timing, and health thresholds. The admin panel stores the active Mattermost connection settings. `SIDE_EFFECT_FENCE` and `SHADOW_READS_ONLY` are rollout controls; check their scope in each runtime before using either as a deployment safeguard.

## Failure handling and observability

| Event | Expected behavior or operator action |
| --- | --- |
| The upstream socket disconnects | The ingester reconnects; the processor can continue consuming committed inbox events. Investigate gaps independently of reconnect success. |
| A processor or worker exits mid-job | Uncommitted database work rolls back. Check the lease and retry state, and verify any external side effect before replay. |
| The API restarts or a browser disconnects | Durable outbox work can be claimed again. Browser sockets reconnect and views can reload; publication is not proof that every client received a message. |
| Mattermost REST is slow or unavailable | Check connectivity, rate limits, job attempts, and delivery results. A timeout does not distinguish an absent remote write from an unacknowledged one. |
| PostgreSQL is unavailable | The API cannot reliably serve database-backed operations and durable workers cannot claim work. Verify readiness and backlog after recovery. |
| A catalog reconciliation overlaps another | Local reconciliation writes are serialized; both runs can still spend time discovering remote objects. |

Start with `/api/health`, `/api/readiness`, `/metrics`, structured logs, and runtime heartbeat status. A responsive API alone says little about ingestion freshness. Monitor oldest pending inbox/job/outbox age, retries and terminal failures, socket connectivity, last successful reconciliation, dispatch lag, and database connection and lock pressure. Use request, event, job, broadcast, and remote post identifiers to correlate failures without exposing payloads or credentials.

## Scaling decisions and production goals

- **Browser fan-out:** The outbox survives an API restart, but only the claiming API's hub sees each dispatched event. Sticky sessions alone do not distribute events. Multi-replica delivery would require a shared fan-out mechanism with durable recovery.
- **Ingester availability:** A single active owner avoids unnecessary upstream connections. An active/passive deployment needs explicit leader election or ownership leases before it can promise failover without overlap.
- **Processing capacity:** Worker and processor concurrency can be raised independently. Measure PostgreSQL contention, connection pools, and upstream rate limits before adding replicas. Keep lease expiry and processing deadlines consistent with measured job durations.
- **Operations:** Compose supplies a runnable stack and backup helpers, not an HA or disaster-recovery policy. Plan TLS termination, secret rotation, database failover, retention, recovery point/time objectives, and periodic restore drills for the target installation.
- **Proposed service objectives, not measured guarantees:** Candidates for validation are 99.9% monthly API availability, p95 event-to-screen latency below five seconds under normal load, and p95 local read latency below 500 ms excluding remote discovery. Define the workload, measurement points, and approved thresholds before treating these as SLOs.
