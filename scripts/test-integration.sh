#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
compose() { docker compose -p cleanops-integration -f compose.integration.yaml "$@"; }
cleanup() { compose down --volumes --remove-orphans; }
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
compose up -d --wait --wait-timeout 120
export CLEANOPS_TEST_DB_URL="postgres://cleanops_test:cleanops-integration-only@localhost:${CLEANOPS_TEST_DB_PORT:-25432}/cleanops_test?sslmode=disable"
export CLEANOPS_TEST_KAFKA_BROKERS="localhost:${CLEANOPS_TEST_KAFKA_PORT:-29092}"
export CLEANOPS_TEST_KAFKA_CONTAINER="$(compose ps -q kafka)"
export CLEANOPS_TEST_ALLOW_KAFKA_RESTART=true
go test -v -race -count=1 -p=1 -timeout=4m ./...
