# DevOps Onboarding — From Laptop to Production

Welcome! This is the guide for someone who can run the app locally (see
[ONBOARDING.md](ONBOARDING.md)) and now wants to understand **how FoodDash is
built, shipped, scaled, and observed in the cloud** — even if you've never
touched Kubernetes before.

We go in four rungs, each one closer to production. Don't skip — every rung
reuses what the last one taught you.

```mermaid
flowchart LR
    A["Rung 1<br/>Docker Compose<br/>(your laptop)"] --> B["Rung 2<br/>Local Kubernetes<br/>(kind / minikube)"]
    B --> C["Rung 3<br/>Observability<br/>(metrics, logs, traces)"]
    C --> D["Rung 4<br/>Cloud (EKS / ECS / EC2)<br/>+ autoscaling + CI/CD"]
```

> **Mental model in one line:** we package each service as a **container image**,
> describe how to run it as **declarative YAML**, hand that YAML to **Kubernetes**
> which keeps it running and scales it, and wrap everything in **observability**
> (so we can see it) and **CI/CD** (so shipping is one `git push`).

---

## The 30-second glossary (read this first)

| Term | In one sentence | FoodDash example |
|---|---|---|
| **Image** | A frozen, runnable snapshot of a service + its deps | `fooddash/order-service:latest` |
| **Container** | A running instance of an image | one order-service process |
| **Pod** | Kubernetes' smallest unit — wraps one (or few) containers | one order-service pod |
| **ReplicaSet** | Keeps *N* identical pods alive | "always 2 gateways" |
| **Deployment** | Manages ReplicaSets + rolling updates | [api-gateway.yaml](../deploy/k8s/base/api-gateway.yaml) |
| **Service** | A stable internal DNS name + load balancer for pods | `order-service:50053` |
| **Ingress** | Routes outside HTTP traffic to a Service | [ingress.yaml](../deploy/k8s/base/ingress.yaml) |
| **ConfigMap / Secret** | Non-secret / secret config injected as env vars | [configmap.yaml](../deploy/k8s/base/configmap.yaml) |
| **HPA** | Autoscaler driven by CPU/memory | gateway scales on CPU |
| **KEDA** | Autoscaler driven by *events* (queue depth, lag) | order-service scales on RabbitMQ depth |
| **Probe** | Health check K8s runs on your pod | `/healthz`, `/readyz` |
| **Namespace** | A folder that groups resources | `fooddash`, `monitoring` |

Keep this table open. Every file below is just these nouns in YAML.

---

## Rung 1 — Containers & Compose (you already did this)

You ran `docker compose up`. That built one **image per service** (from each
`Dockerfile`) and ran them together. Two things to internalize:

1. **The Dockerfile is a multi-stage build.** Stage 1 (`golang:1.25`) compiles a
   static binary; stage 2 (`alpine`) copies just that binary in. Result: a tiny,
   secure image with no build tools or source inside. Look at
   [services/user-service/Dockerfile](../services/user-service/Dockerfile).
2. **Compose is "Kubernetes for one machine."** `docker-compose.yml` already
   declares services, env, dependencies, health checks. Kubernetes is the same
   ideas, but across many machines and with autoscaling/self-healing. Everything
   you learn next maps back to a Compose concept you've seen.

**Why move past Compose?** Compose can't: run across many nodes, self-heal a dead
node, autoscale on a queue, do zero-downtime rollouts, or give you one place to
manage secrets/observability. That's Kubernetes' job.

---

## Rung 2 — Run it on local Kubernetes (kind)

You don't need the cloud to learn Kubernetes. `kind` runs a real cluster inside
Docker.

```bash
# 1. Install kind + kubectl (one-time). https://kind.sigs.k8s.io
kind create cluster --name fooddash

# 2. Build the images and load them into the cluster (kind can't pull local tags).
for s in api-gateway user-service restaurant-service order-service notification-service; do
  case $s in
    api-gateway) df=api-gateway/Dockerfile ;;
    *)           df=services/$s/Dockerfile ;;
  esac
  docker build -f $df -t fooddash/$s:dev .
  kind load docker-image fooddash/$s:dev --name fooddash
done

# 3. Install the platform add-ons the manifests expect.
helm repo add ingress-nginx https://kubernetes.github.io/ingress-nginx
helm install ingress-nginx ingress-nginx/ingress-nginx -n ingress-nginx --create-namespace
helm repo add kedacore https://kedacore.github.io/charts
helm install keda kedacore/keda -n keda --create-namespace

# 4. Bring up the stateful infra (Postgres x3, Kafka, RabbitMQ).
#    See deploy/k8s/infra/README.md (Helm one-liners).

# 5. Create the secret (never commit the real one), then deploy the app.
kubectl create namespace fooddash
kubectl apply -f deploy/k8s/base/secret.example.yaml   # demo values only
kubectl apply -k deploy/k8s/overlays/dev

# 6. Watch it converge.
kubectl -n fooddash get pods -w
```

Now poke the same demo from [ONBOARDING.md](ONBOARDING.md), but against the
cluster:

```bash
kubectl -n fooddash port-forward svc/api-gateway 8080:8080
./scripts/demo.sh      # hits localhost:8080 → into the cluster
```

**What just happened, mapped to the glossary:** `kubectl apply -k` rendered the
[Kustomize overlay](../deploy/k8s/overlays/dev) into a pile of YAML and sent it to
the cluster. Kubernetes created Deployments → ReplicaSets → Pods, gave each a
Service, and the Ingress exposed the gateway. The probes (`/readyz`) gate traffic
until each pod is wired. Read [KUBERNETES_GUIDE.md](KUBERNETES_GUIDE.md) now — it
walks every resource type using these exact files.

### See autoscaling for real

```bash
# Watch KEDA add order-service pods as the RabbitMQ queue grows:
kubectl -n fooddash get scaledobject,hpa,pods -w
# In another terminal, fire many orders (loop the demo) and watch replicas climb.
```

---

## Rung 3 — Observability (you can't operate what you can't see)

Before the cloud, learn to *see*. Install the stack (one-time) from
[deploy/observability/README.md](../deploy/observability/README.md): Prometheus +
Grafana (metrics), Loki (logs), Tempo + OTel Collector (traces).

Every FoodDash service already:
- exposes **Prometheus metrics** at `:9100/metrics` (request rate, latency,
  gRPC error codes, Go runtime) — see [pkg/observability](../pkg/observability/observability.go);
- writes **structured JSON logs** that Loki indexes by `service`/`level`;
- runs **liveness/readiness probes** Kubernetes uses to self-heal and route.

Open Grafana and watch the demo's metrics, logs, and (once tracing is enabled) the
full REST→gRPC→Kafka→SSE trace of one order. Details + the tracing how-to:
[OBSERVABILITY.md](OBSERVABILITY.md).

---

## Rung 4 — The cloud (EKS / ECS / EC2) + CI/CD

Now the same manifests go to a real cluster.

- **Provision** an EKS cluster with the Terraform skeleton in
  [deploy/terraform](../deploy/terraform/README.md) (`terraform apply`).
- **Deploy** with the *prod* overlay (`kubectl apply -k deploy/k8s/overlays/prod`)
  — more replicas, real hostname, TLS.
- **Automate** it: every push to `main` triggers [CI](../.github/workflows/ci.yml)
  (build/vet/test + manifest validation) and [CD](../.github/workflows/cd.yml)
  (build & push 5 images to a registry, then roll them out). A
  [`Jenkinsfile`](../Jenkinsfile) runs the same pipeline if your org uses Jenkins
  instead of GitHub Actions.
- **EKS vs ECS vs EC2**: which to pick and how each differs is in
  [DEPLOYMENT.md](DEPLOYMENT.md).

The beauty: **Rungs 2–4 use the same YAML.** Local kind and production EKS run the
identical Kustomize base; only the overlay (replicas, host, image tags) differs.
That's the whole point of declarative infra.

---

## How the pieces fit (one diagram)

```mermaid
flowchart TB
    DEV["git push"] --> CI["GitHub Actions CI<br/>build · vet · test · kustomize validate"]
    CI --> CD["CD: build 5 images → registry<br/>kustomize set image → kubectl apply"]
    CD --> K8S

    subgraph K8S["Kubernetes cluster (EKS)"]
        ING["Ingress (nginx)"] --> GW["api-gateway Deployment + HPA"]
        GW --> US["user-service"]
        GW --> RS["restaurant-service"]
        GW --> OS["order-service (KEDA: RabbitMQ depth)"]
        OS --> NS["notification-service (KEDA: Kafka lag)"]
    end

    K8S -. /metrics .-> PROM["Prometheus"]
    K8S -. stdout JSON .-> LOKI["Loki"]
    K8S -. OTLP spans .-> TEMPO["Tempo"]
    PROM --> GRAF["Grafana"]
    LOKI --> GRAF
    TEMPO --> GRAF
```

---

## Your first week checklist

- [ ] Run the app on **kind** and complete `scripts/demo.sh` through a port-forward.
- [ ] Read [KUBERNETES_GUIDE.md](KUBERNETES_GUIDE.md) with the `deploy/k8s/base` files open.
- [ ] Trigger **KEDA** scaling by flooding orders; watch `kubectl get scaledobject,pods -w`.
- [ ] Install the observability stack; find the demo's request-rate panel and order-service logs in Grafana.
- [ ] Do a **rolling update**: change a log line, rebuild, `kind load`, `kubectl rollout restart`, watch zero-downtime.
- [ ] Read [DEPLOYMENT.md](DEPLOYMENT.md) and [OBSERVABILITY.md](OBSERVABILITY.md) end to end.
- [ ] Trace one order across services in Tempo (after enabling tracing).

When you can explain *why order-service uses KEDA but api-gateway uses an HPA*,
you've understood the core of this project's DevOps story. Next stop:
[KUBERNETES_GUIDE.md](KUBERNETES_GUIDE.md).
