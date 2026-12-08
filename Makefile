NAME         ?= sub2api-codex-candy-eval
DIST         ?= dist
BIN          := $(DIST)/bin
TARGETS      ?= linux-amd64 linux-arm64 darwin-arm64 darwin-amd64 windows-amd64
HOST_TARGET  := $(shell go env GOOS)-$(shell go env GOARCH)
ALL_TARGETS  := $(sort $(TARGETS) $(HOST_TARGET))
S2PLUGIN     ?= go tool s2plugin
HOST_VERSION ?= 0.2.27
SIGNING_KEY  ?= build/keys/publisher.private
KEY_ID       ?= sub2api-codex-candy-eval-v1
PACKAGE      := $(DIST)/$(NAME).s2plugin

.PHONY: all test build pack verify keygen clean

all: test build pack verify

test:
	go vet ./...
	go test ./... -count=1
	node --check ui/assets/bridge-v1.js
	node --check ui/assets/app.js

build:
	@set -e; for t in $(ALL_TARGETS); do \
	  os=$${t%-*}; arch=$${t#*-}; ext=""; if [ "$$os" = "windows" ]; then ext=".exe"; fi; \
	  echo "building $$t"; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "-s -w" -o $(BIN)/$$t/plugin$$ext ./cmd/plugin; \
	done

keygen:
	@mkdir -p build/keys
	@if [ ! -f build/keys/publisher.private ]; then $(S2PLUGIN) keygen -out build/keys/publisher; fi

pack: build
	go run ./cmd/bundleui -src ui -out build/ui-dist
	@set -e; args=""; for t in $(ALL_TARGETS); do \
	  os=$${t%-*}; ext=""; if [ "$$os" = "windows" ]; then ext=".exe"; fi; \
	  args="$$args -runtime $$t=$(BIN)/$$t/plugin$$ext"; \
	done; \
	sign=""; if [ -f "$(SIGNING_KEY)" ] && [ -n "$(KEY_ID)" ]; then sign="-signing-key $(SIGNING_KEY) -key-id $(KEY_ID)"; fi; \
	$(S2PLUGIN) pack -manifest manifest.source.json -ui build/ui-dist -output $(PACKAGE) $$args $$sign

verify:
	@if [ -f "build/keys/publisher.public" ]; then \
	  PUB=$$(cat build/keys/publisher.public | tr -d '\r\n '); \
	  $(S2PLUGIN) verify -trusted $(KEY_ID)=$$PUB -host-version $(HOST_VERSION) -platform $(HOST_TARGET) $(PACKAGE); \
	else \
	  $(S2PLUGIN) verify -allow-unsigned -host-version $(HOST_VERSION) -platform $(HOST_TARGET) $(PACKAGE); \
	fi

clean:
	rm -rf $(DIST)
