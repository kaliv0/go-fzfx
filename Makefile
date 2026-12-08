GOLANGCI_VERSION ?= v2.15.0

.PHONY: help tidy vet lint staticcheck build test test-race test-chaos all

help:
	@echo "Targets:"
	@echo "  tidy         go mod tidy"
	@echo "  vet          go vet ./..."
	@echo "  lint         golangci-lint via go run ($(GOLANGCI_VERSION))"
	@echo "  staticcheck  staticcheck ./..."
	@echo "  build        go build -v ./..."
	@echo "  test         go test ./..."
	@echo "  test-race    go test -race ./..."
	@echo "  test-chaos   optional chaos stress test (-tags chaos)"
	@echo "  all          tidy, lint, build, test-race"

tidy:
	go mod tidy

vet:
	go vet ./...

lint:
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION) run ./...

staticcheck:
	go run honnef.co/go/tools/cmd/staticcheck@latest ./...

build:
	go build -v ./...

test:
	go test ./...

test-race:
	go test -race ./...

# Optional randomized UI stress test (build tag: chaos).
# Override with e.g. make test-chaos ARGS='-hotreload -numCases 50'
ARGS ?= -numCases 30 -numEvents 10
test-chaos:
	go test -tags chaos -count=1 -run '^TestChaos$$' . $(ARGS)

all: tidy lint build test-race
