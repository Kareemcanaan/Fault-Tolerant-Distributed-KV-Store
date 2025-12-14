INP_DIR = ./proto/v1/
OUT_DIR = ./internal/pb

.PHONY: proto
proto:
	@protoc -I=$(INP_DIR) \
		--go_out=paths=source_relative:$(OUT_DIR) \
		--go-grpc_out=paths=source_relative:$(OUT_DIR) \
		$(INP_DIR)/*.proto

.PHONY: build
build:
	@echo "Building distributed cache..."
	@go build -o bin/distributed-cache ./cmd/
	@go build -o bin/benchmark ./cmd/benchmark/

.PHONY: test
test:
	@echo "Running unit tests..."
	@go test -v ./internal/...

.PHONY: test-integration
test-integration:
	@echo "Running integration tests (requires running cluster)..."
	@go test -v ./test/ -timeout=60s

.PHONY: test-property
test-property:
	@echo "Running property tests (requires running cluster)..."
	@go test -v ./test/ -run="Property" -timeout=120s

.PHONY: benchmark
benchmark: build
	@echo "Running benchmark suite..."
	@./scripts/benchmark.sh

.PHONY: benchmark-quick
benchmark-quick: build
	@echo "Running quick benchmark..."
	@./bin/benchmark -concurrency=10 -duration=10s -value-size=1024 -read-ratio=0.8

.PHONY: docker
docker:
	docker compose down --remove-orphans && \
	docker rmi ml/go-distributed-cache; \
	docker compose build --force-rm && \
	docker image prune -f && \
	docker compose up -d

.PHONY: docker-logs
docker-logs:
	@docker compose logs -f

.PHONY: docker-test
docker-test: docker
	@echo "Waiting for cluster to start..."
	@sleep 10
	@make test-integration

.PHONY: clean
clean:
	@rm -rf bin/
	@docker compose down --remove-orphans

.PHONY: help
help:
	@echo "Available targets:"
	@echo "  proto           - Generate protobuf code"
	@echo "  build           - Build binaries"
	@echo "  test            - Run unit tests"
	@echo "  test-integration - Run integration tests (requires cluster)"
	@echo "  test-property   - Run property tests (requires cluster)"
	@echo "  benchmark       - Run full benchmark suite"
	@echo "  benchmark-quick - Run quick benchmark"
	@echo "  docker          - Start cluster with docker-compose"
	@echo "  docker-logs     - Show cluster logs"
	@echo "  docker-test     - Start cluster and run integration tests"
	@echo "  clean           - Clean build artifacts and stop cluster"
	@echo "  help            - Show this help"
