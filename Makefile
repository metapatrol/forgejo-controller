# Tool versions — single source of truth for local + CI
CONTROLLER_GEN_VERSION ?= v0.20.1

.PHONY: generate generate-crds build test integration-test lint clean build-platformd build-platformctl build-all changelog helm-docs helm-lint helm-package install-tools

VERSION ?= $(shell git describe --tags --always --dirty)

build:
	go build ./...

test:
	go test -v -count=1 ./...

# Run integration tests (requires INTEGRATION=true and service credentials).
# Set FORGEJO_URL, FORGEJO_TOKEN, WOODPECKER_URL, WOODPECKER_TOKEN before running.
integration-test:
	INTEGRATION=true go test ./tests/integration/... -v -timeout 5m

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

# Generate deepcopy + CRD manifests + API types
generate:
	controller-gen object:headerFile="hack/boilerplate.go.txt" paths="./..."
	@echo "NOTE: run 'cd api && oapi-codegen -config oapi-codegen.yaml openapi.yaml > gen.go' to regenerate API types"

# Install pinned tool versions
install-tools:
	go install sigs.k8s.io/controller-tools/cmd/controller-gen@$(CONTROLLER_GEN_VERSION)

# Generate CRD manifests from CRD type annotations into charts/platform-operator/crds/
# CRDs are managed by Flux (install.crds/upgrade.crds: CreateReplace in HelmRelease).
generate-crds:
	@mkdir -p charts/platform-operator/crds
	controller-gen crd:generateEmbeddedObjectMeta=true \
		paths="./api/v1alpha1/..." \
		output:crd:artifacts:config=charts/platform-operator/crds
	@echo "Done. CRDs updated in charts/platform-operator/crds/"

# Generate Helm chart documentation (README.md) via helm-docs
helm-docs:
	helm-docs --chart-search-root charts/

# Lint the Helm chart
helm-lint:
	helm lint charts/platform-operator

# Package the Helm chart
helm-package:
	helm package charts/platform-operator --destination bin/

# Generate CHANGELOG.md from conventional commits
changelog:
	git-cliff --config cliff.toml -o CHANGELOG.md

# DEPRECATED: releases are now fully automated via semantic-release in CI.
release:
	@echo "ERROR: manual releases are deprecated. Push conventional commits to main — CI handles releases automatically." && exit 1
