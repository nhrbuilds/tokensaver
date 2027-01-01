# The default target builds only the local CLI. Packaged releases use dist/.
.PHONY: build test

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o ./build/ ./cmd/tokensaver

test:
	go test ./...
