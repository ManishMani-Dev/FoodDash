# Stateful infrastructure (Postgres ×3, Kafka, RabbitMQ)

The fooddash services are stateless and live in `deploy/k8s/base`. Their backing
stores are stateful and provisioned separately. You have two options.

## Option A — In-cluster (dev / learning), via Helm

Quickest way to get a full cluster running. Uses Bitnami charts.

```bash
helm repo add bitnami https://charts.bitnami.com/bitnami
helm repo update

# Three Postgres instances — one per service (database-per-service pattern).
helm install users-db bitnami/postgresql -n fooddash --create-namespace \
  --set auth.username=postgres --set auth.password=postgres --set auth.database=users
helm install restaurants-db bitnami/postgresql -n fooddash \
  --set auth.username=postgres --set auth.password=postgres --set auth.database=restaurants
helm install orders-db bitnami/postgresql -n fooddash \
  --set auth.username=postgres --set auth.password=postgres --set auth.database=orders

# Kafka (event streaming) and RabbitMQ (task queue).
helm install kafka bitnami/kafka -n fooddash \
  --set listeners.client.protocol=PLAINTEXT --set controller.replicaCount=1
helm install rabbitmq bitnami/rabbitmq -n fooddash \
  --set auth.username=guest --set auth.password=guest
```

> The Service names created by these charts (e.g. `users-db-postgresql`,
> `kafka`, `rabbitmq`) must match the host names in
> [`../base/configmap.yaml`](../base/configmap.yaml) and the secret. Adjust the
> ConfigMap/Secret (or use `--set fullnameOverride=...`) so they line up. The
> example values assume `users-db`, `restaurants-db`, `orders-db`, `kafka`,
> `rabbitmq`.

## Option B — Managed AWS (production)

Don't run stateful systems yourself in prod if a managed service exists:

| In-cluster (dev) | Managed AWS (prod) |
|---|---|
| Bitnami PostgreSQL | **Amazon RDS for PostgreSQL** (or Aurora) |
| Bitnami Kafka | **Amazon MSK** (managed Kafka) |
| Bitnami RabbitMQ | **Amazon MQ for RabbitMQ** |

With managed stores, you delete the in-cluster installs and just point the
`fooddash-secrets` / `fooddash-config` at the managed endpoints. Provision them
with Terraform (see [`../../terraform`](../../terraform)) and inject credentials
with the **External Secrets Operator** reading from **AWS Secrets Manager** —
never commit real credentials. See [`../../../docs/DEPLOYMENT.md`](../../../docs/DEPLOYMENT.md).

## KEDA (for queue-based autoscaling)

```bash
helm repo add kedacore https://kedacore.github.io/charts
helm install keda kedacore/keda -n keda --create-namespace
```

KEDA reads the RabbitMQ queue depth / Kafka lag and scales `order-service` and
`notification-service` — see [`../base/keda.yaml`](../base/keda.yaml).
