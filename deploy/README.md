# deploy/ — Infrastructure & Delivery

Everything needed to run FoodDash beyond `docker compose`. Start with
[../docs/DEVOPS_ONBOARDING.md](../docs/DEVOPS_ONBOARDING.md) if you're new to this.

```
deploy/
├── k8s/
│   ├── base/         # Kustomize base: Deployments, Services, HPA, Ingress,
│   │                 # KEDA, PDB, NetworkPolicy, ServiceMonitor, Config/Secret
│   ├── overlays/
│   │   ├── dev/      # 1 replica, :dev images, *.local host
│   │   └── prod/     # scaled up, real host + TLS, registry images
│   └── infra/        # Postgres ×3, Kafka, RabbitMQ (Helm or managed AWS)
├── observability/    # Prometheus + Grafana, Loki, Tempo + OTel Collector, dashboard
└── terraform/eks/    # IaC: VPC + EKS cluster + node group
```

## TL;DR

```bash
# Validate manifests render (no cluster needed):
kubectl kustomize deploy/k8s/overlays/dev

# Deploy to a cluster:
kubectl apply -k deploy/k8s/overlays/dev      # or overlays/prod
```

| I want to… | Go to |
|---|---|
| Understand each resource | [../docs/KUBERNETES_GUIDE.md](../docs/KUBERNETES_GUIDE.md) |
| Deploy to AWS (EKS/ECS/EC2) | [../docs/DEPLOYMENT.md](../docs/DEPLOYMENT.md) |
| Provision the cluster | [terraform/README.md](terraform/README.md) |
| Stand up Postgres/Kafka/RabbitMQ | [k8s/infra/README.md](k8s/infra/README.md) |
| Install monitoring | [observability/README.md](observability/README.md) |
| See the CI/CD pipeline | [../.github/workflows](../.github/workflows/) (GitHub Actions) or [../Jenkinsfile](../Jenkinsfile) (Jenkins) |

## Prerequisites for a cluster deploy

`kubectl`, `kustomize` (or `kubectl -k`), `helm`, and a cluster (kind locally or
EKS in the cloud). The manifests assume these add-ons are installed: **ingress-nginx**,
**KEDA**, **metrics-server**, and the **kube-prometheus-stack** (for the
ServiceMonitor CRD). Install commands are in the linked READMEs.
