# Admission Webhook Validation — Sequence Diagrams

This document illustrates the admission webhook validation flows for the
`platform-operator`. All webhooks are registered via
`SetupWebhookWithManager` and handled by the controller-runtime webhook
server.

---

## 1. Platform CREATE — Valid

A `Platform` resource with both `spec.forgejo.url` and
`spec.forgejo.tokenSecretRef.name` set passes validation and is
persisted by the API server.

```mermaid
sequenceDiagram
    actor User as kubectl
    participant API as K8s API Server
    participant WH as Webhook Server
    participant Val as PlatformValidator

    User->>API: kubectl apply -f platform.yaml (CREATE)
    API->>WH: AdmissionReview (operation=CREATE, kind=Platform)
    WH->>Val: ValidateCreate(ctx, obj)
    Val->>Val: validate(p)<br/>spec.forgejo.url ✓<br/>spec.forgejo.tokenSecretRef.name ✓
    Val-->>WH: (nil warnings, nil error)
    WH-->>API: AdmissionResponse{allowed: true}
    API-->>User: platform.platform.metapatrol.local/my-platform created
```

---

## 2. Platform CREATE — Invalid (missing `spec.forgejo.url`)

When `spec.forgejo.url` is empty the validator rejects the request and
the resource is never stored.

```mermaid
sequenceDiagram
    actor User as kubectl
    participant API as K8s API Server
    participant WH as Webhook Server
    participant Val as PlatformValidator

    User->>API: kubectl apply -f platform-bad.yaml (CREATE)
    API->>WH: AdmissionReview (operation=CREATE, kind=Platform)
    WH->>Val: ValidateCreate(ctx, obj)
    Val->>Val: validate(p)<br/>spec.forgejo.url == "" ✗
    Val-->>WH: (nil, error("spec.forgejo.url must not be empty"))
    WH-->>API: AdmissionResponse{allowed: false,<br/>status.message: "spec.forgejo.url must not be empty"}
    API-->>User: Error from server (Forbidden):<br/>admission webhook denied the request:<br/>spec.forgejo.url must not be empty
```

---

## 3. TeamMember CREATE — Invalid (missing `spec.username`)

When `spec.username` is empty the `TeamMemberValidator` rejects the
request before it reaches the reconciler.

```mermaid
sequenceDiagram
    actor User as kubectl
    participant API as K8s API Server
    participant WH as Webhook Server
    participant Val as TeamMemberValidator

    User->>API: kubectl apply -f teammember-bad.yaml (CREATE)
    API->>WH: AdmissionReview (operation=CREATE, kind=TeamMember)
    WH->>Val: ValidateCreate(ctx, obj)
    Val->>Val: validate(m)<br/>spec.username == "" ✗
    Val-->>WH: (nil, error("spec.username must not be empty"))
    WH-->>API: AdmissionResponse{allowed: false,<br/>status.message: "spec.username must not be empty"}
    API-->>User: Error from server (Forbidden):<br/>admission webhook denied the request:<br/>spec.username must not be empty
```

---

## 4. General Webhook Rejection Flow

This diagram shows the complete error propagation path from a failed
validator through the controller-runtime webhook server back to the
caller. The pattern is identical for `PlatformValidator`,
`ForgeRepositoryValidator`, and `TeamMemberValidator`.

```mermaid
sequenceDiagram
    actor User as kubectl
    participant API as K8s API Server
    participant WH as Webhook Server
    participant Val as Validator<br/>(Platform / ForgeRepository / TeamMember)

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
| `PlatformValidator` | `Platform` | `spec.forgejo.url`, `spec.forgejo.tokenSecretRef.name` |
| `ForgeRepositoryValidator` | `ForgeRepository` | `spec.organization`, `metadata.name` |
| `TeamMemberValidator` | `TeamMember` | `spec.username`, `spec.email`, at least one of `spec.forgeOrganization` / `spec.mattermostTeam` |
