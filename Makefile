# Offline by default: GOTOOLCHAIN=local stops Go from downloading a toolchain.
export GOTOOLCHAIN := local

GO   ?= go
LINT := $(shell command -v golangci-lint 2>/dev/null)

.PHONY: all build test test-live lint generate tidy clean

all: lint test build

## build: compile every package (and the CLI once cmd/gplay exists)
build:
	$(GO) build ./...
	$(GO) build -o bin/gplay ./cmd/gplay

## test: offline unit tests only (live tests need GPLAY_LIVE=1)
test:
	$(GO) test -race -count=1 ./...

## test-live: tests that talk to Google; needs a throwaway account in env vars
test-live:
	GPLAY_LIVE=1 $(GO) test -count=1 -run Live ./...

## lint: golangci-lint if installed, otherwise go vet + gofmt check
lint:
ifdef LINT
	golangci-lint run ./...
else
	@echo "golangci-lint not found; falling back to go vet + gofmt"
	$(GO) vet ./...
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed on:"; gofmt -l .; exit 1)
endif

## generate: run go:generate directives (protobuf from phase 2)
generate:
	$(GO) generate ./...

tidy:
	$(GO) mod tidy

clean:
	$(GO) clean ./...
	rm -rf bin
