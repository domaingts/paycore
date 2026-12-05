.PHONY: up down test test-ledger build

up:
	docker compose up -d --wait

down:
	docker compose down -v

test:
	go test -v -race ./...

test-ledger:
	go test -v -race -count=1 ./internal/ledger/... ./internal/outbox/...

build:
	go build ./...
