# Vision — forgejo-controller

> **The forgejo-controller is the glue layer** for all platform-relevant components and user
> enablement. It lets you define your entire developer platform — forge, CI, users,
> teams, and secrets — as Kubernetes custom resources and have the controller reconcile them into
> reality.

---

## Core Idea

A developer platform built around a self-hosted forge accumulates a lot of state in it:
organizations and teams, user and service accounts, repositories and their settings, CI
secrets and variables, webhooks, OAuth clients. Managing these manually is
error-prone, hard to audit, and impossible to reproduce reliably.

The forgejo-controller solves this by providing a **declarative, Kubernetes-native API** for
the entire forge. You describe the desired state of your platform in YAML; the controller
continuously reconciles that state across all integrated systems.

```
Desired State (CRDs in K8s)  ──►  forgejo-controller  ──►  Actual State (Forgejo)
```

Think of it as Crossplane or ACK — but purpose-built for your self-hosted developer platform.

---

## What's In Scope

The forgejo-controller manages one external system, Forgejo:

### Forge — Forgejo

- **Organizations** (`Organization`) — create and configure Forgejo organizations
- **Teams** (`Team`) — declare teams within organizations (permission, units, repo access)
- **Repositories** (`Repository`) — create repositories with CI activation
- **Users** (`User`) — provision Forgejo accounts, register SSH keys, optionally
  auto-issue and lifecycle-manage per-user Personal Access Tokens
- **Memberships** (`Membership`) — authoritative association of a user with a named
  Forgejo team (team membership transitively grants org membership)
- **Actions secrets** (`ActionSecret`) — sync K8s Secrets to Forgejo Actions
  secrets at user, organization or repository scope. Forgejo has no instance-wide
  Actions secret, so one CR can fan the same set out across several scopes.
- **Actions variables** (`ActionVariable`) — the non-secret counterpart
  (`${{ vars.NAME }}`), sourced inline or from a ConfigMap. Values are readable,
  so the controller compares before writing instead of overwriting blindly.
- **OAuth2 applications** (`OAuthApplication`) — client registrations that turn
  Forgejo into the OIDC provider for the rest of the platform. Client ID, client
  secret and the OIDC endpoints land in a K8s Secret. Forgejo hands the secret out
  exactly once and regenerates it on every update, so the controller writes only on
  real drift — a steady-state reconcile never rotates.

### Forgejo Root Config

- **Forgejo** (`Forgejo`) — the instance CR, one per Forgejo. Holds connection details (URLs,
  admin credentials) for Forgejo. All other CRDs depend on it.

### Identity & Membership

- **User** — represents a user identity across integrated services. One CR
  maps to one user in Forgejo (with optional SSH keypair and controller-managed
  Personal Access Token).
- **Membership** — authoritative association between a `User` and a named
  Forgejo team. One Membership CR = one team membership. Reference the built-in
  `Owners` team to grant org-admin permissions.

---

## What's Out of Scope

The forgejo-controller deliberately **does not** manage:

| Concern | Managed by |
|---|---|
| Installing and upgrading Forgejo itself | Forgejo's Helm chart |
| Chat / messaging | its own operator or Helm chart |
| Application workloads | Application-specific operators / Argo CD / Flux |
| Kubernetes cluster provisioning | Cluster API / k3s / kubeadm |
| Observability (metrics, logs, tracing) | Prometheus / Grafana / Loki stack |
| DNS / ingress / TLS | cert-manager / external-dns |

---

## Design Principles

### One Controller, One Binary

All reconcilers run in a single `forgejo-controller` binary. No separate controller per service. This
reduces operational complexity and makes deployment straightforward (one Helm chart, one Pod).

### Namespaced, and Bound to an Instance

Every kind is namespaced, and every Secret it reads resolves in its own namespace.
A resource binds to one `Forgejo` — named in `spec.forgejoRef`, or the one marked
`spec.default` — and an instance limits which namespaces may bind to it with
`spec.allowedFrom`. So a team can declare what it owns in its own namespace without
write access to anyone else's, and several Forgejo instances can be managed side by
side. See [the namespaced resource model](./design/namespaced-resource-model.md).

### Idempotent Reconciliation

Every controller implements fully idempotent `Ensure*` operations. Running reconcile N times
produces the same result as running it once. This means:
- Safe to restart the controller at any time
- Safe to re-apply CRs without side effects
- External drift is corrected on the next reconcile cycle

### Graceful Degradation

If an external service is temporarily unavailable, the controller:
1. Records the error in `status.lastError`
2. Increments `status.retryCount`
3. Requeues with exponential backoff (base: 10s, factor: 2×, max: 10min)

Other controllers are not affected. The Forgejo CR becoming temporarily unreachable does not
crash the controller — it simply retries.

### DeletionPolicy: Retain What People Use

Organizations, users, teams, repositories, memberships and branch protections are
**retained** when their CR is deleted, unless `spec.deletionPolicy: Delete` is set —
dropping a manifest should not delete something people are using. Credentials
(Actions secrets and variables, OAuth applications) default to `Delete`: a credential
should not outlive the declaration that created it. See
[Deletion policy](./crd-reference.md#deletion-policy).

---

## Technology Stack

| Component | Technology |
|---|---|
| Language | Go 1.27 |
| Controller framework | controller-runtime (Kubebuilder) |
| CRD API group | `forgejo.metapatrol.com/v1alpha1` |
| Forgejo client | `code.gitea.io/sdk/gitea` |
| Packaging | Helm chart, container image on ghcr.io |
| CI | Forgejo Actions |

---

## Roadmap Ideas

- Webhook-based instant reconcile (vs. polling)
- Cross-controller secret rotation coordination
- `User` OIDC/SSO attribute sync
- Audit log CRD for tracking external changes
