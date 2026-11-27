SHELL := /bin/bash
.PHONY: env web build up-mock migrate test integration bench smoke down dev fmt
env:
	python3 scripts/setup-env.py
web:
	cd web && npm ci && npm run build
build: web
	mkdir -p bin
	go build -trimpath -o bin/gateway ./cmd/gateway
	go build -trimpath -o bin/mock ./cmd/mock
up-mock: env
	docker compose --profile dev up --build -d
migrate: env
	docker compose --profile dev run --rm migrate
test: web
	go test -race ./...
integration:
	set -a; source .env; set +a; SOCPOOL_INTEGRATION=1 go test -race -count=1 ./tests/...
smoke:
	set -a; source .env; set +a; python3 scripts/smoke.py
bench:
	set -a; source .env; set +a; python3 scripts/bench.py
down:
	docker compose --profile dev down
dev: env build
	set -a; source .env; set +a; bin/gateway -config configs/mock.yaml
fmt:
	gofmt -w cmd internal tests web/embed.go
