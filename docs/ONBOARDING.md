# Onboarding — Getting Started with FoodDash

Welcome to the team! 👋 This guide takes you from a fresh clone to a running system
you can poke at, in about **30 minutes**. It assumes nothing — if a step looks
obvious to you, skip it.

If you are **new to Go**, read [GO_FOR_NEWCOMERS.md](GO_FOR_NEWCOMERS.md) alongside
this. It explains the language and the exact patterns this codebase uses, line by
line. This document is about *running and operating* the system; that one is about
*reading the code*.

---

## 0. What is FoodDash, in one paragraph

FoodDash is a Swiggy/Zomato-style food-delivery backend, split into small
independent services that talk to each other. A customer signs up, browses
restaurants, places an order, and watches it move through `PLACED → ACCEPTED →
COOKING → ON_THE_WAY → DELIVERED` in real time. It exists to demonstrate **every
major backend communication pattern** (REST, gRPC, Kafka, RabbitMQ, WebSocket, SSE)
in one runnable project. See the [README](../README.md) for the architecture
diagrams.

---

## 1. Prerequisites — install these first

You only strictly need **Docker**. Everything runs in containers, so you do *not*
need Go, Postgres, Kafka, or RabbitMQ installed on your laptop to run the system.

| Tool | Why | Check it's installed |
|---|---|---|
| **Docker** + **Docker Compose v2** | Runs the whole stack | `docker version` and `docker compose version` |
| **curl** | The demo script + manual API calls | `curl --version` |
| **jq** | Pretty-prints JSON in the demo | `jq --version` |
| **Go 1.23+** *(optional)* | Only if you want to build/run a service *outside* Docker, or use your editor's Go tooling | `go version` |
| **git** | Clone the repo | `git --version` |

> **macOS:** `brew install jq` (curl and git ship with the OS; install Docker Desktop).
> **Ubuntu/Debian:** `sudo apt-get install -y curl jq` (install Docker Engine + the compose plugin separately).
> **Windows:** use **WSL2** with Docker Desktop, then follow the Linux steps inside WSL.

Make sure Docker is actually *running* (Docker Desktop open, or `systemctl status docker`)
before the next step.

---

## 2. Run the whole thing (the happy path)

From the repo root:

```bash
docker compose up --build
```

This single command:

1. Builds a container image for each of the 5 Go services.
2. Starts the infrastructure: 3 Postgres databases, Kafka + Zookeeper, RabbitMQ.
3. Starts the 5 services and 2 web UIs (Kafka UI, RabbitMQ admin).

**First run takes a few minutes** — it downloads base images and compiles Go. Later
runs are much faster thanks to Docker's layer cache. The stack is ready when the logs
go quiet and you see lines like `... gRPC listening` and `api-gateway ... :8080`.

> Prefer the background? Use `docker compose up --build -d`, then `docker compose logs -f`
> to follow logs. Or just use the **Makefile shortcuts**: `make up`, `make up-detached`,
> `make logs`, `make down`. Run `make` with no target to see them all.

### Verify it's alive

In a second terminal:

```bash
curl http://localhost:8080/healthz      # -> ok
```

---

## 3. See an order flow end-to-end (the demo)

With the stack still up, in your second terminal:

```bash
./scripts/demo.sh
```

This script walks the **entire system** in ~30 seconds and narrates each step:

1. Signs up a **customer** and a **restaurant** owner → gets back JWT tokens.
2. Browses restaurants and a menu as the customer.
3. Proves **RBAC** works: the customer tries to add a menu item and gets `403 Forbidden`.
4. **Places an order** (this fires a gRPC pricing call, a Kafka event, and a RabbitMQ task).
5. **Streams live status over SSE** for ~20s — you'll watch it go
   `PLACED → ACCEPTED → COOKING → ON_THE_WAY → DELIVERED` as the background worker
   advances it.
6. Prints the final order state.

If you see the status transitions stream in step 7, **everything works**. 🎉

### Bonus: the customer-support demo

There's a second script that exercises the **customer-support subsystem** — live chat
(WebSocket), the agent dashboard feed (SSE), and outbound webhooks, all with RBAC:

```bash
./scripts/support-demo.sh
# Optional — see a real signed webhook delivery (e.g. grab a URL from webhook.site):
#   WEBHOOK_URL=https://webhook.site/<your-id> ./scripts/support-demo.sh
```

It opens a ticket as a customer, exchanges messages, watches the agent SSE feed, proves
the RBAC boundary (a customer is `403` on the agent feed), and registers a webhook. The
full walkthrough is in [CUSTOMER_SUPPORT.md](CUSTOMER_SUPPORT.md).

---

## 4. Look under the hood (the two web UIs)

While the demo runs (or anytime), open these in your browser:

| UI | URL | Login | What you'll see |
|---|---|---|---|
| **Kafka UI** | http://localhost:8081 | none | The `order.placed` and `order.status_changed` topics filling with events |
| **RabbitMQ admin** | http://localhost:15672 | `guest` / `guest` | The `driver.assign` and `notify.send` queues processing tasks |

Re-run `./scripts/demo.sh` with these open and watch the messages appear live. This
is the fastest way to build intuition for "Kafka = an event happened" vs.
"RabbitMQ = do this job."

---

## 5. Make your first calls by hand

Once the demo makes sense, drive the API yourself. The gateway is the only
public entry point, at `http://localhost:8080`, and all app routes live under
`/api/v1`.

```bash
GW=http://localhost:8080/api/v1

# Sign up — you get a JWT back. Save it.
TOKEN=$(curl -s -X POST "$GW/auth/signup" \
  -H 'Content-Type: application/json' \
  -d '{"email":"you@example.com","password":"password123","name":"You","role":"customer"}' \
  | jq -r .token)

# Every protected call needs:  Authorization: Bearer <token>
curl -s "$GW/restaurants?city=Kolkata" -H "Authorization: Bearer $TOKEN" | jq
```

See the **API reference** table in the [README](../README.md#api-reference) for the
full route list and which role each one needs. The route → role policy is enforced
in one file: [api-gateway/internal/handler/router.go](../api-gateway/internal/handler/router.go).

---

## 6. The day-to-day workflow

### Common commands (cheat sheet)

```bash
make up               # build + start everything (foreground)
make up-detached      # start in the background
make logs             # tail all logs
make logs-order       # tail just the order-service (watch events + workers)
make ps               # list running containers
make down             # stop & remove containers (keeps DB data)
make down-volumes     # stop & WIPE the databases too (fresh start)
make demo             # run the end-to-end demo
```

### Editing a service and seeing your change

The services are compiled into images, so after editing Go code you must rebuild:

```bash
# Rebuild & restart just one service (faster than the whole stack):
docker compose up --build -d order-service

# Watch its logs:
docker compose logs -f order-service
```

### Resetting to a clean slate

If the databases get into a weird state, wipe the volumes and start over:

```bash
make down-volumes
make up
```

---

## 7. Running a single service *outside* Docker (optional, for fast iteration)

Once you're comfortable, you may want to run one service directly with `go run` for
a tight edit-compile-run loop, while keeping the infra (DBs, Kafka, RabbitMQ) in
Docker. The services read their configuration from **environment variables** with
sensible localhost defaults.

```bash
# 1. Keep infra up in Docker:
docker compose up -d users-db restaurants-db orders-db kafka rabbitmq

# 2. Copy the env template and adjust if needed:
cp .env.example .env

# 3. Run one service against your local Go toolchain (needs Go 1.23+):
go run ./services/user-service        # listens on :50051 by default
```

The default DSNs in [.env.example](../.env.example) point at the ports each Postgres
container exposes on `localhost` (`5432` users, `5433` restaurants, `5434` orders).
Look at each service's `internal/config` and `main.go` to see every variable it reads.

---

## 8. Troubleshooting

| Symptom | Likely cause & fix |
|---|---|
| `docker compose` fails immediately | Docker daemon isn't running. Start Docker Desktop / `sudo systemctl start docker`. |
| `port is already allocated` | Something else uses 8080/5432/9092/etc. Stop it, or change the host port in `docker-compose.yml`. |
| Demo step fails with connection refused | The stack isn't healthy yet — wait ~30s after `up` on first boot, then retry `./scripts/demo.sh`. |
| `jq: command not found` | Install jq (see Prerequisites). |
| Order status never advances in SSE | Check the order-service worker: `docker compose logs -f order-service`. Confirm Kafka & RabbitMQ are healthy in `make ps`. |
| Weird/stale data | `make down-volumes && make up` for a clean database. |
| Changed code but behavior is the same | You didn't rebuild. `docker compose up --build -d <service>`. |

To inspect everything at once: `make ps` shows container health; `make logs` tails all
services together (each line is prefixed with the service name).

---

## 9. Where to go next

1. **Understand the architecture** → top of the [README](../README.md) (diagrams of the
   system, the life of one order, and the clean-architecture layering inside a service).
2. **Read the code in the right order** → [LEARNING_PATH.md](LEARNING_PATH.md) walks you
   through the codebase layer by layer so you're never dropped in the middle.
3. **Understand auth** → [RBAC.md](RBAC.md) explains JWT, roles, and the two layers of
   authorization.
4. **Real-time + integrations** → [CUSTOMER_SUPPORT.md](CUSTOMER_SUPPORT.md) walks the
   WebSocket chat, SSE agent feed, and webhook patterns added for customer support.
5. **New to Go?** → [GO_FOR_NEWCOMERS.md](GO_FOR_NEWCOMERS.md) teaches the language using
   this exact codebase as the textbook.

Welcome aboard — once the demo streams those status updates, you've already touched
REST, JWT, gRPC, Kafka, RabbitMQ, and SSE in a single run. Now go read how it works.
</invoke>
