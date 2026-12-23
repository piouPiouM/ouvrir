BINARY_NAME := ouvrir
GO := go

.PHONY: all build build-upx install test lint fmt hooks fonts logo screenshots clean help

all: lint test build

## build: Build bin/ouvrir
build:
	$(GO) build -o bin/$(BINARY_NAME) ./cmd/$(BINARY_NAME)

## build-upx: Build bin/ouvrir as the releases do, compressed with UPX
build-upx:
	rm -f bin/$(BINARY_NAME) # Go keeps a file it built before, and UPX refuses to pack it twice
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags='-s -w' -o bin/$(BINARY_NAME) ./cmd/$(BINARY_NAME)
	upx --best bin/$(BINARY_NAME)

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

## hooks: Check format and lint before each commit (.githooks/pre-commit)
hooks:
	git config core.hooksPath .githooks

## fonts: Download the logo fonts into internal/tools/genlogo/fonts/
fonts:
	internal/tools/genlogo/fetch-fonts.sh

## logo: Generate the light and dark WebP logos into assets/
logo: fonts
	$(GO) run ./internal/tools/genlogo -svg assets/ouvrir-logo.svg -fonts internal/tools/genlogo/fonts -size 400 -out assets/ouvrir-logo-light.webp
	$(GO) run ./internal/tools/genlogo -svg assets/ouvrir-logo.svg -fonts internal/tools/genlogo/fonts -size 400 -dark-mode -out assets/ouvrir-logo-dark.webp

## screenshots: Take the screenshots of every scene into assets/screenshots/
screenshots:
	internal/tools/screenshots/run.sh

## clean: Remove build artifacts
clean:
	rm -rf bin/ coverage.out coverage.html

## help: Show this help
help:
	@sed -n 's/^## //p' $(MAKEFILE_LIST) | column -t -s ':'
