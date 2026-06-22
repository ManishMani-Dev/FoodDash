# Observability Guide — Metrics, Logs, Traces

"Observability" = being able to answer *"what is the system doing, and why?"* from
the outside. FoodDash ships the three pillars. This guide shows what's already
wired, how to read it, and how to finish the tracing integration.

```mermaid
flowchart LR
    subgraph svc["each fooddash pod"]
        M["/metrics :9100"]
        L["JSON logs → stdout"]
        T["OTLP spans"]
    end
    M --> P["Prometheus"] --> G["Grafana"]
    L --> PT["Promtail"] --> LO["Loki"] --> G
    T --> OC["OTel Collector"] --> TE["Tempo"] --> G
```

Install everything: [deploy/observability/README.md](../deploy/observability/README.md).

---

## 1. Metrics (Prometheus + Grafana) — working out of the box

Every service exposes Prometheus metrics at `:9100/metrics` via
[pkg/observability](../pkg/observability/observability.go). You get:

| Metric | Type | Meaning |
|---|---|---|
| `fooddash_http_requests_total{service,method,code}` | counter | HTTP requests handled |
| `fooddash_http_request_duration_seconds` | histogram | HTTP latency |
| `fooddash_grpc_requests_total{service,grpc_method,code}` | counter | gRPC calls handled |
| `fooddash_grpc_request_duration_seconds` | histogram | gRPC latency |
| `go_*`, `process_*` | — | Go runtime + process metrics (free from client_golang) |

The [ServiceMonitor](../deploy/k8s/base/servicemonitor.yaml) makes Prometheus
scrape these automatically. Useful **PromQL** to paste into Grafana → Explore:

```promql
# Request rate per service (req/s)
sum by (service) (rate(fooddash_http_requests_total[5m]))

# p95 HTTP latency per service
histogram_quantile(0.95, sum by (service, le) (rate(fooddash_http_request_duration_seconds_bucket[5m])))

# gRPC error rate (anything not OK)
sum by (service, code) (rate(fooddash_grpc_requests_total{code!="OK"}[5m]))

# Saturation: is a service near its CPU limit? (drives the HPA)
sum by (pod) (rate(container_cpu_usage_seconds_total{namespace="fooddash"}[5m]))
```

A ready-made dashboard is in
[deploy/observability/grafana-dashboards/fooddash-overview.json](../deploy/observability/grafana-dashboards/fooddash-overview.json)
— import it in Grafana.

**The four golden signals**, here: *latency* (the histogram), *traffic* (the
counters), *errors* (`code!="OK"` / HTTP 5xx), *saturation* (CPU/mem + queue depth
exported by KEDA).

---

## 2. Logs (Loki + Promtail) — working out of the box

Services log **structured JSON** via [pkg/logger](../pkg/logger/logger.go), e.g.
`{"service":"order-service","level":"INFO","msg":"assigning driver","order_id":"..."}`.
Promtail tails every pod's stdout and ships to Loki, parsing those JSON fields into
labels. Query with **LogQL** in Grafana → Explore:

```logql
{namespace="fooddash", app_kubernetes_io_name="order-service"}        # one service
{namespace="fooddash"} | json | level="ERROR"                          # all errors
{namespace="fooddash"} | json | order_id="<id>"                        # one order's logs
sum by (service) (rate({namespace="fooddash"} | json | level="ERROR" [5m]))  # error log rate
```

Because metrics and logs share `service`/labels, you can pivot from a spiking
error-rate panel straight to the matching error logs.

---

## 3. Traces (Tempo + OTel Collector) — wired in, end to end

Distributed tracing is **implemented**, not just a backend you point at. One
`POST /orders` produces **a single trace with one trace id** that flows through
every transport — REST → gRPC → Postgres → Kafka → RabbitMQ → back to Kafka — and
shows up in Grafana → Tempo as one waterfall. It's **env-gated**: set
`OTEL_EXPORTER_OTLP_ENDPOINT` (the ConfigMap already does) to turn it on; leave it
empty and every hook below is a no-op (so local `docker compose` runs need nothing).

### What's instrumented, and how the trace id survives each hop

| Hop | Mechanism | Code |
|---|---|---|
| Browser → api-gateway (HTTP) | `otelhttp` creates the root span | [api-gateway/main.go](../api-gateway/main.go) |
| gateway → user/restaurant/order (gRPC) | `otelgrpc` injects W3C `traceparent` into gRPC metadata | [client/clients.go](../api-gateway/internal/client/clients.go) + each service's `grpc.NewServer` |
| order → restaurant (gRPC) | same `otelgrpc` client/server | [order-service/main.go](../services/order-service/main.go) |
| service → Postgres | `otelpgx` tracer on the pool → a span per query | [config.OpenPostgres](../services/order-service/internal/config/config.go) |
| order → **Kafka** → notification | **custom header carrier** injects `traceparent` into the Kafka message headers on publish, extracts it on consume | [pkg/kafkabus](../pkg/kafkabus/kafkabus.go) |
| order → **RabbitMQ** → workers | **custom header carrier** over the AMQP header table, inject on publish / extract on consume | [pkg/rabbitmq](../pkg/rabbitmq/rabbitmq.go) |

The async hops are the interesting part. A message broker doesn't carry context
for you — so the bus wrappers use the global OTel propagator to **inject** the W3C
trace context into the message **headers** when publishing and **extract** it when
consuming, then start the consumer span as a child of the producer's. The
order-service worker threads that extracted context into `UpdateStatus`, so the
`order.status_changed` events it publishes stay on the **same** trace — meaning the
customer's live SSE update traces all the way back to the original `POST /orders`.

```mermaid
flowchart LR
    A["POST /orders<br/>(otelhttp root span)"] --> B["order-service<br/>(otelgrpc)"]
    B --> C["restaurant-service<br/>(otelgrpc)"]
    B --> D["orders-db<br/>(otelpgx span)"]
    B --> E["Kafka order.placed<br/>(traceparent in headers)"]
    B --> F["RabbitMQ driver.assign<br/>(traceparent in headers)"]
    F --> G["worker → UpdateStatus"]
    G --> H["Kafka order.status_changed"]
    E --> I["notification-service<br/>(extract → same trace)"]
    H --> I
```

### Turn it on / off

```yaml
# deploy/k8s/base/configmap.yaml (already set):
OTEL_EXPORTER_OTLP_ENDPOINT: "otel-collector.monitoring:4317"   # empty string = tracing off
```

The tracer setup lives in [pkg/observability/tracing.go](../pkg/observability/tracing.go)
(`StartTracing`), called from every `main.go`. It sets the W3C `TraceContext`
propagator globally — which is exactly what the gRPC/HTTP instrumentations and the
Kafka/RabbitMQ carriers use to move the trace id around.

### View it

Grafana → Explore → **Tempo**, search recent traces, open one order. You'll see the
gateway span, the gRPC children, the DB query spans, and the Kafka/RabbitMQ
produce/consume spans all under one trace id. Because the Tempo datasource has
`tracesToLogsV2` configured
([values](../deploy/observability/kube-prometheus-stack.values.yaml)), you can jump
from any span straight to its Loki logs.

> **Why a Collector in the middle?** Services speak generic OTLP to one address;
> the Collector batches and routes to whatever backend you run. Swap Tempo for
> Jaeger or AWS X-Ray by editing only [otel-collector.yaml](../deploy/observability/otel-collector.yaml).

---

## Alerts (next step)

The Prometheus Operator reads `PrometheusRule` CRDs. A starter rule:

```yaml
apiVersion: monitoring.coreos.com/v1
kind: PrometheusRule
metadata: { name: fooddash-alerts, namespace: fooddash, labels: { release: kube-prometheus-stack } }
spec:
  groups:
    - name: fooddash
      rules:
        - alert: HighGrpcErrorRate
          expr: sum by (service) (rate(fooddash_grpc_requests_total{code!="OK"}[5m])) > 1
          for: 5m
          labels: { severity: warning }
          annotations: { summary: "{{ $labels.service }} gRPC error rate elevated" }
        - alert: PodNotReady
          expr: kube_pod_container_status_ready{namespace="fooddash"} == 0
          for: 10m
          labels: { severity: critical }
```

Route alerts to Slack/PagerDuty via Alertmanager (configured in the
kube-prometheus-stack values).

---

## What you can answer now

- *Is it up?* → readiness probes + `PodNotReady` alert.
- *Is it fast?* → latency histograms / p95 panels.
- *Is it failing?* → error-rate metrics + Loki error logs.
- *Is it keeping up?* → KEDA queue-depth/lag + CPU saturation.
- *Why is this one request slow?* → its trace in Tempo (after step 3).

Back to [DEVOPS_ONBOARDING.md](DEVOPS_ONBOARDING.md) · concepts in
[KUBERNETES_GUIDE.md](KUBERNETES_GUIDE.md) · shipping in [DEPLOYMENT.md](DEPLOYMENT.md).
