<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".metapatrol/forgejo-controller-lockup-dark.png">
    <img alt="metapatrol / forgejo-controller" src=".metapatrol/forgejo-controller-lockup-light.png" width="420">
  </picture>
</p>

<p align="center">
  <strong>Forgejo as Kubernetes resources: organisations, teams, users, repositories and their secrets, reconciled by a controller.</strong>
</p>

<p align="center">
  <a href="https://github.com/metapatrol/forgejo-controller/releases"><img alt="Release" src="https://img.shields.io/github/v/release/metapatrol/forgejo-controller?sort=semver"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
  <a href="https://github.com/metapatrol/forgejo-controller/pkgs/container/forgejo-controller"><img alt="Container image" src="https://img.shields.io/badge/image-ghcr.io-2496ed"></a>
  <img alt="Go" src="https://img.shields.io/badge/go-1.27-00add8">
</p>

<p align="center">
  <a href="docs/installation.md">Installation</a> ·
  <a href="docs/README.md">Documentation</a> ·
  <a href="docs/crd-reference.md">CRD reference</a> ·
  <a href="docs/faq.md">FAQ</a> ·
  <a href="CONTRIBUTING.md">Contributing</a> ·
  <a href="SECURITY.md">Security</a>
</p>

---

## Why

A self-hosted Forgejo collects a lot of state that nobody wrote down:
organizations and teams, who is in them, service accounts and their tokens,
repositories and their settings, branch protection, CI secrets, webhooks, the
OAuth clients that let other services log in with Forgejo. It is set up by
hand in the web UI, drifts, and cannot be rebuilt from anything.

forgejo-controller turns that state into Kubernetes resources. You declare it in
YAML next to the rest of your platform, review it in pull requests, roll it
out with Flux or Argo CD — and the controller makes Forgejo match, and keeps it
matching. Credentials it creates on the way, such as a service account's
token or an OAuth client secret, land in Kubernetes Secrets where the
workloads that need them can read them.

## How it works

```mermaid
flowchart LR
  gitops(["Git · Flux · Argo CD<br/>kubectl apply"])

  subgraph cluster["Kubernetes cluster"]
    crs["Custom resources<br/>Organization · Team · Repository<br/>User · ActionSecret · …"]
    controller["forgejo-controller"]
    secrets[("Secrets<br/>tokens · keys · OAuth clients")]
    apps(["Workloads"])
  end

  fj["Forgejo<br/>one or several instances"]

  gitops --> crs
  crs -- "watch" --> controller
  controller -- "admin API" --> fj
  controller -- "status" --> crs
  controller -- "writes" --> secrets
  secrets --> apps
```

- **Declarative.** Every resource says what should exist; the controller
  creates, updates and, where you allow it, deletes to match. Objects that
  already exist in Forgejo are adopted by name rather than recreated.
- **Namespaced.** Every kind lives in a namespace and reads its Secrets from
  there, so a team can declare what it owns in its own namespace. A resource
  binds to one `Forgejo` instance, which decides which namespaces may use it.
- **Kubernetes is the only API.** There is no REST endpoint and no separate
  CLI; `kubectl` is the client, and RBAC decides who may declare what.

## Features

**Accounts and access**

- `User` — accounts and service accounts, SSH keys generated on request,
  the admin flag, and a controller-managed personal access token in a Secret.
- `Organization`, `Team` and `Membership` — organizations, their teams with
  permissions and units, and who is in them.

**Repositories**

- `Repository` — units, merge behaviour, collaborators, team access, deploy
  keys (generated or given), the archived flag, and push mirrors — over SSH
  with a key Forgejo generates and a Secret to install it from, limited to the
  branches you name. Mirrors made by hand are adopted, not replaced.
- `BranchProtection` — who may push and merge, and whose approval counts.
- `Webhook` — on a repository or an organization, in any of Forgejo's hook
  flavours.

**CI and integration**

- `ActionSecret` and `ActionVariable` — Forgejo Actions secrets and variables
  from Kubernetes Secrets and ConfigMaps, at user, organization or repository
  scope, fanned out to several at once.
- `OAuthApplication` — Forgejo as the OIDC provider for the rest of the
  platform: client ID, client secret and every OIDC endpoint in a Secret, with
  the key names the consumer expects. The client secret is only rotated when
  something actually changed.

**Operations**

- One Deployment, one Helm chart, no database. Several Forgejo instances
  from one controller.
- `Retain` by default for what people use, `Delete` for credentials: dropping
  a manifest never deletes a repository unless you said so.
- Conflicts are refused, not raced: two resources claiming the same Forgejo
  object leave the older one in charge and the younger in `Error`.
- Prometheus metrics, a ready-made Grafana dashboard, and
  [`kubectl forgejo`](docs/kubectl-plugin.md) — a kubectl plugin for status,
  the resource tree and ready-to-paste OIDC client configuration.

## Quick start

You need a Kubernetes cluster, Helm, and a Forgejo instance the cluster can
reach, with an administrator account for the controller.

1. **Install the controller:**

   ```bash
   helm upgrade --install forgejo-controller \
     oci://ghcr.io/metapatrol/charts/forgejo-controller \
     --namespace forge-system --create-namespace
   ```

2. **Point it at your Forgejo**, with the admin credentials in a Secret beside
   the `Forgejo` resource:

   ```yaml
   apiVersion: v1
   kind: Secret
   metadata:
     name: forgejo-admin
     namespace: forgejo
   stringData:
     username: admin
     password: <password>
   ---
   apiVersion: forgejo.metapatrol.com/v1alpha1
   kind: Forgejo
   metadata:
     name: default
     namespace: forgejo
   spec:
     url: https://forgejo.example.com
     default: true          # resources that name no instance bind to this one
     credentialsSecretRef:
       name: forgejo-admin
   ```

3. **Declare something:**

   ```yaml
   apiVersion: forgejo.metapatrol.com/v1alpha1
   kind: Organization
   metadata:
     name: platform
     namespace: forgejo
   spec:
     displayName: Platform
     visibility: public
   ---
   apiVersion: forgejo.metapatrol.com/v1alpha1
   kind: Repository
   metadata:
     name: website          # the repository's name in Forgejo
     namespace: forgejo
   spec:
     ownerRef:
       name: platform
     defaultBranch: main
   ```

   Both turn `Ready` within seconds:

   ```bash
   kubectl get organizations,repositories -n forgejo
   ```

The [installation guide](docs/installation.md) goes through every step,
including credentials, multiple instances and namespaces, and what to check
when a resource does not become `Ready`.

## Documentation

| | |
|---|---|
| [Installation](docs/installation.md) | from nothing to a first reconciled resource, step by step |
| [CRD reference](docs/crd-reference.md) | every kind and every field, with examples |
| [kubectl plugin](docs/kubectl-plugin.md) | `kubectl forgejo get · status · tree · describe · oidc · rotate` |
| [Operations](docs/operations.md) | status, metrics, the dashboard, troubleshooting, upgrades |
| [Architecture](docs/architecture.md) | controllers, binding and claims, backoff |
| [Security](docs/security.md) | what the controller holds, what it writes, and who may use it |
| [FAQ](docs/faq.md) | why namespaced, why not Terraform, what happens on delete, and more |
| [Development](docs/development.md) | building, testing and changing it |
| [Vision](docs/VISION.md) | what is in scope and what is not |

## Status

forgejo-controller is in the 0.x series, and its API is `v1alpha1`: fields may
still change between minor versions, and the changelog says when. It runs in
production against Forgejo 16 — it has run against 15 as well — and manages
the Forgejo it is itself developed in.

## Contributing

This repository is developed in a private Forgejo and published here. Open
issues and pull requests on GitHub as usual;
[forgejo-github-bridge](https://github.com/metapatrol/forgejo-github-bridge)
carries them to the maintainers, and their answers come back the same way.
See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[Apache License 2.0](LICENSE)
