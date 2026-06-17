# Learning Path — How to Read This Codebase

You said you want to deep-dive the code yourself. Here's the order that builds understanding layer by layer instead of dropping you in the middle. Each step says what to read and the one idea to extract.

```mermaid
flowchart TD
    A[1. Shared contracts: /proto + pkg/auth] --> B[2. One simple service: user-service]
    B --> C[3. The gateway edge: REST + JWT + RBAC]
    C --> D[4. Inter-service gRPC: order → restaurant]
    D --> E[5. Async: Kafka events + RabbitMQ tasks]
    E --> F[6. Real-time out: SSE + WebSocket]
    F --> G[7. Run it + trace one order end-to-end]
```

## 1. Contracts first — `proto/` and `pkg/`
- Read `proto/*.proto` — the service contracts in their canonical form.
- Read `pkg/auth/jwt.go` — the token shape both issuer and verifier share.
- **Idea:** in microservices, the contract is the API. Everything else is an implementation detail behind it.
- Read `pkg/discovery/jsoncodec.go` to understand the one shortcut this repo takes (JSON-over-gRPC instead of protobuf binary) and exactly how to switch it to real protobuf.

## 2. One service, fully — `services/user-service/`
Read in this order: `internal/repository` → `internal/service` → `internal/handler` → `main.go`.
- **Idea:** clean layering. The repository knows SQL but no HTTP/gRPC; the service knows business rules but no transport; the handler knows gRPC but no SQL. Each depends on the layer below through an **interface**, which is why tests can swap a fake repository in.
- Notice `main.go`: open DB → run migrations → build layers → start gRPC → block on a signal → graceful stop. Every service follows this skeleton.

## 3. The edge — `api-gateway/`
Read `internal/middleware/auth.go`, then `internal/handler/router.go`, then `internal/handler/handler.go`.
- **Idea:** the gateway is a translator. It turns REST+JSON into gRPC, verifies JWTs, enforces RBAC per route, maps gRPC status codes back to HTTP codes (`grpcToHTTP`), and rate-limits. The backend services never deal with auth tokens or HTTP at all.

## 4. Synchronous inter-service calls — `services/order-service/internal/service/order_service.go`
Focus on `PlaceOrder`.
- **Idea:** when order-service needs menu prices, it calls restaurant-service over **gRPC synchronously** and trusts only the authoritative price it gets back — never the client's number. This is request/response between services.

## 5. Asynchronous messaging — same file + `workers.go`
- `PlaceOrder` publishes an `order.placed` event to **Kafka** and enqueues a `driver.assign` task to **RabbitMQ**.
- `workers.go` consumes the RabbitMQ task and drives the order through its lifecycle.
- **Idea — the distinction that matters most:**
  - **Kafka = "this happened"** (an event many consumers can read, now or replayed later). order-service doesn't know or care who listens.
  - **RabbitMQ = "do this work"** (a task one worker performs and acks). 
- Read `pkg/kafkabus` and `pkg/rabbitmq` to see the two client styles side by side.

## 6. Real-time to the client — `notification-service/` + gateway streaming handlers
- `notification-service/internal/consumer` reads Kafka status events and feeds the **SSE hub** (`internal/sse/hub.go`).
- `api-gateway/internal/handler/sse_handler.go` authenticates the browser and proxies that SSE stream.
- `api-gateway/internal/handler/ws_handler.go` is the **WebSocket** path for live driver-location tracking (full duplex).
- **Idea:** SSE for one-way server→client status pushes; WebSocket for bidirectional location streaming. Both are just long-lived HTTP connections fed by channels.

## 6b. Customer support — all three push patterns in one feature
Read `api-gateway/internal/handler/support_handler.go` then `webhooks.go`.
- **WebSocket** `/support/tickets/{id}/chat` is *true full-duplex* (both sides type) — contrast with the driver WS where only one side writes. Note the reader-loop + writer-goroutine pair on one socket.
- **SSE** `/support/agent/feed` pushes every support event to agent dashboards (the support-side twin of the order-status stream).
- **Webhooks** invert the direction entirely: instead of a client connecting to us, *we* POST signed (HMAC-SHA256) events to externally-registered URLs with retries — the standard third-party integration pattern.
- **Idea:** SSE/WebSocket are inbound long-lived connections; a webhook is an *outbound* call you make. Same events, three delivery shapes, each with its own RBAC (`customer` owns their ticket; `support`/`admin` see the feed + manage webhooks). Full walkthrough: [CUSTOMER_SUPPORT.md](CUSTOMER_SUPPORT.md).

## 7. Run it and trace one order
```bash
docker compose up --build
./scripts/demo.sh
```
Then open the Kafka UI (`:8081`) and RabbitMQ admin (`:15672`) and watch the `order.placed` / `order.status_changed` topics and the `driver.assign` / `notify.send` queues fill as the demo runs. Re-read `PlaceOrder` with the live system in front of you — that's when it clicks.

## Where this is deliberately simplified (so you know what to add for true production)
- **JWT:** HS256 shared secret → use RS256 + JWKS rotation.
- **gRPC encoding:** JSON codec for zero-setup → regenerate with `protoc` for protobuf binary (the `.proto` files are ready).
- **Event delivery:** best-effort publish → add the **transactional outbox** pattern so a DB commit and its event are atomic.
- **RabbitMQ failures:** requeue-on-error → add a **dead-letter queue** for poison messages and bounded retries.
- **Support state & webhooks:** in-memory tickets + in-process webhook retries → back tickets with a `support-service` + Postgres, and enqueue webhook deliveries on **RabbitMQ** so a crash can't drop one. See [CUSTOMER_SUPPORT.md](CUSTOMER_SUPPORT.md).
- **Observability:** structured logs are here → add OpenTelemetry tracing + Prometheus metrics + Grafana.
- **Resilience:** add timeouts/retries/circuit-breakers on inter-service gRPC calls (e.g. via interceptors).
- **Deployment:** Compose for local → Kubernetes manifests/Helm for real (this maps directly onto the k8s guide you have).
