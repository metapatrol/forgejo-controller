# Membership Controller — Sequence Diagrams

This document describes the reconciliation lifecycle of the `Membership` custom resource
through Mermaid sequence diagrams. Each diagram corresponds to a distinct reconciliation path
inside `MembershipReconciler.Reconcile` (and `handleMemberDeletion`).

`Membership` is now a **junction table** — it assigns a `User` to an organization
and optionally a team. User creation/SSH key management is handled by the `User`
controller (see [user.md](user.md)).

Participants used throughout match the real code identifiers:

| Participant | Source |
|---|---|
| `MembershipReconciler` | `internal/controller/membership_controller.go` |
| `clients.Store` | `internal/clients/clients.go` — holds one lazily-initialised client per Forgejo |
| `forgejo.Client` | `internal/adapters/forgejo` — returned by `clients.Store.Forgejo()` |
| `Kubernetes API` | controller-runtime `client.Client` (Get / Update / Status().Update()) |

---

## 1. Membership Create

A new `Membership` CR is applied. On the **first reconcile pass** the finalizer is added and
the loop returns early. On the **second pass** the reconciler looks up the referenced
`User`, waits for it to be `Ready`, then assigns the user to the organization
(and team if set).

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as MembershipReconciler
    participant CS as clients.Store
    participant FC as forgejo.Client

    Note over K8s,R: First reconcile pass — add finalizer
    K8s->>R: Reconcile(Membership)
    R->>K8s: Get(Membership)
    K8s-->>R: object (no DeletionTimestamp, no finalizer)
    R->>K8s: Update(Membership) — add finalizer "forgejo.metapatrol.com/membership-cleanup"
    K8s-->>R: ok
    R-->>K8s: Result{} (requeue)

    Note over K8s,R: Second reconcile pass — assign user to org
    K8s->>R: Reconcile(Membership)
    R->>K8s: Get(Membership)
    K8s-->>R: object (finalizer present)
    R->>K8s: Get(User[spec.userRef])
    K8s-->>R: User (phase=Ready)

    R->>CS: Forgejo()
    CS-->>R: forgejo.Client

    Note over R,FC: Adding the user to the team is the authoritative<br/>grant of org membership in Forgejo.
    R->>FC: EnsureMembershipship(organization, team, username)
    FC-->>R: err=nil

    R->>K8s: Status().Update(Membership) — phase=Ready, condition=Synced
    K8s-->>R: ok
    R-->>K8s: Result{}
```

---

## 2. Membership — User Not Ready

If the referenced `User` does not exist or is not in the `Ready` phase,
the reconciler requeues with a short delay (`requeueNotReady = 10s`).

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as MembershipReconciler

    K8s->>R: Reconcile(Membership)
    R->>K8s: Get(Membership)
    K8s-->>R: object (finalizer present)
    R->>K8s: Get(User[spec.userRef])
    alt User not found
        K8s-->>R: NotFound
        Note over R: Log "User not found, requeuing"
    else User not Ready
        K8s-->>R: User (phase=Pending)
        Note over R: Log "User not ready, requeuing"
    end
    R-->>K8s: Result{RequeueAfter: 10s}
```

---

## 3. Membership Delete — DeletionPolicy=Retain

The CR is deleted while `spec.deletionPolicy` is `Retain` (the default). External resources
in Forgejo are **not** touched — the finalizer is simply removed.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as MembershipReconciler

    K8s->>R: Reconcile(Membership)
    R->>K8s: Get(Membership)
    K8s-->>R: object (DeletionTimestamp set, finalizer present)

    Note over R: DeletionPolicy=Retain — skip external cleanup
    R->>K8s: Update(Membership) — remove finalizer "forgejo.metapatrol.com/membership-cleanup"
    K8s-->>R: ok
    R-->>K8s: Result{}
```

---

## 4. Membership Delete — DeletionPolicy=Delete

The CR is deleted while `spec.deletionPolicy` is `Delete`. The reconciler looks up the
`User` to obtain the username, then removes the user from the named team.
Other Membership CRs referencing the same user but a different team remain intact.
Errors are logged but do **not** block finalizer removal.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as MembershipReconciler
    participant CS as clients.Store
    participant FC as forgejo.Client

    K8s->>R: Reconcile(Membership)
    R->>K8s: Get(Membership)
    K8s-->>R: object (DeletionTimestamp set, finalizer present)

    Note over R: DeletionPolicy=Delete — clean up external resources
    R->>K8s: Get(User[spec.userRef])
    alt User found
        K8s-->>R: User
        R->>CS: Forgejo()
        alt Forgejo client ready
            CS-->>R: forgejo.Client
            R->>FC: RemoveMembershipship(organization, team, username)
            FC-->>R: err (logged, non-fatal)
        else Forgejo client not ready
            CS-->>R: err
            Note over R: Log error, continue with finalizer removal
        end
    else User not found
        K8s-->>R: NotFound
        Note over R: Log info, skip org member removal
    end

    R->>K8s: Update(Membership) — remove finalizer
    K8s-->>R: ok
    R-->>K8s: Result{}
```
