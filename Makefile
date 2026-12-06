GO ?= go
BUN ?= bun
BIN_DIR ?= bin
BINARY := $(BIN_DIR)/jellymetrics
VERSION ?= dev
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all web build run test race vet check healthcheck setup-code image clean

all: check

## web: build the Svelte app into web/dist, which web/embed.go compiles in
web:
	cd web && $(BUN) install --frozen-lockfile && $(BUN) run build

## build: static binary for the distroless image (builds the frontend first)
build: web
	$(GO) build -trimpath -ldflags '$(LDFLAGS)' -o $(BINARY) ./cmd/server

## run: serve against the local data directory
run:
	$(GO) run ./cmd/server serve

## test: unit and integration tests
test:
	$(GO) test ./...

## race: the same suite under the race detector
race:
	$(GO) test -race ./...

## vet: static analysis
vet:
	$(GO) vet ./...

## check: every gate before handoff
check: vet test race
	cd web && $(BUN) install --frozen-lockfile && $(BUN) run check && $(BUN) run test

## healthcheck: the distroless container health probe
healthcheck:
	$(GO) run ./cmd/server healthcheck

## setup-code: print or rotate the one-time bootstrap code
setup-code:
	$(GO) run ./cmd/server setup-code

## image: the one container that holds the app and the embedded frontend
image:
	docker build --build-arg VERSION=$(VERSION) -t jellymetrics:$(VERSION) .

clean:
	rm -rf $(BIN_DIR)
