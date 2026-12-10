BIN := bin/picontrol
PKG := ./cmd/picontrol

.PHONY: build build-pi test vet clean

# For local runs on the development machine.
build:
	go build -o $(BIN) $(PKG)

# Static linux/arm64 binary for the Raspberry Pi 5.
build-pi:
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o $(BIN) $(PKG)

test:
	go test -race ./...

vet:
	go vet ./...

clean:
	rm -rf bin
