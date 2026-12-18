#!/usr/bin/env bash
set -euo pipefail

GATEWAY_URL="${GATEWAY_URL:-http://localhost:8080/query}"
GATEWAY_HEALTH_URL="${GATEWAY_HEALTH_URL:-http://localhost:8080/healthz}"
PROMETHEUS_URL="${PROMETHEUS_URL:-http://localhost:9090/-/healthy}"

for cmd in curl jq; do
  if ! command -v "$cmd" >/dev/null 2>&1; then
    echo "ERROR: '$cmd' is required to run end-to-end tests." >&2
    exit 1
  fi
done

curl -sf "$GATEWAY_HEALTH_URL" | grep -q "ok"
curl -sf "$PROMETHEUS_URL" >/dev/null

RUN_ID="$(date +%s)"
TEST_EMAIL="e2e_${RUN_ID}@nexus.dev"
TEST_USER="e2e_user_${RUN_ID}"
TEST_PASS="E2ePass123!"

REG_RESP="$(curl -sf -X POST "$GATEWAY_URL" -H "Content-Type: application/json" -d "$(jq -nc --arg email "$TEST_EMAIL" --arg user "$TEST_USER" --arg pass "$TEST_PASS" '{query: "mutation Register($input: RegisterInput!) { register(input: $input) { accessToken user { id email username } } }", variables: {input: {email: $email, username: $user, password: $pass}}}')")"
TOKEN="$(echo "$REG_RESP" | jq -r '.data.register.accessToken')"
test -n "$TOKEN" && test "$TOKEN" != "null"

FEED_RESP="$(curl -sf -X POST "$GATEWAY_URL" -H "Content-Type: application/json" -H "Authorization: Bearer $TOKEN" -d '{"query":"query FeedCheck($limit: Int) { feed(limit: $limit) { items { id content } } }","variables":{"limit":10}}')"
echo "$FEED_RESP" | jq -e '.errors == null' >/dev/null

echo "ALL END-TO-END CHECKS PASSED"
