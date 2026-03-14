# PlatformUser Controller — Sequence Diagrams

This document contains Mermaid sequence diagrams for all lifecycle scenarios of the
`PlatformUserReconciler`.

The `PlatformUser` controller provisions a user identity across all integrated services:
- **Forgejo** — creates the user account and registers SSH keys
- **Zot Registry** — creates a per-user API key (if `spec.registry` is configured in `Platform`)

`TeamMember` resources reference a `PlatformUser` via `spec.userRef`. See
[teammember.md](teammember.md) for the junction-table pattern.

Participants used throughout:

| Participant | Description |
|---|---|
| `K8s` | Kubernetes API Server |
| `R` | `PlatformUserReconciler` |
| `CS` | `clients.Store` (client factory) |
| `FC` | `forgejo.Client` (Forgejo API wrapper) |
| `ZC` | `zot.Client` (Zot registry API client) |

---

## 1. Create — Forgejo user + SSH key + Registry key

A new `PlatformUser` CR is applied. On the **first pass** the reconciler adds the finalizer.
On the **second pass** it ensures the Forgejo user exists, registers the SSH key (if set),
and provisions a Zot API key (if registry is configured).

```mermaid
sequenceDiagram
    autonumber
    actor User
    participant K8s as Kubernetes API
    participant R as PlatformUserReconciler
    participant CS as clients.Store
    participant FC as forgejo.Client
    participant ZC as zot.Client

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

    R->>FC: EnsureUser(username, email, fullName, serviceAccount)
    FC-->>R: EnsureUserResult{Created: true/false}
    R->>K8s: Status().Update — forgeUserCreated=true/false

    opt spec.sshPublicKey != ""
        R->>FC: EnsureSSHKey(username, title, publicKey)
        FC-->>R: nil
    end

    opt Platform has spec.registry configured
        R->>CS: Registry()
        CS-->>R: zot.Client
        R->>ZC: EnsureUserAPIKey(username)
        ZC-->>R: APIKeyResult{KeyID, Token}
        R->>K8s: Create/Update Secret (registry credentials)
        K8s-->>R: ok
        R->>K8s: Status().Update — registryKeyID=<uuid>, registrySecretName=<name>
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

    R->>FC: EnsureUser(username, email, fullName, serviceAccount)
    Note over FC: Idempotent — updates user fields if changed
    FC-->>R: EnsureUserResult{Created: false}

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

    Note over K8s: Kubernetes removes the CR.<br/>Forgejo user and Zot API key remain intact.
```

---

## 4. Delete — DeletionPolicy=Delete

The CR is deleted with `deletionPolicy: Delete`. The reconciler revokes the Zot API key
(if provisioned) and removes the Forgejo user.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as PlatformUserReconciler
    participant CS as clients.Store
    participant FC as forgejo.Client
    participant ZC as zot.Client

    K8s->>R: Reconcile(req) [DELETE event]
    R->>K8s: Get PlatformUser
    K8s-->>R: PlatformUser (DeletionTimestamp set, DeletionPolicy=Delete)

    opt status.registryKeyID != ""
        R->>CS: Registry()
        CS-->>R: zot.Client
        R->>ZC: RevokeAPIKey(username, registryKeyID)
        ZC-->>R: nil (error logged, non-fatal)
        R->>K8s: Delete registry credentials Secret
    end

    R->>CS: Forgejo()
    CS-->>R: forgejo.Client
    R->>FC: DeleteUser(username)
    Note over FC: Errors are logged but do not block finalizer removal
    FC-->>R: nil (or error, logged)

    R->>K8s: Update — remove finalizer "metapatrol.local/platformuser-cleanup"
    K8s-->>R: ok
    R-->>K8s: Result{}

    Note over K8s: Kubernetes removes the CR.<br/>Forgejo user and Zot API key have been deleted.
```

---

## 5. Registry Key Provisioning Detail

When `Platform.spec.registry` is configured, the reconciler creates a per-user Zot API key
and stores it in a K8s Secret in the operator namespace.

```mermaid
sequenceDiagram
    autonumber
    participant R as PlatformUserReconciler
    participant ZC as zot.Client
    participant K8s as Kubernetes API

    R->>ZC: EnsureUserAPIKey(username)
    Note over ZC: Creates API key if status.registryKeyID is empty;<br/>otherwise verifies key still exists

    alt Key created successfully
        ZC-->>R: {KeyID: "uuid-...", Token: "zot-token-..."}
        R->>K8s: Create/Update Secret "<username>-registry-credentials"<br/>{.dockerconfigjson: base64(registry auth)}
        K8s-->>R: Secret name
        R->>K8s: Status().Update — registryKeyID, registrySecretName
    else Key creation failed
        ZC-->>R: error
        R->>K8s: Status().Update — phase=Error, lastError=<msg>, retryCount++
        R-->>K8s: Result{RequeueAfter: requeueBackoff(retryCount)}
    end
```
