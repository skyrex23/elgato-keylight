BINARY  := elgato-keylight
PACKAGE := ./cmd/elgato-keylight
VERSION ?= dev
LDFLAGS := -s -w -X github.com/skyrex23/elgato-keylight/internal/cli.Version=$(VERSION)

.PHONY: all build test race vet fmt fmt-check lint clean

all: lint test build

build:
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o dist/$(BINARY) $(PACKAGE)

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -w .

fmt-check:
	@files="$$(gofmt -l .)"; if [ -n "$$files" ]; then echo "gofmt is needed for:"; echo "$$files"; exit 1; fi

lint: fmt-check vet

clean:
	rm -rf dist
