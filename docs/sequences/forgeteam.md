# ForgeTeam Controller — Sequence Diagrams

This document contains Mermaid sequence diagrams for all lifecycle scenarios of the
`ForgeTeamReconciler`.

Participants used throughout:

| Participant | Description |
|---|---|
| `K8s` | Kubernetes API Server |
| `Reconciler` | `ForgeTeamReconciler` |
| `Store` | `clients.Store` (client factory) |
| `ForgejoClient` | `forgejo.Client` (Forgejo API wrapper) |

---

## 1. Create — Finalizer Added, EnsureTeam + SyncNamedTeamMembers, status=Ready

A new `ForgeTeam` CR is created. The reconciler registers the cleanup finalizer on the first
pass. On the next reconciliation it creates or updates the team and synchronises its member list.

```mermaid
sequenceDiagram
    autonumber
    participant K8s
    participant Reconciler as ForgeTeamReconciler
    participant Store as clients.Store
    participant ForgejoClient as forgejo.Client

    K8s->>Reconciler: Reconcile(req) [CREATE event]
    Reconciler->>K8s: Get ForgeTeam
    K8s-->>Reconciler: team (no DeletionTimestamp)

    Note over Reconciler: finalizer not present
    Reconciler->>K8s: AddFinalizer("metapatrol.local/forge-cleanup")
    K8s-->>Reconciler: ok
    Reconciler-->>K8s: Result{} (requeue triggered by update)

    K8s->>Reconciler: Reconcile(req) [UPDATE event — finalizer added]
    Reconciler->>K8s: Get ForgeTeam
    K8s-->>Reconciler: team (finalizer present)

    Reconciler->>Store: Forgejo()
    Store-->>Reconciler: forgeClient

    Reconciler->>ForgejoClient: EnsureTeam(ctx, org, team.Name, team.Spec.Permission)
    ForgejoClient-->>Reconciler: teamID, nil

    Reconciler->>ForgejoClient: SyncNamedTeamMembers(ctx, org, team.Name, team.Spec.Members)
    Note over ForgejoClient: Adds missing members, removes unlisted members
    ForgejoClient-->>Reconciler: nil

    Reconciler->>K8s: Status().Update — Phase=Ready, Synced=True, LastSyncedAt=now
    K8s-->>Reconciler: ok
    Reconciler-->>K8s: Result{}
```

---

## 2. Update — Re-sync Team Members

The `ForgeTeam` spec changes (e.g. a member is added or removed, or `permission` is updated).
The reconciler calls `EnsureTeam` and `SyncNamedTeamMembers` again to converge state.

```mermaid
sequenceDiagram
    autonumber
    participant K8s
    participant Reconciler as ForgeTeamReconciler
    participant Store as clients.Store
    participant ForgejoClient as forgejo.Client

    K8s->>Reconciler: Reconcile(req) [UPDATE event — spec changed]
    Reconciler->>K8s: Get ForgeTeam
    K8s-->>Reconciler: team (finalizer present, no DeletionTimestamp)

    Reconciler->>Store: Forgejo()
    Store-->>Reconciler: forgeClient

    Reconciler->>ForgejoClient: EnsureTeam(ctx, org, team.Name, team.Spec.Permission)
    Note over ForgejoClient: Updates permission if changed
    ForgejoClient-->>Reconciler: teamID, nil

    Reconciler->>ForgejoClient: SyncNamedTeamMembers(ctx, org, team.Name, team.Spec.Members)
    Note over ForgejoClient: Reconciles member set to match spec.members
    ForgejoClient-->>Reconciler: nil

    Reconciler->>K8s: Status().Update — Phase=Ready, Synced=True, RetryCount=0
    K8s-->>Reconciler: ok
    Reconciler-->>K8s: Result{}
```

---

## 3. Delete — DeletionPolicy=Retain (Team Preserved)

The CR is deleted with `deletionPolicy: Retain` (the default). The reconciler removes the
finalizer and lets Kubernetes proceed with deletion. The Forgejo team is **not** removed.

```mermaid
sequenceDiagram
    autonumber
    participant K8s
    participant Reconciler as ForgeTeamReconciler

    K8s->>Reconciler: Reconcile(req) [DELETE event]
    Reconciler->>K8s: Get ForgeTeam
    K8s-->>Reconciler: team (DeletionTimestamp set)

    Note over Reconciler: handleTeamDeletion()
    Note over Reconciler: DeletionPolicy=Retain → skip Forgejo API call

    Reconciler->>K8s: RemoveFinalizer("metapatrol.local/forge-cleanup")
    K8s-->>Reconciler: ok
    Reconciler-->>K8s: Result{}

    Note over K8s: Kubernetes removes the CR.<br/>Forgejo team remains intact.
```

---

## 4. Delete — DeletionPolicy=Delete (Team Deleted in Forgejo)

The CR is deleted with `deletionPolicy: Delete`. The reconciler calls `DeleteTeam` before
removing the finalizer, so the Forgejo team is torn down.

```mermaid
sequenceDiagram
    autonumber
    participant K8s
    participant Reconciler as ForgeTeamReconciler
    participant Store as clients.Store
    participant ForgejoClient as forgejo.Client

    K8s->>Reconciler: Reconcile(req) [DELETE event]
    Reconciler->>K8s: Get ForgeTeam
    K8s-->>Reconciler: team (DeletionTimestamp set)

    Note over Reconciler: handleTeamDeletion()
    Note over Reconciler: DeletionPolicy=Delete → call Forgejo API

    Reconciler->>Store: Forgejo()
    Store-->>Reconciler: forgeClient

    Reconciler->>ForgejoClient: DeleteTeam(ctx, org, team.Name)
    ForgejoClient-->>Reconciler: nil (or error — finalizer removed regardless)

    Reconciler->>K8s: RemoveFinalizer("metapatrol.local/forge-cleanup")
    K8s-->>Reconciler: ok
    Reconciler-->>K8s: Result{}

    Note over K8s: Kubernetes removes the CR.<br/>Forgejo team has been deleted.
```
