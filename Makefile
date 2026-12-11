BIN := bin/picontrol
PKG := ./cmd/picontrol
VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X main.version=$(VERSION)

.PHONY: build build-pi go go-pi ui ui-dev check test vet clean

# For local runs on the development machine.
build: ui go

# Static linux/arm64 binary for the Raspberry Pi 5.
build-pi: ui go-pi

# The Go binaries alone, with whatever web/dist holds.
go:
	go build -ldflags="$(LDFLAGS)" -o $(BIN) $(PKG)

go-pi:
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w $(LDFLAGS)" -o $(BIN) $(PKG)

# The Svelte UI, into web/dist, which the binary embeds (D4).
ui:
	cd web && npm ci && npm run build

# The UI with Vite's dev server and a mock backend (web/mock), for working
# without the Pi.
ui-dev:
	cd web && npm install && npm run dev

check:
	cd web && npm run check

test:
	go test -race ./...

vet:
	go vet ./...

clean:
	rm -rf bin
	find web/dist -mindepth 1 ! -name .gitkeep -delete
