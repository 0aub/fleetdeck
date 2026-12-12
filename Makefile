VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/0aub/fleetdeck/internal/cli.Version=$(VERSION)

.PHONY: build test check cross clean

## build: build fleetdeck for this machine into ./dist
build:
	go build -ldflags "$(LDFLAGS)" -o dist/ ./cmd/fleetdeck

## test: run the tests
test:
	go test ./...

## check: format check, vet and tests (what CI runs)
check:
	@test -z "$$(gofmt -l .)" || (gofmt -l . && exit 1)
	go vet ./...
	go test ./...

## cross: build for Linux, macOS and Windows into ./dist
cross:
	GOOS=linux   GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/fleetdeck-linux-amd64 ./cmd/fleetdeck
	GOOS=linux   GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o dist/fleetdeck-linux-arm64 ./cmd/fleetdeck
	GOOS=darwin  GOARCH=arm64 go build -ldflags "$(LDFLAGS)" -o dist/fleetdeck-darwin-arm64 ./cmd/fleetdeck
	GOOS=darwin  GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/fleetdeck-darwin-amd64 ./cmd/fleetdeck
	GOOS=windows GOARCH=amd64 go build -ldflags "$(LDFLAGS)" -o dist/fleetdeck-windows-amd64.exe ./cmd/fleetdeck

clean:
	rm -rf dist
