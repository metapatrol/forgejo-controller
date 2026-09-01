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

The operator runs one reconciler per CRD kind. They share a `clients.Store`,
which holds **one client per `Forgejo` resource**, keyed by its namespace and
name — not a singleton: a cluster may run several instances, and a resource says
which one it belongs to. The `ForgejoReconciler` fills and refreshes the store.

| Controller | CRD | External System | Key Operation |
|---|---|---|---|
| `ForgejoReconciler` | `Forgejo` | — | Initialises `clients.Store` with the Forgejo client |
| `UserReconciler` | `User` | Forgejo | `EnsureUser`, `EnsureSSHKey`, **operator-managed Forgejo PAT** (opt-in via `spec.forgejoToken`) |
| `MembershipReconciler` | `Membership` | Forgejo | `EnsureTeamMembership` (authoritative grant of org+team membership) |
| `OrganizationReconciler` | `Organization` | Forgejo | `EnsureOrg` |
| `TeamReconciler` | `Team` | Forgejo | `EnsureTeam` (team declaration only — no member sync) |
| `RepositoryReconciler` | `Repository` | Forgejo | `EnsureRepo`, units, merge behaviour, collaborators, teams, push mirrors, deploy keys. Each sub-resource runs regardless of how the ones before it fared, and the failures are reported together |
| `BranchProtectionReconciler` | `BranchProtection` | Forgejo | `EnsureBranchProtection` — the rule about what may reach a branch |
| `WebhookReconciler` | `Webhook` | Forgejo | `EnsureRepoWebhook`/`EnsureOrgWebhook`. The hook goes with its CR: there is no deletion policy, because a delivery target whose declaration is gone is not worth keeping |
| `ActionSecretReconciler` | `ActionSecret` | Forgejo | Writes secrets per scope, comparing a hash per entry because Forgejo never reads one back |
| `ActionVariableReconciler` | `ActionVariable` | Forgejo | The same for the readable counterpart |
| `OAuthApplicationReconciler` | `OAuthApplication` | Forgejo | `FindOAuthApp`/`CreateOAuthApp`/`UpdateOAuthApp` — drift-gated, because every update regenerates the client secret |

---

## Binding and Claims

Two mechanisms decide which Forgejo a resource acts on, and which resource owns
a Forgejo object. Every kind goes through both.

**Binding** answers *which instance*. A resource names one with
`spec.forgejoRef`, or names none and binds to the `Forgejo` marked
`spec.default` — but only while exactly one is; with two, neither serves and
both are marked in conflict. The answer is recorded in `status.forgejoRef` and
never decided twice: a default that changes later must not silently move a bound
resource somewhere else. The instance's own side of it is
`spec.allowedFrom.namespaceSelector`, which limits the namespaces that may bind
at all.

**Claims** answer *which resource owns the Forgejo object*. Two manifests naming
the same organization on the same instance are a conflict, not a race: the older
resource keeps it and the younger goes to `Error` naming the owner. The loser
also has its finalizer removed, and that ordering is the whole safety of it — a
resource that does not own the object must not carry a finalizer, or deleting
the duplicate manifest would run its deletion path against the real thing.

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
| `ForgejoValidator` | `Forgejo` | `spec.url`, `spec.tokenSecretRef.name` |
| `RepositoryValidator` | `Repository` | `spec.ownerRef.name`, `metadata.name` |
| `MembershipValidator` | `Membership` | `spec.userRef`, `spec.organizationRef` |

See [docs/sequences/webhooks.md](./sequences/webhooks.md) for validation flow diagrams.
