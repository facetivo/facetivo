SHELL := /bin/bash
COMPOSE ?= docker compose
EXAMPLES ?= $(COMPOSE) -f examples/datasources/compose.yaml --profile olap

.PHONY: help db api admin dev build lint fmt clean examples-up examples-verify examples-reset examples-down examples-clean

help:
	@echo "make db      start PostgreSQL via docker compose"
	@echo "make api     run the Go API on :8080"
	@echo "make admin   run the admin console dev server on :5173"
	@echo "make dev     run both (Ctrl-C stops the pair)"
	@echo "make build   compile server binary and admin console bundle"
	@echo "make fmt     gofmt + prettier-free formatting check (tsc)"
	@echo "make lint    go vet + TypeScript typecheck"
	@echo "make examples-up       start the five example engines (PostgreSQL/MySQL/ClickHouse/StarRocks/Doris)"
	@echo "make examples-verify   register all five with the running API and probe them"
	@echo "make examples-reset    delete the example data sources"
	@echo "make examples-down     stop the example engines, keep their data"
	@echo "make examples-clean    stop them and drop the volumes"

db:
	$(COMPOSE) up -d db

api:
	cd server && go run ./cmd/api

admin:
	cd apps/admin && npm run dev

dev:
	@trap 'kill 0' INT TERM; \
	( cd server && go run ./cmd/api ) & \
	( cd apps/admin && npm run dev ) & \
	wait

build:
	cd server && go build -o ../bin/facetivo-api ./cmd/api
	cd apps/admin && npm run build

lint:
	cd server && go vet ./...
	cd apps/admin && npx tsc --noEmit

fmt:
	cd server && gofmt -l -w .
