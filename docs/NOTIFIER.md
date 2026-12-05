# Notifier: Support Inbox and Ingestion

## Purpose

Notifier is an operational support inbox built on top of Mattermost. Its purpose is to prevent customer conversations from being lost across many teams and channels and to give the support team a consistent workflow for triage, ownership, classification, and resolution.

Notifier is not a generic notification center. Each row represents a tracked customer conversation or Mattermost thread that may require action from a support agent.

The intended workflow is:

```text
Triage → Ownership → Classification → Resolution
```

## Message ingestion

The manager can receive posts from a Mattermost outgoing webhook, ingest WebSocket events for enabled channels, and recover posts through REST synchronization. The `ingester` process receives live events; the `processor` consumes stored events and updates local conversation state. This upstream connection is separate from the browser WebSocket, which tells agents when their view may have changed.

The ingestion layer ignores messages that should not create support work:

- Active support-agent messages
- Bot messages
- System messages
- Broadcast posts marked with `from_broadcast`

Webhook and background synchronization use `processed_customer_posts` to avoid counting the same customer post twice.

## Conversation model

Notifier stores one `channel_notifications` row per Mattermost thread root.

For a root customer post:

- A new notification is created.
- `new_messages_count` starts at one.
- The conversation is unread and unacknowledged.

For a later customer reply:

- The existing thread notification is updated.
- The latest message, sender, and timestamp are stored.
- `new_messages_count` is incremented.
- The conversation becomes unread and active again where allowed.

For a duplicate post:

- No additional notification or message count is created.

For a closed conversation:

- Later posts are recorded as processed but do not reopen the conversation.

Historical replies at or before the acknowledgment timestamp are also recorded as processed without reopening completed work.

## Main states

A conversation can move through several operational states.

### Unread

A customer message exists that has not yet been reviewed in the support console.

### Assigned

An agent has accepted ownership of the conversation. Assignment records the agent and assignment time.

### Acknowledged

An agent has classified and accepted the conversation. Acknowledgment can include:

- Product
- Product tag
- Notes
- Acknowledging agent
- Acknowledgment time

A new qualifying customer reply may clear the previous acknowledgment and make the conversation actionable again.

### Archived

The conversation is removed from the active work queue but remains available for history and reporting.

### Closed

An agent has explicitly ended the Mattermost conversation, normally using the `/end` command. Closing also marks the item read, archives it, clears the new-message count, and records the closer.

## Agent actions

Notifier is intended to support these actions:

- Mark as read
- Mark all matching rows as read
- Assign to me
- Unassign
- Acknowledge
- Unacknowledge
- Archive
- Unarchive
- Add an internal handoff comment
- View action and comment history
- Open the original Mattermost thread
- Close the conversation through `/end`

Every important state transition should be recorded in `acknowledgment_logs` for auditability.

Supported log actions include:

```text
acknowledged
unacknowledged
assigned
unassigned
archived
unarchived
closed
commented
```

## `/end` command

The `/end` command closes a conversation from Mattermost.

Rules:

- Only an active local agent mapped to the Mattermost user may use it.
- When `root_id` is present, the related thread is closed.
- When `root_id` is absent, the newest open conversation in the channel is used as a fallback.
- A closed conversation is marked read and archived.
- `new_messages_count` is reset to zero.
- The local agent and Mattermost user ID are recorded.
- If the conversation was not already acknowledged, closing may implicitly acknowledge it.

The webhook returns an in-channel Mattermost response so the agent receives immediate confirmation.

## Notifier table

The operational table is designed to expose the following information:

| Column | Purpose |
|---|---|
| Selection | Select conversations for bulk actions |
| Sender | Customer display name or username, with team information |
| Message | Latest qualifying customer message |
| New | Customer messages received since the last acknowledgment |
| Channel | Mattermost channel where the conversation exists |
| Time | Time of the latest customer activity |
| Assigned To | Current owner and assignment time |
| Acknowledged By | Agent who classified the conversation and acknowledgment time |
| Product / Tag | Operational classification selected during acknowledgment |
| Comments | Number of internal handoff comments |
| Actions | Assign, comment, open thread, and other workflow actions |

When the browser receives a relevant realtime event, it refreshes the active query. HTTP polling provides a fallback when realtime delivery is disconnected.

## Mattermost thread links

When an active Mattermost configuration and a post ID are available, Notifier builds a link to the original Mattermost thread.

The public Mattermost URL is preferred when configured. The internal server URL is used only as a fallback.

The frontend must not expose the Mattermost API token.

## Permissions

Notifier access is restricted to:

- Super administrators
- Agents with the `view-notifier` permission

More powerful bulk operations can be protected through dedicated permissions such as:

- `acknowledge-all-notifier`
- `archive-all-notifier`

Authorization must always be enforced by the backend, even if the frontend hides unavailable actions.

## Background synchronization

The sync worker polls active tracked Mattermost channels and processes recent posts.

Expected worker behavior:

- Prevent overlapping sync runs through a distributed lock.
- Use checkpoints with overlap to avoid missing delayed posts.
- Skip posts already handled by the webhook.
- Skip active-agent, system, bot, and broadcast posts.
- Reuse the same notification ingestion logic as the webhook.
- Update the channel checkpoint only after successful processing.

## Design reference: scalable ingestion for large channel counts

A webhook and full-channel polling model becomes increasingly expensive as the number of tracked channels grows. With 300–400 channels, frequently polling every channel creates unnecessary Mattermost API traffic even when most channels are idle.

The design below explains why the project uses WebSocket ingestion and REST reconciliation. The example timings, lock policy, and migration sequence are design guidance, not runtime defaults or a deployment checklist:

```text
Mattermost WebSocket
        │
        ▼
Go ingestion worker
        │
        ├── Validate and filter posts
        ├── Deduplicate by Mattermost post ID
        ├── Process `/end`
        └── RecordCustomerMessage
                │
                ▼
        Local notification state

Periodic reconciliation
        │
        └── Recover posts missed during disconnects
```

### WebSocket as the primary path

The worker should maintain one authenticated connection to the Mattermost WebSocket endpoint:

```text
GET /api/v4/websocket
```

The connection should subscribe to `posted` events visible to the configured Mattermost account. A single connection can cover all channels that the account is permitted to access; a separate connection per channel is not required.

For each qualifying event, the consumer should extract and normalize at least:

- Post ID
- Channel ID
- User ID
- Root post ID
- Message
- Creation timestamp
- Post properties

The normalized post should pass through the same filters and `RecordCustomerMessage` path used by webhook and background synchronization. The Mattermost post ID must remain the common idempotency key across all ingestion paths.

The configured Mattermost bot or service account must be a member of every tracked channel. Private channels require explicit membership. Channel synchronization should verify membership for newly created channels and report channels from which the account has been removed.

### Durable event processing

The WebSocket consumer should perform minimal work before persisting an event. The preferred flow is:

```text
WebSocket event
        │
        ▼
Durable inbox/outbox job
        │
        ▼
Notifier processing worker
        │
        ▼
RecordCustomerMessage
```

A job should use an idempotency key such as:

```text
mattermost:post:<post_id>
```

Persisting events before processing allows the existing worker model to retry transient failures without holding up the WebSocket reader. A unique database constraint or equivalent repository guarantee must prevent the same Mattermost post from creating duplicate work.

### Connection lifecycle

The WebSocket client should support:

- Automatic reconnect with exponential backoff and jitter
- Ping/pong or equivalent connection health checks
- A maximum reconnect delay to avoid excessively long outages
- Recording the disconnect and reconnect timestamps
- Reconciliation immediately after reconnect
- Clean shutdown so the last known checkpoint can be persisted

A suitable reconnect sequence is approximately:

```text
1s → 2s → 4s → 8s → ... → 30s maximum
```

Jitter should be added so multiple worker replicas do not reconnect simultaneously.

### Single active consumer

Only one worker replica should own the WebSocket connection for a Mattermost installation. The consumer should acquire a distributed leader lock, renew it while healthy, and close the connection if lock renewal fails.

An example lock policy is:

```text
Lock key: mattermost:websocket:consumer
TTL:      30 seconds
Renewal:  every 10 seconds
```

If the active worker stops, another replica can acquire the expired lock, connect, and reconcile the missing interval.

### REST reconciliation

WebSocket delivery is not a durable message queue. Events may be missed while the worker, network, or Mattermost server is unavailable. Periodic REST synchronization must therefore remain enabled as a recovery path rather than as the primary ingestion mechanism.

After reconnect, reconciliation should start before the recorded disconnect time with a safety overlap. For example:

```text
Disconnected:      12:10
Reconnected:       12:13
Reconcile from:    12:08
```

The overlap is safe because posts are deduplicated by post ID.

Routine reconciliation should be adaptive instead of scanning every channel at the same interval:

| Channel category | Suggested reconciliation interval |
|---|---:|
| Channel with an active conversation | 1–2 minutes |
| Recently active channel | 5–10 minutes |
| Inactive channel | 30–60 minutes |
| Archived or untracked channel | Disabled |

The exact intervals should be configurable. A channel should also be reconciled when its checkpoint is stale, a processing failure occurred, or the WebSocket connection experienced an outage.

### Webhook role during migration

The existing webhook may remain enabled while the WebSocket consumer is introduced. Webhook, WebSocket, and reconciliation can safely overlap when all three use the same post-ID deduplication boundary.

The recommended rollout is:

1. Add the WebSocket consumer behind a feature flag.
2. Persist WebSocket events to the durable queue.
3. Run WebSocket and webhook ingestion in parallel.
4. Compare event counts, lag, duplicates, and missed-post recovery.
5. Convert full-channel polling to adaptive reconciliation.
6. Disable the webhook only after WebSocket stability and recovery behavior are verified.

### Observability

The ingestion system should expose enough information to detect silent delivery failures:

- WebSocket connection state
- Time of the last received event
- Time and duration of the last disconnect
- Reconnect count
- Current leader-lock owner
- Durable ingestion queue depth and oldest job age
- Event processing failures and retry count
- Reconciliation duration and channels scanned
- Posts recovered by reconciliation
- Duplicate posts ignored
- Per-channel checkpoint age

An apparently connected socket with no heartbeat or stale checkpoints must be treated as unhealthy.

### Mattermost server plugin alternative

When the Mattermost server is fully controlled by the same organization, a Mattermost server plugin can observe post events directly and forward them to the application. This may remove channel-membership limitations and provide tighter server-side integration, but it adds deployment, upgrade, and compatibility overhead.

For the current Go service, WebSocket ingestion plus adaptive reconciliation is the preferred balance of low API load, near-real-time delivery, recoverability, and implementation complexity.

## Notifier API reference

Use the [OpenAPI specification](api/openapi.yaml) for exact methods, permissions, payloads, and responses. The routes below are relative to `/api/v1/notifier`.

| Task | Route |
| --- | --- |
| Find conversations | `/rows`, `/advanced`, `/filter-options` |
| Inspect a thread or its action history | `/{id}/conversation`, `/{id}/history` |
| Accept or change ownership | `/{id}/assign-me`, `/{id}/assignment`, `/{id}/unassign` |
| Classify or reopen for triage | `/{id}/acknowledge`, `/{id}/unacknowledge` |
| Leave a handoff note | `/{id}/comments` |
| Archive or restore | `/{id}/archive`, `/{id}/restore` |
| Mark or clear an incident | `/{id}/incident`, `/{id}/unincident` |
| Act on multiple records | `/bulk` |

## Data integrity principles

Notifier should preserve these invariants:

1. A Mattermost post is processed at most once.
2. A thread has at most one active local notification row.
3. Duplicate webhook and sync delivery must not increment message counts twice.
4. Closing a conversation is idempotent.
5. Historical replies must not reopen acknowledged work.
6. State-changing actions must record the acting agent.
7. Secrets and Mattermost tokens must never appear in API responses, logs, or frontend state.
