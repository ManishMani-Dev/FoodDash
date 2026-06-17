# Authentication & RBAC

## How auth flows through the system

```mermaid
sequenceDiagram
    participant C as Client
    participant GW as API Gateway
    participant US as User Service
    C->>GW: POST /auth/signup or /auth/login
    GW->>US: gRPC Signup/Login
    US->>US: bcrypt hash/verify, then sign JWT (HS256)
    US-->>GW: { token, user }
    GW-->>C: token
    Note over C: client stores token, sends it as<br/>Authorization: Bearer <token>
    C->>GW: GET /orders (Bearer token)
    GW->>GW: RequireAuth verifies JWT → claims{uid, role}
    GW->>GW: RequireRole(customer) checks claims.role
    GW->>US: (proceeds if allowed)
```

## The token

A signed JWT (HS256) carrying:

```json
{ "uid": "<user-uuid>", "role": "customer", "sub": "<uuid>", "exp": ..., "iss": "fooddash" }
```

The **same `JWT_SECRET`** is configured on both `user-service` (issuer) and `api-gateway` (verifier) via Docker Compose env. The shared claim shape lives in `pkg/auth/jwt.go` so issuer and verifier can never drift apart. In production you'd move to RS256 with a public/private key pair (gateway only needs the public key) and a rotating JWKS endpoint.

## Roles & route policy

The authoritative policy is `api-gateway/internal/handler/router.go`. Summary:

| Route | Method | Required role |
|---|---|---|
| `/auth/signup`, `/auth/login` | POST | public |
| `/restaurants`, `/restaurants/{id}/menu` | GET | any authenticated |
| `/orders` | POST, GET | customer |
| `/orders/{id}`, `/orders/{id}/stream`, `/orders/{id}/track` | GET | customer (owner-checked) |
| `/restaurants/{id}/menu` | POST | restaurant |
| `/orders/{id}/status` | PATCH | restaurant |
| `/driver/orders/{id}/location` | GET (WS) | driver |
| `/driver/orders/{id}/status` | PATCH | driver |
| `/admin/orders/{id}/status` | PATCH | admin |
| `/support/tickets` | POST | customer |
| `/support/tickets`, `/support/tickets/{id}` | GET | customer (own) / support / admin |
| `/support/tickets/{id}/messages` | POST | customer (owner) / support / admin |
| `/support/tickets/{id}/chat` | GET (WS) | customer (owner) / support / admin |
| `/support/tickets/{id}/close` | PATCH | support / admin |
| `/support/agent/feed` | GET (SSE) | support / admin |
| `/support/webhooks`, `/support/webhooks/{id}` | POST/GET/DELETE | support / admin |

The **`support`** role (customer-support agent) was added for the support subsystem — see [CUSTOMER_SUPPORT.md](CUSTOMER_SUPPORT.md). Like `admin`, support agents would be provisioned out-of-band in production; the demo allows `support` self-signup only so it stays runnable.

## Two layers of authorization

1. **Role-level (coarse):** `RequireRole(...)` middleware on the route — "is this role allowed to call this endpoint at all?"
2. **Resource-level (fine):** inside handlers/services — "does THIS order belong to THIS customer?" See `GetOrder` in `order_handler.go`, which rejects a customer reading someone else's order even though their role is allowed to read orders generally. The support subsystem applies the same split: `canAccessTicket` in `support_handler.go` lets agents reach any ticket but restricts a customer to their own — including before a WebSocket chat upgrade.

This two-layer split is the standard production pattern. Coarse checks at the edge fail fast and cheap; fine checks near the data are the only place that can see ownership.

## Security choices worth noting in the code

- **Passwords:** bcrypt cost 12, never stored or logged in plaintext.
- **Login error:** identical message for "unknown email" and "wrong password" — don't leak which accounts exist.
- **`admin` role** is not self-assignable through signup (`validRole` in `user_service.go`); you'd grant it out-of-band.
- **`alg` pinning:** the verifier rejects any token not signed with HMAC, blocking `alg=none` and algorithm-confusion attacks (`pkg/auth/jwt.go`).
- **User identity from the token, not the body:** `PlaceOrder` takes `user_id` from JWT claims, so a client can't place an order as someone else.
