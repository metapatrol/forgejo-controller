# Development

Building, testing and changing forgejo-controller. How contributions reach the
maintainers is in [CONTRIBUTING.md](../CONTRIBUTING.md).

**Contents**

- [Layout](#layout)
- [Tools](#tools)
- [Building](#building)
- [Tests](#tests)
- [Running it locally](#running-it-locally)
- [Changing the API](#changing-the-api)
- [Releases](#releases)

## Layout

```
api/v1alpha1/             the custom resource types; CRDs are generated from them
cmd/forgejo-controller/   the controller: flags, manager, controller registration
cmd/kubectl-forgejo/        the kubectl plugin
internal/controller/      one reconciler per kind, plus binding, claims and backoff
internal/adapters/forgejo the Forgejo API client the reconcilers talk to
internal/adapters/mocks   a fake of it, for the tests
internal/clients/         the per-instance client store and credential resolution
internal/webhook/         the validating admission webhooks
internal/metrics/         the controller's own Prometheus metrics
charts/forgejo-controller/ the Helm chart; crds/ is generated
charts/…-grafana-dashboard  the dashboard chart
samples/                  one example manifest per kind
tests/integration/        tests against a real Forgejo
tests/cluster/            system tests against a real cluster
docs/                     this documentation
```

Reconcilers never call Forgejo directly: they go through the interface in
`internal/adapters/forgejo`, which is what lets the unit tests replace Forgejo
with the fake in `internal/adapters/mocks`.

## Tools

Go 1.27, and for the generators and checks:

```bash
make install-tools      # controller-gen and golangci-lint, at the pinned versions
```

helm and [helm-docs](https://github.com/norwoodj/helm-docs) for the chart
targets. The pinned versions are at the top of the `Makefile`, which CI reads
too, so a local run and CI cannot drift apart.

## Building

```bash
make build                  # compile everything
make build-forgejo-controller   # the controller → bin/forgejo-controller
make build-kubectl-forgejo    # the kubectl plugin → bin/kubectl-forgejo
docker build .              # the image
```

## Tests

```bash
make test           # unit tests: controllers against a fake client and a fake Forgejo
make lint           # golangci-lint
make secret-scan    # gitleaks over the working tree
make helm-lint
```

**Integration tests** run the Forgejo adapter against a real instance. They
are skipped unless `INTEGRATION=true`:

```bash
FORGEJO_URL=https://forgejo.example.com FORGEJO_TOKEN=… make integration-test
# or FORGEJO_USERNAME and FORGEJO_PASSWORD instead of the token
```

Use a disposable instance: they create and delete organizations, teams,
repositories and OAuth applications.

**System tests** check binding, ownership and admission against a real API
server, which a fake client cannot — a schema that makes an optional field
required, a watch that does not fire. They need a cluster running the
controller and two Forgejo instances:

```bash
make cluster-fixtures KUBECONFIG=… FORGEJO_A=forgejo-a FORGEJO_B=forgejo-b   # once per cluster
make cluster-test     KUBECONFIG=… FORGEJO_A=forgejo-a FORGEJO_B=forgejo-b
```

They create what they use and remove it on exit, also on failure. Worth running
after anything that touches binding or claims.

## Running it locally

Against a cluster from your kubeconfig, without the admission webhooks (they
need a serving certificate):

```bash
kubectl apply --server-side -f charts/forgejo-controller/crds/
go run ./cmd/forgejo-controller --disable-webhooks --log-format text
```

Make sure no other instance of the controller reconciles the same resources at
the same time — scale the in-cluster one to zero, or use a cluster of your
own.

## Changing the API

After changing a type in `api/v1alpha1`:

```bash
make generate        # zz_generated.deepcopy.go
make generate-crds   # charts/forgejo-controller/crds/
```

and commit what changed. CI fails when either is out of date, and the same
for the chart READMEs (`make helm-docs`). The field comments become the CRD's
descriptions and what `kubectl explain` shows, so write them for users.

A change to a CRD reaches users only if they apply it: Helm does not upgrade
CRDs. Say so in the commit message, and in the pull request.

## Releases

Releases are automatic. Commits follow
[Conventional Commits](https://www.conventionalcommits.org/); when `develop`
is merged into `main`, semantic-release in the maintainers' Forgejo decides the
version from them, writes the changelog, sets the chart versions and tags the
release. In 0.x, a breaking change bumps the minor version.

The tag reaches GitHub through the push mirror, where
[`.github/workflows/publish.yml`](../.github/workflows/publish.yml) builds the
image and both charts to ghcr.io and creates the GitHub release with the
binaries. What the Forgejo workflows do is described in
[.forgejo/README.md](../.forgejo/README.md).
