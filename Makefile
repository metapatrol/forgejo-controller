# Tool versions — single source of truth for local + CI
CONTROLLER_GEN_VERSION ?= v0.20.1
# Pinned here rather than in a CI image tag, so that `make lint` and the ci.yml
# lint job cannot drift apart.
#
# This must be a full release tag. The Woodpecker step pinned the *image* tag
# golangci/golangci-lint:v2.11, which Docker resolves to the newest v2.11.x;
# the install script the workflow uses fetches a GitHub release, and there is
# no release called v2.11 — only v2.11.0 through v2.11.4.
GOLANGCI_LINT_VERSION ?= v2.11.4
GITLEAKS_VERSION ?= v8.30.1

.PHONY: secret-scan secret-scan-history generate generate-crds build test integration-test lint clean build-forged build-forgectl build-kubectl-forge build-all changelog helm-docs helm-lint helm-package install-tools

VERSION ?= $(shell git describe --tags --always --dirty)

build:
	go build ./...

test:
	go test -v -count=1 ./...

# Run integration tests (requires INTEGRATION=true and service credentials).
# Set FORGEJO_URL and FORGEJO_TOKEN (or FORGEJO_USERNAME + FORGEJO_PASSWORD) before running.
integration-test:
	INTEGRATION=true go test ./tests/integration/... -v -timeout 5m

lint:
	golangci-lint run ./...

clean:
	rm -f forged forgectl kubectl-forge forged-* forgectl-* kubectl-forge-*
	rm -rf bin/

# Build binaries for current platform (quick dev build)
build-forged:
	CGO_ENABLED=0 go build \
		-ldflags="-s -w -X main.version=$(VERSION) -X main.commit=$(shell git rev-parse --short HEAD) -X main.builtAt=$(shell date -u +%Y-%m-%dT%H:%M:%SZ)" \
		-o bin/forged ./cmd/forged

build-forgectl:
	CGO_ENABLED=0 go build -ldflags="-X main.version=$(VERSION)" \
		-o bin/forgectl ./cmd/forgectl

# kubectl plugin: kubectl finds it on PATH as "kubectl-forge" and exposes it
# as "kubectl forge <command>".
build-kubectl-forge:
	CGO_ENABLED=0 go build -ldflags="-s -w -X main.version=$(VERSION)" \
		-o bin/kubectl-forge ./cmd/kubectl-forge

# Cross-compile all binaries for release platforms
build-all:
	@mkdir -p bin
	@for bin in forged forgectl kubectl-forge; do \
		for arch in amd64 arm64; do \
			echo "Building $$bin linux/$$arch..."; \
			CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build \
				-ldflags="-X main.version=$(VERSION)" \
				-o bin/$$bin-linux-$$arch ./cmd/$$bin; \
		done; \
	done

# Generate deepcopy + CRD manifests + API types
generate:
	controller-gen object paths="./..."
	@echo "NOTE: run 'cd api && oapi-codegen -config oapi-codegen.yaml openapi.yaml' to regenerate API types"
	@echo "      (the config sets output: gen.go — the tool writes the file, do not redirect stdout into it)"

# Install pinned tool versions
install-tools:
	go install sigs.k8s.io/controller-tools/cmd/controller-gen@$(CONTROLLER_GEN_VERSION)
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

# Generate CRD manifests from CRD type annotations into charts/forged/crds/
# CRDs are managed by Flux (install.crds/upgrade.crds: CreateReplace in HelmRelease).
generate-crds:
	@mkdir -p charts/forged/crds
	controller-gen crd:generateEmbeddedObjectMeta=true \
		paths="./api/v1alpha1/..." \
		output:crd:artifacts:config=charts/forged/crds
	@echo "Done. CRDs updated in charts/forged/crds/"

# Generate Helm chart documentation (README.md) via helm-docs
helm-docs:
	helm-docs --chart-search-root charts/

# Lint the Helm chart
helm-lint:
	helm lint charts/forged

# Package the Helm chart
helm-package:
	helm package charts/forged --destination bin/

# Cross-compile forgectl for all supported platforms
build-forgectl-all:
	@mkdir -p bin
	GOOS=linux GOARCH=amd64 go build -ldflags="-X main.version=$(VERSION)" -o bin/forgectl-linux-amd64 ./cmd/forgectl
	GOOS=linux GOARCH=arm64 go build -ldflags="-X main.version=$(VERSION)" -o bin/forgectl-linux-arm64 ./cmd/forgectl

# Generate manifest.json from cross-compiled binaries
generate-manifest:
	go run ./cmd/internal/gen-manifest bin/ $(VERSION) > cmd/forged/embedded/manifest.json

# Copy binaries to embedded directory
embed-binaries:
	cp bin/forgectl-* cmd/forged/embedded/

# Verify embedded manifest
verify-manifest:
	go run ./cmd/internal/gen-manifest --verify cmd/forged/embedded/

# Full build: cross-compile → embed → verify → build forged
build-forged-release: build-forgectl-all generate-manifest embed-binaries verify-manifest
	CGO_ENABLED=0 go build -ldflags="-X main.version=$(VERSION)" -o bin/forged ./cmd/forged

# Generate CHANGELOG.md from conventional commits
changelog:
	git-cliff --config cliff.toml -o CHANGELOG.md

# DEPRECATED: releases are now fully automated via semantic-release in CI.
release:
	@echo "ERROR: manual releases are deprecated. Push conventional commits to main — CI handles releases automatically." && exit 1

# gitleaks, downloaded rather than compiled: it is a static binary and the
# release tarball is seconds where `go install` is a minute of dependencies.
bin/gitleaks:
	@mkdir -p bin
	curl -sSfL "https://github.com/gitleaks/gitleaks/releases/download/$(GITLEAKS_VERSION)/gitleaks_$(GITLEAKS_VERSION:v%=%)_linux_x64.tar.gz" \
		| tar xz -C bin gitleaks
	@chmod +x bin/gitleaks

# What ci.yml runs. The working tree, so the result depends only on the commit
# under test and not on how much history the checkout happened to fetch.
secret-scan: bin/gitleaks
	bin/gitleaks dir . --no-banner --redact

# The whole history, for an audit. Deliberately not in CI: a leak in an old
# commit would turn every run red until the history is rewritten, which is a
# decision to take once and not a gate on unrelated work.
secret-scan-history: bin/gitleaks
	bin/gitleaks git . --no-banner --redact
