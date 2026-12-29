BINARY  := elgato-keylight
PACKAGE := ./cmd/elgato-keylight
# The version reaches the linker flags, where make expands it: a dollar sign is refused.
ifndef VERSION
VERSION := $(shell (git describe --tags --always --dirty 2>/dev/null || echo dev) | LC_ALL=C tr -cd '0-9A-Za-z.+-')
endif
ifneq (,$(findstring $$,$(value VERSION)))
$(error the version must not contain a dollar sign)
endif
LDFLAGS := -s -w -X github.com/skyrex23/elgato-keylight/internal/cli.Version=$(VERSION)

# Tool versions are pinned here, so every entry point uses the same ones.
# golines v0.15.0 is the last release that builds with Go 1.25; v0.16 needs Go 1.26.
GOLINES_VERSION  ?= v0.15.0
MAX_LINE_LENGTH ?= 120
GOLINES := go run github.com/golangci/golines@$(GOLINES_VERSION) -m $(MAX_LINE_LENGTH)

.PHONY: all build test race vet fmt fmt-check lint clean help

help: ## List the available targets
	@echo "Targets:"
	@echo "  build      compile the static binary into dist/"
	@echo "  test       run the test suite once"
	@echo "  race       run the test suite with the race detector enabled"
	@echo "  vet        report suspicious constructs in the Go code"
	@echo "  fmt        rewrite the source and the documentation with the repository format"
	@echo "  fmt-check  report the files that do not follow the repository format"
	@echo "  lint       check the format of every file and report suspicious constructs"
	@echo "  clean      remove the compiled binary and the build output"
	@echo "  all        check, test and build"

all: lint test build

build:
	@mkdir -p dist
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o dist/$(BINARY) $(PACKAGE)

test:
	go test ./...

race:
	go test -race ./...

vet:
	go vet ./...

fmt:
	gofmt -w .
	$(GOLINES) -w .
	pnpm format

fmt-check:
	@files="$$(gofmt -l .)" || { echo "gofmt could not run" >&2; exit 1; }; \
	if [ -n "$$files" ]; then echo "gofmt is needed for:"; echo "$$files"; exit 1; fi
	@golines_out="$$($(GOLINES) --dry-run .)" || { echo "golines could not run" >&2; exit 1; }; \
	if [ -n "$$golines_out" ]; then echo "golines is needed for:"; echo "$$golines_out"; exit 1; fi
	@pnpm format:check

lint: fmt-check vet

clean:
	rm -rf dist
