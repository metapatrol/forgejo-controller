# Tool versions — single source of truth for local + CI
CONTROLLER_GEN_VERSION ?= v0.20.1
# Pinned here rather than in a CI image tag, so that `make lint` and the ci.yml
# lint job cannot drift apart.
#
# This must be a full release tag. The Woodpecker step pinned the *image* tag
# golangci/golangci-lint:v2.11, which Docker resolves to the newest v2.11.x;
# the install script the workflow uses fetches a GitHub release, and there is
# no release called v2.11 — only v2.11.0 through v2.11.4.
GOLANGCI_LINT_VERSION ?= v2.15.0
GITLEAKS_VERSION ?= v8.30.1

.PHONY: secret-scan secret-scan-history generate generate-crds build test integration-test lint clean build-forgejo-controller build-kubectl-forgejo build-all changelog helm-docs helm-lint helm-package install-tools cluster-test cluster-fixtures

VERSION ?= $(shell git describe --tags --always --dirty)

build:
	go build ./...

test:
	go test -v -count=1 ./...

# System tests against a live cluster: binding, ownership and admission, checked
# against a real API server rather than a fake client. Needs KUBECONFIG pointing
# at a cluster running the controller, with a Forgejo in each of two namespaces.
#
#   make cluster-test KUBECONFIG=... FORGEJO_A=forgejo-a FORGEJO_B=forgejo-b
#
# It creates and removes everything it uses. Safe to run repeatedly, and worth
# running after anything that touches binding or claims — that is where the bugs
# a fake client cannot show have all been.
cluster-test:
	./tests/cluster/edge-cases.sh

# The two Forgejo objects the suite needs, for a cluster that has the instances
# and nothing declaring them — which is how a fresh CAPI test cluster arrives.
# Run once per cluster; it leaves an existing Forgejo untouched.
#
#   make cluster-fixtures KUBECONFIG=... FORGEJO_A=forgejo-a FORGEJO_B=forgejo-b
cluster-fixtures:
	./tests/cluster/fixtures.sh

# Run integration tests (requires INTEGRATION=true and service credentials).
# Set FORGEJO_URL and FORGEJO_TOKEN (or FORGEJO_USERNAME + FORGEJO_PASSWORD) before running.
integration-test:
	INTEGRATION=true go test ./tests/integration/... -v -timeout 5m

lint:
	golangci-lint run ./...

clean:
	rm -f forgejo-controller kubectl-forgejo forgejo-controller-* kubectl-forgejo-*
	rm -rf bin/

# Build binaries for current platform (quick dev build)
build-forgejo-controller:
	CGO_ENABLED=0 go build \
		-ldflags="-s -w -X main.version=$(VERSION) -X main.commit=$(shell git rev-parse --short HEAD) -X main.builtAt=$(shell date -u +%Y-%m-%dT%H:%M:%SZ)" \
		-o bin/forgejo-controller ./cmd/forgejo-controller

# kubectl plugin: kubectl finds it on PATH as "kubectl-forgejo" and exposes it
# as "kubectl forgejo <command>".
build-kubectl-forgejo:
	CGO_ENABLED=0 go build -ldflags="-s -w -X main.version=$(VERSION)" \
		-o bin/kubectl-forgejo ./cmd/kubectl-forgejo

# Cross-compile all binaries for release platforms
build-all:
	@mkdir -p bin
	@for bin in forgejo-controller kubectl-forgejo; do \
		for arch in amd64 arm64; do \
			echo "Building $$bin linux/$$arch..."; \
			CGO_ENABLED=0 GOOS=linux GOARCH=$$arch go build \
				-ldflags="-X main.version=$(VERSION)" \
				-o bin/$$bin-linux-$$arch ./cmd/$$bin; \
		done; \
	done

# Generate deepcopy
generate:
	controller-gen object paths="./..."

# Install pinned tool versions
install-tools:
	go install sigs.k8s.io/controller-tools/cmd/controller-gen@$(CONTROLLER_GEN_VERSION)
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

# Generate CRD manifests from CRD type annotations into charts/forgejo-controller/crds/
# CRDs are managed by Flux (install.crds/upgrade.crds: CreateReplace in HelmRelease).
generate-crds:
	@mkdir -p charts/forgejo-controller/crds
	controller-gen crd:generateEmbeddedObjectMeta=true \
		paths="./api/v1alpha1/..." \
		output:crd:artifacts:config=charts/forgejo-controller/crds
	@echo "Done. CRDs updated in charts/forgejo-controller/crds/"

# Generate Helm chart documentation (README.md) via helm-docs
helm-docs:
	helm-docs --chart-search-root charts/

# Lint the Helm chart
helm-lint:
	helm lint charts/forgejo-controller

# Package the Helm chart
helm-package:
	helm package charts/forgejo-controller --destination bin/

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
