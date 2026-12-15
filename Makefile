.PHONY: build web-install web-build run dev test test-cover compose-up compose-down compose-logs prod-up prod-down docker-build tidy clean sqlc-generate runner-image

# Default binary output
BINARY=bin/zesh

# Install frontend dependencies
web-install:
	cd web && npm ci

# Build frontend static bundle for go:embed
web-build:
	cd web && npm run build

# Build the unified zesh binary (frontend + Go backend)
build: web-build
	@mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/zesh

# Run the platform locally
run:
	go run ./cmd/zesh

# Run Vite dev server + Go API server concurrently for frontend development
dev:
	@trap 'kill 0' EXIT; \
	(cd web && npm run dev) & \
	go run ./cmd/zesh

# Run all unit tests
test:
	go test -v -race ./...

# Run tests with coverage output
test-cover:
	go test -v -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out

# Start PostgreSQL service
compose-up:
	docker compose up -d postgres

# Stop PostgreSQL service
compose-down:
	docker compose down

# View PostgreSQL logs
compose-logs:
	docker compose logs -f postgres

# Generate sqlc type-safe Go queries
sqlc-generate:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc generate

# Build the runner sandbox Docker image
runner-image:
	docker build -t zesh/runner-base:latest -f images/runner/Dockerfile .

# Build the production Zesh multi-stage Docker image
docker-build:
	docker build -t zesh/zesh:latest -f Dockerfile .

# Start production stack (Zesh + PostgreSQL 16)
prod-up:
	docker compose -f docker-compose.prod.yml up -d --build

# Stop production stack
prod-down:
	docker compose -f docker-compose.prod.yml down

# Format and tidy Go module dependencies
tidy:
	go fmt ./...
	go mod tidy

# Remove build artifacts
clean:
	rm -rf bin/ coverage.out

