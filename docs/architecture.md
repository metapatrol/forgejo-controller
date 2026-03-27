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
        Zot["Zot\n(OCI registry)"]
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

    %% Platform is root config
    Platform -.->|provides clients to| platformd

    %% External system calls
    platformd -->|"users, SSH keys"| Forgejo
    platformd -->|"orgs, teams, repos"| Forgejo
    platformd -->|"registry API keys"| Zot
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
| `PlatformReconciler` | `Platform` | — | Initialises `clients.Store` with Forgejo, Woodpecker, Zot clients |
| `PlatformUserReconciler` | `PlatformUser` | Forgejo, Zot | `EnsureUser`, `EnsureSSHKey`, `EnsureRegistryKey` |
| `TeamMemberReconciler` | `TeamMember` | Forgejo | `EnsureOrgMembership`, `EnsureTeamMembership` |
| `ForgeOrganizationReconciler` | `ForgeOrganization` | Forgejo | `EnsureOrg` |
| `ForgeTeamReconciler` | `ForgeTeam` | Forgejo | `EnsureTeam`, `SyncNamedTeamMembers` |
| `ForgeRepositoryReconciler` | `ForgeRepository` | Forgejo, Woodpecker | `EnsureRepo`, `EnsureRepoActive` |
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
    participant Zot

    PlatformReconciler->>Store: Refresh(ctx, k8sClient, platform)
    Store->>K8s: Get forgejo token secret
    Store->>K8s: Get woodpecker token secret
    Store->>K8s: Get zot admin secret (if registry configured)
    Store->>Forgejo: Initialise forgejo.Client
    Store->>Woodpecker: Initialise woodpecker.Client
    Store->>Zot: Initialise zot.Client (optional)
    Store-->>PlatformReconciler: clients ready
```

All other reconcilers call `clients.Store.Forgejo()` / `clients.Store.Woodpecker()` /
`clients.Store.Registry()`. If the store is not yet initialised (Platform not yet synced),
they requeue with a fixed `requeueNotReady = 10s` delay — **without** incrementing the
retry counter.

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
