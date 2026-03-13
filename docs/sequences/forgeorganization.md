# ForgeOrganization Controller — Sequence Diagrams

This document contains Mermaid sequence diagrams for all lifecycle scenarios of the
`ForgeOrganizationReconciler`.

Participants used throughout:

| Participant | Description |
|---|---|
| `K8s` | Kubernetes API Server |
| `Reconciler` | `ForgeOrganizationReconciler` |
| `Store` | `clients.Store` (client factory) |
| `ForgejoClient` | `forgejo.Client` (Forgejo API wrapper) |

---

## 1. Create — Finalizer Added, EnsureOrg Called, status=Ready

A new `ForgeOrganization` CR is created. The reconciler first registers the cleanup finalizer,
then on the next reconciliation loop calls `EnsureOrg` and marks the resource `Ready`.

```mermaid
sequenceDiagram
    autonumber
    participant K8s
    participant Reconciler as ForgeOrganizationReconciler
    participant Store as clients.Store
    participant ForgejoClient as forgejo.Client

    K8s->>Reconciler: Reconcile(req) [CREATE event]
    Reconciler->>K8s: Get ForgeOrganization
    K8s-->>Reconciler: org (no DeletionTimestamp)

    Note over Reconciler: finalizer not present
    Reconciler->>K8s: AddFinalizer("metapatrol.local/forge-cleanup")
    K8s-->>Reconciler: ok
    Reconciler-->>K8s: Result{} (requeue triggered by update)

    K8s->>Reconciler: Reconcile(req) [UPDATE event — finalizer added]
    Reconciler->>K8s: Get ForgeOrganization
    K8s-->>Reconciler: org (finalizer present)

    Reconciler->>Store: Forgejo()
    Store-->>Reconciler: forgeClient

    Reconciler->>ForgejoClient: EnsureOrg(ctx, OrgSpec{Name, DisplayName, Visibility})
    ForgejoClient-->>Reconciler: nil (org created or already exists)

    Reconciler->>K8s: Status().Update — Phase=Ready, Synced=True, LastSyncedAt=now
    K8s-->>Reconciler: ok
    Reconciler-->>K8s: Result{}
```

---

## 2. Update — Spec Change, EnsureOrg Idempotent

The `ForgeOrganization` spec (e.g. `displayName` or `visibility`) is updated.
The reconciler calls `EnsureOrg` again; the Forgejo adapter applies only the delta.

```mermaid
sequenceDiagram
    autonumber
    participant K8s
    participant Reconciler as ForgeOrganizationReconciler
    participant Store as clients.Store
    participant ForgejoClient as forgejo.Client

    K8s->>Reconciler: Reconcile(req) [UPDATE event — spec changed]
    Reconciler->>K8s: Get ForgeOrganization
    K8s-->>Reconciler: org (finalizer present, no DeletionTimestamp)

    Reconciler->>Store: Forgejo()
    Store-->>Reconciler: forgeClient

    Reconciler->>ForgejoClient: EnsureOrg(ctx, OrgSpec{Name, DisplayName, Visibility})
    Note over ForgejoClient: Idempotent — creates or patches org as needed
    ForgejoClient-->>Reconciler: nil

    Reconciler->>K8s: Status().Update — Phase=Ready, Synced=True, RetryCount=0
    K8s-->>Reconciler: ok
    Reconciler-->>K8s: Result{}
```

---

## 3. Delete — DeletionPolicy=Retain (Org Preserved)

The CR is deleted with `deletionPolicy: Retain` (the default). The reconciler removes the
finalizer and lets Kubernetes proceed with deletion. The Forgejo organization is **not** removed.

```mermaid
sequenceDiagram
    autonumber
    participant K8s
    participant Reconciler as ForgeOrganizationReconciler

    K8s->>Reconciler: Reconcile(req) [DELETE event]
    Reconciler->>K8s: Get ForgeOrganization
    K8s-->>Reconciler: org (DeletionTimestamp set)

    Note over Reconciler: handleOrgDeletion()
    Note over Reconciler: DeletionPolicy=Retain → skip Forgejo API call

    Reconciler->>K8s: RemoveFinalizer("metapatrol.local/forge-cleanup")
    K8s-->>Reconciler: ok
    Reconciler-->>K8s: Result{}

    Note over K8s: Kubernetes removes the CR.<br/>Forgejo org remains intact.
```

---

## 4. Delete — DeletionPolicy=Delete (Org Deleted in Forgejo)

The CR is deleted with `deletionPolicy: Delete`. The reconciler calls `DeleteOrg` before
removing the finalizer, so the Forgejo organization is torn down.

```mermaid
sequenceDiagram
    autonumber
    participant K8s
    participant Reconciler as ForgeOrganizationReconciler
    participant Store as clients.Store
    participant ForgejoClient as forgejo.Client

    K8s->>Reconciler: Reconcile(req) [DELETE event]
    Reconciler->>K8s: Get ForgeOrganization
    K8s-->>Reconciler: org (DeletionTimestamp set)

    Note over Reconciler: handleOrgDeletion()
    Note over Reconciler: DeletionPolicy=Delete → call Forgejo API

    Reconciler->>Store: Forgejo()
    Store-->>Reconciler: forgeClient

    Reconciler->>ForgejoClient: DeleteOrg(ctx, org.Name)
    ForgejoClient-->>Reconciler: nil (or error — finalizer removed regardless)

    Reconciler->>K8s: RemoveFinalizer("metapatrol.local/forge-cleanup")
    K8s-->>Reconciler: ok
    Reconciler-->>K8s: Result{}

    Note over K8s: Kubernetes removes the CR.<br/>Forgejo org has been deleted.
```
