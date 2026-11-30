.PHONY: up down web build test dev-ui loadgen testapp

up: ## Start Postgres, the admin system, a GOFF relay proxy and the flag test app
	docker compose up -d --build

down:
	docker compose down

web: ## Build the UI into internal/webui/dist (embedded in the binary)
	cd web && npm ci && npm run build

build: web
	go build -o switchboard ./cmd/switchboard

test:
	go test ./...
	cd web && npx tsc -b
	cd testapp && npx tsc --noEmit

dev-ui: ## Vite dev server with hot reload, proxying /api to the admin service on :8080
	cd web && npm run dev

loadgen: ## Send evaluations through the relay proxy so stats have data
	go run ./cmd/loadgen -key prod-api-key -flags new-checkout,banner-text,unknown-flag -rps 5

testapp: ## Run the flag test app on the host instead of in compose (stop the compose one first: docker compose stop testapp)
	cd testapp && npm install && npm run dev
