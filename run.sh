#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT_DIR"

COMPOSE_CMD="docker compose"
if ! docker compose version >/dev/null 2>&1; then
  COMPOSE_CMD="docker-compose"
fi

log() {
  printf "[%s] %s\n" "$(date -u +"%Y-%m-%dT%H:%M:%SZ")" "$*"
}

cleanup() {
  log "Caught shutdown signal. Stopping services cleanly..."
  if [ -n "${FRONT_PID:-}" ] && kill -0 "$FRONT_PID" 2>/dev/null; then
    kill "$FRONT_PID" 2>/dev/null || true
  fi
  $COMPOSE_CMD down --remove-orphans || true
  log "Cleanup complete."
}

trap cleanup INT TERM

check_prereqs() {
  log "Verifying required CLI prerequisites..."
  for bin in go docker node npm protoc; do
    if ! command -v "$bin" >/dev/null 2>&1; then
      echo "ERROR: Missing required binary: $bin" >&2
      exit 1
    fi
  done
}

generate_code() {
  log "Generating protobuf stubs, sqlc repositories, and GraphQL types..."
  mkdir -p proto/gen/auth/v1 proto/gen/profile/v1 proto/gen/social/v1 proto/gen/feed/v1
  protoc -I proto \
    --go_out=proto --go_opt=module=github.com/nexus-social/proto \
    --go-grpc_out=proto --go-grpc_opt=module=github.com/nexus-social/proto \
    proto/*.proto

  if command -v sqlc >/dev/null 2>&1; then
    for svc in auth-service profile-service social-service feed-service; do
      (cd "services/$svc" && sqlc generate)
    done
  else
    log "sqlc not installed on host; skipping local sqlc generate"
  fi

  if [ -d "frontend/node_modules" ] && [ -x "frontend/node_modules/.bin/graphql-codegen" ]; then
    (cd frontend && npx graphql-codegen --config codegen.ts || true)
  fi
}

provision_env_and_dirs() {
  log "Provisioning local directories and .env..."
  mkdir -p scripts data/minio
  if [ ! -f .env ]; then
    cat > .env <<'EOF'
JWT_SECRET=super-secret-nexus-key-change-in-production-2026
MINIO_ROOT_USER=minioadmin
MINIO_ROOT_PASSWORD=minioadmin
EOF
  fi
}

wait_for_infra() {
  log "Starting core infrastructure containers..."
  $COMPOSE_CMD up -d postgres redis kafka minio

  log "Waiting for PostgreSQL..."
  until $COMPOSE_CMD exec -T postgres pg_isready -U nexus -d postgres >/dev/null 2>&1; do
    sleep 2
  done

  log "Waiting for Redis..."
  until $COMPOSE_CMD exec -T redis redis-cli ping | grep -q PONG; do
    sleep 2
  done

  log "Waiting for Kafka..."
  until $COMPOSE_CMD exec -T kafka /opt/kafka/bin/kafka-topics.sh --bootstrap-server localhost:9092 --list >/dev/null 2>&1; do
    sleep 3
  done

  log "Waiting for MinIO..."
  until $COMPOSE_CMD exec -T minio mc ready local >/dev/null 2>&1; do
    sleep 2
  done
}

migrate_and_seed() {
  log "Applying database schemas and seeding sample data..."
  for pair in "auth_db:auth-service" "profile_db:profile-service" "social_db:social-service" "feed_db:feed-service"; do
    db_name="${pair%%:*}"
    svc_name="${pair#*:}"
    for f in services/"$svc_name"/db/migrations/*.sql; do
      [ -e "$f" ] || continue
      $COMPOSE_CMD exec -T postgres psql -U nexus -d "$db_name" < "$f" >/dev/null
    done
  done

  if [ -f scripts/seed-all.sql ]; then
    $COMPOSE_CMD exec -T postgres psql -U nexus -d postgres < scripts/seed-all.sql >/dev/null
  fi

  log "Ensuring MinIO bucket nexus-media exists..."
  $COMPOSE_CMD exec -T minio mc alias set local http://localhost:9000 "${MINIO_ROOT_USER:-minioadmin}" "${MINIO_ROOT_PASSWORD:-minioadmin}" >/dev/null 2>&1 || true
  $COMPOSE_CMD exec -T minio mc mb -p local/nexus-media >/dev/null 2>&1 || true
}

start_services() {
  log "Building and starting Go microservices, outbox-relay, gateway, and observability stack..."
  $COMPOSE_CMD up -d --build auth-service profile-service social-service feed-service outbox-relay gateway envoy prometheus grafana redpanda-console consul adminer

  if [ -d "frontend" ]; then
    log "Installing frontend dependencies and starting Next.js dev server..."
    (cd frontend && npm install --no-audit --no-fund && npm run dev) &
    FRONT_PID=$!
  fi

  log "Nexus platform is running. Gateway: http://localhost:8080/query | Frontend: http://localhost:3000 | Prometheus: http://localhost:9090 | Grafana: http://localhost:3001 | Kafka UI: http://localhost:8081 | Adminer: http://localhost:8082 | Consul: http://localhost:8500"
  wait "${FRONT_PID:-}" || wait
}

check_prereqs
generate_code
provision_env_and_dirs
wait_for_infra
migrate_and_seed
start_services
