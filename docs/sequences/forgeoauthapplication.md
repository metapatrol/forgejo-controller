# ForgeOAuthApplication Controller — Sequence Diagrams

Lifecycle diagrams for `ForgeOAuthApplicationReconciler`, which manages Forgejo OAuth2
applications — the client registrations that let other services use Forgejo as their
OAuth2/OIDC provider — and publishes the credentials as a Kubernetes Secret.

Two properties of the Forgejo API shape this controller:

- **The client secret is handed out once.** `POST` and `PATCH` return `client_secret`; `GET`
  and the list endpoint return it empty. The generated Kubernetes Secret is the only copy.
- **Every update regenerates it.** Forgejo documents `PATCH /user/applications/oauth2/{id}` as
  *"this includes regenerating the client secret"*. A write is therefore never free: it locks
  out every consumer still holding the previous value.

Together these force a **drift-gated** reconcile — the controller reads first and writes only
when the registration actually differs or the stored secret is gone. Everything else about the
application (name, redirect URIs, confidential flag) *is* readable, so drift detection itself
costs nothing.

Applications live under `/user/applications/oauth2` and belong to one account — there is no
instance-wide endpoint. By default that is the admin identity from `Platform.spec.forgejo`;
`spec.ownerRef` pins a `PlatformUser` instead, which the operator reaches through the **`Sudo`
header** with its own admin credentials (no per-user password, unlike the PAT endpoints).
Retargeting the owner is a delete-and-recreate: Forgejo cannot move an application between
accounts.

---

## 1. Create (first sync)

```mermaid
sequenceDiagram
    autonumber
    actor User
    participant K8s as Kubernetes API
    participant R as ForgeOAuthApplicationReconciler
    participant FJ as Forgejo API

    User->>K8s: apply ForgeOAuthApplication CR
    K8s->>R: Reconcile(req)

    R->>K8s: Get ForgeOAuthApplication
    K8s-->>R: CR (no finalizer yet)
    R->>K8s: Update — add finalizer
    R-->>K8s: Requeue

    K8s->>R: Reconcile(req)
    Note over R: Validate redirect URIs<br/>(absolute, no duplicates)
    R->>K8s: Get Platform "default"
    K8s-->>R: spec.forgejo.url → OIDC endpoints

    R->>FJ: GET /user/applications/oauth2 (find by name)
    FJ-->>R: 200 — no match
    R->>FJ: POST /user/applications/oauth2
    FJ-->>R: 201 {id, client_id, client_secret}

    R->>K8s: Create Secret <name>-oauth<br/>clientID, clientSecret, issuer, *URL keys
    R->>K8s: Patch status (phase=Ready, applicationID,<br/>clientID, secretName, clientSecretRotatedAt)
    R-->>K8s: RequeueAfter 30m
```

---

## 2. Steady state — the reconcile that writes nothing

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as ForgeOAuthApplicationReconciler
    participant FJ as Forgejo API

    K8s->>R: Reconcile(req) — resync after 30m
    R->>FJ: GET /user/applications/oauth2/{status.applicationID}
    FJ-->>R: 200 {name, redirect_uris, confidential_client}<br/>client_secret is empty

    Note over R: Compare name, redirect URIs (as a set)<br/>and confidentialClient → no drift
    R->>K8s: Get Secret <name>-oauth
    K8s-->>R: clientSecret present, clientID matches

    Note over R: Nothing to do — no PATCH,<br/>so no rotation
    R->>K8s: Update Secret — endpoint keys only<br/>(stored clientSecret preserved)
    R->>K8s: Patch status (phase=Ready)
    R-->>K8s: RequeueAfter 30m
```

---

## 3. Rotation paths

Three situations make the controller write, and all three rotate the client secret.

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as ForgeOAuthApplicationReconciler
    participant FJ as Forgejo API

    K8s->>R: Reconcile(req)
    R->>FJ: GET application by ID
    FJ-->>R: current registration

    alt spec changed (redirect URI added, renamed, flag flipped)
        Note over R: drift reason = "redirect URIs … != …"
    else edited in the Forgejo web UI
        Note over R: same comparison catches it —<br/>the CR is authoritative
    else credentials Secret deleted
        R->>K8s: Get Secret <name>-oauth
        K8s-->>R: 404
        Note over R: drift reason =<br/>"stored client secret is missing"
    end

    R->>FJ: PATCH /user/applications/oauth2/{id}
    FJ-->>R: 200 {client_id, client_secret}<br/>previous secret now invalid
    R->>K8s: Update Secret with the new clientSecret
    R->>K8s: Patch status (clientSecretRotatedAt = now)
    R-->>K8s: RequeueAfter 30m
```

Deleting the Secret is the supported way to rotate on purpose. The controller watches Secrets
in the operator namespace, so the deletion triggers a reconcile immediately instead of waiting
out the 30-minute resync.

---

## 4. Adoption and recovery

```mermaid
sequenceDiagram
    autonumber
    participant K8s as Kubernetes API
    participant R as ForgeOAuthApplicationReconciler
    participant FJ as Forgejo API

    K8s->>R: Reconcile(req)

    alt status.applicationID set
        R->>FJ: GET /user/applications/oauth2/{id}
        alt 200
            FJ-->>R: current registration
        else 404 — deleted in the web UI
            FJ-->>R: 404
            Note over R: fall back to a lookup by name
            R->>FJ: GET /user/applications/oauth2 (list)
            FJ-->>R: no match → create a new application
        end
    else no ID yet (first reconcile, or status lost)
        R->>FJ: GET /user/applications/oauth2 (list)
        alt name matches an existing application
            FJ-->>R: {id, client_id} — adopt it
            Note over R: no stored secret for it, so<br/>adoption rotates once
            R->>FJ: PATCH /user/applications/oauth2/{id}
        else no match
            R->>FJ: POST /user/applications/oauth2
        end
    end
```

Adopting an application created by hand is a one-time migration: Forgejo will not return the
old secret, so the consumer has to be pointed at the operator-managed Secret.

---

## 5. Deletion

```mermaid
sequenceDiagram
    autonumber
    actor User
    participant K8s as Kubernetes API
    participant R as ForgeOAuthApplicationReconciler
    participant FJ as Forgejo API

    User->>K8s: delete ForgeOAuthApplication CR
    K8s->>R: Reconcile(req) — deletionTimestamp set

    alt deletionPolicy = Delete (default)
        R->>FJ: DELETE /user/applications/oauth2/{id}
        FJ-->>R: 204 (404 is treated as success)
        R->>K8s: Delete Secret <name>-oauth<br/>(only if operator-managed)
    else deletionPolicy = Retain
        Note over R: application and Secret both stay —<br/>dropping the Secret would strand<br/>a client that still works
    end

    R->>K8s: Update — remove finalizer
    Note over R: Forgejo failures are logged,<br/>never block deletion
```

Unlike organizations, users and repositories, the default here is **Delete**: a client
registration is a credential, and leaving it behind leaves a working login into the platform.
