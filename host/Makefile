# Builds the native messaging host into dist/ at the root of the repository.
BIN := ../dist/redpencil

build:
	go build -o $(BIN) .

install: build
	$(BIN) install

test:
	go vet ./...
	go test ./...

.PHONY: build install test
