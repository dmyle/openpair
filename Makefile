GO ?= go
BIN ?= bin/openpair
ARGS ?=

.PHONY: build run fmt vet test install clean

build:
	$(GO) build -o $(BIN) ./cmd/openpair

run: build
	./$(BIN) $(if $(strip $(ARGS)),$(ARGS),$(filter-out run,$(MAKECMDGOALS)))

# Ignore the command words after `make run` (e.g. `make run setup`).
%:
	@:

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
