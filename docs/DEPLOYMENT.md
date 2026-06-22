# Deployment Guide — EKS, ECS, and EC2

How to ship FoodDash to AWS. We cover the **recommended path (EKS)** in depth,
then how **ECS** and **plain EC2** differ so you can pick. All paths reuse the same
container images built by [CI/CD](../.github/workflows/cd.yml).

## Pick your target

| Option | What it is | Use when | Trade-off |
|---|---|---|---|
| **EKS** (recommended) | Managed Kubernetes | You want the manifests in this repo, autoscaling (HPA+KEDA), portability | Most moving parts to learn |
| **ECS (Fargate)** | AWS-native containers, no nodes to manage | You want simplest ops and are all-in on AWS | No K8s ecosystem (KEDA, Operators); different YAML |
| **EC2 (plain)** | VMs you run containers on yourself | Tiny scale, a demo box, or learning | You rebuild what K8s gives you (self-healing, scaling, LB) |

---

## Path A — Amazon EKS (full walkthrough)

### 1. Provision the cluster (Terraform)

```bash
cd deploy/terraform/eks
terraform init && terraform apply          # ~15 min: VPC + EKS + node group
aws eks update-kubeconfig --region ap-south-1 --name fooddash
kubectl get nodes
```

Details and production-hardening notes: [deploy/terraform/README.md](../deploy/terraform/README.md).

### 2. Install the platform add-ons

```bash
# Ingress controller (creates an AWS Load Balancer for the gateway):
helm install ingress-nginx ingress-nginx/ingress-nginx -n ingress-nginx --create-namespace
# KEDA (queue/lag autoscaling):
helm install keda kedacore/keda -n keda --create-namespace
# Metrics-server (HPA needs pod CPU metrics) — EKS doesn't ship it by default:
kubectl apply -f https://github.com/kubernetes-sigs/metrics-server/releases/latest/download/components.yaml
# Observability (Prometheus/Grafana/Loki/Tempo): see deploy/observability/README.md
```

### 3. Provision data stores

For production, use **managed** services and skip in-cluster databases:

| Need | Managed AWS | Wire-up |
|---|---|---|
| Postgres ×3 | **RDS for PostgreSQL** | put each connection string in the Secret |
| Kafka | **Amazon MSK** | set `KAFKA_BROKERS` in the ConfigMap |
| RabbitMQ | **Amazon MQ** | set `RABBITMQ_URL` in the Secret |

For dev/learning, the in-cluster Helm installs in
[deploy/k8s/infra/README.md](../deploy/k8s/infra/README.md) are fine.

### 4. Secrets (the right way)

Never `kubectl apply` real secrets from a file in git. Two good options:

- **Quick:** `kubectl -n fooddash create secret generic fooddash-secrets --from-literal=...`
  (values from your password manager).
- **Production:** the **External Secrets Operator** syncs from **AWS Secrets
  Manager** into the `fooddash-secrets` Secret, using **IRSA** (IAM Roles for
  Service Accounts) so no static AWS keys live in the cluster.

### 5. Deploy the app

```bash
kubectl apply -k deploy/k8s/overlays/prod
kubectl -n fooddash rollout status deploy/api-gateway
kubectl -n fooddash get pods,svc,ingress,hpa,scaledobject
```

Get the load balancer hostname and point your DNS (or `/etc/hosts` for testing) at
it:

```bash
kubectl -n ingress-nginx get svc ingress-nginx-controller -o wide
```

### 6. TLS

Install **cert-manager** and a `ClusterIssuer` (Let's Encrypt); the prod overlay
already adds the `cert-manager.io/cluster-issuer` annotation and a TLS block is
ready to uncomment in [ingress.yaml](../deploy/k8s/base/ingress.yaml).

### 7. CI/CD takes over

Once the cluster exists, you stop running `kubectl` by hand. Two equivalent
pipelines are included — use whichever your org runs:

- **GitHub Actions** — [CI](../.github/workflows/ci.yml) builds/tests/validates,
  [CD](../.github/workflows/cd.yml) builds 5 images → GHCR → `kustomize set image`
  → `kubectl apply` → waits for the rollout. Provide `KUBE_CONFIG` (or switch to
  OIDC) and gate prod behind a protected GitHub Environment.
- **Jenkins** — the [`Jenkinsfile`](../Jenkinsfile) at the repo root runs the same
  flow (Go build/test in a `golang:1.25` container → validate manifests → matrix
  build & push the five images → deploy). It expects two Jenkins credentials:
  `registry-creds` (registry username/password) and `kubeconfig` (a Secret-file
  kubeconfig), plus Docker + kubectl/kustomize on the agent.

Both do the identical thing: build immutable per-commit image tags, pin the prod
overlay to them with `kustomize edit set image`, apply, and wait on the rollout.

---

## Path B — Amazon ECS (Fargate)

ECS is AWS's own container orchestrator. **The images are identical**; what changes
is the orchestration description — ECS **task definitions** + **services** instead
of Kubernetes manifests.

Mapping so the concepts transfer:

| Kubernetes | ECS equivalent |
|---|---|
| Pod | Task |
| Deployment / ReplicaSet | Service (desired count) |
| Service (ClusterIP) | Service discovery (Cloud Map) |
| Ingress | Application Load Balancer + listener rules |
| HPA | Service Auto Scaling (target tracking on CPU/ALB requests) |
| KEDA (queue) | Application Auto Scaling on a **CloudWatch** queue-depth metric |
| ConfigMap/Secret | Task def env + **Secrets Manager**/SSM valueFrom |
| Probes | ALB health check + container `healthCheck` |

Practical notes:
- Run on **Fargate** to avoid managing nodes.
- The gRPC services need service discovery (Cloud Map) so the gateway/order-service
  can resolve `user-service`, etc.
- Replicate KEDA's behavior with **Application Auto Scaling** tracking an SQS/MQ
  depth or MSK lag CloudWatch metric.
- Author task defs by hand, or generate them from `docker-compose.yml` via
  `docker compose` ECS integration / `ecs-cli`, then refine.

ECS is simpler to operate but you give up the Kubernetes ecosystem (Operators,
KEDA scalers, Helm). If this repo's manifests/KEDA are the point, prefer EKS.

---

## Path C — Plain EC2 (smallest scale / learning)

A single EC2 box can run the whole stack with Docker Compose:

```bash
# On an EC2 instance with Docker + the compose plugin:
git clone <repo> && cd fooddash
docker compose up --build -d
# Put an nginx/ALB in front of :8080 for TLS.
```

This is great for a demo or to understand the app, but you’re manually doing what
Kubernetes automates: no self-healing across machines, no autoscaling, no rolling
updates, single point of failure. Graduate to EKS for anything real.

A middle ground: run **k3s** (lightweight Kubernetes) on one/few EC2 instances and
use the *dev* overlay — you keep the manifests and KEDA without a full EKS bill.

---

## Operational runbook (any target)

```bash
# Roll out a new version (CD does this; manual fallback):
kubectl -n fooddash set image deploy/order-service order-service=<registry>/order-service:<sha>
kubectl -n fooddash rollout status deploy/order-service
kubectl -n fooddash rollout undo deploy/order-service       # instant rollback

# Scale manually (overrides autoscaler floor temporarily):
kubectl -n fooddash scale deploy/api-gateway --replicas=5

# Investigate:
kubectl -n fooddash get events --sort-by=.lastTimestamp | tail
kubectl -n fooddash logs -f deploy/order-service
```

### Known caveat — notification-service & SSE at scale

`notification-service` keeps its SSE subscriptions **in memory per pod**. With more
than one replica, a browser connected to pod A won't receive events Kafka delivered
to pod B. For multi-replica SSE you need either sticky routing all the way through
or a **shared pub/sub** (e.g. Redis) between the Kafka consumer and the SSE hub.
That's why its KEDA `minReplicaCount` is 1 and the manifest calls this out. The
order-service KEDA scaling has no such limitation (competing consumers on a queue
is exactly what RabbitMQ is for).

Next: [OBSERVABILITY.md](OBSERVABILITY.md) to monitor what you just shipped.
