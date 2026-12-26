# Nexus Social — Distributed Systems & Full-Stack Platform

## System Topology

```mermaid
flowchart LR
    Client["Next.js App Router + TanStack Query (:3000)"] -->|GraphQL over HTTP| Envoy["Envoy Edge API Gateway (:8080 / :9901)"]
    Envoy -->|Verified headers + rate limit + CORS| GW["gqlgen GraphQL Engine (:8085)"]
    GW -->|gRPC + x-user-id metadata| Auth["auth-service (:9001)"]
    GW -->|gRPC + BatchGetProfiles DataLoader| Profile["profile-service (:9002)"]
    GW -->|gRPC| Social["social-service (:9003)"]
    GW -->|gRPC| Feed["feed-service (:9004)"]

    Auth --> PG[(PostgreSQL: auth_db, profile_db, social_db, feed_db)]
    Profile --> PG
    Social --> PG
    Feed --> PG

    Profile -->|Presigned PUT/GET| MinIO[(MinIO S3 :9000)]
    Feed -->|ZREVRANGEBYSCORE / ZADD| Redis[(Redis :6379)]

    Relay["outbox-relay (:9105)"] -->|FOR UPDATE SKIP LOCKED| PG
    Relay -->|CloudEvents JSON| Kafka[(Apache Kafka :9092)]
    Kafka -->|post.created| Feed
    Kafka -->|user.created| Profile
    Prom["Prometheus (:9090)"] -->|Scrape /metrics| GW
    Prom --> Auth
    Prom --> Profile
    Prom --> Social
    Prom --> Feed
    Prom --> Relay
```

## Observability & Admin UIs

| Tool | URL | Role |
| :--- | :--- | :--- |
| **Envoy Admin / Stats** | `http://localhost:9901` | Edge proxy config, `/ready`, and `/stats/prometheus` scraped by Prometheus |
| **Redpanda Console** | `http://localhost:8081` | Lightweight Kafka UI (replaces Kafdrop) for topics, consumer lag, and CloudEvents JSON inspection |
| **Consul** | `http://localhost:8500` | Service catalog & live `/healthz` / TCP health checks (`ops/consul/services.json`) |
| **Adminer** | `http://localhost:8082` | Lightweight PostgreSQL admin UI (replaces pgAdmin) across `auth_db`, `profile_db`, `social_db`, `feed_db` |
| **Grafana** | `http://localhost:3001` | Pre-provisioned dashboards backed by Prometheus (`ops/grafana/`) |
| **Prometheus** | `http://localhost:9090` | Scrapes `/metrics` across `gateway` and all Go microservices |

## Quick Start

1. Run `./run.sh` (or `make up`) to verify CLI tools, start infrastructure, apply migrations, seed data, start Go services + GraphQL Gateway + Prometheus, and run Next.js.
2. Run E2E tests against the stack:
   `docker compose -f docker-compose.yml -f docker-compose.test.yml --profile test up --build --abort-on-container-exit --exit-code-from e2e-runner`
