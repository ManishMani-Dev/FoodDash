#!/usr/bin/env bash
# Customer-support demo: opens a ticket, watches the agent SSE feed, exchanges
# messages, registers a webhook, and proves RBAC. Exercises the support
# subsystem's REST + SSE + webhook paths. (Live WebSocket chat needs a WS client
# such as `websocat`; see docs/CUSTOMER_SUPPORT.md.)
#
# Run AFTER `docker compose up` is healthy. Requires: curl, jq.
# Optional: set WEBHOOK_URL=https://your.endpoint to see a signed delivery.
set -euo pipefail

GW="http://localhost:8080/api/v1"

echo "==> 1. Sign up a CUSTOMER and a SUPPORT agent"
CUST_TOKEN=$(curl -s -X POST "$GW/auth/signup" -H 'Content-Type: application/json' \
  -d '{"email":"cust@example.com","password":"password123","name":"Cara","role":"customer"}' | jq -r .token)
AGENT_TOKEN=$(curl -s -X POST "$GW/auth/signup" -H 'Content-Type: application/json' \
  -d '{"email":"agent@fooddash.com","password":"password123","name":"Sam","role":"support"}' | jq -r .token)
echo "    got customer + support tokens"

echo "==> 2. RBAC check: customer tries to read the AGENT feed (should be 403)"
code=$(curl -s -o /dev/null -w "%{http_code}" "$GW/support/agent/feed" -H "Authorization: Bearer $CUST_TOKEN")
echo "    HTTP $code (expected 403)"

if [ -n "${WEBHOOK_URL:-}" ]; then
  echo "==> 3. Agent registers a webhook for all support events -> $WEBHOOK_URL"
  curl -s -X POST "$GW/support/webhooks" -H "Authorization: Bearer $AGENT_TOKEN" \
    -H 'Content-Type: application/json' \
    -d "{\"url\":\"$WEBHOOK_URL\",\"events\":[\"*\"]}" | jq '{id,url,events,secret}'
else
  echo "==> 3. (skipping webhook registration — set WEBHOOK_URL=... to try it)"
fi

echo "==> 4. Customer opens a support ticket"
TICKET_ID=$(curl -s -X POST "$GW/support/tickets" -H "Authorization: Bearer $CUST_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"subject":"My order is late","order_id":""}' | jq -r .id)
echo "    ticket: $TICKET_ID"

echo "==> 5. Agent opens the live SSE feed for ~8s (watch ticket.message events arrive)"
( curl -s -N --max-time 8 "$GW/support/agent/feed" -H "Authorization: Bearer $AGENT_TOKEN" || true ) &
FEED_PID=$!
sleep 1

echo "==> 6. Customer and agent exchange messages (over REST; also flows to WS chat + SSE + webhooks)"
curl -s -X POST "$GW/support/tickets/$TICKET_ID/messages" -H "Authorization: Bearer $CUST_TOKEN" \
  -H 'Content-Type: application/json' -d '{"body":"Where is my food?"}' | jq -c '{role,body}'
sleep 1
curl -s -X POST "$GW/support/tickets/$TICKET_ID/messages" -H "Authorization: Bearer $AGENT_TOKEN" \
  -H 'Content-Type: application/json' -d '{"body":"On its way — 5 minutes!"}' | jq -c '{role,body}'

wait $FEED_PID 2>/dev/null || true
echo ""

echo "==> 7. Agent closes the ticket"
curl -s -X PATCH "$GW/support/tickets/$TICKET_ID/close" -H "Authorization: Bearer $AGENT_TOKEN" | jq

echo "==> 8. Final ticket transcript (as the agent)"
curl -s "$GW/support/tickets/$TICKET_ID" -H "Authorization: Bearer $AGENT_TOKEN" \
  | jq '{id,subject,status,messages:[.messages[]|{role,body}]}'

echo ""
echo "Done. For live WebSocket chat, see docs/CUSTOMER_SUPPORT.md (uses websocat)."
