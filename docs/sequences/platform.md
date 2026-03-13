# Platform Controller — Sequence Diagrams

Lifecycle diagrams for the `PlatformReconciler` controller.

---

## 1. Platform Create

A new `Platform` CR is applied to the cluster. The controller resolves all
referenced Secrets, initialises adapter clients in `clients.Store`, and sets
`status.phase=Ready`.

```mermaid
sequenceDiagram
    actor User
    participant APIServer as Kubernetes API Server
    participant PlatformReconciler
    participant Store as clients.Store
    participant Secrets as Kubernetes Secrets
    participant Forgejo as Forgejo API
    participant Woodpecker as Woodpecker CI
    participant Mattermost as Mattermost

    User->>APIServer: kubectl apply Platform CR
    APIServer-->>PlatformReconciler: Reconcile(req)

    PlatformReconciler->>APIServer: Get Platform (NamespacedName)
    APIServer-->>PlatformReconciler: Platform spec

    PlatformReconciler->>Store: Refresh(ctx, k8sClient, platform)

    Store->>Secrets: Get forgejo-token Secret
    Secrets-->>Store: token value
    Store->>Secrets: Get woodpecker-token Secret
    Secrets-->>Store: token value
    Store->>Secrets: Get mattermost-token Secret
    Secrets-->>Store: token value

    Store->>Forgejo: forgejo.New(Config{URL, AdminToken})
    Forgejo-->>Store: forgejo.Client
    Store->>Woodpecker: woodpecker.NewClient(URL, token)
    Woodpecker-->>Store: woodpecker.Interface
    Store->>Mattermost: mattermost.New(Config{URL, AdminToken})
    Mattermost-->>Store: mattermost.Client

    Store-->>PlatformReconciler: nil (ready=true)

    PlatformReconciler->>APIServer: Status().Update — phase=Ready, Synced=True
    APIServer-->>PlatformReconciler: ok
```

---

## 2. Platform Update

The `Platform` spec changes (e.g. new URL or rotated secret reference). The
controller re-resolves all Secrets and refreshes the `clients.Store` atomically,
then updates status.

```mermaid
sequenceDiagram
    actor User
    participant APIServer as Kubernetes API Server
    participant PlatformReconciler
    participant Store as clients.Store
    participant Secrets as Kubernetes Secrets

    User->>APIServer: kubectl apply Platform CR (updated spec)
    APIServer-->>PlatformReconciler: Reconcile(req) — new generation

    PlatformReconciler->>APIServer: Get Platform
    APIServer-->>PlatformReconciler: updated Platform spec

    PlatformReconciler->>Store: Refresh(ctx, k8sClient, platform)
    Note over Store: Acquires write lock (mu.Lock)

    Store->>Secrets: Get forgejo-token Secret
    Secrets-->>Store: token value
    Store->>Secrets: Get woodpecker-token Secret
    Secrets-->>Store: token value
    Store->>Secrets: Get mattermost-token Secret
    Secrets-->>Store: token value

    Note over Store: Rebuilds all three adapter clients
    Note over Store: Atomically replaces forgejo/woodpecker/mattermost fields

    Store-->>PlatformReconciler: nil

    PlatformReconciler->>APIServer: Status().Update — phase=Ready, retryCount=0
    APIServer-->>PlatformReconciler: ok
```

---

## 3. Platform Secret Change

A referenced `Secret` is updated or deleted. The Secret watch handler maps it
back to the owning `Platform` and triggers an immediate reconcile. On success
the store is refreshed; on failure the phase is set to `Error` with exponential
backoff.

```mermaid
sequenceDiagram
    actor Operator as Cluster Operator
    participant APIServer as Kubernetes API Server
    participant SecretWatch as Secret Watcher (findPlatformsForSecret)
    participant PlatformReconciler
    participant Store as clients.Store
    participant Secrets as Kubernetes Secrets

    Operator->>APIServer: kubectl apply/delete Secret (e.g. forgejo-token)
    APIServer-->>SecretWatch: Secret event (Updated / Deleted)

    SecretWatch->>APIServer: List all Platform CRs
    APIServer-->>SecretWatch: PlatformList

    Note over SecretWatch: referencesSecret() checks each<br/>tokenSecretRef against secret name
    SecretWatch-->>PlatformReconciler: reconcile.Request{Name: "default"}

    PlatformReconciler->>APIServer: Get Platform
    APIServer-->>PlatformReconciler: Platform spec

    PlatformReconciler->>Store: Refresh(ctx, k8sClient, platform)

    alt Secret exists and key is valid
        Store->>Secrets: Get Secret (updated value)
        Secrets-->>Store: new token value
        Note over Store: Rebuilds adapter clients with new credentials
        Store-->>PlatformReconciler: nil
        PlatformReconciler->>APIServer: Status().Update — phase=Ready, retryCount=0
    else Secret missing or key not found
        Store->>Secrets: Get Secret
        Secrets-->>Store: NotFound / missing key error
        Store-->>PlatformReconciler: error
        PlatformReconciler->>APIServer: Status().Update — phase=Error, lastError=<msg>
        Note over PlatformReconciler: RequeueAfter = requeueBackoff(retryCount)
    end
```

---

## 4. Platform Delete

The `Platform` CR is deleted. Because there are no external resources to clean
up, the controller does not add a finalizer — the API server removes the object
immediately after the `Reconcile` call returns `NotFound`.

```mermaid
sequenceDiagram
    actor User
    participant APIServer as Kubernetes API Server
    participant PlatformReconciler
    participant Store as clients.Store

    User->>APIServer: kubectl delete Platform default
    APIServer->>APIServer: Sets deletionTimestamp (or immediate removal if no finalizer)
    APIServer-->>PlatformReconciler: Reconcile(req)

    PlatformReconciler->>APIServer: Get Platform (NamespacedName)
    APIServer-->>PlatformReconciler: NotFound (already gone)

    Note over PlatformReconciler: apierrors.IsNotFound → return nil<br/>No finalizer logic, no external cleanup

    Note over Store: Store retains last-known clients until<br/>next Platform CR is applied (or process restarts)
```
