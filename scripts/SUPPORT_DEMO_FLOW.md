# `support-demo.sh` — Flow & Sequence

What [`support-demo.sh`](support-demo.sh) executes. It signs up a customer and a support
agent, proves the RBAC boundary, optionally registers a webhook, opens a ticket, exchanges
messages, watches the **agent SSE feed**, and closes the ticket.

**Key difference from `demo.sh`:** the entire support subsystem lives **in the api-gateway**
and is **in-memory** (no gRPC to a backend, no DB) — only the initial signup touches
user-service. One event fans out three ways: to **WebSocket** chat rooms, the **SSE** agent
feed, and any registered **webhooks** (outbound, HMAC-signed). See
[../docs/CUSTOMER_SUPPORT.md](../docs/CUSTOMER_SUPPORT.md).

---

## High-level flow

```mermaid
flowchart TD
    A["1. signup customer + support agent, returns JWTs"] --> B{"2. RBAC: customer GETs the agent feed"}
    B -->|RequireRole support/admin fails| B2["403 Forbidden"]
    B2 --> C{"3. WEBHOOK_URL set?"}
    C -->|yes| C1["register webhook, returns id + secret"]
    C -->|no| C2["skip"]
    C1 --> D["4. customer opens a ticket"]
    C2 --> D
    D --> E["5. agent opens SSE feed in background, about 8s"]
    E --> F["6. customer and agent POST messages,<br/>each fans out to WS room + SSE feed + webhooks"]
    F --> G["7. agent closes the ticket"]
    G --> H["8. agent GETs the final transcript"]
```

---

## Detailed sequence

```mermaid
sequenceDiagram
    autonumber
    participant SH as support-demo.sh
    participant FEED as Agent SSE feed
    participant GW as API Gateway
    participant US as user-service
    participant EXT as Webhook receiver

    Note over SH,US: Step 1  sign up customer and support agent
    SH->>GW: POST /auth/signup  role customer
    GW->>US: gRPC Signup
    US->>US: bcrypt-hash, sign JWT
    US-->>GW: token
    GW-->>SH: customer JWT
    SH->>GW: POST /auth/signup  role support
    GW->>US: gRPC Signup, support is self-signup-able in the demo
    US-->>GW: token
    GW-->>SH: agent JWT

    Note over SH,GW: Step 2  RBAC denial
    SH->>GW: GET /support/agent/feed  Bearer customer
    GW->>GW: RequireRole support or admin, role customer not allowed
    GW-->>SH: 403 Forbidden

    opt Step 3  WEBHOOK_URL is set
        SH->>GW: POST /support/webhooks  url and events star, Bearer agent
        GW->>GW: store endpoint, generate HMAC signing secret
        GW-->>SH: 201 id, url, events, secret shown once
    end

    Note over SH,EXT: Step 4  customer opens a ticket
    SH->>GW: POST /support/tickets  subject, Bearer customer
    GW->>GW: CreateTicket, customer_id from JWT, status open
    GW->>GW: broadcastFeed ticket.created, no SSE subscriber yet
    GW->>EXT: POST webhook support.ticket.created, HMAC signed
    GW-->>SH: 201 ticket id, status open

    Note over FEED,GW: Step 5  agent opens the live SSE feed in the background
    FEED->>GW: GET /support/agent/feed  Bearer agent
    GW->>GW: RequireRole support or admin ok, addAgent
    GW-->>FEED: SSE comment subscribed to support feed

    Note over SH,EXT: Step 6  exchange messages over REST, fans out three ways
    SH->>GW: POST /support/tickets/{id}/messages  body, Bearer customer
    GW->>GW: addMessage appends to ticket
    GW->>GW: fan to WebSocket chat room, any live websocat clients
    GW-->>FEED: SSE event ticket.message
    GW->>EXT: POST webhook support.ticket.message, HMAC signed
    GW-->>SH: 201 role customer and body
    SH->>GW: POST /support/tickets/{id}/messages  body, Bearer agent
    GW->>GW: addMessage with the same fan-out
    GW-->>FEED: SSE event ticket.message
    GW->>EXT: POST webhook support.ticket.message, HMAC signed
    GW-->>SH: 201 role support and body

    Note over SH,EXT: Step 7  agent closes the ticket
    SH->>GW: PATCH /support/tickets/{id}/close  Bearer agent
    GW->>GW: set status closed, broadcastFeed ticket.closed
    GW-->>FEED: SSE event ticket.closed
    GW->>EXT: POST webhook support.ticket.closed, HMAC signed
    GW-->>SH: 200 status closed

    Note over SH,GW: Step 8  final transcript
    SH->>GW: GET /support/tickets/{id}  Bearer agent
    GW->>GW: GetTicket, agents may read any ticket
    GW-->>SH: 200 subject, status, messages
```

> The **SSE feed** (`FEED`) is the backgrounded `curl -N` from script step 5. Because the
> ticket is created in step 4 **before** the feed is open, the feed only receives the
> `ticket.message` and `ticket.closed` events — the `ticket.created` event still reaches any
> registered webhook.

---

## Step → script line → what happens

| Step | `support-demo.sh` | Call | RBAC / behind the gateway |
|---|---|---|---|
| 1 | L13–18 | `POST /auth/signup` ×2 | gRPC `Signup` → JWT; `support` role self-signup-able in demo |
| 2 | L20–22 | `GET /support/agent/feed` as customer | `RequireRole(support, admin)` → **403** |
| 3 | L24–31 | `POST /support/webhooks` (if `WEBHOOK_URL`) | agents/admin only; returns one-time signing **secret** |
| 4 | L33–37 | `POST /support/tickets` | customer only; emits `ticket.created` → SSE feed + webhooks |
| 5 | L39–42 | `GET /support/agent/feed` (background) | agents only; subscribed comment, then live events |
| 6 | L44–51 | `POST /support/tickets/{id}/messages` ×2 | owner customer / agent; each emits `ticket.message` → WS room + SSE feed + webhooks |
| 7 | L54–55 | `PATCH /support/tickets/{id}/close` | agents only; emits `ticket.closed` |
| 8 | L57–59 | `GET /support/tickets/{id}` | owner customer / agent (ownership-checked) |

## The fan-out (the core idea)

```mermaid
flowchart LR
    EV(["a support event:<br/>created / message / closed"]) --> WS["WebSocket chat room<br/>live participants"]
    EV --> SSE["SSE agent feed<br/>dashboards"]
    EV --> WH["Outbound webhooks<br/>HMAC-signed, retried"]
    WH --> EXT[("External system:<br/>CRM / Slack / partner")]
```

**Webhook signature:** body is `{event, at, data}`; header
`X-FoodDash-Signature: sha256=<HMAC-SHA256 of the body, keyed by the secret>`. Receivers
recompute and compare. Full detail in [../docs/CUSTOMER_SUPPORT.md](../docs/CUSTOMER_SUPPORT.md).

**Note:** this script drives the support flow over **REST + SSE + webhooks** (all scriptable
with `curl`). The live **WebSocket** chat is the same `addMessage` fan-out; test it with a WS
client like `websocat` — see the customer-support doc.

See [DEMO_FLOW.md](DEMO_FLOW.md) for the order-flow script.
