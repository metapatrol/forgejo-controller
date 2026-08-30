# Documentation

- **[Architecture](./architecture.md)** — how the operator is put together
- **[CRD Reference](./crd-reference.md)** — every field of all 10 CRDs
- **[kubectl plugin](./kubectl-plugin.md)** — `kubectl forge get | status | tree | describe | oidc | rotate`
- **[Vision](./VISION.md)** — where this is going
- **[Sequence diagrams](./sequences/)** — per-controller lifecycles
- **[Design: namespaced resource model](./design/namespaced-resource-model.md)** — the shape the next major version takes
- **[System tests](../tests/cluster/edge-cases.sh)** — binding, ownership and admission against a live cluster (`make cluster-test`)
- **[Design: hard fork](./design/hard-fork.md)** — naming, what carries over, migrating a live cluster
