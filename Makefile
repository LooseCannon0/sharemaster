VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build test vet run-dev clean

# Static amd64 binary: runs on any supported Ubuntu without extra libraries.
build:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/sharemaster ./cmd/sharemaster

test:
	go test ./...

vet:
	go vet ./...

# Run on any machine without root, skipping the distro check.
run-dev:
	SHAREMASTER_DEV=1 go run ./cmd/sharemaster

clean:
	rm -rf dist
