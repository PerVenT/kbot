APP=$(shell basename -s .git $(shell git remote get-url origin))
REGISTRY=ghcr.io/pervent
VERSION=$(shell git describe --tags --abbrev=0 2>/dev/null || echo "v0.0.0")
ID=$(shell git rev-parse --short HEAD 2>/dev/null || echo "dev")
TARGETOS ?= $(shell uname -s)
TARGETARCH ?= $(shell dpkg --print-architecture)
OS_LOWER := $(shell echo $(TARGETOS) | tr '[:upper:]' '[:lower:]')
ARCH_LOWER := $(shell echo $(TARGETARCH) | tr '[:upper:]' '[:lower:]')
IMAGE_TAG=$(REGISTRY)/$(APP):$(VERSION)-$(OS_LOWER)-$(ARCH_LOWER)
format:
	gofmt -s -w ./

lint:
	go vet ./...

test:
	go test ./...

update:
	go mod tidy

build: format update
	CGO_ENABLED=0 GOOS=$(OS_LOWER) GOARCH=$(ARCH_LOWER) go build -v -o "kbot-$(VERSION)-$(OS_LOWER)-$(ARCH_LOWER)" -ldflags "-X 'kbot/cmd.appVersion=$(VERSION)'"

linux:
	$(MAKE) build TARGETOS=linux TARGETARCH=amd64

arm:
	$(MAKE) build TARGETOS=linux TARGETARCH=arm64

macos:
	$(MAKE) build TARGETOS=darwin TARGETARCH=amd64

macos-arm:
	$(MAKE) build TARGETOS=darwin TARGETARCH=arm64

windows:
	$(MAKE) build TARGETOS=windows TARGETARCH=amd64

android:
	$(MAKE) build TARGETOS=android TARGETARCH=arm64


image:
	docker build \
		--platform $(OS_LOWER)/$(ARCH_LOWER) \
		--tag $(IMAGE_TAG) .
# image:
# 	docker buildx build \
# 		--platform $(OS_LOWER)/$(ARCH_LOWER) \
# 		--build-arg TARGETOS=$(OS_LOWER) \
# 		--build-arg TARGETARCH=$(ARCH_LOWER) \
# 		-t $(IMAGE_TAG) .

push:
	docker push $(IMAGE_TAG)

clean:
	rm -rf kbot-*
	docker rmi --force $(IMAGE_TAG) || true

# --- dev environment (docs/environments-delivery-design.md §5) ---------------
DEV_TOOLS = docker kind kubectl helm sops age

.PHONY: deps-check dev dev-down dev-reset dev-image

deps-check:
	@missing=""; \
	for t in $(DEV_TOOLS); do command -v $$t >/dev/null 2>&1 || missing="$$missing $$t"; done; \
	if [ -n "$$missing" ]; then echo "deps-check: missing tools:$$missing" >&2; exit 1; fi; \
	docker info >/dev/null 2>&1 || { echo "deps-check: docker daemon is not running" >&2; exit 1; }; \
	echo "deps-check: ok"

dev: deps-check
	sh scripts/dev-up.sh

dev-down:
	sh scripts/dev-down.sh

# Secrets in state/ and the authelia DB volume belong together: reset both.
dev-reset:
	PURGE=1 sh scripts/dev-down.sh
	rm -rf state
	$(MAKE) dev

# Build kbot locally and load it into kind (until CI publishes images).
dev-image:
	sh scripts/dev-image.sh
