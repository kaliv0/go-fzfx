SHELL := /bin/bash

export GOBIN := $(PWD)/_tools
export PATH := $(GOBIN):$(PATH)
export GO111MODULE := on

GOLANGCI_VERSION ?= v2.15.0

.PHONY: generate
generate:
	go generate ./...

.PHONY: tools
tools: $(GOBIN)/gocredits

# gocredits is required by make test / credits. goreleaser stays in tools.go
# for module pinning but is not installed here (current pin does not build).
$(GOBIN)/gocredits:
	@mkdir -p $(GOBIN)
	@cd tools && go install github.com/Songmu/gocredits/cmd/gocredits

.PHONY: build
build:
	go build ./...

.PHONY: test
test: format unit-test credits

.PHONY: format
format:
	go mod tidy

.PHONY: credits
credits: $(GOBIN)/gocredits
	gocredits -skip-missing . > CREDITS

.PHONY: unit-test
unit-test: lint
	go test -race ./...

.PHONY: vet
vet:
	go vet ./...

.PHONY: lint
lint:
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION) run ./...

.PHONY: coverage
coverage:
	DEBUG=true go test -coverpkg ./... -covermode=atomic -coverprofile=coverage.txt -race $(shell go list ./...)

.PHONY: coverage-web
coverage-web: coverage
	go tool cover -html=coverage.txt
