.PHONY: build run test test-cover compose-up compose-down compose-logs tidy clean sqlc-generate runner-image

# Default binary output
BINARY=bin/zesh

# Build the unified zesh binary
build:
	@mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BINARY) ./cmd/zesh

# Run the platform locally
run:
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

# Format and tidy Go module dependencies
tidy:
	go fmt ./...
	go mod tidy

# Remove build artifacts
clean:
	rm -rf bin/ coverage.out

