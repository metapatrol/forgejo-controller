.PHONY: generate generate-crds build test lint clean build-platformd build-platformctl build-all changelog helm-docs helm-lint helm-package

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

# Generate deepcopy + CRD manifests + API types
generate:
	controller-gen object:headerFile="hack/boilerplate.go.txt" paths="./..."
	@echo "NOTE: run 'cd api && oapi-codegen -config oapi-codegen.yaml openapi.yaml > gen.go' to regenerate API types"

# Generate CRD manifests from CRD type annotations directly into the Helm chart
generate-crds:
	@mkdir -p /tmp/crd-gen
	controller-gen crd:generateEmbeddedObjectMeta=true \
		paths="./api/v1alpha1/..." \
		output:crd:artifacts:config=/tmp/crd-gen
	@echo "Copying CRDs into Helm chart..."
	@for f in /tmp/crd-gen/*.yaml; do \
		name=$$(basename $$f); \
		{ echo '{{- if .Values.crds.install }}'; cat $$f; echo '{{- end }}'; } \
		> charts/platform-operator/templates/crds/$$name; \
	done
	@rm -rf /tmp/crd-gen
	@echo "Done. CRDs updated in charts/platform-operator/templates/crds/"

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
