.PHONY: up down logs demo support-demo tidy build clean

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
