BINARY_NAME := ouvrir
GO := go

.PHONY: all build install test lint fmt clean help

all: lint test build

## build: Build bin/ouvrir
build:
	$(GO) build -o bin/$(BINARY_NAME) ./cmd/$(BINARY_NAME)

## install: Install into $(go env GOBIN)
install:
	$(GO) install ./cmd/$(BINARY_NAME)

## test: Run the tests with the race detector
test:
	$(GO) test -race ./...

## lint: Run golangci-lint
lint:
	golangci-lint run ./...

## fmt: Format and vet the code
fmt:
	gofmt -s -w .
	$(GO) vet ./...

## clean: Remove build artifacts
clean:
	rm -rf bin/ coverage.out coverage.html

## help: Show this help
help:
	@sed -n 's/^## //p' $(MAKEFILE_LIST) | column -t -s ':'
