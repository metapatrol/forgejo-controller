# TeamMember Controller — Sequence Diagrams

This document describes the reconciliation lifecycle of the `TeamMember` custom resource
through Mermaid sequence diagrams. Each diagram corresponds to a distinct reconciliation path
inside `TeamMemberReconciler.Reconcile` (and `handleMemberDeletion`).

`TeamMember` is now a **junction table** — it assigns a `PlatformUser` to an organization
and optionally a team. User creation/SSH key management is handled by the `PlatformUser`
controller (see [platformuser.md](platformuser.md)).

Participants used throughout match the real code identifiers:

| Participant | Source |
|---|---|
| `TeamMemberReconciler` | `internal/controller/teammember_controller.go` |
| `clients.Store` | `internal/clients/store.go` — holds lazily-initialised client singletons |
| `forgejo.Client` | `internal/adapters/forgejo` — returned by `clients.Store.Forgejo()` |
| `Kubernetes API` | controller-runtime `client.Client` (Get / Update / Status().Update()) |

---

## 1. TeamMember Create

A new `TeamMember` CR is applied. On the **first reconcile pass** the finalizer is added and
the loop returns early. On the **second pass** the reconciler looks up the referenced
`PlatformUser`, waits for it to be `Ready`, then assigns the user to the organization
(and team if set).

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as TeamMemberReconciler
    participant CS as clients.Store
    participant FC as forgejo.Client

    Note over K8s,R: First reconcile pass — add finalizer
    K8s->>R: Reconcile(TeamMember)
    R->>K8s: Get(TeamMember)
    K8s-->>R: object (no DeletionTimestamp, no finalizer)
    R->>K8s: Update(TeamMember) — add finalizer "metapatrol.local/teammember-cleanup"
    K8s-->>R: ok
    R-->>K8s: Result{} (requeue)

    Note over K8s,R: Second reconcile pass — assign user to org
    K8s->>R: Reconcile(TeamMember)
    R->>K8s: Get(TeamMember)
    K8s-->>R: object (finalizer present)
    R->>K8s: Get(PlatformUser[spec.userRef])
    K8s-->>R: PlatformUser (phase=Ready)

    R->>CS: Forgejo()
    CS-->>R: forgejo.Client

    Note over R,FC: Adding the user to the team is the authoritative<br/>grant of org membership in Forgejo.
    R->>FC: EnsureTeamMembership(organization, team, username)
    FC-->>R: err=nil

    R->>K8s: Status().Update(TeamMember) — phase=Ready, condition=Synced
    K8s-->>R: ok
    R-->>K8s: Result{}
```

---

## 2. TeamMember — PlatformUser Not Ready

If the referenced `PlatformUser` does not exist or is not in the `Ready` phase,
the reconciler requeues with a short delay (`requeueNotReady = 10s`).

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as TeamMemberReconciler

    K8s->>R: Reconcile(TeamMember)
    R->>K8s: Get(TeamMember)
    K8s-->>R: object (finalizer present)
    R->>K8s: Get(PlatformUser[spec.userRef])
    alt PlatformUser not found
        K8s-->>R: NotFound
        Note over R: Log "PlatformUser not found, requeuing"
    else PlatformUser not Ready
        K8s-->>R: PlatformUser (phase=Pending)
        Note over R: Log "PlatformUser not ready, requeuing"
    end
    R-->>K8s: Result{RequeueAfter: 10s}
```

---

## 3. TeamMember Delete — DeletionPolicy=Retain

The CR is deleted while `spec.deletionPolicy` is `Retain` (the default). External resources
in Forgejo are **not** touched — the finalizer is simply removed.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as TeamMemberReconciler

    K8s->>R: Reconcile(TeamMember)
    R->>K8s: Get(TeamMember)
    K8s-->>R: object (DeletionTimestamp set, finalizer present)

    Note over R: DeletionPolicy=Retain — skip external cleanup
    R->>K8s: Update(TeamMember) — remove finalizer "metapatrol.local/teammember-cleanup"
    K8s-->>R: ok
    R-->>K8s: Result{}
```

---

## 4. TeamMember Delete — DeletionPolicy=Delete

The CR is deleted while `spec.deletionPolicy` is `Delete`. The reconciler looks up the
`PlatformUser` to obtain the username, then removes the user from the named team.
Other TeamMember CRs referencing the same user but a different team remain intact.
Errors are logged but do **not** block finalizer removal.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as TeamMemberReconciler
    participant CS as clients.Store
    participant FC as forgejo.Client

    K8s->>R: Reconcile(TeamMember)
    R->>K8s: Get(TeamMember)
    K8s-->>R: object (DeletionTimestamp set, finalizer present)

    Note over R: DeletionPolicy=Delete — clean up external resources
    R->>K8s: Get(PlatformUser[spec.userRef])
    alt PlatformUser found
        K8s-->>R: PlatformUser
        R->>CS: Forgejo()
        alt Forgejo client ready
            CS-->>R: forgejo.Client
            R->>FC: RemoveTeamMembership(organization, team, username)
            FC-->>R: err (logged, non-fatal)
        else Forgejo client not ready
            CS-->>R: err
            Note over R: Log error, continue with finalizer removal
        end
    else PlatformUser not found
        K8s-->>R: NotFound
        Note over R: Log info, skip org member removal
    end

    R->>K8s: Update(TeamMember) — remove finalizer
    K8s-->>R: ok
    R-->>K8s: Result{}
```
