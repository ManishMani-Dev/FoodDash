.PHONY: up down logs demo support-demo tidy build clean k8s-render k8s-deploy-dev k8s-deploy-prod k8s-delete

up:            ## Build and start everything
	docker compose up --build

up-detached:   ## Start in background
	docker compose up --build -d

down:          ## Stop and remove containers
	docker compose down

down-volumes:  ## Stop and wipe data volumes too
	docker compose down -v

logs:          ## Tail all logs
	docker compose logs -f

logs-order:    ## Tail just the order-service (watch events + workers)
	docker compose logs -f order-service

demo:          ## Run the end-to-end demo (needs the stack up + curl + jq)
	./scripts/demo.sh

support-demo:  ## Run the customer-support demo (tickets, chat, SSE feed, webhooks)
	./scripts/support-demo.sh

tidy:          ## Regenerate go.sum locally (needs Go + internet)
	go mod tidy

ps:
	docker compose ps

# ---- Kubernetes ----
k8s-render:        ## Render the dev overlay to stdout (what CI validates)
	kubectl kustomize deploy/k8s/overlays/dev

k8s-deploy-dev:    ## Apply the dev overlay to the current kube context
	kubectl apply -k deploy/k8s/overlays/dev

k8s-deploy-prod:   ## Apply the prod overlay to the current kube context
	kubectl apply -k deploy/k8s/overlays/prod

k8s-delete:        ## Remove the dev deployment
	kubectl delete -k deploy/k8s/overlays/dev
