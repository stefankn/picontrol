bin := "bin/picontrol"
pkg := "./cmd/picontrol"
version := `git describe --tags --always --dirty 2>/dev/null || echo dev`
ldflags := "-X main.version=" + version

# List the recipes.
default:
    @just --list

# UI and binary for the development machine.
build: ui go

# UI and static linux/arm64 binary for the Raspberry Pi 5.
build-pi: ui go-pi

# The binary alone, with whatever web/dist holds.
go:
    go build -ldflags="{{ldflags}}" -o {{bin}} {{pkg}}

# The Pi binary alone, with whatever web/dist holds.
go-pi:
    GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w {{ldflags}}" -o {{bin}} {{pkg}}

# Build the Svelte UI into web/dist, which the binary embeds (D4).
[working-directory: 'web']
ui:
    npm ci
    npm run build

# Vite's dev server with the mock backend (web/mock), for working without the Pi.
[working-directory: 'web']
ui-dev:
    npm install
    npm run dev

# Type-check the UI.
[working-directory: 'web']
check:
    npm run check

# Go tests with the race detector.
test:
    go test -race ./...

vet:
    go vet ./...

clean:
    rm -rf bin
    find web/dist -mindepth 1 ! -name .gitkeep -delete
