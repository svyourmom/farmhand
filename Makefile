.PHONY: build test docker

VERSION ?= 0.1.0
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)

build:
	go build -trimpath -ldflags "-s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)" -o bin/farmhand ./cmd/farmhand

test:
	go test -race ./...

docker:
	docker build -t farmhand:local .
