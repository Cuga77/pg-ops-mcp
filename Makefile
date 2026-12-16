.PHONY: build test test-integration check docker-up docker-down tidy smoke
COMPOSE = docker compose --env-file deploy/.env -f deploy/docker-compose.yml

build:
	go build -buildvcs=false -o bin/pg-ops-mcp ./cmd/mcp-server

tidy:
	go mod tidy

test:
	go test -buildvcs=false -race ./...

test-integration: build
	go test -buildvcs=false -race -v -tags=integration ./tests/integration/... ./cmd/demo

check: build test
	go vet -buildvcs=false ./...
	test -z "$$(gofmt -l cmd internal tests)"

deploy/.env:
	@sh deploy/local-env.sh

docker-up: deploy/.env
	$(COMPOSE) up -d --build --wait

docker-down: deploy/.env
	$(COMPOSE) down

smoke: deploy/.env
	@MCP_HTTP_TOKEN=$$(sed -n 's/^MCP_HTTP_TOKEN=//p' deploy/.env) go test -buildvcs=false -count=1 -tags=compose ./tests/integration/...

.PHONY: demo
demo: build
	go build -buildvcs=false -o bin/demo ./cmd/demo
	./bin/demo

.PHONY: test-browser
test-browser: build
	go build -buildvcs=false -o bin/demo-test ./cmd/demo
	npm ci --prefix tests/browser --ignore-scripts --no-fund --no-audit
	npm test --prefix tests/browser

.PHONY: demo-lock
demo-lock:
	@sh demo/lock.sh
