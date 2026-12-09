.PHONY: up down logs deps backend frontend generate generate-openapi generate-sqlc test test-integration test-frontend test-acceptance

ENV_FILE ?= .env
compose = docker compose --env-file "$(ENV_FILE)"
compose_local = $(compose) -f compose.yaml -f compose.local.yaml

up: $(ENV_FILE)
	$(compose) up --build --wait

down: $(ENV_FILE)
	$(compose) down

logs: $(ENV_FILE)
	$(compose) logs -f service

$(ENV_FILE):
	cp .env.example "$@"

deps: $(ENV_FILE)
	$(compose_local) up -d --wait postgres kafka
	$(compose_local) run --rm --no-deps kafka-init

backend: deps
	set -ae; . "$(abspath $(ENV_FILE))"; set +a; \
	export CLEANOPS_DB_HOST=localhost CLEANOPS_DB_PORT="$${CLEANOPS_LOCAL_DB_PORT:-15432}"; \
	export CLEANOPS_KAFKA_BROKERS="localhost:$${CLEANOPS_LOCAL_KAFKA_PORT:-19092}"; \
	export CLEANOPS_HTTP_ADDR="127.0.0.1:$${CLEANOPS_HTTP_PORT:-8080}"; \
	go run ./cmd/service migrate && exec go run ./cmd/service serve

generate: generate-openapi generate-sqlc

generate-openapi:
	go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.8.2 -config contracts/oapi-codegen.yaml contracts/openapi.yaml

generate-sqlc:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate

test:
	go test ./...

test-acceptance:
	./scripts/test-acceptance.sh

test-frontend:
	npm --prefix frontend test

test-integration:
	./scripts/test-integration.sh

frontend:
	npm --prefix frontend ci --no-audit --no-fund
	npm --prefix frontend run build
