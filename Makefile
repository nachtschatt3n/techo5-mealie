# The TECHO5 Mealie add-on (techo5-mealie). Go 1.27; releases (build.sh) with go.mod's toolchain, Go 1.27.4.
# mkcatalog (the manifest check and the pins) is a tool in go.mod: the TECHO5 module the add-on builds
# against. TECHO5 is a checkout of HuskerMinion/techo5, for the fake run only.
TECHO5 ?= ../techo5
VERSION ?= dev
GO ?= go
LDFLAGS = -s -w -X main.version=$(VERSION)

.PHONY: all build-arm build-arm64 build-amd64 release test scenes manifest pin fake clean

all: test build-arm

build-arm:
	GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 $(GO) build -trimpath -ldflags='$(LDFLAGS)' -o dist/arm/techo5-mealie ./cmd/techo5-mealie

build-arm64:
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags='$(LDFLAGS)' -o dist/arm64/techo5-mealie ./cmd/techo5-mealie

# For the scripted run against techo5-addon-fake on a Linux x86-64 host.
build-amd64:
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -ldflags='$(LDFLAGS)' -o dist/amd64/techo5-mealie ./cmd/techo5-mealie
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 $(GO) build -trimpath -o dist/amd64/fakemealie ./cmd/fakemealie

# The release files, as CI builds them: bin/techo5-mealie-arm, bin/techo5-mealie-arm64, bin/addon.json and
# bin/SHA256SUMS.
release:
	GO='$(GO)' ./build.sh

test:
	$(GO) vet ./... && $(GO) test ./...

# The page scenes per view and screen, as a device would be sent them, from the test fixtures.
scenes:
	$(GO) run ./cmd/scenedump -fixtures test/parity/fixtures -out out/addon-scenes

# Checks addon.json as a device would.
manifest:
	$(GO) tool mkcatalog -manifest addon.json

pin: release
	for f in techo5-mealie-arm techo5-mealie-arm64 addon.json; do \
		$(GO) tool mkcatalog -pin https://github.com/nachtschatt3n/techo5-mealie/releases/download/v$$(sed -n 's/.*"version":"\([^"]*\)".*/\1/p' $(CURDIR)/addon.json)/$$f=$(CURDIR)/bin/$$f; done

# Linux only: techo5-addon-fake does not build on macOS.
fake: build-amd64
	TECHO5=$(TECHO5) test/fake/run.sh

clean:
	rm -rf dist out bin
