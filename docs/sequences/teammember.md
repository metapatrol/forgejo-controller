# TeamMember Controller — Sequence Diagrams

This document describes the reconciliation lifecycle of the `TeamMember` custom resource
through Mermaid sequence diagrams. Each diagram corresponds to a distinct reconciliation path
inside `TeamMemberReconciler.Reconcile` (and `handleMemberDeletion`).

Participants used throughout match the real code identifiers:

| Participant | Source |
|---|---|
| `TeamMemberReconciler` | `internal/controller/teammember_controller.go` |
| `clients.Store` | `internal/clients/store.go` — holds lazily-initialised client singletons |
| `forgejo.Client` | `internal/adapters/forgejo` — returned by `clients.Store.Forgejo()` |
| `mattermost.Client` | `internal/adapters/mattermost` — returned by `clients.Store.Mattermost()` |
| `Kubernetes API` | controller-runtime `client.Client` (Get / Update / Status().Update()) |

---

## 1. TeamMember Create

A new `TeamMember` CR is applied. On the **first reconcile pass** the finalizer is added and
the loop returns early. On the **second pass** the reconciler provisions the user across
Forgejo and Mattermost and sets the status to `Ready`.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as TeamMemberReconciler
    participant CS as clients.Store
    participant FC as forgejo.Client
    participant MM as mattermost.Client

    Note over K8s,R: First reconcile pass — add finalizer
    K8s->>R: Reconcile(TeamMember)
    R->>K8s: Get(TeamMember)
    K8s-->>R: object (no DeletionTimestamp, no finalizer)
    R->>K8s: Update(TeamMember) — add finalizer "metapatrol.local/teammember-cleanup"
    K8s-->>R: ok
    R-->>K8s: Result{} (requeue)

    Note over K8s,R: Second reconcile pass — provision user
    K8s->>R: Reconcile(TeamMember)
    R->>K8s: Get(TeamMember)
    K8s-->>R: object (finalizer present)
    R->>CS: Forgejo()
    CS-->>R: forgejo.Client
    R->>CS: Mattermost()
    CS-->>R: mattermost.Client

    R->>FC: EnsureUser(UserSpec{LoginName, Email, FullName, Password})
    FC-->>R: created=true/false, err=nil

    opt spec.forgeOrganization != ""
        R->>FC: EnsureOrgMembership(org, username)
        FC-->>R: err=nil
    end

    opt spec.sshPublicKey != ""
        R->>FC: EnsureSSHKey(username, keyTitle, publicKey)
        FC-->>R: err=nil
    end

    R->>MM: EnsureUser(UserSpec{Username, Email, FirstName, Password})
    MM-->>R: mmUserID, err=nil

    opt spec.mattermostTeam != ""
        R->>MM: EnsureTeamMembership(team, mmUserID)
        MM-->>R: err=nil
    end

    R->>K8s: Status().Update(TeamMember) — phase=Ready, condition=Synced
    K8s-->>R: ok
    R-->>K8s: Result{}
```

---

## 2. TeamMember Update

An existing `TeamMember` CR is modified (e.g. a new SSH key or changed org). The reconciler
re-runs the full provisioning chain to reconcile actual vs desired state across both services.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as TeamMemberReconciler
    participant CS as clients.Store
    participant FC as forgejo.Client
    participant MM as mattermost.Client

    K8s->>R: Reconcile(TeamMember) — spec changed
    R->>K8s: Get(TeamMember)
    K8s-->>R: object (finalizer present, no DeletionTimestamp)
    R->>CS: Forgejo()
    CS-->>R: forgejo.Client
    R->>CS: Mattermost()
    CS-->>R: mattermost.Client

    Note over R,FC: Re-sync Forgejo — idempotent calls
    R->>FC: EnsureUser(UserSpec{LoginName, Email, FullName, Password})
    FC-->>R: created=false (user already exists), err=nil

    opt spec.forgeOrganization != ""
        R->>FC: EnsureOrgMembership(org, username)
        FC-->>R: err=nil
    end

    opt spec.sshPublicKey != ""
        R->>FC: EnsureSSHKey(username, keyTitle, publicKey)
        FC-->>R: err=nil
    end

    Note over R,MM: Re-sync Mattermost — idempotent calls
    R->>MM: EnsureUser(UserSpec{Username, Email, FirstName, Password})
    MM-->>R: mmUserID, err=nil

    opt spec.mattermostTeam != ""
        R->>MM: EnsureTeamMembership(team, mmUserID)
        MM-->>R: err=nil
    end

    R->>K8s: Status().Update(TeamMember) — phase=Ready, lastSyncedAt=now
    K8s-->>R: ok
    R-->>K8s: Result{}
```

---

## 3. TeamMember Delete — DeletionPolicy=Retain

The CR is deleted while `spec.deletionPolicy` is `Retain` (the default). External resources
in Forgejo and Mattermost are **not** touched — the finalizer is simply removed so Kubernetes
can complete garbage collection.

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

    Note over K8s: Kubernetes garbage-collects the CR
    R-->>K8s: Result{}
```

---

## 4. TeamMember Delete — DeletionPolicy=Delete

The CR is deleted while `spec.deletionPolicy` is `Delete`. The reconciler calls
`RemoveOrgMember` on Forgejo and `DeactivateUser` on Mattermost before removing the
finalizer. Errors from either call are logged but do **not** block finalizer removal — the
operator follows a best-effort cleanup strategy to avoid stuck finalizers.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as TeamMemberReconciler
    participant CS as clients.Store
    participant FC as forgejo.Client
    participant MM as mattermost.Client

    K8s->>R: Reconcile(TeamMember)
    R->>K8s: Get(TeamMember)
    K8s-->>R: object (DeletionTimestamp set, finalizer present)

    Note over R: DeletionPolicy=Delete — clean up external resources

    R->>CS: Forgejo()
    alt Forgejo client ready
        CS-->>R: forgejo.Client
        opt spec.forgeOrganization != ""
            R->>FC: RemoveOrgMember(org, username)
            FC-->>R: err (logged, non-fatal)
        end
    else Forgejo client not ready
        CS-->>R: err
        Note over R: Log error, continue with finalizer removal
    end

    R->>CS: Mattermost()
    alt Mattermost client ready
        CS-->>R: mattermost.Client
        opt status.mattermostUserID != ""
            R->>MM: DeactivateUser(mattermostUserID)
            MM-->>R: err (logged, non-fatal)
        end
    else Mattermost client not ready
        CS-->>R: err
        Note over R: Log error, continue with finalizer removal
    end

    R->>K8s: Update(TeamMember) — remove finalizer "metapatrol.local/teammember-cleanup"
    K8s-->>R: ok

    Note over K8s: Kubernetes garbage-collects the CR
    R-->>K8s: Result{}
```
