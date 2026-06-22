# Kubernetes Guide — Every Resource, Explained with FoodDash

A from-scratch tour of Kubernetes for someone new to it, using **this repo's
actual manifests** as the textbook. Read it with [deploy/k8s/base/](../deploy/k8s/base/)
open. Pairs with [DEVOPS_ONBOARDING.md](DEVOPS_ONBOARDING.md) (the journey) — this
one is the reference.

## The one idea behind Kubernetes

You declare the **desired state** ("I want 2 gateway pods, version X, reachable on
port 8080"). Kubernetes' controllers continuously make the **actual state** match.
Pod died? It makes a new one. Node vanished? It reschedules. You almost never run
imperative commands; you edit YAML and `kubectl apply`.

```mermaid
flowchart LR
    Y["your YAML<br/>(desired state)"] --> API["kube-apiserver"]
    API --> C["controllers reconcile"]
    C --> N["actual pods on nodes"]
    N -. "drift? heal it" .-> C
```

---

## 1. Namespace — a folder for resources

[namespace.yaml](../deploy/k8s/base/namespace.yaml) creates `fooddash`. Everything
the app owns lives there; the observability stack lives in `monitoring`. Namespaces
give you scoping for names, quotas, RBAC, and NetworkPolicies.

```bash
kubectl get ns
kubectl -n fooddash get all
```

## 2. Pod — the smallest unit

A Pod wraps one running container (sometimes a few that must share a network/disk).
You rarely create Pods directly — a Deployment does it for you. Each FoodDash pod
runs one service container, exposing its main port (e.g. gRPC `50053`) **plus** a
telemetry port `9100` for `/metrics` + health probes.

## 3. Deployment & ReplicaSet — keep N copies running

This is the workhorse. A **Deployment** ([api-gateway.yaml](../deploy/k8s/base/api-gateway.yaml))
describes a pod template + how many replicas. It creates a **ReplicaSet** that
ensures exactly that many pods exist. Change the image and the Deployment does a
**rolling update**: new ReplicaSet up, old one down, gradually.

```yaml
spec:
  replicas: 2                 # ReplicaSet keeps 2 pods alive
  strategy:
    rollingUpdate:
      maxUnavailable: 0       # never drop below 2 during a deploy → zero downtime
      maxSurge: 1             # may temporarily run a 3rd while rolling
  template:
    spec:
      containers: [ ... ]     # the pod blueprint
```

> **Deployment → ReplicaSet → Pod** is a chain of controllers. You manage the
> Deployment; it manages the rest. `kubectl -n fooddash get deploy,rs,pods`.

## 4. Probes — how Kubernetes knows a pod is healthy

Every FoodDash pod declares two probes against the telemetry port:

```yaml
livenessProbe:  { httpGet: { path: /healthz, port: telemetry } }  # wedged? restart it
readinessProbe: { httpGet: { path: /readyz,  port: telemetry } }  # ready? send traffic
```

- **Liveness** fails → Kubernetes **restarts** the container.
- **Readiness** fails → Kubernetes **stops routing** to it (but leaves it running).

Our code backs these honestly: [pkg/observability](../pkg/observability/observability.go)
returns `/readyz` = 503 until the service finished wiring (`SetReady(true)`), and
flips it back to 503 on shutdown so the pod drains before it dies.

## 5. Service — a stable address for a moving target

Pods are cattle: they come and go with random IPs. A **Service** gives a stable
DNS name + virtual IP that load-balances across the current pods.

```yaml
kind: Service
metadata: { name: order-service }
spec:
  selector: { app.kubernetes.io/name: order-service }   # which pods to target
  ports: [ { port: 50053, targetPort: grpc } ]
```

Now anything in the namespace dials `order-service:50053` and Kubernetes routes it
to a healthy pod. This is exactly what [configmap.yaml](../deploy/k8s/base/configmap.yaml)
puts in `ORDER_GRPC_ADDR` — **Kubernetes DNS replaces hardcoded IPs.**

## 6. ConfigMap & Secret — inject configuration

12-factor: config comes from the environment, not the image.

- [ConfigMap](../deploy/k8s/base/configmap.yaml): non-secret values (service
  addresses, broker URLs) → mounted as env via `envFrom`.
- [Secret](../deploy/k8s/base/secret.example.yaml): sensitive values (JWT secret,
  DB URLs) → mounted via `secretKeyRef`. **Never commit real secrets**; create them
  from the CLI or an external secrets manager.

```yaml
env:
  - name: JWT_SECRET
    valueFrom: { secretKeyRef: { name: fooddash-secrets, key: JWT_SECRET } }
```

The same `JWT_SECRET` flows to user-service (issuer) and api-gateway (verifier) —
which is why one Secret feeds both.

## 7. Ingress — let the outside world in

A **Service** is internal. An **Ingress** ([ingress.yaml](../deploy/k8s/base/ingress.yaml))
plus an ingress controller (nginx) exposes ONE service — the gateway — over real
HTTP(S). Our annotations matter for this app:

```yaml
nginx.ingress.kubernetes.io/proxy-read-timeout: "3600"   # don't cut SSE/WebSocket
nginx.ingress.kubernetes.io/proxy-buffering: "off"       # stream SSE frames live
nginx.ingress.kubernetes.io/upstream-hash-by: "$remote_addr"  # sticky → in-memory hubs
```

Without these, the long-lived SSE (`/orders/{id}/stream`) and WebSocket
(`/support/tickets/{id}/chat`) connections would be buffered or dropped.

## 8. HorizontalPodAutoscaler (HPA) — scale on CPU

The gateway/user/restaurant services scale on CPU:

```yaml
kind: HorizontalPodAutoscaler
spec:
  scaleTargetRef: { kind: Deployment, name: api-gateway }
  minReplicas: 2
  maxReplicas: 10
  metrics:
    - type: Resource
      resource: { name: cpu, target: { type: Utilization, averageUtilization: 70 } }
```

Above ~70% average CPU it adds pods; below, it removes them (after a stabilization
window so it doesn't flap). Great for **request-bound** services.

## 9. KEDA — scale on events (the key one for message-driven services)

CPU is the *wrong* signal for a worker waiting on a queue: 1000 messages can be
backed up while CPU looks idle. **KEDA** scales on the backlog itself.
[keda.yaml](../deploy/k8s/base/keda.yaml):

```yaml
kind: ScaledObject
spec:
  scaleTargetRef: { name: order-service }
  minReplicaCount: 1
  maxReplicaCount: 20
  triggers:
    - type: rabbitmq                 # scale on RabbitMQ queue DEPTH
      metadata: { queueName: driver.assign, mode: QueueLength, value: "5" }
      authenticationRef: { name: rabbitmq-auth }
    - type: kafka                    # (notification-service) scale on Kafka LAG
      metadata: { topic: order.status_changed, lagThreshold: "50" }
```

KEDA reads the broker, computes how many pods are needed, and drives a managed HPA
under the hood. A flood of orders → more order-service pods consuming
`driver.assign` in parallel → queue drains → scale back to 1. **This is the
canonical pattern for queue/stream-driven microservices**, and exactly what the
project demonstrates.

> **HPA vs KEDA, the rule:** request-bound + stateless → HPA on CPU. Event/queue
> driven → KEDA on backlog. FoodDash uses both, deliberately.

## 10. PodDisruptionBudget — stay up during maintenance

[pdb.yaml](../deploy/k8s/base/pdb.yaml) says "keep ≥1 pod of each service during
*voluntary* disruptions" (node drains, upgrades). It lets ops do maintenance
without taking your service to zero.

## 11. NetworkPolicy — zero-trust networking

[networkpolicy.yaml](../deploy/k8s/base/networkpolicy.yaml) default-denies ingress,
then allows only what's needed: nginx→gateway, internal pods→backend ports,
Prometheus→telemetry port. A compromised pod can't freely talk to everything.

## 12. ServiceMonitor — tell Prometheus what to scrape

[servicemonitor.yaml](../deploy/k8s/base/servicemonitor.yaml) is a CRD from the
Prometheus Operator. It says "scrape `/metrics` on the `telemetry` port of every
fooddash Service every 15s." The Operator converts it into live scrape config — no
manual Prometheus editing.

---

## Kustomize — base + overlays (no templating)

Rather than copy-paste YAML per environment, we keep one **base** and small
**overlays** that patch it.

```
deploy/k8s/
├── base/            # environment-agnostic truth (all the files above)
└── overlays/
    ├── dev/         # replicas=1, :dev images, *.local host
    └── prod/        # replicas↑, real host + TLS, registry images
```

```bash
kubectl kustomize deploy/k8s/overlays/dev    # render to stdout (what CI validates)
kubectl apply   -k deploy/k8s/overlays/dev    # render + apply
```

The [dev overlay](../deploy/k8s/overlays/dev/kustomization.yaml) patches replicas
to 1 and image tags to `:dev`; the [prod overlay](../deploy/k8s/overlays/prod/kustomization.yaml)
raises the HPA ceiling, sets the real Ingress host + cert-manager TLS, and uses
`:stable` images. **Same base, different knobs** — the heart of GitOps-friendly
config.

---

## Cheat sheet

```bash
kubectl -n fooddash get pods -w                 # watch pods converge
kubectl -n fooddash describe pod <pod>          # events: why is it pending/crashing?
kubectl -n fooddash logs -f deploy/order-service
kubectl -n fooddash get deploy,rs,svc,ingress,hpa,scaledobject
kubectl -n fooddash rollout status deploy/api-gateway
kubectl -n fooddash rollout restart deploy/api-gateway   # redeploy same image
kubectl -n fooddash port-forward svc/api-gateway 8080:8080
kubectl top pods -n fooddash                    # live CPU/mem (needs metrics-server)
```

**Debugging order when a pod won't start:** `get pods` (status) → `describe pod`
(events) → `logs` (app errors) → check the Service `selector` matches pod labels →
check the ConfigMap/Secret keys exist. 90% of issues are an image pull error, a
missing secret key, or a failing readiness probe.

Next: [DEPLOYMENT.md](DEPLOYMENT.md) (ship to EKS/ECS/EC2) and
[OBSERVABILITY.md](OBSERVABILITY.md) (see it running).
