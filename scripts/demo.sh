#!/usr/bin/env bash
# End-to-end demo: signup customers + restaurant, browse, place an order, watch
# it progress live over SSE. Requires: curl, jq.
#
# Run AFTER `docker compose up` is healthy (give it ~30s on first boot).
set -euo pipefail

GW="http://localhost:8080/api/v1"

echo "==> 1. Sign up a CUSTOMER"
CUST=$(curl -s -X POST "$GW/auth/signup" \
  -H 'Content-Type: application/json' \
  -d '{"email":"alice@example.com","password":"password123","name":"Alice","role":"customer"}')
CUST_TOKEN=$(echo "$CUST" | jq -r .token)
echo "    customer token acquired: ${CUST_TOKEN:0:24}..."

echo "==> 2. Sign up a RESTAURANT owner"
REST=$(curl -s -X POST "$GW/auth/signup" \
  -H 'Content-Type: application/json' \
  -d '{"email":"owner@spicegarden.com","password":"password123","name":"Owner","role":"restaurant"}')
REST_TOKEN=$(echo "$REST" | jq -r .token)
echo "    restaurant token acquired."

echo "==> 3. Browse restaurants (Kolkata) as the customer"
curl -s "$GW/restaurants?city=Kolkata" -H "Authorization: Bearer $CUST_TOKEN" | jq '.restaurants[] | {id,name}'

# Spice Garden is seeded with this fixed UUID.
RESTAURANT_ID="11111111-1111-1111-1111-111111111111"
echo "==> 4. View Spice Garden's menu"
MENU=$(curl -s "$GW/restaurants/$RESTAURANT_ID/menu" -H "Authorization: Bearer $CUST_TOKEN")
echo "$MENU" | jq '.items[] | {id,name,price_cents,available}'

ITEM1="aaaaaaaa-0000-0000-0000-000000000001" # Paneer Tikka
ITEM2="aaaaaaaa-0000-0000-0000-000000000002" # Butter Naan

echo "==> 5. RBAC check: customer tries to add a menu item (should be 403 Forbidden)"
code=$(curl -s -o /dev/null -w "%{http_code}" -X POST "$GW/restaurants/$RESTAURANT_ID/menu" \
  -H "Authorization: Bearer $CUST_TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"Hacker Special","price_cents":1}')
echo "    HTTP $code (expected 403)"

echo "==> 6. Place an order as the customer (gRPC→restaurant for pricing, Kafka event, RabbitMQ task)"
ORDER=$(curl -s -X POST "$GW/orders" \
  -H "Authorization: Bearer $CUST_TOKEN" -H 'Content-Type: application/json' \
  -d "{\"restaurant_id\":\"$RESTAURANT_ID\",\"lines\":[{\"menu_item_id\":\"$ITEM1\",\"quantity\":2},{\"menu_item_id\":\"$ITEM2\",\"quantity\":3}]}")
ORDER_ID=$(echo "$ORDER" | jq -r .id)
echo "$ORDER" | jq '{id,status,total_cents,items}'
echo "    order placed: $ORDER_ID"

echo "==> 7. Stream live status over SSE for ~20s (watch it go PLACED→ACCEPTED→COOKING→ON_THE_WAY→DELIVERED)"
echo "    (the order-service RabbitMQ worker drives these transitions automatically)"
curl -s -N --max-time 20 "$GW/orders/$ORDER_ID/stream" -H "Authorization: Bearer $CUST_TOKEN" || true

echo ""
echo "==> 8. Final order state"
curl -s "$GW/orders/$ORDER_ID" -H "Authorization: Bearer $CUST_TOKEN" | jq '{id,status,total_cents}'

echo ""
echo "Done. Explore:"
echo "  Kafka UI:       http://localhost:8081  (see order.placed / order.status_changed topics)"
echo "  RabbitMQ admin: http://localhost:15672 (guest/guest — see driver.assign / notify.send queues)"
