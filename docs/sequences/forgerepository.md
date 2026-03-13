# ForgeRepository Controller — Sequence Diagrams

This document describes the reconciliation lifecycle of the `ForgeRepository` custom resource
through Mermaid sequence diagrams. Each diagram corresponds to a distinct reconciliation path
inside `ForgeRepositoryReconciler.Reconcile` (and `handleRepoDeletion`).

Participants used throughout match the real code identifiers:

| Participant | Source |
|---|---|
| `ForgeRepositoryReconciler` | `internal/controller/forgerepository_controller.go` |
| `clients.Store` | `internal/clients/store.go` — holds lazily-initialised client singletons |
| `forgejo.Client` | `internal/adapters/forgejo` — returned by `clients.Store.Forgejo()` |
| `woodpecker.Interface` | returned by `clients.Store.Woodpecker()` |
| `Kubernetes API` | controller-runtime `client.Client` (Get / Update / Status().Update()) |

---

## 1. ForgeRepository Create — no CI

A new `ForgeRepository` CR lands without a `spec.ci` block (or `spec.ci.enabled: false`).
The reconciler adds the finalizer on the first pass, then on the second pass ensures the
repository exists in Forgejo and sets the status to `Ready`.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as ForgeRepositoryReconciler
    participant CS as clients.Store
    participant FC as forgejo.Client

    Note over K8s,R: First reconcile — finalizer not yet present
    K8s->>R: Reconcile(req)
    R->>K8s: Get(ForgeRepository)
    K8s-->>R: repo (no finalizer, DeletionTimestamp=nil)
    R->>K8s: AddFinalizer + Update(repo)
    K8s-->>R: ok
    R-->>K8s: Result{} (requeue implicit via watch)

    Note over K8s,R: Second reconcile — finalizer present, create repo
    K8s->>R: Reconcile(req)
    R->>K8s: Get(ForgeRepository)
    K8s-->>R: repo (finalizer present)
    R->>CS: Forgejo()
    CS-->>R: forgejo.Client
    R->>FC: EnsureRepo(RepoSpec{Owner, Name, Description, Private})
    FC-->>R: EnsureRepoResult{ID, HTMLURL}
    R->>K8s: Status().Update(phase=Syncing, ForgeRepoID, HTMLURL)
    K8s-->>R: ok
    Note over R: spec.ci == nil → skip Woodpecker
    R->>K8s: Status().Update(phase=Ready, Synced condition=True)
    K8s-->>R: ok
    R-->>K8s: Result{}
```

---

## 2. ForgeRepository Create — with Woodpecker CI

Same as diagram 1, but the CR has `spec.ci.enabled: true`. After `EnsureRepo` succeeds the
reconciler fetches the Woodpecker client and activates the repository.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as ForgeRepositoryReconciler
    participant CS as clients.Store
    participant FC as forgejo.Client
    participant WP as woodpecker.Interface

    Note over K8s,R: First reconcile — add finalizer
    K8s->>R: Reconcile(req)
    R->>K8s: Get(ForgeRepository)
    K8s-->>R: repo (no finalizer)
    R->>K8s: AddFinalizer + Update(repo)
    K8s-->>R: ok
    R-->>K8s: Result{}

    Note over K8s,R: Second reconcile — ensure repo + activate CI
    K8s->>R: Reconcile(req)
    R->>K8s: Get(ForgeRepository)
    K8s-->>R: repo (spec.ci.enabled=true)
    R->>CS: Forgejo()
    CS-->>R: forgejo.Client
    R->>FC: EnsureRepo(RepoSpec{Owner, Name, Description, Private})
    FC-->>R: EnsureRepoResult{ID, HTMLURL}
    R->>K8s: Status().Update(phase=Syncing, ForgeRepoID, HTMLURL)
    K8s-->>R: ok
    R->>CS: Woodpecker()
    CS-->>R: woodpecker.Interface
    R->>WP: EnsureRepoActive(ctx, "org/name", repoID)
    WP-->>R: nil (success)
    R->>K8s: Status().Update(phase=Ready, Synced condition=True)
    K8s-->>R: ok
    R-->>K8s: Result{}
```

---

## 3. ForgeRepository Update

The CR already exists (finalizer present, status=Ready). A spec change triggers a reconcile.
The reconciler re-runs `EnsureRepo` and, if CI is enabled, re-runs `EnsureRepoActive`.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as ForgeRepositoryReconciler
    participant CS as clients.Store
    participant FC as forgejo.Client
    participant WP as woodpecker.Interface

    K8s->>R: Reconcile(req) [spec changed]
    R->>K8s: Get(ForgeRepository)
    K8s-->>R: repo (finalizer present, DeletionTimestamp=nil)
    R->>CS: Forgejo()
    CS-->>R: forgejo.Client
    R->>FC: EnsureRepo(RepoSpec{Owner, Name, Description, Private})
    FC-->>R: EnsureRepoResult{ID, HTMLURL}
    R->>K8s: Status().Update(phase=Syncing, ForgeRepoID, HTMLURL)
    K8s-->>R: ok

    alt spec.ci.enabled == true
        R->>CS: Woodpecker()
        CS-->>R: woodpecker.Interface
        R->>WP: EnsureRepoActive(ctx, "org/name", repoID)
        WP-->>R: nil (success)
    else spec.ci == nil or disabled
        Note over R: Skip Woodpecker step
    end

    R->>K8s: Status().Update(phase=Ready, Synced condition=True, RetryCount=0)
    K8s-->>R: ok
    R-->>K8s: Result{}
```

---

## 4. ForgeRepository Delete — DeletionPolicy: Retain

The CR is deleted with `spec.deletionPolicy: Retain` (the default). The reconciler only removes
the finalizer; the Forgejo repository is **not** deleted.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as ForgeRepositoryReconciler

    Note over K8s: kubectl delete forgerepository <name>
    K8s->>R: Reconcile(req) [DeletionTimestamp set]
    R->>K8s: Get(ForgeRepository)
    K8s-->>R: repo (DeletionTimestamp≠nil, DeletionPolicy=Retain)
    Note over R: DeletionPolicy != Delete → skip DeleteRepo
    R->>K8s: RemoveFinalizer + Update(repo)
    K8s-->>R: ok
    Note over K8s: Kubernetes garbage-collects the CR
    R-->>K8s: Result{}
```

---

## 5. ForgeRepository Delete — DeletionPolicy: Delete

The CR is deleted with `spec.deletionPolicy: Delete`. The reconciler calls `DeleteRepo` on the
Forgejo client before removing the finalizer, permanently removing the repository from Forgejo.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as ForgeRepositoryReconciler
    participant CS as clients.Store
    participant FC as forgejo.Client

    Note over K8s: kubectl delete forgerepository <name>
    K8s->>R: Reconcile(req) [DeletionTimestamp set]
    R->>K8s: Get(ForgeRepository)
    K8s-->>R: repo (DeletionTimestamp≠nil, DeletionPolicy=Delete)
    R->>CS: Forgejo()
    CS-->>R: forgejo.Client

    alt DeleteRepo succeeds
        R->>FC: DeleteRepo(ctx, org, name)
        FC-->>R: nil
    else DeleteRepo fails
        R->>FC: DeleteRepo(ctx, org, name)
        FC-->>R: error
        Note over R: Log error, continue with finalizer removal
    end

    R->>K8s: RemoveFinalizer + Update(repo)
    K8s-->>R: ok
    Note over K8s: Kubernetes garbage-collects the CR
    R-->>K8s: Result{}
```
