# PlatformUser Controller — Sequence Diagrams

This document contains Mermaid sequence diagrams for all lifecycle scenarios of the
`PlatformUserReconciler`.

The `PlatformUser` controller provisions a user identity in the integrated services:
- **Forgejo** — creates the user account and registers SSH keys
- **Woodpecker** (only when `spec.serviceAccount: true`) — creates the matching Woodpecker
  user and stores an admin-level API token in `<username>-woodpecker-token` Secret

`TeamMember` resources reference a `PlatformUser` via `spec.userRef`. See
[teammember.md](teammember.md) for the junction-table pattern.

Participants used throughout:

| Participant | Description |
|---|---|
| `K8s` | Kubernetes API Server |
| `R` | `PlatformUserReconciler` |
| `CS` | `clients.Store` (client factory) |
| `FC` | `forgejo.Client` (Forgejo API wrapper) |
| `WC` | `woodpecker.Client` (Woodpecker API wrapper) |

---

## 1. Create — Forgejo user + SSH key

A new `PlatformUser` CR is applied. On the **first pass** the reconciler adds the finalizer.
On the **second pass** it ensures the Forgejo user exists and registers the SSH key (if set).
For service accounts it additionally provisions the matching Woodpecker user + token.

```mermaid
sequenceDiagram
    autonumber
    actor User
    participant K8s as Kubernetes API
    participant R as PlatformUserReconciler
    participant CS as clients.Store
    participant FC as forgejo.Client
    participant WC as woodpecker.Client

    User->>K8s: apply PlatformUser CR
    K8s->>R: Reconcile(req) [CREATE — first pass]
    R->>K8s: Get PlatformUser
    K8s-->>R: PlatformUser (no finalizer, no DeletionTimestamp)
    R->>K8s: Update — add finalizer "metapatrol.local/platformuser-cleanup"
    K8s-->>R: ok
    R-->>K8s: Result{} (requeue)

    K8s->>R: Reconcile(req) [CREATE — second pass]
    R->>K8s: Get PlatformUser
    K8s-->>R: PlatformUser (finalizer present)
    R->>CS: Forgejo()
    CS-->>R: forgejo.Client

    R->>FC: EnsureUser(username, email, fullName, password)
    FC-->>R: created=true/false
    R->>K8s: Status().Update — forgeUserCreated=true/false

    opt spec.sshPublicKey != ""
        R->>FC: EnsureSSHKey(username, title, publicKey)
        FC-->>R: nil
    end

    opt spec.serviceAccount == true
        R->>CS: Woodpecker()
        CS-->>R: woodpecker.Client
        R->>WC: EnsureUser(username)
        WC-->>R: created=true/false
        R->>K8s: Create/Update Secret "<username>-woodpecker-token"<br/>{token: <copy of admin token>}
        R->>K8s: Status().Update — woodpeckerTokenSecretName=<name>
    end

    R->>K8s: Status().Update — phase=Ready, condition Synced=True, lastSyncedAt=now
    K8s-->>R: ok
    R-->>K8s: Result{}
```

---

## 2. Update — Spec Changed

A spec field changes (e.g. email, fullName, or SSH key). The reconciler re-runs all `Ensure*`
operations idempotently — only the delta is applied in the external systems.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as PlatformUserReconciler
    participant CS as clients.Store
    participant FC as forgejo.Client

    K8s->>R: Reconcile(req) [UPDATE — spec changed]
    R->>K8s: Get PlatformUser
    K8s-->>R: PlatformUser (finalizer present, phase=Ready)
    R->>CS: Forgejo()
    CS-->>R: forgejo.Client

    R->>FC: EnsureUser(username, email, fullName, password)
    Note over FC: Idempotent — updates user fields if changed
    FC-->>R: created=false

    opt spec.sshPublicKey != ""
        R->>FC: EnsureSSHKey(username, title, publicKey)
        Note over FC: Idempotent — adds key if not present
        FC-->>R: nil
    end

    R->>K8s: Status().Update — phase=Ready, condition Synced=True, retryCount=0
    K8s-->>R: ok
    R-->>K8s: Result{}
```

---

## 3. Delete — DeletionPolicy=Retain

The CR is deleted with `deletionPolicy: Retain` (the default). No external resources are
removed — the finalizer is simply cleared.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as PlatformUserReconciler

    K8s->>R: Reconcile(req) [DELETE event]
    R->>K8s: Get PlatformUser
    K8s-->>R: PlatformUser (DeletionTimestamp set, DeletionPolicy=Retain)

    Note over R: DeletionPolicy=Retain — skip external cleanup
    R->>K8s: Update — remove finalizer "metapatrol.local/platformuser-cleanup"
    K8s-->>R: ok
    R-->>K8s: Result{}

    Note over K8s: Kubernetes removes the CR.<br/>Forgejo user remains intact.
```

---

## 4. Delete — DeletionPolicy=Delete

The CR is deleted with `deletionPolicy: Delete`. The reconciler removes the Forgejo user,
and the matching Woodpecker user for service accounts.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as PlatformUserReconciler
    participant CS as clients.Store
    participant FC as forgejo.Client
    participant WC as woodpecker.Client

    K8s->>R: Reconcile(req) [DELETE event]
    R->>K8s: Get PlatformUser
    K8s-->>R: PlatformUser (DeletionTimestamp set, DeletionPolicy=Delete)

    R->>CS: Forgejo()
    CS-->>R: forgejo.Client
    R->>FC: DeleteUser(username)
    Note over FC: Errors are logged but do not block finalizer removal
    FC-->>R: nil (or error, logged)

    opt spec.serviceAccount == true
        R->>CS: Woodpecker()
        CS-->>R: woodpecker.Client
        R->>WC: DeleteUser(username)
        WC-->>R: nil (or error, logged)
    end

    opt status.woodpeckerTokenSecretName != ""
        R->>K8s: Delete Secret <woodpeckerTokenSecretName>
    end

    R->>K8s: Update — remove finalizer "metapatrol.local/platformuser-cleanup"
    K8s-->>R: ok
    R-->>K8s: Result{}

    Note over K8s: Kubernetes removes the CR.<br/>Forgejo user (and Woodpecker user) have been deleted.
```
