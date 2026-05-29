APP=$(shell basename -s .git $(shell git remote get-url origin))
REGISTRY=pervent
VERSION=$(shell git describe --tags --abbrev=0)-$(shell git rev-parse --short HEAD)
TARGETOS=linux # linux darwin windows
TARGETARCH=amd64 # arm64

format:
	gofmt -s -w ./

lint:
	golint

test:
	go test -v

update:
	go mod tidy

build: format update
	CGO_ENABLED=0 GOOS=$(TARGETOS) GOARCH=$(TARGETARCH) go build -v -o kbot -ldflags "-X 'kbot/cmd.appVersion=$(VERSION)'"

image:
	docker build -t "$(REGISTRY)/$(APP):$(VERSION)-$(TARGETARCH)" .

push:
	docker push "$(REGISTRY)/$(APP):$(VERSION)-$(TARGETARCH)"

clean: 
	rm -rf kbot