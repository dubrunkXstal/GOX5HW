.PHONY: run build test cover fmt vet check

run:
	go run ./cmd/api

build:
	go build ./...

test:
	go test ./...

cover:
	go test ./internal/service -cover

fmt:
	gofmt -l .

vet:
	go vet ./...

check: fmt vet test build
