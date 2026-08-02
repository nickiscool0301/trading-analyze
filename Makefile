.PHONY: test test-race vet fmt run compose-up compose-down compose-status compose-clean

test:
	go test ./...

test-race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	go fmt ./...

run:
	go run ./cmd/collector

compose-up:
	docker compose up -d --wait

compose-down:
	docker compose down

compose-status:
	docker compose ps --format json

compose-clean:
	docker compose down
