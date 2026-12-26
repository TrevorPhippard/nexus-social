#!/bin/sh
set -eu

JWT_SECRET="${JWT_SECRET:-super-secret-nexus-key-change-in-production-2026}"
JWT_ISSUER="${JWT_ISSUER:-nexus-auth}"

JWT_SECRET_B64="$(printf '%s' "$JWT_SECRET" | base64 | tr -d '\n' | tr '+/' '-_' | tr -d '=')"

sed -e "s|\${JWT_SECRET_B64}|${JWT_SECRET_B64}|g" \
    -e "s|\${JWT_ISSUER}|${JWT_ISSUER}|g" \
    /etc/envoy/envoy.yaml.tmpl > /tmp/envoy.yaml

exec envoy -c /tmp/envoy.yaml --log-level "${ENVOY_LOG_LEVEL:-info}"
