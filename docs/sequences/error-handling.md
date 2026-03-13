# Error Handling & Exponential Backoff – Sequence Diagrams

This document illustrates how the platform-operator handles reconciliation failures using
exponential backoff, how it recovers when external services become available again, and how
the "client not ready" case is treated differently from genuine errors.

All durations and function names reference the real implementation in
`internal/controller/backoff.go` and `internal/controller/forgeorganization_controller.go`.

---

## Constants (from `backoff.go`)

| Constant        | Value    | Description                                |
|-----------------|----------|--------------------------------------------|
| `backoffBase`   | 10s      | Initial requeue delay after first failure  |
| `backoffFactor` | 2.0      | Multiplier applied per additional failure  |
| `backoffMax`    | 10m (600s) | Upper bound on any requeue delay         |
| `requeueNotReady` | 10s    | Fixed delay when Forgejo client isn't ready (defined in `forgeteam_controller.go`) |

---

## 1. Transient Error – Forgejo Unreachable

A single reconcile cycle where the Forgejo API is unreachable.
`RetryCount` is incremented, `LastError` is recorded, and the controller requeues
after `requeueBackoff(RetryCount)`.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as Reconciler
    participant F as Forgejo API

    K8s->>R: Reconcile(ForgeOrganization)
    R->>K8s: Get ForgeOrganization
    K8s-->>R: org (RetryCount=0, LastError="")

    R->>K8s: Clients.Forgejo() – get client
    K8s-->>R: forgeClient ready

    R->>F: EnsureOrg(spec)
    F-->>R: ❌ error: connection refused

    R->>R: org.Status.RetryCount++ → 1
    R->>R: org.Status.LastError = "connection refused"
    R->>K8s: setOrgStatus(phase=Error, "EnsureOrg failed: ...")
    R-->>K8s: Result{RequeueAfter: requeueBackoff(1)} → 20s
```

---

## 2. Repeated Failures – Backoff Growth

Successive failures cause `RequeueAfter` to double each time, up to the `backoffMax` cap of 600s.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as Reconciler
    participant F as Forgejo API

    note over R,F: Attempt 1  (RetryCount=0 → 1)
    R->>F: EnsureOrg(spec)
    F-->>R: ❌ error
    R->>R: RetryCount=1
    R-->>K8s: RequeueAfter = requeueBackoff(1) = 20s

    note over R,F: Attempt 2  (RetryCount=1 → 2)
    R->>F: EnsureOrg(spec)
    F-->>R: ❌ error
    R->>R: RetryCount=2
    R-->>K8s: RequeueAfter = requeueBackoff(2) = 40s

    note over R,F: Attempt 3  (RetryCount=2 → 3)
    R->>F: EnsureOrg(spec)
    F-->>R: ❌ error
    R->>R: RetryCount=3
    R-->>K8s: RequeueAfter = requeueBackoff(3) = 80s

    note over R,F: Attempt 4  (RetryCount=3 → 4)
    R->>F: EnsureOrg(spec)
    F-->>R: ❌ error
    R->>R: RetryCount=4
    R-->>K8s: RequeueAfter = requeueBackoff(4) = 160s

    note over R,F: Attempt 5  (RetryCount=4 → 5)
    R->>F: EnsureOrg(spec)
    F-->>R: ❌ error
    R->>R: RetryCount=5
    R-->>K8s: RequeueAfter = requeueBackoff(5) = 320s

    note over R,F: Attempt 6  (RetryCount=5 → 6)
    R->>F: EnsureOrg(spec)
    F-->>R: ❌ error
    R->>R: RetryCount=6
    R-->>K8s: RequeueAfter = requeueBackoff(6) = 600s  ← capped at backoffMax

    note over R,F: All subsequent attempts
    R-->>K8s: RequeueAfter = backoffMax = 600s (cap stays)
```

### Backoff schedule summary

| `RetryCount` (after increment) | Formula                              | `RequeueAfter` |
|--------------------------------|--------------------------------------|----------------|
| 1                              | `backoffBase × backoffFactor^1`      | 20s            |
| 2                              | `backoffBase × backoffFactor^2`      | 40s            |
| 3                              | `backoffBase × backoffFactor^3`      | 80s            |
| 4                              | `backoffBase × backoffFactor^4`      | 160s           |
| 5                              | `backoffBase × backoffFactor^5`      | 320s           |
| 6                              | `backoffBase × backoffFactor^6 = 640s` → capped | 600s |
| ≥7                             | capped                               | 600s           |

---

## 3. Recovery – Forgejo Comes Back

After a series of failures Forgejo recovers. The next successful reconcile
clears `RetryCount`, `LastError`, and sets `phase=Ready`.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as Reconciler
    participant F as Forgejo API

    note over R,F: Previous state: RetryCount=4, LastError set, phase=Error

    K8s->>R: Reconcile(ForgeOrganization)  [triggered after RequeueAfter=160s]
    R->>K8s: Get ForgeOrganization
    K8s-->>R: org (RetryCount=4, LastError="...", phase=Error)

    R->>K8s: Clients.Forgejo() – get client
    K8s-->>R: forgeClient ready

    R->>F: EnsureOrg(spec)
    F-->>R: ✅ nil (Forgejo is back!)

    R->>R: org.Status.RetryCount = 0
    R->>R: org.Status.LastError = ""
    R->>K8s: setOrgStatus(phase=Ready, "Organization synced successfully")
    K8s-->>R: status updated

    R-->>K8s: Result{} (no requeue — watch-driven from here)

    note over K8s: ForgeOrganization: phase=Ready, RetryCount=0, LastError=""
```

---

## 4. Client Not Ready – Platform Not Yet Synced

If the `Platform` resource has not finished initialising its clients (e.g. Forgejo
credentials are not yet available), `Clients.Forgejo()` returns an error.  
This case is handled **before** any API call and uses a **fixed** `requeueNotReady = 10s`
delay.  Crucially, `RetryCount` is **not** incremented — this is not a reconciliation
error, just a startup ordering issue.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as Reconciler
    participant CS as clients.Store

    K8s->>R: Reconcile(ForgeOrganization)
    R->>K8s: Get ForgeOrganization
    K8s-->>R: org (RetryCount=0, LastError="")

    R->>CS: Clients.Forgejo()
    CS-->>R: ❌ error: "forgejo client not initialised"

    note over R: RetryCount stays at 0 — no status update written
    R-->>K8s: Result{RequeueAfter: requeueNotReady} → 10s

    note over K8s,CS: Controller retries every 10s until Platform syncs

    K8s->>R: Reconcile(ForgeOrganization)  [after 10s]
    R->>CS: Clients.Forgejo()
    CS-->>R: ✅ forgeClient ready (Platform synced in the meantime)

    note over R: Normal reconcile continues → EnsureOrg(spec) …
```

> **Why no backoff here?**  
> The `requeueNotReady` path is a deliberate short-circuit: the operator is waiting for
> a dependency (the `Platform` CR) to become ready, not recovering from a failure.
> Applying exponential backoff would slow down the initial sync unnecessarily.
> Once the client is available the controller proceeds with its normal reconcile logic,
> including full backoff if `EnsureOrg` subsequently fails.
