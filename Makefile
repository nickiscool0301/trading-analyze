.PHONY: test run compose-up compose-down

test:
	go test ./...

run:
	go run ./cmd/collector

compose-up:
	docker compose up -d

compose-down:
	docker compose down
