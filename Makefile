.PHONY: web build test verify run clean docker docker-cold docker-fast package source-package

VERSION ?= $(shell sh scripts/release-version.sh)
GO ?= go
NPM ?= npm
DOCKER ?= docker
IMAGE ?= wstxwd007/subtitlehub
DOCKER_BUILD_ARGS ?= --network=host --progress=plain
FAST_BUILDER_IMAGE ?= wstxwd007/subtitlehub-builder:node24-go1.26-v1

web:
	cd web && $(NPM) ci && $(NPM) run check && $(NPM) test && VITE_APP_VERSION="$(VERSION)" $(NPM) run build

build: web
	CGO_ENABLED=1 $(GO) build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o subtitlehub ./cmd/subtitlehub

test: web
	CGO_ENABLED=1 $(GO) test ./...

verify: web
	CGO_ENABLED=1 $(GO) test ./...
	CGO_ENABLED=1 $(GO) vet ./...

run: web
	CGO_ENABLED=1 $(GO) run -ldflags "-X main.version=$(VERSION)" ./cmd/subtitlehub

clean:
	rm -f subtitlehub
	rm -rf internal/webui/dist web/node_modules .build

docker:
	$(DOCKER) buildx build $(DOCKER_BUILD_ARGS) --build-arg APP_VERSION=$(VERSION) --load -t $(IMAGE):$(VERSION) -t $(IMAGE):latest .

docker-cold:
	$(DOCKER) buildx build $(DOCKER_BUILD_ARGS) --no-cache --build-arg APP_VERSION=$(VERSION) --load -t $(IMAGE):$(VERSION) -t $(IMAGE):latest .

docker-fast:
	APP_VERSION=$(VERSION) \
	IMAGE=$(IMAGE):$(VERSION) \
	LATEST_IMAGE=$(IMAGE):latest \
	BUILDER_IMAGE=$(FAST_BUILDER_IMAGE) \
	DOCKER=$(DOCKER) \
	sh scripts/docker-fast.sh

package:
	mkdir -p .build
	$(DOCKER) buildx build --platform linux/amd64,linux/arm64 --build-arg APP_VERSION=$(VERSION) -t $(IMAGE):$(VERSION) --output type=oci,dest=.build/subtitlehub-$(VERSION).oci.tar .

source-package:
	VERSION=$(VERSION) ./scripts/package-source.sh
