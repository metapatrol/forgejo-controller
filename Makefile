.PHONY: generate build test lint clean build-platformd build-platformctl build-all changelog

VERSION ?= $(shell git describe --tags --always --dirty)

build:
	go build ./...

test:
	go test -v -count=1 ./...

lint:
	golangci-lint run ./...

clean:
	rm -f platformd platformctl platformd-* platformctl-*
	rm -rf bin/

# Build binaries for current platform (quick dev build)
build-platformd:
	CGO_ENABLED=0 go build \
		-ldflags="-s -w -X main.version=$(VERSION) -X main.commit=$(shell git rev-parse --short HEAD) -X main.builtAt=$(shell date -u +%Y-%m-%dT%H:%M:%SZ)" \
		-o bin/platformd ./cmd/platformd

build-platformctl:
	CGO_ENABLED=0 go build -ldflags="-X main.version=$(VERSION)" \
		-o bin/platformctl ./cmd/platformctl

# Cross-compile all binaries for release platforms
build-all:
	@mkdir -p bin
	@for bin in platformd platformctl; do \
		for arch in amd64 arm64; do \
			echo "Building $$bin linux/$$arch..."; \
			CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build \
				-ldflags="-X main.version=$(VERSION)" \
				-o bin/$$bin-linux-$$arch ./cmd/$$bin; \
		done; \
	done

# Generate code (controller-gen, oapi-codegen)
generate:
	controller-gen object:headerFile="hack/boilerplate.go.txt" paths="./..."
	@echo "NOTE: run 'oapi-codegen -config api/oapi-codegen.yaml api/openapi.yaml' to regenerate API types"

# Generate CHANGELOG.md from conventional commits
changelog:
	git-cliff --config cliff.toml -o CHANGELOG.md

# DEPRECATED: releases are now fully automated via semantic-release in CI.
release:
	@echo "ERROR: manual releases are deprecated. Push conventional commits to main — CI handles releases automatically." && exit 1
