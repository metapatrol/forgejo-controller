# CI Secret Controllers — Sequence Diagrams

Lifecycle diagrams for `CIOrganizationSecretReconciler` and `CIRepositorySecretReconciler`.

Both controllers follow the same reconciliation pattern: resolve the secret value from a
Kubernetes `Secret`, compute a SHA-256 hash for change detection, and call
`wpClient.EnsureSecret` only when the value has actually changed.

---

## CIOrganizationSecret

### 1. Create (first sync)

Triggered when a new `CIOrganizationSecret` CR is applied to the cluster.

```mermaid
sequenceDiagram
    autonumber
    actor User
    participant K8s as Kubernetes API
    participant R as CIOrganizationSecretReconciler
    participant WP as Woodpecker API

    User->>K8s: apply CIOrganizationSecret CR
    K8s->>R: Reconcile(req)

    R->>K8s: Get CIOrganizationSecret (req.NamespacedName)
    K8s-->>R: CIOrganizationSecret

    R->>R: Clients.Woodpecker() — get WP client

    note over R,K8s: resolveSecret — reads K8s Secret from operator namespace
    R->>K8s: Get Secret (spec.secretRef.name / spec.secretRef.key)
    K8s-->>R: secret value

    R->>R: secretHash(secretValue) → SHA-256[:8] hex

    note over R: status.SecretHash == "" → hash differs → proceed

    R->>WP: OrgIDByName(spec.organization)
    WP-->>R: orgID

    R->>WP: EnsureSecret(SecretTarget{OrgID}, spec.woodpecker.name, secretValue)
    WP-->>R: ok

    R->>K8s: Status().Update — phase=Ready, secretHash=hash,<br/>condition Synced=True, lastSyncedAt=now
    K8s-->>R: ok

    R-->>K8s: Result{} (no requeue)
```

---

### 2. Update — hash unchanged (no-op)

Triggered on any re-reconciliation (e.g. periodic resync or controller restart)
when the secret value has not changed.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as CIOrganizationSecretReconciler
    participant WP as Woodpecker API

    K8s->>R: Reconcile(req)

    R->>K8s: Get CIOrganizationSecret
    K8s-->>R: CIOrganizationSecret (status.phase=Ready, status.secretHash=H)

    R->>R: Clients.Woodpecker() — get WP client

    R->>K8s: Get Secret (spec.secretRef)
    K8s-->>R: secret value

    R->>R: secretHash(secretValue) → H  (same as stored)

    note over R: status.SecretHash == H AND phase == Ready<br/>→ skip Woodpecker call

    R-->>K8s: Result{} (no requeue, no status write)
```

---

### 3. Update — hash changed (re-sync)

Triggered when the referenced Kubernetes `Secret` value has been rotated.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as CIOrganizationSecretReconciler
    participant WP as Woodpecker API

    K8s->>R: Reconcile(req)

    R->>K8s: Get CIOrganizationSecret
    K8s-->>R: CIOrganizationSecret (status.phase=Ready, status.secretHash=H_old)

    R->>R: Clients.Woodpecker() — get WP client

    R->>K8s: Get Secret (spec.secretRef)
    K8s-->>R: new secret value

    R->>R: secretHash(newValue) → H_new  (differs from H_old)

    note over R: hash mismatch → re-sync to Woodpecker

    R->>WP: OrgIDByName(spec.organization)
    WP-->>R: orgID

    R->>WP: EnsureSecret(SecretTarget{OrgID}, spec.woodpecker.name, newValue)
    WP-->>R: ok

    R->>K8s: Status().Update — phase=Ready, secretHash=H_new,<br/>condition Synced=True, lastSyncedAt=now
    K8s-->>R: ok

    R-->>K8s: Result{} (no requeue)
```

---

## CIRepositorySecret

`CIRepositorySecretReconciler` follows the **identical reconciliation pattern** as
`CIOrganizationSecretReconciler`. The only differences are:

| | `CIOrganizationSecret` | `CIRepositorySecret` |
|---|---|---|
| CR type | `CIOrganizationSecret` | `CIRepositorySecret` |
| Scope field | `spec.organization` | `spec.repository` (owner/name) |
| WP ID lookup | `OrgIDByName(spec.organization)` | `RepoIDByName(spec.repository)` |
| WP target | `SecretTarget{OrgID: orgID}` | `SecretTarget{RepoID: repoID}` |
| Status helper | `setCIOrgSecretStatus` | `setCIRepoSecretStatus` |

### Create / Update flows

```mermaid
sequenceDiagram
    autonumber
    actor User
    participant K8s as Kubernetes API
    participant R as CIRepositorySecretReconciler
    participant WP as Woodpecker API

    User->>K8s: apply CIRepositorySecret CR
    K8s->>R: Reconcile(req)

    R->>K8s: Get CIRepositorySecret (req.NamespacedName)
    K8s-->>R: CIRepositorySecret

    R->>R: Clients.Woodpecker() — get WP client

    R->>K8s: Get Secret (spec.secretRef)
    K8s-->>R: secret value

    R->>R: secretHash(secretValue) → SHA-256[:8] hex

    alt hash unchanged AND phase == Ready
        note over R: skip Woodpecker call → return Result{}
    else hash differs OR phase != Ready
        R->>WP: RepoIDByName(spec.repository)
        WP-->>R: repoID

        R->>WP: EnsureSecret(SecretTarget{RepoID}, spec.woodpecker.name, secretValue)
        WP-->>R: ok

        R->>K8s: Status().Update — phase=Ready, secretHash=hash,<br/>condition Synced=True, lastSyncedAt=now
        K8s-->>R: ok
    end

    R-->>K8s: Result{} (no requeue)
```

> **Error handling (both controllers):** if any step fails (`resolveSecret`,
> `OrgIDByName`/`RepoIDByName`, or `EnsureSecret`), the reconciler calls
> `failCIOrgSecret`/`failCIRepoSecret` which increments `status.retryCount`,
> records `status.lastError`, sets `phase=Error` with condition `Synced=False`,
> and requeues with exponential back-off via `requeueBackoff(retryCount)`.
