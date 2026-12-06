# Version: the latest vX.Y.Z tag, or 0.1.0~git<commit> before the first tag.
# The ~ makes a pre-release sort before the real 0.1.0 in dpkg.
GIT        := $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
VERSION    ?= $(shell git describe --tags --match 'v[0-9]*' 2>/dev/null | sed 's/^v//')
ifeq ($(VERSION),)
VERSION    := 0.1.0~git$(GIT)
endif
# apk allows only digits after a suffix such as _pre, so before the first tag
# the .apk is 0.1.0_pre<commit count>, which also sorts before 0.1.0.
APK_VERSION ?= $(if $(findstring ~git,$(VERSION)),$(firstword $(subst ~, ,$(VERSION)))_pre$(shell git rev-list --count HEAD),$(VERSION))
# Debian wants "Name <email>"; the GitHub no-reply address keeps a real one private.
MAINTAINER ?= $(shell git config user.name) <LooseCannon0@users.noreply.github.com>
NFPM       := go run github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.48.0
LDFLAGS    := -s -w -X main.version=$(VERSION)
TARBALL    := dist/sharemaster_$(VERSION)_linux_amd64.tar.gz

.PHONY: build test vet run-dev run-dev-alpine package clean

# Static amd64 binary: runs on Ubuntu (glibc) and Alpine (musl) without extra
# libraries.
build:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/sharemaster ./cmd/sharemaster

test:
	go test ./...

vet:
	go vet ./...

# Run on any machine without root, skipping the distro check. run-dev-alpine
# uses Alpine's sample files and commands.
run-dev:
	SHAREMASTER_DEV=1 go run ./cmd/sharemaster

run-dev-alpine:
	SHAREMASTER_DEV=alpine go run ./cmd/sharemaster

# .deb, .apk (unsigned) and a tarball (binary, README, man page, licenses)
# in dist/.
package: build
	gzip -9n < packaging/sharemaster.8 > dist/sharemaster.8.gz
	cat packaging/copyright > dist/copyright
	packaging/licenses.sh >> dist/copyright
	VERSION='$(VERSION)' MAINTAINER='$(MAINTAINER)' $(NFPM) package -f packaging/nfpm.yaml -p deb -t dist/
	VERSION='$(APK_VERSION)' MAINTAINER='$(MAINTAINER)' $(NFPM) package -f packaging/nfpm.yaml -p apk -t dist/
	rm -rf dist/tar && mkdir -p dist/tar/sharemaster
	cp dist/sharemaster README.md packaging/sharemaster.8 dist/tar/sharemaster/
	cp dist/copyright dist/tar/sharemaster/LICENSES
	tar -C dist/tar -czf $(TARBALL) --owner=0 --group=0 sharemaster
	rm -rf dist/tar
	@ls -1 dist/*.deb dist/*.apk $(TARBALL)

clean:
	rm -rf dist
