# Customer Support — WebSocket, SSE & Webhooks

The customer-support subsystem is a deliberate showcase of the **three "push"
patterns** a real product needs, each with its own **role-based access control**:

| Pattern | Endpoint | Direction | Who |
|---|---|---|---|
| **WebSocket** | `GET /api/v1/support/tickets/{id}/chat` | full-duplex (both ways) | ticket-owner customer + support/admin |
| **SSE** | `GET /api/v1/support/agent/feed` | server → agent (one way) | support/admin only |
| **Webhooks** | `POST /api/v1/support/webhooks` | server → external system (outbound) | support/admin only |

It lives in the **api-gateway** (`api-gateway/internal/handler/support_handler.go`
and `webhooks.go`) next to the existing `WSHub` (driver tracking) and `SSEProxy`
(order status). State is in-memory to keep the demo dependency-free; in production
this would be a `support-service` backed by Postgres, exactly like the other
services here.

> **New `support` role.** A fifth RBAC role, `support`, identifies agents. See
> [RBAC.md](RBAC.md). For demo convenience it's self-signup-able; in production
> you'd provision agents out-of-band like `admin`.

---

## The model

A **Ticket** is a support conversation, optionally tied to an order, holding a list
of **Messages**. A customer opens a ticket; the customer and any agent exchange
messages; an agent closes it.

```mermaid
flowchart LR
    C[Customer] -->|POST /support/tickets| T[(Ticket: open)]
    C <-->|WebSocket chat| T
    A[Support agent] <-->|WebSocket chat| T
    T -->|every event| F[SSE agent feed]
    T -->|every event| W[Outbound webhooks]
    A -->|PATCH .../close| T2[(Ticket: closed)]
```

Every ticket event (`ticket.created`, `ticket.message`, `ticket.closed`) fans out to
**three** places at once: connected WebSocket chat participants, the SSE agent feed,
and any registered webhooks.

---

## 1. WebSocket — live chat (full-duplex)

`GET /api/v1/support/tickets/{id}/chat`

Unlike the order-status SSE (one-way) or driver-push WebSocket (the customer only
reads), support chat is **genuinely bidirectional**: both the customer and the agent
send *and* receive over one persistent connection. The handler runs a **reader loop**
(inbound lines typed by this participant) and a **writer goroutine** (outbound lines
from everyone else) concurrently on the same socket.

**Access control (two layers):**
1. *Route (coarse):* roles `customer`, `support`, `admin` may reach the endpoint.
2. *Handler (fine):* a `customer` may only join **their own** ticket's room
   (`canAccessTicket`), checked *before* the WebSocket upgrade so a denial is a clean
   `403`. Agents may join any room.

On connect, the handler **replays the message history** so a joiner sees the
conversation so far, then streams new messages live.

### Try it with `websocat`

```bash
# Install websocat (https://github.com/vi/websocat), then:
TICKET_ID=...        # from POST /support/tickets
TOKEN=...            # a customer (owner) or support token

websocat "ws://localhost:8080/api/v1/support/tickets/$TICKET_ID/chat" \
  -H "Authorization: Bearer $TOKEN"
# Type a JSON line to send a message:
#   {"body":"hello from the customer"}
# Messages from the other party stream in as JSON.
```

Open two terminals — one with the customer token, one with a support token, both on
the same ticket — and watch messages cross in real time.

---

## 2. SSE — the agent dashboard feed (one-way)

`GET /api/v1/support/agent/feed`

A support agent's dashboard subscribes once and receives **every** support event
across **all** tickets — new tickets, new messages, closures — so the UI lights up
without polling. This is the support-side analogue of the customer's order-status
SSE stream. **Agents only** (`support`/`admin`); a customer hitting it gets `403`.

```bash
TOKEN=...  # support or admin token
curl -N "http://localhost:8080/api/v1/support/agent/feed" \
  -H "Authorization: Bearer $TOKEN"
```

```
: subscribed to support feed

event: ticket.created
data: {"type":"ticket.created","ticket_id":"...","subject":"My order is late","status":"open"}

event: ticket.message
data: {"type":"ticket.message","ticket_id":"...","message":{"role":"customer","body":"Where is my food?",...}}
```

A 15-second keepalive comment (`: keepalive`) prevents idle-timeout disconnects.

---

## 3. Webhooks — outbound integration (server → external)

WebSocket and SSE keep a connection open *from a client to us*. A **webhook** is the
inverse: **we call them**. Register an external URL and FoodDash POSTs a signed JSON
payload to it whenever a subscribed event fires — the standard way to integrate a CRM,
Slack, or a partner backend.

### Register (support/admin only)

```bash
TOKEN=...  # support or admin token
curl -s -X POST "http://localhost:8080/api/v1/support/webhooks" \
  -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"url":"https://example.com/hook","events":["support.ticket.created","support.ticket.message"]}'
# -> { "id": "...", "url": "...", "events": [...], "secret": "<hex>" }   (secret shown ONCE)
```

Use `"events":["*"]` to receive everything. Manage them with `GET /support/webhooks`
(secrets omitted) and `DELETE /support/webhooks/{id}`.

### The delivery

Each delivery is an HTTP `POST` with this body…

```json
{ "event": "support.ticket.message", "at": "2026-06-17T12:00:00Z", "data": { ...the message... } }
```

…and these headers:

| Header | Meaning |
|---|---|
| `X-FoodDash-Event` | the event name |
| `X-FoodDash-Delivery` | unique id for this attempt (for idempotency/dedup) |
| `X-FoodDash-Signature` | `sha256=<hex HMAC of the raw body, keyed by your secret>` |

### Verifying the signature (receiver side)

Recompute the HMAC over the **raw request body** with your stored secret and compare:

```go
mac := hmac.New(sha256.New, []byte(secret))
mac.Write(rawBody)
expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
if !hmac.Equal([]byte(expected), []byte(r.Header.Get("X-FoodDash-Signature"))) {
    http.Error(w, "bad signature", http.StatusUnauthorized) // forged or tampered
}
```

Delivery is **fire-and-forget with bounded retries** (3 attempts, linear backoff) so a
slow receiver never blocks the request that triggered the event.

---

## Events reference

| Event | Fires when | `data` payload |
|---|---|---|
| `support.ticket.created` | a customer opens a ticket | the full ticket |
| `support.ticket.message` | anyone posts a message (REST or WS) | the message |
| `support.ticket.closed` | an agent closes a ticket | `{ ticket_id, status }` |

---

## REST surface (full list)

| Method | Path | Role | Notes |
|---|---|---|---|
| `POST` | `/support/tickets` | customer | Open a ticket (customer id from JWT) |
| `GET` | `/support/tickets` | customer / support / admin | Customer sees own; agents see all |
| `GET` | `/support/tickets/{id}` | owner customer / agent | Ownership-checked |
| `POST` | `/support/tickets/{id}/messages` | owner customer / agent | Post a line over REST |
| `GET` | `/support/tickets/{id}/chat` | owner customer / agent | **WebSocket** live chat |
| `PATCH` | `/support/tickets/{id}/close` | support / admin | Close the ticket |
| `GET` | `/support/agent/feed` | support / admin | **SSE** dashboard feed |
| `POST` | `/support/webhooks` | support / admin | Register a receiver |
| `GET` | `/support/webhooks` | support / admin | List (no secrets) |
| `DELETE` | `/support/webhooks/{id}` | support / admin | Remove a receiver |

The authoritative policy is `api-gateway/internal/handler/router.go`.

---

## Run the demo

```bash
docker compose up --build          # if not already running
./scripts/support-demo.sh          # opens a ticket, exchanges messages, RBAC check
# Optional: WEBHOOK_URL=https://webhook.site/<id> ./scripts/support-demo.sh
```

The script proves the RBAC boundary (a customer is `403` on the agent feed), exchanges
messages, watches the SSE feed, and — if you set `WEBHOOK_URL` — registers a receiver
so you can inspect a real signed delivery (e.g. on <https://webhook.site>).

---

## What's simplified here (vs. production)

- **Storage:** in-memory map → a `support-service` + Postgres (tickets survive restarts).
- **Webhook reliability:** in-process retries → enqueue deliveries to **RabbitMQ** (a
  durable work queue) so a gateway crash can't drop one — the same "do this work" pattern
  used for `driver.assign`/`notify.send`. See [LEARNING_PATH.md](LEARNING_PATH.md).
- **Fan-out across instances:** the in-memory hub only reaches clients on *this* gateway
  instance → back it with Redis Pub/Sub or Kafka so events reach every instance.
- **WebSocket origin check:** `InsecureSkipVerify` for the demo → pin allowed origins.
