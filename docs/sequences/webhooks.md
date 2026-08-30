# Admission Webhook Validation — Sequence Diagrams

This document illustrates the admission webhook validation flows for the
`forge-operator`. All webhooks are registered via
`SetupWebhookWithManager` and handled by the controller-runtime webhook
server.

---

## 1. Forgejo CREATE — Valid

A `Forgejo` resource with both `spec.forgejo.url` and
`spec.forgejo.tokenSecretRef.name` set passes validation and is
persisted by the API server.

```mermaid
sequenceDiagram
    actor User as kubectl
    participant API as K8s API Server
    participant WH as Webhook Server
    participant Val as ForgejoValidator

    User->>API: kubectl apply -f forgejo.yaml (CREATE)
    API->>WH: AdmissionReview (operation=CREATE, kind=Forgejo)
    WH->>Val: ValidateCreate(ctx, obj)
    Val->>Val: validate(p)<br/>spec.forgejo.url ✓<br/>spec.forgejo.tokenSecretRef.name ✓
    Val-->>WH: (nil warnings, nil error)
    WH-->>API: AdmissionResponse{allowed: true}
    API-->>User: forgejo.metapatrol.local/my-forgejo created
```

---

## 2. Forgejo CREATE — Invalid (missing `spec.forgejo.url`)

When `spec.forgejo.url` is empty the validator rejects the request and
the resource is never stored.

```mermaid
sequenceDiagram
    actor User as kubectl
    participant API as K8s API Server
    participant WH as Webhook Server
    participant Val as ForgejoValidator

    User->>API: kubectl apply -f forgejo-bad.yaml (CREATE)
    API->>WH: AdmissionReview (operation=CREATE, kind=Forgejo)
    WH->>Val: ValidateCreate(ctx, obj)
    Val->>Val: validate(p)<br/>spec.forgejo.url == "" ✗
    Val-->>WH: (nil, error("spec.forgejo.url must not be empty"))
    WH-->>API: AdmissionResponse{allowed: false,<br/>status.message: "spec.forgejo.url must not be empty"}
    API-->>User: Error from server (Forbidden):<br/>admission webhook denied the request:<br/>spec.forgejo.url must not be empty
```

---

## 3. Membership CREATE — Invalid (missing `spec.userRef`)

When `spec.userRef` is empty the `MembershipValidator` rejects the
request before it reaches the reconciler.

```mermaid
sequenceDiagram
    actor User as kubectl
    participant API as K8s API Server
    participant WH as Webhook Server
    participant Val as MembershipValidator

    User->>API: kubectl apply -f membership-bad.yaml (CREATE)
    API->>WH: AdmissionReview (operation=CREATE, kind=Membership)
    WH->>Val: ValidateCreate(ctx, obj)
    Val->>Val: validate(m)<br/>spec.userRef == "" ✗
    Val-->>WH: (nil, error("spec.userRef must not be empty"))
    WH-->>API: AdmissionResponse{allowed: false,<br/>status.message: "spec.userRef must not be empty"}
    API-->>User: Error from server (Forbidden):<br/>admission webhook denied the request:<br/>spec.userRef must not be empty
```

---

## 4. General Webhook Rejection Flow

This diagram shows the complete error propagation path from a failed
validator through the controller-runtime webhook server back to the
caller. The pattern is identical for `ForgejoValidator`,
`RepositoryValidator`, and `MembershipValidator`.

```mermaid
sequenceDiagram
    actor User as kubectl
    participant API as K8s API Server
    participant WH as Webhook Server
    participant Val as Validator<br/>(Forgejo / Repository / Membership)

    User->>API: kubectl apply (CREATE or UPDATE)
    API->>+WH: HTTPS POST /validate-*<br/>AdmissionReview{request}

    WH->>WH: decode runtime.Object from request

    alt ValidateCreate
        WH->>Val: ValidateCreate(ctx, obj)
    else ValidateUpdate
        WH->>Val: ValidateUpdate(ctx, oldObj, newObj)
    end

    Val->>Val: validate(obj)<br/>field checks…

    alt validation passes
        Val-->>WH: (nil, nil)
        WH-->>-API: AdmissionResponse{allowed: true}
        API-->>User: resource created / updated ✓
    else validation fails
        Val-->>WH: (nil, error("…field error message…"))
        WH->>WH: wrap error in<br/>AdmissionResponse{allowed: false,<br/>status.code: 403,<br/>status.message: err.Error()}
        WH-->>-API: AdmissionResponse{allowed: false}
        API-->>User: Error from server (Forbidden):<br/>admission webhook denied the request:<br/>…field error message…
    end
```

---

## Validators at a Glance

| Validator | Resource | Key checks |
|---|---|---|
| `ForgejoValidator` | `Forgejo` | `spec.forgejo.url`, `spec.forgejo.tokenSecretRef.name` |
| `RepositoryValidator` | `Repository` | `spec.organization`, `metadata.name` |
| `MembershipValidator` | `Membership` | `spec.userRef`, `spec.organization` |
