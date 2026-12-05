# Real-Time Synchronization Across Support Agents

This is a design benchmark and acceptance plan, not a performance report. The p95 latency target below one second is a proposed threshold, not a measured result. The [project assessment](#current-project-assessment) describes the single-node baseline; the diagrams, example endpoints, and phased recommendations also cover capabilities outside that baseline. Use the [OpenAPI specification](api/openapi.yaml) for implemented routes.

## Purpose

This document defines the benchmark architecture and acceptance criteria for keeping operational data synchronized across all support agents in near real time.

Products such as SmarterTrack are used only as a conceptual benchmark for the expected user experience:

- Every connected agent sees important changes quickly.
- Assignment, acknowledgment, comments, messages, and queue transitions remain consistent.
- Temporary network failures do not require a manual page reload.
- Concurrent actions do not silently overwrite one another.
- The database remains the authoritative source of truth.

This document does not claim knowledge of SmarterTrack's private implementation. It describes established architectural patterns used by multi-agent helpdesk and contact-center systems.

## Benchmark user experience

When Agent A changes a notification, Agents B and C should see the result without manually refreshing the page.

Examples include:

- A new customer message arrives.
- An agent assigns a conversation.
- A conversation is acknowledged, archived, restored, or marked as an incident.
- An internal comment is added.
- Product or tag classification changes.
- Ingestion connectivity changes.

The expected interaction is:

```text
Agent action
    │
    ▼
Authoritative database transaction
    │
    ├── Persist business state
    └── Persist durable realtime event
             │
             ▼
      Realtime dispatcher
             │
             ▼
        Shared event bus
             │
       ┌─────┴─────┐
       ▼           ▼
   API node 1   API node 2
       │           │
       ▼           ▼
    Agent B      Agent C
```

For a single API node, the shared event bus may temporarily be an in-process hub. Multiple API replicas require a shared transport.

## Architectural principles

### 1. The database is authoritative

WebSocket messages are synchronization hints, not the system of record.

Clients must be able to recover the correct state through the HTTP API even if:

- An event is delayed.
- Events arrive more than once.
- A browser disconnects.
- A server restarts.
- An event is missed.
- Events arrive out of order.

### 2. Commands and events have different responsibilities

Agent actions should use authenticated HTTP commands:

```text
POST /assign
POST /archive
PATCH /notification
```

Committed changes should then produce realtime events:

```json
{
  "id": 982341,
  "topic": "notifier",
  "type": "notification.updated",
  "entity_id": 1842,
  "entity_version": 12,
  "at": "2026-10-20T14:30:00Z"
}
```

The command response confirms the initiating agent's action. The realtime event informs other clients and reconciles the initiating client with authoritative state.

### 3. Business state and event creation must be atomic

A database update must not succeed without recording the corresponding event.

The recommended pattern is a transactional outbox:

```sql
BEGIN;

UPDATE channel_notifications
SET assigned_to_agent_id = $1,
    version = version + 1,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $2;

INSERT INTO notifier_realtime_events (
    notifier_message_id,
    idempotency_key,
    topic,
    event_type,
    payload
) VALUES (
    $2,
    $3,
    'notifier',
    'notification.updated',
    $4
);

COMMIT;
```

This prevents the failure mode where business data changes but connected agents never receive an event.

### 4. Delivery must tolerate duplicates

Realtime delivery should be treated as at-least-once.

Every event should contain a stable unique identifier. Clients should retain a bounded collection of recently processed IDs and ignore duplicates.

Idempotency is required at:

- Mattermost event ingestion
- Transactional outbox insertion
- Event dispatch
- Browser event handling
- Command retries where applicable

### 5. Events need ordering information

A unique event ID prevents duplicate application but does not prevent stale events from overwriting newer state.

Each mutable entity should have a monotonic version:

```json
{
  "event_id": 982341,
  "entity_id": 1842,
  "entity_version": 12,
  "type": "notification.assigned"
}
```

The client should ignore an event when its `entity_version` is older than the locally known version.

If entity versions are not yet available, the safe initial strategy is to debounce events and refetch the affected record or active result set.

## Reference architecture

### Single API instance

The current project can support a reliable single-node deployment with PostgreSQL outbox records and a process-local WebSocket hub:

```mermaid
flowchart LR
    A[Agent HTTP command] --> B[API transaction]
    M[Mattermost event] --> I[Ingestion worker]
    I --> B
    B --> D[(PostgreSQL)]
    B --> O[(Realtime outbox)]
    O --> X[Outbox dispatcher]
    X --> H[Process-local realtime hub]
    H --> W1[Agent WebSocket]
    H --> W2[Agent WebSocket]
    H --> W3[Agent WebSocket]
```

This design is appropriate only while exactly one API instance owns the realtime hub and dispatcher.

### Multiple API instances

A process-local hub cannot synchronize clients connected to different API replicas.

The multi-node target requires a shared event transport:

```mermaid
flowchart LR
    A[Agent HTTP command] --> API1[API node 1]
    API1 --> DB[(PostgreSQL)]
    DB --> O[(Transactional outbox)]
    O --> D[Outbox dispatcher]
    D --> B[Shared event bus]

    B --> API1
    B --> API2[API node 2]
    B --> API3[API node 3]

    API1 --> C1[Connected agents]
    API2 --> C2[Connected agents]
    API3 --> C3[Connected agents]
```

Suitable transports include:

| Transport | Strengths | Limitations | Recommended stage |
|---|---|---|---|
| PostgreSQL `LISTEN/NOTIFY` | No additional infrastructure, low latency | No durable replay; payload and operational limitations | Small deployment or wake-up signal |
| Redis Pub/Sub | Simple fan-out and broad operational familiarity | No native durable replay | Temporary multi-node fan-out |
| Redis Streams | Durable records, consumer groups, replay | Additional infrastructure and stream management | Good production option |
| NATS JetStream | Low latency, durable streams, replay, scalable fan-out | Additional operational component | Strong production option |
| Kafka | Durable, high-throughput, mature replay | Higher operational cost | Large-scale event platform |

For this project, Redis Streams or NATS JetStream is a suitable target when multiple API replicas become necessary.

## Connection lifecycle

### Initial load

The client should establish a consistent baseline:

1. Start the realtime connection.
2. Subscribe to the required topics.
3. Fetch the current HTTP state.
4. Apply events received after the baseline.
5. Render the synchronized state.

If strict gap-free initialization is required, the server should return a cursor with the baseline response.

### Heartbeats

The server should periodically send WebSocket ping frames. A connection that does not answer within the configured timeout should be closed.

Closing unhealthy or slow connections prevents one client from delaying delivery to other agents.

### Reconnect

The client should reconnect automatically using exponential backoff with jitter:

```text
1s → 2s → 4s → 8s → 15s → 30s maximum
```

A fixed reconnect delay can cause all clients to reconnect simultaneously after an outage.

Recommended delay:

```text
delay = min(maxDelay, baseDelay × 2^attempt) + randomJitter
```

### Recovery after reconnect

A successful socket reconnect does not prove that no event was missed.

The client must perform one of these recovery strategies.

#### Phase-one strategy: refetch

After reconnect:

1. Resubscribe to all topics.
2. Reload the active notifier query.
3. Reload the selected conversation when applicable.
4. Reset the fallback polling state.

This is straightforward and appropriate for the current project.

#### Target strategy: cursor replay

Persist a monotonic event cursor and support:

```http
GET /api/v1/realtime/events?after=982341
```

The browser stores the last applied cursor and requests missed events after reconnect.

If the cursor is outside retention, the server instructs the client to perform a full refetch.

## Client update strategy

Three approaches are available.

### Full-list refetch

Every relevant event triggers a debounced list request.

Advantages:

- Simple
- Correct when event payloads are incomplete
- Resistant to schema drift

Disadvantages:

- More database and network traffic
- Visible loading can occur if implemented poorly

This is the safest current approach.

### Record-level refetch

The event identifies an affected notification and the client fetches only that record.

Advantages:

- Less traffic
- Still uses authoritative HTTP data

Disadvantages:

- Requires a record-detail endpoint
- List membership can still change after archive or status transitions

### Payload patching

The browser updates state directly from the event payload.

Advantages:

- Lowest latency and request volume

Disadvantages:

- Requires complete, versioned event contracts
- More susceptible to ordering and compatibility defects

A practical target is a hybrid:

- Patch safe, versioned fields immediately.
- Refetch when list membership, permissions, classification, or aggregate counts may have changed.

## Concurrent agent actions

### Optimistic concurrency

Two agents may act on the same notification simultaneously.

Mutable rows should expose a version:

```json
{
  "id": 1842,
  "version": 12,
  "assigned_to_agent_id": 7
}
```

Commands should include the expected version:

```http
PATCH /api/v1/notifier/1842
If-Match: "12"
```

Equivalent SQL:

```sql
UPDATE channel_notifications
SET assigned_to_agent_id = $1,
    version = version + 1,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $2
  AND version = $3;
```

If no row is updated, the API should return:

```http
409 Conflict
```

```json
{
  "message": "Notification was modified by another agent",
  "current_version": 13
}
```

The client should reload the current record and explain that another agent changed it.

### Database constraints and short transactions

Optimistic versioning should be complemented by:

- Unique constraints for idempotency
- Short database transactions
- `SELECT ... FOR UPDATE` only where serialized transitions are required
- Idempotent command semantics where practical

Distributed locks should not be the default mechanism for ordinary row updates.

## Optimistic UI

The initiating client may update the interface before the command finishes, but it must retain the previous state.

```text
User action
    │
    ├── Apply optimistic state
    ├── Send HTTP command
    │
    ├── Success: reconcile with response/event
    └── Failure: restore previous state and show error
```

Optimistic UI should be avoided for destructive or difficult-to-reverse actions unless rollback behavior is reliable.

## Slow-client policy

A slow browser must not block the realtime dispatcher or other agents.

Each connection should have a bounded send queue.

When the queue becomes full:

1. Close that client connection.
2. Allow the client to reconnect.
3. Refetch authoritative state.

This is safer than allowing unbounded memory growth or blocking global event publication.

## Authorization

Realtime subscriptions must enforce the same permissions as HTTP endpoints.

Requirements:

- Authenticate before WebSocket upgrade.
- Validate request origin.
- Authorize every topic subscription.
- Do not trust topic names supplied by the browser.
- Do not include secrets or inaccessible entity data in event payloads.
- Revalidate long-lived sessions when the permission model requires it.

Hiding a subscription in the frontend is not authorization.

## Topic model

Recommended topics:

| Topic | Purpose |
|---|---|
| `notifier` | List-level changes affecting active queues and counts |
| `notifier:{id}` | Conversation-specific messages and history |
| `ingestion.status` | Mattermost ingestion connection and reconciliation state |
| `agent:{id}` | Private notifications for an individual agent, if introduced |
| `team:{id}` | Team-scoped updates, if required and authorized |

Avoid creating one permanent server-side goroutine or upstream Mattermost connection per local topic.

## Event contract

A stable event envelope should contain:

```json
{
  "id": 982341,
  "topic": "notifier",
  "type": "notification.updated",
  "entity_id": 1842,
  "entity_version": 12,
  "occurred_at": "2026-10-20T14:30:00Z",
  "data": {
    "changed_fields": [
      "assigned_to_agent_id",
      "assigned_at"
    ]
  }
}
```

Required properties:

- Stable event ID
- Topic
- Event type
- Occurrence timestamp
- Entity ID where applicable
- Entity version where applicable
- Schema version when event contracts begin evolving

Event names should represent committed facts:

```text
notification.created
notification.updated
notification.assigned
notification.archived
message.created
comment.created
ingestion.status.changed
```

## Current project assessment

### Implemented

The project already contains several benchmark foundations:

- Authenticated browser WebSocket connections
- Topic subscriptions
- Permission checks on realtime topics
- Same-origin WebSocket validation
- Server ping/pong handling
- Bounded per-client send queues
- Slow-client disconnection
- Automatic browser reconnect
- Automatic topic resubscription
- PostgreSQL-backed durable realtime outbox records
- Idempotency keys for realtime outbox insertion
- Lease ownership and fencing tokens for dispatch
- Retry scheduling for failed dispatch
- Debounced notifier refetch after realtime events
- Client-side event deduplication
- Periodic HTTP fallback while realtime is disconnected
- Refetch after reconnect

### Current limitations

The current architecture has these limitations:

1. The realtime hub is process-local.
2. Exactly one API replica must run while that hub owns dispatch.
3. Successfully published outbox events are acknowledged after process-local publication, not after individual browser receipt.
4. The browser does not have durable cursor replay.
5. Reconnect uses a fixed delay without exponential backoff or jitter.
6. Events do not consistently expose an explicit envelope-level event ID.
7. Mutable entities do not yet use a general entity-version contract.
8. Most realtime events trigger list refetch rather than precise record updates.
9. Browser deduplication is memory-only and bounded to the current session.
10. Realtime delivery metrics and end-to-end latency objectives are not yet documented.

These limitations are acceptable for an initial single-node deployment but must be addressed before horizontal API scaling.

## Phased recommendations

### Phase 1: harden the current single-node design

- Continue using PostgreSQL transactional outbox.
- Keep exactly one API replica.
- Add exponential reconnect backoff with jitter.
- Include outbox event ID in every browser event.
- Refetch notifier state after every reconnect.
- Expand event coverage to all important state transitions.
- Add structured metrics for outbox delay, dispatch failures, connected clients, and reconnects.
- Document the single-replica constraint in deployment configuration.

### Phase 2: improve correctness and efficiency

- Add entity versions to mutable notifier rows.
- Return versions through HTTP APIs.
- Include versions in realtime events.
- Add `409 Conflict` behavior for stale commands.
- Introduce record-level refetch where safe.
- Add cursor-based replay or an equivalent recovery endpoint.
- Define event schema compatibility and versioning rules.

### Phase 3: support multiple API replicas

- Introduce Redis Streams or NATS JetStream.
- Separate outbox dispatch from process-local WebSocket publication.
- Have every API node consume the shared fan-out stream.
- Preserve global event IDs and ordering keys.
- Confirm that clients receive events regardless of the API node handling the command.
- Add broker outage, replay, and failover tests.

### Phase 4: operational maturity

- Define and monitor service-level objectives.
- Add distributed tracing from command to browser event.
- Add dead-letter visibility and replay tooling.
- Add connection and subscription administration metrics.
- Run multi-node load and chaos tests.
- Establish retention and privacy rules for event payloads.

## How to evaluate a deployment

1. Record the build, number of API replicas, number of agents, and the workload. Include both a steady stream of messages and a burst.
2. Connect two authorized agents in separate browser sessions. Change a conversation in one session and check the other without reloading. Correlate the committed change with the rendered state; do not substitute HTTP response time for commit-to-browser latency.
3. Repeat while one browser is disconnected. Compare its recovered view with the HTTP result after reconnect. Record missed transitions, duplicates, conflicts, and backlog separately from latency.
4. Report the sample count, measured p95, and any untested criteria. Exercise cross-node delivery only in a deployment with shared fan-out; two browsers on one API node do not validate multi-node support.

## Evaluation criteria

| Category | Benchmark |
|---|---|
| Normal delivery latency | p95 below 1 second from database commit to connected browser |
| Reconnect recovery | Correct state restored automatically without manual refresh |
| Duplicate handling | Duplicate event causes no duplicate state transition or notification |
| Ordering | Older entity version never overwrites a newer version |
| Durability | Committed business state always has a durable event record |
| Slow clients | One slow browser does not delay other clients |
| Horizontal scaling | Clients on different API nodes observe the same committed event |
| Authorization | Unauthorized clients cannot subscribe to protected topics |
| Conflict handling | Concurrent stale command returns `409 Conflict` |
| Observability | Operators can inspect backlog, failures, latency, and client count |
| Degraded mode | HTTP fallback continues while realtime is unavailable |
| Recovery | Broker/API restart does not require user intervention |

## Recommended metrics

### Server metrics

- Active WebSocket connections
- Connections by topic
- Connection and disconnection rate
- Authentication and subscription failures
- Slow-client disconnect count
- Outbox pending count
- Oldest pending outbox age
- Dispatch attempts and failures
- Dispatch latency
- Event-bus publish latency
- Replay requests and replay misses

### Client telemetry

- Current connection state
- Reconnect attempts
- Time disconnected
- Last event timestamp
- Duplicate events ignored
- Full refetch count
- Conflict responses
- Event-to-render latency

## Acceptance checklist

### Functional

- [ ] Agent B sees Agent A's assignment without manual refresh.
- [ ] New customer messages appear for all connected authorized agents.
- [ ] Archive and restore remove or add rows in the correct views.
- [ ] Internal comments appear in history for other agents.
- [ ] Product, tag, acknowledgment, and incident changes synchronize.
- [ ] Queue counts synchronize with row state.
- [ ] Unauthorized agents cannot connect or subscribe.

### Reliability

- [ ] Restarting the API does not lose committed outbox events.
- [ ] Disconnecting a browser triggers automatic reconnect.
- [ ] Reconnect performs authoritative state recovery.
- [ ] Duplicate event delivery does not duplicate UI effects.
- [ ] Out-of-order events do not overwrite newer state.
- [ ] A full client send queue disconnects only that client.
- [ ] Failed event publication is retried with bounded backoff.
- [ ] Dead or exhausted events are visible to operators.

### Concurrency

- [ ] Simultaneous assignments have deterministic outcomes.
- [ ] Stale updates return `409 Conflict`.
- [ ] UI explains when another agent changed the record.
- [ ] Retried commands do not create duplicate audit entries.
- [ ] Audit history records the final authoritative transition.

### Multi-node readiness

- [ ] An event created on API node 1 reaches clients on API node 2.
- [ ] Event IDs remain globally unique.
- [ ] Broker reconnect does not silently lose events.
- [ ] Replay restores events missed during node failure.
- [ ] Rolling deployments do not require agents to reload manually.

### Performance

- [ ] Commit-to-browser p95 is below the agreed target.
- [ ] A burst of events is debounced without excessive list requests.
- [ ] Reconnect storms are reduced with jitter.
- [ ] Outbox backlog returns to zero after transient failure.
- [ ] Browser and server memory remain bounded under slow-client tests.

## Decision summary

The recommended benchmark architecture is:

```text
HTTP commands
    +
PostgreSQL authoritative state
    +
Transactional outbox
    +
Shared durable event transport
    +
WebSocket delivery
    +
Reconnect recovery
    +
Optimistic concurrency
```

The current project already has the key foundations for a reliable single-node implementation. The most important next steps are to strengthen event identity and reconnect behavior, introduce entity versions, improve observability, and replace the process-local fan-out path before running multiple API replicas.
