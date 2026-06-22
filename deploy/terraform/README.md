# Terraform — provision the EKS cluster

This `eks/` module stands up the infrastructure fooddash runs on: a VPC and an
Amazon EKS cluster with a managed EC2 node group. It uses the well-maintained
community modules (`terraform-aws-modules/vpc` and `.../eks`).

## Prerequisites

- An AWS account + credentials (`aws configure`, or an assumed role).
- Terraform >= 1.6, AWS CLI, kubectl.

## Provision

```bash
cd deploy/terraform/eks
terraform init
terraform plan      # review what will be created
terraform apply     # ~15 minutes for an EKS control plane + nodes

# Point kubectl at the new cluster (this exact command is a Terraform output):
aws eks update-kubeconfig --region ap-south-1 --name fooddash
kubectl get nodes
```

## Then deploy the app + platform add-ons

```bash
# Ingress controller + KEDA + observability stack, then the app:
helm install ingress-nginx ingress-nginx/ingress-nginx -n ingress-nginx --create-namespace
helm install keda kedacore/keda -n keda --create-namespace
# (Prometheus/Loki/Tempo — see ../observability/README.md)
# (Postgres/Kafka/RabbitMQ — see ../k8s/infra/README.md, or use RDS/MSK/Amazon MQ)

kubectl apply -k ../k8s/overlays/prod
```

## Tear down

```bash
terraform destroy
```

## Notes & next steps (production hardening)

- **State:** switch to the S3 + DynamoDB backend (commented in `versions.tf`) so
  state is shared and locked — never keep prod state on a laptop.
- **IAM for pods:** use IRSA / EKS Pod Identity to give pods scoped AWS access
  (e.g. the External Secrets Operator reading AWS Secrets Manager) instead of
  node-wide credentials.
- **Autoscaling nodes:** add Karpenter or the Cluster Autoscaler so the node
  group grows when HPA/KEDA schedule more pods than fit.
- **Managed data:** prefer RDS (Postgres), MSK (Kafka), Amazon MQ (RabbitMQ)
  over in-cluster stateful sets for production durability.

This is intentionally a **starter skeleton** — readable over exhaustive. See
[../../docs/DEPLOYMENT.md](../../docs/DEPLOYMENT.md) for the full path including
ECS and plain EC2 alternatives.
