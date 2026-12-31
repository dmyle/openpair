GO ?= go
BIN ?= bin/openpair

.PHONY: build fmt vet test install clean

build:
	$(GO) build -o $(BIN) ./cmd/openpair

fmt:
	gofmt -w cmd internal

vet:
	$(GO) vet ./...

test:
	$(GO) test ./...

install:
	$(GO) install ./cmd/openpair

clean:
	rm -rf $(BIN)
