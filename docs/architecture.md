# Architecture — platform-operator

This document describes the high-level component architecture of the platform-operator.

---

## Component Diagram

```mermaid
graph TB
    subgraph "Kubernetes Cluster"
        subgraph "platform-system namespace"
            platformd["platformd\n(controller-manager)"]
            platformctl["platformctl\n(CLI / self-update)"]
        end

        subgraph "CRDs — metapatrol.local/v1alpha1"
            Platform["Platform\n(root config)"]

            subgraph "Identity CRDs"
                PlatformUser["PlatformUser"]
                TeamMember["TeamMember"]
            end

            subgraph "Forge CRDs"
                ForgeOrg["ForgeOrganization"]
                ForgeTeam["ForgeTeam"]
                ForgeRepo["ForgeRepository"]
                ForgeWebhook["ForgeWebhook"]
                ForgeOAuthApp["ForgeOAuthApplication"]
            end

            subgraph "CI Secret CRDs"
                CIGlobal["CIGlobalSecret"]
                CIOrg["CIOrganizationSecret"]
                CIRepo["CIRepositorySecret"]
                CICronJob["CICronJob"]
            end
        end
    end

    subgraph "External Systems"
        Forgejo["Forgejo\n(code forge)"]
        Woodpecker["Woodpecker CI"]
    end

    %% Controller-CRD relationships
    platformd -->|reconciles| Platform
    platformd -->|reconciles| PlatformUser
    platformd -->|reconciles| TeamMember
    platformd -->|reconciles| ForgeOrg
    platformd -->|reconciles| ForgeTeam
    platformd -->|reconciles| ForgeRepo
    platformd -->|reconciles| CIGlobal
    platformd -->|reconciles| CIOrg
    platformd -->|reconciles| CIRepo
    platformd -->|reconciles| CICronJob
    platformd -->|reconciles| ForgeWebhook
    platformd -->|reconciles| ForgeOAuthApp

    %% Platform is root config
    Platform -.->|provides clients to| platformd

    %% External system calls
    platformd -->|"users, SSH keys"| Forgejo
    platformd -->|"orgs, teams, repos"| Forgejo
    platformd -->|"global/org/repo secrets"| Woodpecker

    %% platformctl self-update
    platformctl -->|"self-update trigger"| platformd
```

---

## Controllers

The operator runs one reconciler per CRD kind. All reconcilers share a single
`clients.Store` that is initialised (and refreshed) by the `PlatformReconciler`.

| Controller | CRD | External System | Key Operation |
|---|---|---|---|
| `PlatformReconciler` | `Platform` | — | Initialises `clients.Store` with Forgejo and Woodpecker clients |
| `PlatformUserReconciler` | `PlatformUser` | Forgejo, Woodpecker | `EnsureUser`, `EnsureSSHKey`, Woodpecker service-account provisioning, **operator-managed Forgejo PAT** (opt-in via `spec.forgejoToken`) |
| `TeamMemberReconciler` | `TeamMember` | Forgejo | `EnsureTeamMembership` (authoritative grant of org+team membership) |
| `ForgeOrganizationReconciler` | `ForgeOrganization` | Forgejo | `EnsureOrg` |
| `ForgeTeamReconciler` | `ForgeTeam` | Forgejo | `EnsureTeam` (team declaration only — no member sync) |
| `ForgeRepositoryReconciler` | `ForgeRepository` | Forgejo, Woodpecker | `EnsureRepo`, `EnsureRepoActive` |
| `ForgeOAuthApplicationReconciler` | `ForgeOAuthApplication` | Forgejo | `FindOAuthApp`/`CreateOAuthApp`/`UpdateOAuthApp` — drift-gated, because every update regenerates the client secret |
| `CIGlobalSecretReconciler` | `CIGlobalSecret` | Woodpecker | `EnsureGlobalSecret` (multi-secret) |
| `CIOrganizationSecretReconciler` | `CIOrganizationSecret` | Woodpecker | `EnsureSecret` (org-scoped) |
| `CIRepositorySecretReconciler` | `CIRepositorySecret` | Woodpecker | `EnsureSecret` (repo-scoped) |

---

## Client Initialisation Flow

The `PlatformReconciler` is the gatekeeper for external service access. When the `Platform`
CR is created or updated, it refreshes the shared `clients.Store`:

```mermaid
sequenceDiagram
    participant PlatformReconciler
    participant Store as clients.Store
    participant K8s as Kubernetes Secrets
    participant Forgejo
    participant Woodpecker

    PlatformReconciler->>Store: Refresh(ctx, k8sClient, platform)
    Store->>K8s: Get forgejo token secret
    Store->>K8s: Get woodpecker token secret
    Store->>Forgejo: Initialise forgejo.Client
    Store->>Woodpecker: Initialise woodpecker.Client
    Store-->>PlatformReconciler: clients ready
```

All other reconcilers call `clients.Store.Forgejo()` / `clients.Store.Woodpecker()`.
If the store is not yet initialised (Platform not yet synced),
they requeue with a fixed `requeueNotReady = 10s` delay — **without** incrementing the
retry counter.

---

## Per-User Forgejo Authentication (PAT Provisioning)

The Forgejo SDK on the shared `forgejo.Client` is configured with admin credentials,
which is sufficient for org/team/repo operations. The per-user token endpoint
(`POST /api/v1/users/{user}/tokens`) however only accepts Basic Auth as the **target
user** — there is no admin sudo for it.

To support `spec.forgejoToken` on `PlatformUser`, the adapter builds a one-shot HTTP
client (mirroring the configured base URL and TLS posture) authenticating as the
user, using the password read from the `spec.credentials.secretRef` Secret. This
path lives in `internal/adapters/forgejo/user_pat.go`; the main SDK-backed client
state is untouched. Validation in the `PlatformUserValidator` webhook rejects
`forgejoToken` configurations without an accompanying `credentials.secretRef`.

---

## Self-Update Flow (platformctl → platformd)

```mermaid
sequenceDiagram
    actor Admin
    participant platformctl
    participant platformd
    participant K8s as Kubernetes API

    Admin->>platformctl: platformctl self-update --version v1.2.3
    platformctl->>platformd: POST /api/v1/update (version, image ref)
    platformd->>K8s: Update Deployment image tag
    K8s-->>platformd: ok
    platformd-->>platformctl: {"status": "updating"}
    platformctl-->>Admin: Update triggered, new version: v1.2.3
```

---

## Error Handling & Backoff

All reconcilers use a shared exponential backoff strategy from `internal/controller/backoff.go`:

| Parameter | Value |
|---|---|
| Base delay | 10s |
| Factor | 2× |
| Maximum delay | 10min (600s) |

On failure: increment `status.retryCount`, set `status.lastError`, set `status.phase = Error`,
requeue after `requeueBackoff(retryCount)`.

On recovery: reset `status.retryCount = 0`, clear `status.lastError`, set `status.phase = Ready`.

See [docs/sequences/error-handling.md](./sequences/error-handling.md) for diagrams.

---

## Admission Webhooks

The operator ships three validating admission webhooks:

| Webhook | Resource | Validates |
|---|---|---|
| `PlatformValidator` | `Platform` | `spec.forgejo.url`, `spec.forgejo.tokenSecretRef.name` |
| `ForgeRepositoryValidator` | `ForgeRepository` | `spec.organization`, `metadata.name` |
| `TeamMemberValidator` | `TeamMember` | `spec.userRef`, `spec.organization` |

See [docs/sequences/webhooks.md](./sequences/webhooks.md) for validation flow diagrams.
