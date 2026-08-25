# Vision — platform-operator

> **The platform-operator is the glue layer** for all platform-relevant components and user
> enablement. It lets you define your entire developer platform — forge, CI, users,
> teams, and secrets — as Kubernetes custom resources and have the operator reconcile them into
> reality.

---

## Core Idea

Modern developer platforms consist of many interconnected services: a code forge, a CI system,
team structures, user identities, and secrets. Managing these manually is
error-prone, hard to audit, and impossible to reproduce reliably.

The platform-operator solves this by providing a **declarative, Kubernetes-native API** for
the entire platform layer. You describe the desired state of your platform in YAML; the operator
continuously reconciles that state across all integrated systems.

```
Desired State (CRDs in K8s)  ──►  platform-operator  ──►  Actual State (Forgejo, Woodpecker)
```

Think of it as Crossplane or ACK — but purpose-built for your self-hosted developer platform.

---

## What's In Scope

The platform-operator manages resources across two external systems:

### Forge — Forgejo

- **Organizations** (`ForgeOrganization`) — create and configure Forgejo organizations
- **Teams** (`ForgeTeam`) — declare teams within organizations (permission, units, repo access)
- **Repositories** (`ForgeRepository`) — create repositories with CI activation
- **Users** (`PlatformUser`) — provision Forgejo accounts, register SSH keys, optionally
  auto-issue and lifecycle-manage per-user Personal Access Tokens
- **Memberships** (`TeamMember`) — authoritative association of a user with a named
  Forgejo team (team membership transitively grants org membership)
- **Actions secrets** (`ForgeActionSecret`) — sync K8s Secrets to Forgejo Actions
  secrets at user, organization or repository scope. Forgejo has no instance-wide
  Actions secret, so one CR can fan the same set out across several scopes.
- **Actions variables** (`ForgeActionVariable`) — the non-secret counterpart
  (`${{ vars.NAME }}`), sourced inline or from a ConfigMap. Values are readable,
  so the operator compares before writing instead of overwriting blindly.
- **OAuth2 applications** (`ForgeOAuthApplication`) — client registrations that turn
  Forgejo into the OIDC provider for the rest of the platform. Client ID, client
  secret and the OIDC endpoints land in a K8s Secret. Forgejo hands the secret out
  exactly once and regenerates it on every update, so the operator writes only on
  real drift — a steady-state reconcile never rotates.

### CI — Woodpecker

- **Organization-scoped secrets** (`CIOrganizationSecret`) — sync K8s Secrets to Woodpecker
  org secrets
- **Repository-scoped secrets** (`CIRepositorySecret`) — sync K8s Secrets to Woodpecker repo
  secrets
- **Global secrets** (`CIGlobalSecret`) — sync K8s Secrets to instance-wide Woodpecker global
  secrets; also supports resolving values from `PlatformUser` fields (e.g. `username`)

### Platform Root Config

- **Platform** (`Platform`) — the singleton root config CR. Holds connection details (URLs,
  admin token references) for Forgejo and Woodpecker. All other CRDs depend on it.

### Identity & Membership

- **PlatformUser** — represents a user identity across integrated services. One CR
  maps to one user in Forgejo (with optional SSH keypair and operator-managed
  Personal Access Token) and, when `serviceAccount: true`, also a Woodpecker
  service account with a copied admin-level token.
- **TeamMember** — authoritative association between a `PlatformUser` and a named
  Forgejo team. One TeamMember CR = one team membership. Reference the built-in
  `Owners` team to grant org-admin permissions.

---

## What's Out of Scope

The platform-operator deliberately **does not** manage:

| Concern | Managed by |
|---|---|
| Bot / agent management | [OpenClaw](https://github.com/openclaw) |
| Chat / messaging (Mattermost) | Mattermost operator / Helm chart |
| Application workloads | Application-specific operators / Argo CD / Flux |
| Kubernetes cluster provisioning | Cluster API / k3s / kubeadm |
| Observability (metrics, logs, tracing) | Prometheus / Grafana / Loki stack |
| DNS / ingress / TLS | cert-manager / external-dns |

---

## Design Principles

### One Operator, One Binary

All controllers run in a single `platformd` binary. No separate operator per service. This
reduces operational complexity and makes deployment straightforward (one Helm chart, one Pod).

### Cluster-Scoped CRDs

Most platform resources are cluster-scoped. Platform users, organizations, teams, and
repositories are not namespace-specific — they represent global platform constructs.
CI secret CRDs are namespace-scoped to support multi-tenant secret management.

### Idempotent Reconciliation

Every controller implements fully idempotent `Ensure*` operations. Running reconcile N times
produces the same result as running it once. This means:
- Safe to restart the operator at any time
- Safe to re-apply CRs without side effects
- External drift is corrected on the next reconcile cycle

### Graceful Degradation

If an external service is temporarily unavailable, the operator:
1. Records the error in `status.lastError`
2. Increments `status.retryCount`
3. Requeues with exponential backoff (base: 10s, factor: 2×, max: 10min)

Other controllers are not affected. The Platform CR becoming temporarily unreachable does not
crash the operator — it simply retries.

### Self-Update via platformctl

The operator ships a companion CLI (`platformctl`) that can trigger in-cluster self-updates
via `platformd`. This allows zero-downtime operator upgrades initiated from outside the cluster
without requiring `kubectl` access to the operator namespace.

### DeletionPolicy: Retain by Default

External resources (Forgejo orgs, users, repos) are **retained** when a CR is deleted unless
`spec.deletionPolicy: Delete` is explicitly set. This prevents accidental data loss.

---

## Technology Stack

| Component | Technology |
|---|---|
| Language | Go 1.23+ |
| Controller framework | controller-runtime (Kubebuilder) |
| CRD API group | `metapatrol.local/v1alpha1` |
| Forgejo client | `code.gitea.io/sdk/gitea` |
| Woodpecker client | `go.woodpecker-ci.org/woodpecker/v3/woodpecker-go` |
| Packaging | Helm chart |
| CI | Woodpecker CI |

---

## Roadmap Ideas

- Webhook-based instant reconcile (vs. polling)
- Cross-operator secret rotation coordination
- `PlatformUser` OIDC/SSO attribute sync
- `ForgeRepository` topic / branch protection rules
- Audit log CRD for tracking external changes
