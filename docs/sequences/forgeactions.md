# Forgejo Actions Controllers — Sequence Diagrams

Lifecycle diagrams for `ForgeActionSecretReconciler` (Kubernetes Secrets → `${{ secrets.NAME }}`)
and `ForgeActionVariableReconciler` (inline values / ConfigMaps → `${{ vars.NAME }}`). Both use
the same scope addressing; they differ in how a write is decided — see the last section.

Three properties of the Forgejo API shape this controller:

- **Write-only values.** Forgejo returns secret *names*, never values. Change detection is a
  SHA-256 hash per entry kept in `status.syncedScopes[].secrets[].hash`.
- **No instance-wide scope.** Secrets exist per user, organization or repository only, so one CR
  writes the same set to every scope in `spec.scopes`.
- **Upper-cased names.** `my_token` is stored as `MY_TOKEN`, so all bookkeeping normalises names.

---

## 1. Create (first sync, fanned out across scopes)

```mermaid
sequenceDiagram
    autonumber
    actor User
    participant K8s as Kubernetes API
    participant R as ForgeActionSecretReconciler
    participant FJ as Forgejo API

    User->>K8s: apply ForgeActionSecret CR
    K8s->>R: Reconcile(req)

    R->>K8s: Get ForgeActionSecret
    K8s-->>R: CR (no finalizer yet)
    R->>K8s: Update — add finalizer
    R-->>K8s: Requeue

    K8s->>R: Reconcile(req)
    Note over R: Resolve all scopes first —<br/>a half-written fan-out would leave<br/>the value in some orgs only
    loop for each spec.scopes[]
        alt userRef
            R->>K8s: Get PlatformUser (fallback: literal username)
        end
    end
    loop for each spec.secrets[]
        R->>K8s: Get Secret / PlatformUser (valueFrom)
        K8s-->>R: value
        Note over R: hash = sha256(value)[:8]
    end

    loop for each resolved scope
        loop for each secret
            R->>FJ: PUT /api/v1/{scope}/actions/secrets/{NAME}
            FJ-->>R: 201 Created / 204 No Content
        end
    end

    R->>K8s: Patch status (phase=Ready, syncedScopes[])
    R-->>K8s: RequeueAfter 15m
```

`{scope}` is one of `orgs/{org}`, `repos/{owner}/{repo}`, or `user` with a `Sudo: {username}`
header — the user endpoint always acts on the caller, so the operator sudoes as the target user.

---

## 2. Update, rotation and drift repair

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as ForgeActionSecretReconciler
    participant FJ as Forgejo API

    alt Kubernetes Secret rotated
        K8s->>R: Watch event → secretToActionSecrets(secret)
        Note over R: A Secret change does not bump the CR<br/>generation, so the watch is what makes<br/>rotation propagate promptly
    else spec changed
        K8s->>R: Reconcile (generation changed)
    else resync tick (15m)
        K8s->>R: Reconcile (RequeueAfter elapsed)
    end

    R->>K8s: Get CR + resolve values
    alt hash changed or resync interval elapsed
        R->>FJ: PUT .../actions/secrets/{NAME}
        Note over R,FJ: The periodic rewrite is the only repair<br/>for a secret deleted in the web UI —<br/>Forgejo cannot be asked what it holds
    else unchanged
        Note over R: skip — no API call
    end

    loop entries dropped from spec
        R->>FJ: DELETE .../actions/secrets/{NAME}
    end
    loop scopes dropped from spec
        R->>FJ: DELETE .../actions/secrets/{NAME} (old scope, best effort)
    end
    R->>K8s: Patch status
```

---

## 3. Deletion

```mermaid
sequenceDiagram
    autonumber
    actor User
    participant K8s as Kubernetes API
    participant R as ForgeActionSecretReconciler
    participant FJ as Forgejo API

    User->>K8s: delete ForgeActionSecret CR
    K8s->>R: Reconcile (deletionTimestamp set)

    alt deletionPolicy = Delete (default)
        loop for each status.syncedScopes[] / secrets[]
            R->>FJ: DELETE .../actions/secrets/{NAME}
            FJ-->>R: 204 / 404 (both treated as success)
        end
    else deletionPolicy = Retain
        Note over R: secrets stay in Forgejo
    end

    Note over R: Failures are logged, never fatal —<br/>a CR stuck on a finalizer is worse<br/>than a leftover secret
    R->>K8s: Update — remove finalizer
```

---

## Error Handling

Failures set `phase=Error`, record `status.lastError`, increment `status.retryCount` and requeue
with the shared exponential backoff (`requeueBackoff()`: base 10s, factor 2×, max 10min).

| Failure | Cause | Surfaced as |
|---|---|---|
| `404` on PUT | Scope missing, or the repository's **Actions unit** is disabled | `scope ... not found or has Actions disabled` |
| Missing key in Secret | `valueFrom.secretRef.key` does not exist | `resolving secret "X": key "k" not found` |
| Duplicate names | Two entries collide after upper-casing | `duplicate secret name "X"` |
| Duplicate scopes | Same scope listed twice | `scope orgs/x is listed more than once` |
| Platform not ready | Forgejo client not initialised yet | requeue after 10s, no status change |


---

## 5. ForgeActionVariable — write only on a real difference

Variables use a different API shape than secrets: `POST` creates but 409s on an existing name,
`PUT` updates but 404s on a missing one, and `GET` returns the stored value. The adapter
therefore reads before writing, which makes drift detection exact instead of a blind rewrite.

```mermaid
sequenceDiagram
    autonumber
    participant R as ForgeActionVariableReconciler
    participant A as forgejo adapter
    participant FJ as Forgejo API

    R->>A: EnsureActionVariable(scope, NAME, value)
    A->>FJ: GET .../actions/variables/NAME

    alt 404 — absent
        FJ-->>A: 404
        A->>FJ: POST .../actions/variables/NAME
        FJ-->>A: 204 created
        A-->>R: changed = true
    else stored value differs
        FJ-->>A: 200 {data: "old"}
        A->>FJ: PUT .../actions/variables/NAME
        FJ-->>A: 204 updated
        A-->>R: changed = true
    else stored value matches
        FJ-->>A: 200 {data: "same"}
        Note over A: no write at all
        A-->>R: changed = false
    end

    Note over A,FJ: A 409 on POST means someone created it<br/>between read and write — reported as an<br/>error and resolved by the next reconcile
```

The controller otherwise mirrors the secret controller exactly: finalizer, fan-out across
`spec.scopes`, pruning of removed entries and scopes, `deletionPolicy`, exponential backoff, and
a 15-minute resync — here a cheap exact check rather than a blind rewrite. The watched source is
ConfigMaps instead of Secrets.
