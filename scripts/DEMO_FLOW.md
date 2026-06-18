# `demo.sh` — Flow & Sequence

What [`demo.sh`](demo.sh) executes, end to end. It signs up a customer + a restaurant
owner, browses, proves RBAC, places an order, and then watches the order march through
its lifecycle **live over SSE** while a background RabbitMQ worker drives the transitions.

**Transports in play:** REST (shell→gateway) · gRPC (gateway→services, order→restaurant) ·
Kafka (`order.placed`, `order.status_changed`) · RabbitMQ (`driver.assign`, `notify.send`) ·
SSE (status→browser). JWT+RBAC guards every step.

---

## High-level flow

```mermaid
flowchart TD
    A["1-2. auth(): signup, or login if the account exists<br/>returns customer + restaurant JWTs"] --> B["3. GET /restaurants?city=Kolkata"]
    B --> C["4. GET /restaurants/{id}/menu"]
    C --> D{"5. RBAC: customer tries to POST a menu item"}
    D -->|RequireRole restaurant fails| D2["403 Forbidden"]
    D2 --> E["6. POST /orders as customer"]
    E --> F["order-service: price via gRPC,<br/>persist PLACED, publish Kafka order.placed,<br/>enqueue RabbitMQ driver.assign"]
    F --> G["7. GET /orders/{id}/stream over SSE"]
    G --> H["background worker advances<br/>ACCEPTED, COOKING, ON_THE_WAY, DELIVERED<br/>each step streamed to the customer"]
    H --> I["8. GET /orders/{id} shows final DELIVERED"]
```

---

## Detailed sequence

```mermaid
sequenceDiagram
    autonumber
    participant SH as demo.sh
    participant GW as API Gateway
    participant US as user-service
    participant RS as restaurant-service
    participant OS as order-service
    participant DB as orders-db
    participant K as Kafka
    participant MQ as RabbitMQ
    participant NS as notification-service

    Note over SH,US: Steps 1-2  auth() for customer, then restaurant owner
    SH->>GW: POST /auth/signup  email, password, name, role
    GW->>US: gRPC Signup
    US->>US: validate role, bcrypt-hash password
    US->>US: INSERT user, sign JWT HS256 with uid and role
    alt email already registered (re-run)
        US-->>GW: gRPC AlreadyExists
        GW-->>SH: 409 error
        SH->>GW: POST /auth/login  email, password
        GW->>US: gRPC Login
        US->>US: load user, bcrypt-compare, sign JWT
        US-->>GW: token and user
    else new account
        US-->>GW: token and user
    end
    GW-->>SH: token

    Note over SH,RS: Steps 3-4  browse (any authenticated role)
    SH->>GW: GET /restaurants?city=Kolkata  Bearer customer
    GW->>GW: RequireAuth verifies JWT signature and expiry
    GW->>RS: gRPC ListRestaurants city Kolkata
    RS->>RS: SELECT from restaurants-db
    RS-->>GW: restaurants list
    GW-->>SH: 200 id and name per restaurant
    SH->>GW: GET /restaurants/{id}/menu
    GW->>RS: gRPC GetMenu restaurantId
    RS->>RS: SELECT menu_items
    RS-->>GW: items list
    GW-->>SH: 200 items with price_cents and available

    Note over SH,GW: Step 5  RBAC denial, fails fast at the edge
    SH->>GW: POST /restaurants/{id}/menu  Bearer customer
    GW->>GW: RequireAuth ok, then RequireRole restaurant
    GW->>GW: role customer is not allowed
    GW-->>SH: 403 Forbidden, restaurant-service never called

    Note over SH,MQ: Step 6  place order, one call exercises every pattern
    SH->>GW: POST /orders  restaurant_id and lines, Bearer customer
    GW->>GW: RequireRole customer, read user_id from JWT claims
    GW->>OS: gRPC PlaceOrder userId, restaurantId, lines
    OS->>RS: gRPC GetMenuItems itemIds
    RS-->>OS: items with authoritative price and availability
    OS->>OS: reject if any item is missing or unavailable
    OS->>OS: compute total server-side, build order status PLACED
    OS->>DB: INSERT order in a transaction
    DB-->>OS: committed
    OS->>K: publish order.placed keyed by orderId
    OS->>MQ: enqueue driver.assign with orderId and restaurantId
    OS-->>GW: order id, status PLACED, total_cents
    GW-->>SH: 201 order id

    Note over SH,NS: Step 7  live status over SSE while a worker drives transitions
    SH->>GW: GET /orders/{id}/stream  SSE, Bearer customer
    GW->>GW: authenticate, set Content-Type text/event-stream
    GW->>NS: GET /sse/orders/{id}  gateway proxies upstream
    NS->>NS: Subscribe orderId on the SSE hub
    NS-->>GW: open stream, comment subscribed
    GW-->>SH: SSE comment subscribed

    par RabbitMQ driver-assign worker
        MQ-->>OS: deliver driver.assign
        loop status in ACCEPTED, COOKING, ON_THE_WAY, DELIVERED
            OS->>OS: sleep 2 to 3 seconds
            OS->>OS: UpdateStatus checks CanTransition
            OS->>DB: UPDATE order status
            OS->>K: publish order.status_changed
            OS->>MQ: enqueue notify.send email task
            K-->>NS: consume order.status_changed
            NS->>NS: Broadcast to subscribers of orderId
            NS-->>GW: SSE event status
            GW-->>SH: SSE frame, customer sees the new status
        end
        OS->>MQ: ack driver.assign
    and RabbitMQ notify worker
        MQ-->>OS: deliver notify.send
        OS->>OS: send email or SMS, logged in the demo
        OS->>MQ: ack notify.send
    end

    Note over SH,DB: Step 8  final state
    SH->>GW: GET /orders/{id}  Bearer customer
    GW->>OS: gRPC GetOrder orderId
    OS->>DB: SELECT order
    OS-->>GW: order status DELIVERED
    GW-->>SH: 200 final order
```

---

## Step → script line → what happens

| Step | `demo.sh` | Call | Behind the gateway |
|---|---|---|---|
| 1–2 | `auth()` L12–35 | `POST /auth/signup` (→ `/auth/login` on conflict) | gRPC `Signup`/`Login` → bcrypt + JWT |
| 3 | L37–38 | `GET /restaurants?city=Kolkata` | gRPC `ListRestaurants` → restaurants-db |
| 4 | L42–44 | `GET /restaurants/{id}/menu` | gRPC `GetMenu` → restaurants-db |
| 5 | L49–53 | `POST /restaurants/{id}/menu` as customer | `RequireRole(restaurant)` → **403**, short-circuits |
| 6 | L55–61 | `POST /orders` | gRPC `PlaceOrder` → gRPC price lookup → persist → Kafka `order.placed` → RabbitMQ `driver.assign` |
| 7 | L63–65 | `GET /orders/{id}/stream` (SSE) | proxied to notification-service; worker drives ACCEPTED→…→DELIVERED, each a Kafka event → SSE |
| 8 | L68–69 | `GET /orders/{id}` | gRPC `GetOrder` → final state |

**Prereqs:** the stack must be up — api-gateway, user/restaurant/order/notification services,
their Postgres DBs, Kafka, RabbitMQ. See [SUPPORT_DEMO_FLOW.md](SUPPORT_DEMO_FLOW.md) for the
support script, and [../README.md](../README.md) for the architecture.
