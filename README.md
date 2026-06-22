# FoodDash — Production-Grade Go Microservices (Swiggy/Zomato-style)

A complete, runnable food-delivery backend demonstrating **every major backend communication pattern** in Go:
REST, WebSocket, Server-Sent Events, gRPC (inter-service), Kafka (event streaming), and RabbitMQ (task queue) — with JWT auth, role-based access control, Postgres, migrations, structured logging, graceful shutdown, and Docker Compose orchestration.

> Built as a learning gold mine. Every file is idiomatic and commented where a concept is non-obvious. Run it with one command, then read the code path of a single order from REST → gRPC → Kafka → SSE to see all the pieces working together.

> **👋 New here?** Start with **[docs/ONBOARDING.md](docs/ONBOARDING.md)** — it takes you from a fresh clone to a running, traceable system in ~30 minutes. **New to Go?** Read **[docs/GO_FOR_NEWCOMERS.md](docs/GO_FOR_NEWCOMERS.md)**, which teaches the language using this exact codebase as the textbook.

## Documentation map

**Application & code**

| Doc | Read it when |
|---|---|
| **[docs/ONBOARDING.md](docs/ONBOARDING.md)** | Day one — install prerequisites, run the stack, trace your first order, learn the daily workflow. |
| **[docs/GO_FOR_NEWCOMERS.md](docs/GO_FOR_NEWCOMERS.md)** | You're new to Go and want the language + this codebase's idioms explained file-by-file. |
| **[docs/LEARNING_PATH.md](docs/LEARNING_PATH.md)** | You want the *order* to read the code so it builds up layer by layer. |
| **[docs/RBAC.md](docs/RBAC.md)** | You need to understand auth: JWT, roles, and the two layers of authorization. |
| **[docs/CUSTOMER_SUPPORT.md](docs/CUSTOMER_SUPPORT.md)** | The customer-support subsystem: WebSocket chat, SSE agent feed, and outbound webhooks (with RBAC). |

**DevOps & deployment**

| Doc | Read it when |
|---|---|
| **[docs/DEVOPS_ONBOARDING.md](docs/DEVOPS_ONBOARDING.md)** | The fresher's path from laptop → local Kubernetes → cloud, in four rungs. **Start here for DevOps.** |
| **[docs/KUBERNETES_GUIDE.md](docs/KUBERNETES_GUIDE.md)** | Every Kubernetes resource (Deployment, Service, Ingress, HPA, KEDA, …) explained using this repo's manifests. |
| **[docs/DEPLOYMENT.md](docs/DEPLOYMENT.md)** | Ship to AWS — EKS (full walkthrough), plus how ECS and EC2 differ. |
| **[docs/OBSERVABILITY.md](docs/OBSERVABILITY.md)** | Metrics (Prometheus), logs (Loki), and distributed tracing (Tempo/OTel) — read it, query it, enable it. |

---

## What each protocol does here (and why)

| Pattern | Where it's used | Why this pattern |
|---|---|---|
| **REST/JSON** | Client → API Gateway → services | Public-facing, browser-friendly CRUD |
| **gRPC** | Gateway → services, service → service | Typed, fast, schema-enforced internal calls |
| **Kafka** | `order.placed`, `order.status_changed` events | Durable event log; many consumers; replayable |
| **RabbitMQ** | Driver-assignment + email/SMS task queue | Work queue with acks/retries; "do this job" |
| **WebSocket** | Driver location ↔ live tracking; **customer-support live chat** | Bidirectional, persistent |
| **SSE** | Order status push to the customer; **support agent dashboard feed** | One-way server→client, auto-reconnect, simple |
| **Webhooks** | Support events → external systems (CRM/Slack/partners) | Outbound, HMAC-signed, retried — *we* call *them* |
| **JWT + RBAC** | Every protected endpoint | Stateless auth; `customer` / `restaurant` / `driver` / `support` / `admin` roles |

---

## System architecture

```mermaid
flowchart TB
    subgraph CLIENT[Clients]
        WEB[Web / Mobile]
    end

    WEB -->|REST + JWT| GW[API Gateway :8080<br/>REST, auth, rate-limit, routing<br/>SSE + WebSocket endpoints]

    GW -->|gRPC| US[User Service :50051<br/>signup, login, JWT, RBAC]
    GW -->|gRPC| RS[Restaurant Service :50052<br/>restaurants, menus]
    GW -->|gRPC| OS[Order Service :50053<br/>place/track orders]

    OS -->|gRPC: validate menu + price| RS
    OS -->|publish events| K[(Kafka<br/>order.placed<br/>order.status_changed)]
    OS -->|enqueue tasks| MQ[(RabbitMQ<br/>driver.assign<br/>notify.send)]

    K --> NS[Notification Service :8090<br/>Kafka consumer → SSE hub]
    MQ --> NS
    NS -->|SSE stream| GW
    GW -.SSE/WS to browser.-> WEB

    US --> UDB[(Postgres: users)]
    RS --> RDB[(Postgres: restaurants)]
    OS --> ODB[(Postgres: orders)]

    style GW fill:#00ADD8,color:#fff
    style K fill:#231F20,color:#fff
    style MQ fill:#FF6600,color:#fff
```

## The life of one order (the path to trace in code)

```mermaid
sequenceDiagram
    participant C as Customer (browser)
    participant GW as API Gateway (REST)
    participant OS as Order Service (gRPC)
    participant RS as Restaurant Service (gRPC)
    participant K as Kafka
    participant MQ as RabbitMQ
    participant NS as Notification Service
    participant SSE as SSE stream

    C->>GW: POST /api/v1/orders (JWT: customer)
    GW->>GW: validate JWT, check role=customer
    GW->>OS: gRPC PlaceOrder(userID, items)
    OS->>RS: gRPC GetMenuItems(ids) — validate + price
    RS-->>OS: items + prices
    OS->>OS: persist order (status=PLACED) in Postgres tx
    OS->>K: publish order.placed
    OS->>MQ: enqueue driver.assign task
    OS-->>GW: orderID, total
    GW-->>C: 201 Created {orderID}

    C->>GW: GET /api/v1/orders/{id}/stream (SSE)
    GW->>NS: subscribe(orderID)
    K->>NS: consume order.placed
    NS->>SSE: event: status=PLACED
    SSE-->>C: live update

    Note over MQ,NS: worker assigns driver → OS updates status →<br/>publishes order.status_changed → NS pushes COOKING, ON_THE_WAY, DELIVERED
```

## Request → response layering inside a service (clean architecture)

```mermaid
flowchart LR
    IN[gRPC / HTTP handler<br/>transport layer] --> SVC[service layer<br/>business logic]
    SVC --> REPO[repository interface]
    REPO --> IMPL[Postgres impl]
    IMPL --> DB[(Postgres)]
    SVC -.publishes.-> BUS[Kafka / RabbitMQ]
    note["handler knows transport, not SQL.<br/>service knows rules, not transport.<br/>repository is an interface → swappable + mockable."]
```

---

## Services

| Service | Port | Transport | Responsibilities |
|---|---|---|---|
| **api-gateway** | 8080 | REST in, gRPC out | Auth, RBAC, routing, rate-limit, SSE & WebSocket endpoints |
| **user-service** | 50051 (gRPC) | gRPC | Signup, login, issue/verify JWT, roles |
| **restaurant-service** | 50052 (gRPC) | gRPC | Restaurants, menus, item pricing |
| **order-service** | 50053 (gRPC) | gRPC + Kafka + RabbitMQ | Place/track orders, emit events, enqueue tasks |
| **notification-service** | 8090 (HTTP/SSE) | Kafka + RabbitMQ consumer | Fan-out order updates to clients over SSE |

Infra (via Docker Compose): Postgres ×3, Kafka + Zookeeper, RabbitMQ, Kafka UI, RabbitMQ management UI.

---

## Prerequisites

You only need **Docker** to run everything — Go, Postgres, Kafka, and RabbitMQ all run in containers.

| Tool | Required? | Why |
|---|---|---|
| **Docker** + **Docker Compose v2** | ✅ Yes | Builds and runs the entire stack |
| **curl** | ✅ Yes | Used by the demo script and manual API calls |
| **jq** | ✅ Yes | Pretty-prints JSON in the demo script |
| **Go 1.23+** | Optional | Only to build/run a service *outside* Docker or for editor tooling |
| **make** | Optional | Convenience shortcuts (see the [Makefile](Makefile)) |

Verify with `docker compose version`, `curl --version`, and `jq --version`. Full setup notes per OS are in [docs/ONBOARDING.md](docs/ONBOARDING.md#1-prerequisites--install-these-first).

## Quick start

```bash
# 1. Bring up infra + all services (first build takes a few minutes)
docker compose up --build           # or:  make up

# 2. In another terminal, confirm the gateway is alive
curl http://localhost:8080/healthz  # -> ok

# 3. Run the demo: signup → login → browse → RBAC check → order → live SSE tracking
./scripts/demo.sh                   # or:  make demo

# 3b. Run the customer-support demo: ticket → live messages → SSE feed → webhooks → RBAC
./scripts/support-demo.sh

# UIs to watch the async machinery in real time:
#   Kafka UI:        http://localhost:8081
#   RabbitMQ admin:  http://localhost:15672  (guest/guest)
```

### Make targets

```bash
make up            # build + start everything (foreground)
make up-detached   # start in the background
make logs          # tail all logs
make logs-order    # tail just the order-service (watch events + workers)
make ps            # list running containers + health
make demo          # run the end-to-end demo
make support-demo  # run the customer-support demo (tickets, chat, SSE feed, webhooks)
make down          # stop & remove containers (keeps DB data)
make down-volumes  # stop & WIPE database volumes (fresh start)
```

---

## Project layout

```
fooddash/
├── docker-compose.yml        # one-command orchestration of infra + all services
├── Makefile                  # up / down / logs / demo shortcuts
├── go.mod                    # one Go module for the whole repo
├── .env.example              # env vars for running a service outside Docker
├── scripts/demo.sh           # end-to-end walkthrough (signup → order → track)
├── scripts/support-demo.sh   # customer-support walkthrough (ticket → chat → SSE → webhooks)
├── proto/                    # service contracts (.proto) + hand-written *pb message structs
│   ├── user.proto  / userpb/
│   ├── restaurant.proto / restaurantpb/
│   └── order.proto / orderpb/
├── pkg/                      # shared libraries any service may import
│   ├── auth/                 # JWT issue/verify + roles (shared by issuer & verifier)
│   ├── discovery/            # gRPC JSON codec + dial/serve helpers
│   ├── httpx/                # tiny JSON HTTP response helpers
│   ├── kafkabus/             # Kafka producer/consumer wrapper
│   ├── rabbitmq/             # RabbitMQ publish/consume wrapper
│   └── logger/               # structured slog logger
├── api-gateway/              # the only public entry point (REST → gRPC, auth, SSE, WS, webhooks)
│   └── internal/{middleware,handler,client}
│       # handler also hosts the customer-support subsystem:
│       #   support_handler.go (tickets, WS chat, SSE agent feed) + webhooks.go (outbound)
└── services/
    ├── user-service/         # signup/login, JWT, roles            (gRPC :50051)
    ├── restaurant-service/   # restaurants, menus, pricing         (gRPC :50052)
    ├── order-service/        # place/track orders, events, tasks   (gRPC :50053)
    └── notification-service/ # Kafka/RabbitMQ consumer → SSE hub    (HTTP :8090)
```

Each service follows the same internal shape (clean architecture): `internal/handler` (transport) → `internal/service` (business rules) → `internal/repository` (data), wired together in `main.go`. The `internal/` folder is a Go convention that prevents other services from importing a service's private code.

---

## API reference

All application routes are served by the **api-gateway** at `http://localhost:8080` under the `/api/v1` prefix. Protected routes require an `Authorization: Bearer <token>` header (get a token from `/auth/signup` or `/auth/login`). The authoritative source is [api-gateway/internal/handler/router.go](api-gateway/internal/handler/router.go).

| Method | Path | Role | Description |
|---|---|---|---|
| `GET` | `/healthz` | public | Liveness check (returns `ok`) |
| `POST` | `/api/v1/auth/signup` | public | Create account (`customer`/`restaurant`/`driver`), returns a JWT |
| `POST` | `/api/v1/auth/login` | public | Authenticate, returns a JWT |
| `GET` | `/api/v1/restaurants` | any authed | List restaurants (`?city=` filter) |
| `GET` | `/api/v1/restaurants/{id}/menu` | any authed | View a restaurant's menu |
| `POST` | `/api/v1/restaurants/{id}/menu` | restaurant | Add a menu item |
| `POST` | `/api/v1/orders` | customer | Place an order |
| `GET` | `/api/v1/orders` | customer | List my orders |
| `GET` | `/api/v1/orders/{id}` | customer (owner) | Get one order |
| `GET` | `/api/v1/orders/{id}/stream` | customer (owner) | **SSE** live status stream |
| `GET` | `/api/v1/orders/{id}/track` | customer (owner) | **WebSocket** live driver location |
| `PATCH` | `/api/v1/orders/{id}/status` | restaurant | Advance an order's status |
| `GET` | `/api/v1/driver/orders/{id}/location` | driver | **WebSocket** push driver location |
| `PATCH` | `/api/v1/driver/orders/{id}/status` | driver | Update delivery status |
| `PATCH` | `/api/v1/admin/orders/{id}/status` | admin | Override any order's status |
| `POST` | `/api/v1/support/tickets` | customer | Open a support ticket |
| `GET` | `/api/v1/support/tickets` | customer / support / admin | List tickets (customer sees own) |
| `GET` | `/api/v1/support/tickets/{id}` | owner / support / admin | Get one ticket |
| `POST` | `/api/v1/support/tickets/{id}/messages` | owner / support / admin | Post a chat line (REST) |
| `GET` | `/api/v1/support/tickets/{id}/chat` | owner / support / admin | **WebSocket** live chat |
| `PATCH` | `/api/v1/support/tickets/{id}/close` | support / admin | Close a ticket |
| `GET` | `/api/v1/support/agent/feed` | support / admin | **SSE** agent dashboard feed |
| `POST`/`GET`/`DELETE` | `/api/v1/support/webhooks[/{id}]` | support / admin | Manage outbound webhooks |

See [docs/RBAC.md](docs/RBAC.md) for how roles and ownership checks are enforced, and [docs/CUSTOMER_SUPPORT.md](docs/CUSTOMER_SUPPORT.md) for the support subsystem in depth.

---

## Configuration (environment variables)

Inside Docker Compose these are set in [docker-compose.yml](docker-compose.yml). To run a service on your host instead, copy [.env.example](.env.example) → `.env` and adjust. Each service reads its config via small `config.Env(key, default)` helpers, so every variable has a sensible localhost default.

| Variable | Used by | Default / example |
|---|---|---|
| `JWT_SECRET` | user-service (issuer), api-gateway (verifier) | `super-secret-shared-key` — **must match** on both |
| `DATABASE_URL` | user / restaurant / order services | `postgres://postgres:postgres@<db>:5432/<name>?sslmode=disable` |
| `GRPC_ADDR` | each gRPC service | `:50051` / `:50052` / `:50053` |
| `HTTP_ADDR` | api-gateway, notification-service | `:8080` / `:8090` |
| `RESTAURANT_GRPC_ADDR` | order-service, api-gateway | `restaurant-service:50052` |
| `USER_GRPC_ADDR` / `ORDER_GRPC_ADDR` | api-gateway | `user-service:50051` / `order-service:50053` |
| `KAFKA_BROKERS` | order-service, notification-service | `kafka:29092` (in-cluster) / `localhost:9092` (host) |
| `RABBITMQ_URL` | order-service | `amqp://guest:guest@rabbitmq:5672/` |
| `NOTIFICATION_BASE_URL` | api-gateway | `http://notification-service:8090` |

---

## Ports

| Port | Service / UI |
|---|---|
| `8080` | api-gateway (REST + SSE + WebSocket) — your public entry point |
| `8090` | notification-service (HTTP/SSE) |
| `50051/2/3` | user / restaurant / order gRPC servers |
| `5432/3/4` | Postgres: users / restaurants / orders |
| `9092` | Kafka (host listener) |
| `5672` / `15672` | RabbitMQ AMQP / management UI |
| `8081` | Kafka UI |

---

## Deploy to Kubernetes (EKS / ECS / EC2)

FoodDash is production-deployable: every service emits Prometheus metrics + health
probes, ships as a small static image, and is described by declarative
Kustomize manifests with autoscaling and observability.

```bash
# Render the manifests (what CI validates):
kubectl kustomize deploy/k8s/overlays/dev

# Local cluster (kind) → cloud (EKS) use the SAME base, different overlay:
kubectl apply -k deploy/k8s/overlays/dev      # or overlays/prod
```

What's included under [deploy/](deploy/):

| Area | What | Where |
|---|---|---|
| **Workloads** | Deployment + Service + readiness/liveness probes per service | [deploy/k8s/base](deploy/k8s/base/) |
| **Autoscaling** | HPA (CPU) for the edge/API services; **KEDA** (RabbitMQ depth + Kafka lag) for the queue-driven workers | [api-gateway.yaml](deploy/k8s/base/api-gateway.yaml), [keda.yaml](deploy/k8s/base/keda.yaml) |
| **Networking** | Ingress (SSE/WebSocket-aware), NetworkPolicies, PodDisruptionBudgets | [ingress.yaml](deploy/k8s/base/ingress.yaml) |
| **Config** | ConfigMap + Secret template, dev/prod overlays | [overlays/](deploy/k8s/overlays/) |
| **Observability** | Prometheus + Grafana, Loki + Promtail, Tempo + OTel Collector, ServiceMonitor, dashboard | [deploy/observability](deploy/observability/) |
| **Infra / IaC** | Postgres/Kafka/RabbitMQ (Helm or managed), Terraform EKS skeleton | [deploy/k8s/infra](deploy/k8s/infra/), [deploy/terraform](deploy/terraform/) |
| **CI/CD** | Build/test/validate + build-push-deploy (GitHub Actions **and** Jenkins) | [.github/workflows](.github/workflows/), [Jenkinsfile](Jenkinsfile) |

**New to all this?** Follow [docs/DEVOPS_ONBOARDING.md](docs/DEVOPS_ONBOARDING.md) — it
takes you laptop → local Kubernetes → cloud in four rungs, then
[docs/KUBERNETES_GUIDE.md](docs/KUBERNETES_GUIDE.md), [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md),
and [docs/OBSERVABILITY.md](docs/OBSERVABILITY.md).

---

## Troubleshooting

| Symptom | Fix |
|---|---|
| `docker compose` won't start | Docker daemon isn't running — start Docker Desktop or `sudo systemctl start docker`. |
| `port is already allocated` | Another process uses that port; stop it or change the host mapping in `docker-compose.yml`. |
| Demo fails with connection refused | Stack isn't healthy yet — wait ~30s after first `up`, then retry. Check `make ps`. |
| Order status never advances | Inspect the worker: `docker compose logs -f order-service`; confirm Kafka & RabbitMQ are healthy. |
| Code change has no effect | Rebuild that service: `docker compose up --build -d <service>`. |
| Stale / corrupt data | `make down-volumes && make up` for a clean database. |

More detail and per-OS notes live in [docs/ONBOARDING.md](docs/ONBOARDING.md#8-troubleshooting).

---

## Roles & access (RBAC summary)

```mermaid
flowchart TB
    subgraph Roles
        CU[customer] 
        RE[restaurant]
        DR[driver]
        SU[support]
        AD[admin]
    end
    CU -->|place/track own orders; open/chat own support tickets| OEP[Order + own-ticket endpoints]
    RE -->|manage own menu, accept orders| MEP[Menu + order-accept endpoints]
    DR -->|update delivery status, push location| DEP[Driver endpoints]
    SU -->|handle any ticket, agent feed, webhooks| SEP[Support endpoints]
    AD -->|everything| ALL[All endpoints]
```

JWT carries `sub` (user id) and `role` (`customer` / `restaurant` / `driver` / `support` / `admin`). The gateway's `RequireRole(...)` middleware enforces access per route. Resource-level checks (e.g. "this order belongs to this customer", "this support ticket belongs to this customer") happen in the service/handler layer.
