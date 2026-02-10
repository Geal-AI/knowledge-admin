.PHONY: build run dev test lint clean frontend docker-build docker-push docker-run

# Go build
build:
	go build -o bin/server ./cmd/server

run: build
	./bin/server

# Development with hot reload (requires air)
dev:
	air

# Run tests
test:
	go test -v ./...

test-coverage:
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html

# Lint
lint:
	golangci-lint run

# Clean build artifacts
clean:
	rm -rf bin/
	rm -rf web/dist/
	rm -f coverage.out coverage.html

# Frontend
frontend:
	cd web && npm install && npm run build

frontend-dev:
	cd web && npm run dev

# Full build (backend + frontend)
all: frontend build

# Docker
docker-build:
	docker build -t ghcr.io/geal-ai/knowledge-admin:latest .

docker-push: docker-build
	docker push ghcr.io/geal-ai/knowledge-admin:latest

docker-run:
	docker compose up -d

docker-stop:
	docker compose down

# Dependencies
deps:
	go mod download
	go mod tidy
