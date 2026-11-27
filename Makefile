SHELL := /bin/bash
COMPOSE ?= docker compose
EXAMPLES ?= $(COMPOSE) -f examples/datasources/compose.yaml --profile olap

.PHONY: help db api admin workbench dev build lint fmt test clean examples-up examples-verify examples-reset examples-down examples-clean

help:
	@echo "make db      start PostgreSQL via docker compose"
	@echo "make api     run the Go API on :8080"
	@echo "make admin   run the admin console dev server on :5173"
	@echo "make dev     run both (Ctrl-C stops the pair)"
	@echo "make workbench run the workbench dev server on :5174"
	@echo "make build   compile server binary and both frontend bundles"
	@echo "make fmt     gofmt + incremental frontend whitespace check"
	@echo "make lint    go vet + ESLint + CSS gate + both frontend typechecks"
	@echo "make test    Go tests + React DOM/SSR and conversation contracts"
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

workbench:
	cd apps/workbench && npm run dev

dev:
	@trap 'kill 0' INT TERM; \
	( cd server && go run ./cmd/api ) & \
	( cd apps/admin && npm run dev ) & \
	wait

build:
	cd server && go build -o ../bin/facetivo-api ./cmd/api
	npm run build

lint:
	cd server && go vet ./...
	npm run lint
	npm run typecheck

fmt:
	cd server && gofmt -l -w .
	npm run format:check

test:
	cd server && go test -count=1 ./...
	npm test
