# Documentation

forgejo-controller manages what is in a Forgejo — accounts, organizations,
teams, repositories, CI secrets, webhooks, OAuth clients — as Kubernetes
resources.

## Getting started

| | |
|---|---|
| [Installation](installation.md) | from nothing to a first reconciled resource, step by step: the chart, the admin account, the `Forgejo` resource, namespaces |
| [CRD reference](crd-reference.md) | every field of all eleven kinds, with examples |
| [FAQ](faq.md) | short answers to the questions that come up first |

## Using it

| | |
|---|---|
| [kubectl plugin](kubectl-plugin.md) | `kubectl forgejo get · status · tree · describe · oidc · rotate` |
| [Operations](operations.md) | health, metrics and alerts, logs, troubleshooting, rotating credentials, drift, upgrades |
| [Grafana dashboard](../charts/forgejo-controller-grafana-dashboard/README.md) | the dashboard chart |
| [Samples](../samples/) | one manifest per kind |

## Understanding it

| | |
|---|---|
| [Architecture](architecture.md) | controllers, binding and claims, client setup, backoff, admission webhooks |
| [Security](security.md) | what the controller holds, who can make it act, what it reads and writes |
| [Sequence diagrams](sequences/) | each controller's reconcile, step by step |
| [Vision](VISION.md) | what is in scope, what is not, and the principles |
| [Design: namespaced resource model](design/namespaced-resource-model.md) | why every kind is namespaced, and how binding and claims work |
| [Design: hard fork](design/hard-fork.md) | the fork from platform-operator: naming, versioning, migration |

## Changing it

| | |
|---|---|
| [Development](development.md) | layout, tools, tests, running it locally, changing the API, releases |
| [Chart values](../charts/forgejo-controller/README.md) | the Helm chart's values, generated |
| [CI](../.forgejo/README.md) | what the workflows do and what they need |
