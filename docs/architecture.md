# Architecture — forge-operator

This document describes the high-level component architecture of the forge-operator.

---

## Component Diagram

```mermaid
graph TB
    subgraph "Kubernetes Cluster"
        subgraph "forge-system namespace"
            forge-operator["forge-operator\n(controller-manager)"]
        end

        subgraph "CRDs — forge.metapatrol.com/v1alpha1"
            Forgejo["Forgejo\n(root config)"]

            subgraph "Identity CRDs"
                User["User"]
                Membership["Membership"]
            end

            subgraph "Forge CRDs"
                ForgeOrg["Organization"]
                Team["Team"]
                ForgeRepo["Repository"]
                Webhook["Webhook"]
                ForgeOAuthApp["OAuthApplication"]
            end
        end
    end

    subgraph "External Systems"
        Forgejo["Forgejo\n(code forge)"]
    end

    %% Controller-CRD relationships
    forge-operator -->|reconciles| Forgejo
    forge-operator -->|reconciles| User
    forge-operator -->|reconciles| Membership
    forge-operator -->|reconciles| ForgeOrg
    forge-operator -->|reconciles| Team
    forge-operator -->|reconciles| ForgeRepo
    forge-operator -->|reconciles| Webhook
    forge-operator -->|reconciles| ForgeOAuthApp

    %% Forgejo is root config
    Forgejo -.->|provides clients to| forge-operator

    %% External system calls
    forge-operator -->|"users, SSH keys"| Forgejo
    forge-operator -->|"orgs, teams, repos"| Forgejo
```

---

## Controllers

The operator runs one reconciler per CRD kind. All reconcilers share a single
`clients.Store` that is initialised (and refreshed) by the `ForgejoReconciler`.

| Controller | CRD | External System | Key Operation |
|---|---|---|---|
| `ForgejoReconciler` | `Forgejo` | — | Initialises `clients.Store` with the Forgejo client |
| `UserReconciler` | `User` | Forgejo | `EnsureUser`, `EnsureSSHKey`, **operator-managed Forgejo PAT** (opt-in via `spec.forgejoToken`) |
| `MembershipReconciler` | `Membership` | Forgejo | `EnsureMembershipship` (authoritative grant of org+team membership) |
| `OrganizationReconciler` | `Organization` | Forgejo | `EnsureOrg` |
| `TeamReconciler` | `Team` | Forgejo | `EnsureTeam` (team declaration only — no member sync) |
| `RepositoryReconciler` | `Repository` | Forgejo | `EnsureRepo`, Actions unit, collaborators |
| `OAuthApplicationReconciler` | `OAuthApplication` | Forgejo | `FindOAuthApp`/`CreateOAuthApp`/`UpdateOAuthApp` — drift-gated, because every update regenerates the client secret |

---

## Client Initialisation Flow

The `ForgejoReconciler` is the gatekeeper for external service access. When the `Forgejo`
CR is created or updated, it refreshes the shared `clients.Store`:

```mermaid
sequenceDiagram
    participant ForgejoReconciler
    participant Store as clients.Store
    participant K8s as Kubernetes Secrets
    participant Forgejo

    ForgejoReconciler->>Store: Refresh(ctx, k8sClient, instance)
    Store->>K8s: Get forgejo token or credentials secret
    Store->>Forgejo: Initialise forgejo.Client
    Store-->>ForgejoReconciler: client ready
```

All other reconcilers call `clients.Store.Forgejo()`.
If the store is not yet initialised (Forgejo not yet synced),
they requeue with a fixed `requeueNotReady = 10s` delay — **without** incrementing the
retry counter.

---

## Per-User Forgejo Authentication (PAT Provisioning)

The Forgejo SDK on the shared `forgejo.Client` is configured with admin credentials,
which is sufficient for org/team/repo operations. The per-user token endpoint
(`POST /api/v1/users/{user}/tokens`) however only accepts Basic Auth as the **target
user** — there is no admin sudo for it.

To support `spec.forgejoToken` on `User`, the adapter builds a one-shot HTTP
client (mirroring the configured base URL and TLS posture) authenticating as the
user, using the password read from the `spec.credentials.secretRef` Secret. This
path lives in `internal/adapters/forgejo/user_pat.go`; the main SDK-backed client
state is untouched. Validation in the `UserValidator` webhook rejects
`forgejoToken` configurations without an accompanying `credentials.secretRef`.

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
| `ForgejoValidator` | `Forgejo` | `spec.forgejo.url`, `spec.forgejo.tokenSecretRef.name` |
| `RepositoryValidator` | `Repository` | `spec.organization`, `metadata.name` |
| `MembershipValidator` | `Membership` | `spec.userRef`, `spec.organization` |

See [docs/sequences/webhooks.md](./sequences/webhooks.md) for validation flow diagrams.
