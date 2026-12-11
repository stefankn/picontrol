BIN := bin/picontrol
PKG := ./cmd/picontrol
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)

.PHONY: build build-pi test vet clean

# For local runs on the development machine.
build:
	go build -ldflags="$(LDFLAGS)" -o $(BIN) $(PKG)

# Static linux/arm64 binary for the Raspberry Pi 5.
build-pi:
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w $(LDFLAGS)" -o $(BIN) $(PKG)

test:
	go test -race ./...

vet:
	go vet ./...

clean:
	rm -rf bin
