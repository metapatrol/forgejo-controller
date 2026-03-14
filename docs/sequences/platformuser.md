# PlatformUser Reconciliation Sequence

```mermaid
sequenceDiagram
    participant K8s as Kubernetes API
    participant Op as platform-operator
    participant Forge as Forgejo API

    Note over K8s,Op: PlatformUser Created
    K8s->>Op: Reconcile(PlatformUser)
    Op->>K8s: Add finalizer (metapatrol.local/platformuser-cleanup)
    Op->>Forge: EnsureUser(username, email, fullName)
    Forge-->>Op: OK (created=true/false)
    alt SSHPublicKey set
        Op->>Forge: EnsureSSHKey(username, title, publicKey)
        Forge-->>Op: OK
    end
    Op->>K8s: Update status: phase=Ready

    Note over K8s,Op: PlatformUser Deleted (DeletionPolicy=Retain)
    K8s->>Op: Reconcile(PlatformUser, deletionTimestamp set)
    Op->>K8s: Remove finalizer
    Note over Op,Forge: No external resources removed

    Note over K8s,Op: PlatformUser Deleted (DeletionPolicy=Delete)
    K8s->>Op: Reconcile(PlatformUser, deletionTimestamp set)
    Note over Op,Forge: Forgejo user deletion currently logged, not implemented
    Op->>K8s: Remove finalizer
```

## Notes

- `PlatformUser` is cluster-scoped and represents a user identity across the platform.
- It is responsible for Forgejo user creation and SSH key registration.
- `TeamMember` resources reference a `PlatformUser` via `spec.userRef` — see [teammember.md](teammember.md).
