# Forgejo Controller — Sequence Diagrams

Lifecycle diagrams for the `ForgejoReconciler` controller.

---

## 1. Forgejo Create

A new `Forgejo` CR is applied to the cluster. The controller resolves all
referenced Secrets, initialises adapter clients in `clients.Store`, and sets
`status.phase=Ready`.

```mermaid
sequenceDiagram
    actor User
    participant APIServer as Kubernetes API Server
    participant ForgejoReconciler
    participant Store as clients.Store
    participant Secrets as Kubernetes Secrets
    participant Forgejo as Forgejo API

    User->>APIServer: kubectl apply Forgejo CR
    APIServer-->>ForgejoReconciler: Reconcile(req)

    ForgejoReconciler->>APIServer: Get Forgejo (NamespacedName)
    APIServer-->>ForgejoReconciler: Forgejo spec

    ForgejoReconciler->>Store: Refresh(ctx, k8sClient, instance)

    Store->>Secrets: Get forgejo-token Secret
    Secrets-->>Store: token value

    Store->>Forgejo: forgejo.New(Config{URL, AdminToken})
    Forgejo-->>Store: forgejo.Client

    Store-->>ForgejoReconciler: nil (ready=true)

    ForgejoReconciler->>APIServer: Status().Update — phase=Ready, Synced=True
    APIServer-->>ForgejoReconciler: ok
```

---

## 2. Forgejo Update

The `Forgejo` spec changes (e.g. new URL or rotated secret reference). The
controller re-resolves all Secrets and refreshes the `clients.Store` atomically,
then updates status.

```mermaid
sequenceDiagram
    actor User
    participant APIServer as Kubernetes API Server
    participant ForgejoReconciler
    participant Store as clients.Store
    participant Secrets as Kubernetes Secrets

    User->>APIServer: kubectl apply Forgejo CR (updated spec)
    APIServer-->>ForgejoReconciler: Reconcile(req) — new generation

    ForgejoReconciler->>APIServer: Get Forgejo
    APIServer-->>ForgejoReconciler: updated Forgejo spec

    ForgejoReconciler->>Store: Refresh(ctx, k8sClient, instance)
    Note over Store: Acquires write lock (mu.Lock)

    Store->>Secrets: Get forgejo-token Secret
    Secrets-->>Store: token value

    Note over Store: Rebuilds the adapter client
    Note over Store: Atomically replaces the forgejo field

    Store-->>ForgejoReconciler: nil

    ForgejoReconciler->>APIServer: Status().Update — phase=Ready, retryCount=0
    APIServer-->>ForgejoReconciler: ok
```

---

## 3. Forgejo Secret Change

A referenced `Secret` is updated or deleted. The Secret watch handler maps it
back to the owning `Forgejo` and triggers an immediate reconcile. On success
the store is refreshed; on failure the phase is set to `Error` with exponential
backoff.

```mermaid
sequenceDiagram
    actor Operator as Cluster Operator
    participant APIServer as Kubernetes API Server
    participant SecretWatch as Secret Watcher (findForgejosForSecret)
    participant ForgejoReconciler
    participant Store as clients.Store
    participant Secrets as Kubernetes Secrets

    Operator->>APIServer: kubectl apply/delete Secret (e.g. forgejo-token)
    APIServer-->>SecretWatch: Secret event (Updated / Deleted)

    SecretWatch->>APIServer: List all Forgejo CRs
    APIServer-->>SecretWatch: ForgejoList

    Note over SecretWatch: referencesSecret() checks each<br/>tokenSecretRef against secret name
    SecretWatch-->>ForgejoReconciler: reconcile.Request{Name: "default"}

    ForgejoReconciler->>APIServer: Get Forgejo
    APIServer-->>ForgejoReconciler: Forgejo spec

    ForgejoReconciler->>Store: Refresh(ctx, k8sClient, instance)

    alt Secret exists and key is valid
        Store->>Secrets: Get Secret (updated value)
        Secrets-->>Store: new token value
        Note over Store: Rebuilds adapter clients with new credentials
        Store-->>ForgejoReconciler: nil
        ForgejoReconciler->>APIServer: Status().Update — phase=Ready, retryCount=0
    else Secret missing or key not found
        Store->>Secrets: Get Secret
        Secrets-->>Store: NotFound / missing key error
        Store-->>ForgejoReconciler: error
        ForgejoReconciler->>APIServer: Status().Update — phase=Error, lastError=<msg>
        Note over ForgejoReconciler: RequeueAfter = requeueBackoff(retryCount)
    end
```

---

## 4. Forgejo Delete

The `Forgejo` CR is deleted. Because there are no external resources to clean
up, the controller does not add a finalizer — the API server removes the object
immediately after the `Reconcile` call returns `NotFound`.

```mermaid
sequenceDiagram
    actor User
    participant APIServer as Kubernetes API Server
    participant ForgejoReconciler
    participant Store as clients.Store

    User->>APIServer: kubectl delete Forgejo default
    APIServer->>APIServer: Sets deletionTimestamp (or immediate removal if no finalizer)
    APIServer-->>ForgejoReconciler: Reconcile(req)

    ForgejoReconciler->>APIServer: Get Forgejo (NamespacedName)
    APIServer-->>ForgejoReconciler: NotFound (already gone)

    Note over ForgejoReconciler: apierrors.IsNotFound → return nil<br/>No finalizer logic, no external cleanup

    Note over Store: Store retains last-known clients until<br/>next Forgejo CR is applied (or process restarts)
```
