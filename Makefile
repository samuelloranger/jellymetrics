GO ?= go
BIN_DIR ?= bin
BINARY := $(BIN_DIR)/jellymetrics
VERSION ?= dev
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all build run test race vet check healthcheck setup-code clean

all: check

## build: static binary for the distroless image
build:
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

## check: every Go gate before handoff
check: vet test race

## healthcheck: the distroless container health probe
healthcheck:
	$(GO) run ./cmd/server healthcheck

## setup-code: print or rotate the one-time bootstrap code
setup-code:
	$(GO) run ./cmd/server setup-code

clean:
	rm -rf $(BIN_DIR)
