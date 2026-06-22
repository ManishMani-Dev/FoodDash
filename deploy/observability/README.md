# Observability stack — metrics, logs, traces

The three pillars, one Grafana to view them all:

| Pillar | Tool | Source in fooddash |
|---|---|---|
| **Metrics** | Prometheus (+ Grafana) | `/metrics` on each pod's `:9100` (pkg/observability), scraped via the ServiceMonitor |
| **Logs** | Loki (+ Promtail) | structured JSON logs on stdout (pkg/logger) |
| **Traces** | Tempo (← OTel Collector) | OTLP spans (see "Enabling tracing" below) |

## Install (in this order)

```bash
# 1. Prometheus + Grafana + Operator (creates the `monitoring` namespace).
helm repo add prometheus-community https://prometheus-community.github.io/helm-charts
helm install kube-prometheus-stack prometheus-community/kube-prometheus-stack \
  -n monitoring --create-namespace -f kube-prometheus-stack.values.yaml

# 2. Loki + Promtail (logs).
helm repo add grafana https://grafana.github.io/helm-charts
helm install loki grafana/loki-stack -n monitoring -f loki-stack.values.yaml

# 3. Tempo (traces) + the OTel Collector that feeds it.
helm install tempo grafana/tempo -n monitoring -f tempo.values.yaml
kubectl apply -f otel-collector.yaml

# 4. (Optional) import the fooddash dashboard into Grafana.
#    Grafana → Dashboards → Import → upload grafana-dashboards/fooddash-overview.json
```

## Open Grafana

```bash
kubectl -n monitoring port-forward svc/kube-prometheus-stack-grafana 3000:80
# http://localhost:3000  (admin / admin — change it)
```

From one Grafana you can now: chart request rate/latency (Prometheus), read
`{app="order-service"}` logs (Loki), and open a trace and jump to its logs (Tempo).

## What's already wired vs. what you enable

- **Metrics + logs: working out of the box.** Every service exposes `/metrics`
  and logs JSON; the ServiceMonitor and Promtail pick them up automatically.
- **Tracing: wired in, end to end.** The services emit OTLP spans (gRPC via
  otelgrpc, HTTP via otelhttp, DB via otelpgx, and Kafka/RabbitMQ via trace
  context injected into message headers). One order is a single trace across all
  of them. It's env-gated by `OTEL_EXPORTER_OTLP_ENDPOINT` (set in the ConfigMap;
  empty = off). How the trace id survives each hop is in
  [`../../docs/OBSERVABILITY.md`](../../docs/OBSERVABILITY.md).

## The SSE/replica caveat

`notification-service`'s SSE hub is in-memory per-pod. Metrics/logs/traces are
per-pod and aggregate fine, but a browser only receives events from the pod it's
connected to. For multi-replica SSE you need shared pub/sub (e.g. Redis) — noted
in [`../../docs/DEPLOYMENT.md`](../../docs/DEPLOYMENT.md).
