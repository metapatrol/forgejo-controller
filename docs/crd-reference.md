# CRD Reference — platform-operator

All CRDs belong to the API group `metapatrol.local/v1alpha1`.

---

## Platform

| Property | Value |
|---|---|
| **Kind** | `Platform` |
| **Plural** | `platforms` |
| **Group** | `metapatrol.local/v1alpha1` |
| **Scope** | Cluster |
| **Singleton** | Yes — use name `default` |

The `Platform` CR is the root configuration object. It holds connection details for all
integrated external services. All other controllers depend on it being in `phase=Ready`.

### Spec Fields

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.forgejo.url` | string (URI) | ✅ | Base URL of the Forgejo instance |
| `spec.forgejo.tokenSecretRef` | SecretKeySelector | ✅ | K8s Secret containing the Forgejo admin API token |
| `spec.forgejo.insecure` | bool | ❌ | Skip TLS verification (internal CAs) |
| `spec.woodpecker.url` | string (URI) | ✅ | Base URL of the Woodpecker CI instance |
| `spec.woodpecker.tokenSecretRef` | SecretKeySelector | ✅ | K8s Secret containing the Woodpecker admin API token |
| `spec.woodpecker.insecure` | bool | ❌ | Skip TLS verification |
| `spec.registry.url` | string (URI) | ❌ | Base URL of the Zot registry instance |
| `spec.registry.adminUsername` | string | ❌ | Zot admin username (default: `admin`) |
| `spec.registry.adminSecretRef` | SecretKeySelector | ❌* | K8s Secret containing the Zot admin API key (*required if registry is set) |
| `spec.registry.insecure` | bool | ❌ | Skip TLS verification |

### Status Fields

| Field | Type | Description |
|---|---|---|
| `status.phase` | string | `Ready` \| `Error` |
| `status.conditions` | []Condition | Standard K8s conditions (`Synced`) |
| `status.lastSyncedAt` | Time | Timestamp of last successful reconcile |
| `status.lastError` | string | Most recent error message |
| `status.retryCount` | int | Consecutive failure count |

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: Platform
metadata:
  name: default
spec:
  forgejo:
    url: https://forgejo.example.com
    insecure: false
    tokenSecretRef:
      name: platform-forgejo-token
      key: token
  woodpecker:
    url: https://woodpecker.example.com
    insecure: false
    tokenSecretRef:
      name: platform-woodpecker-token
      key: token
  registry:
    url: https://registry.example.com
    adminUsername: admin
    adminSecretRef:
      name: platform-zot-admin-key
      key: apikey
```

---

## PlatformUser

| Property | Value |
|---|---|
| **Kind** | `PlatformUser` |
| **Plural** | `platformusers` |
| **Group** | `metapatrol.local/v1alpha1` |
| **Scope** | Cluster |

Represents a user identity across the entire platform. The controller provisions a Forgejo
account, optionally registers an SSH key, and (if registry is configured) creates a Zot API
key stored as a K8s Secret.

### Spec Fields

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.username` | string | ✅ | Login name used across all integrated services |
| `spec.email` | string (email) | ✅ | User's email address |
| `spec.fullName` | string | ❌ | Display name |
| `spec.sshPublicKey` | string | ❌ | SSH public key to register in Forgejo |
| `spec.serviceAccount` | bool | ❌ | Marks the user as a service/bot account |
| `spec.deletionPolicy` | `Retain` \| `Delete` | ❌ | What to do with external resources on CR deletion (default: `Retain`) |

### Status Fields

| Field | Type | Description |
|---|---|---|
| `status.phase` | string | `Ready` \| `Error` \| `Pending` |
| `status.conditions` | []Condition | Standard K8s conditions (`Synced`) |
| `status.lastSyncedAt` | Time | Timestamp of last successful reconcile |
| `status.forgeUserCreated` | bool | Whether the Forgejo user was created by this operator |
| `status.registryKeyID` | string | UUID of the Zot API key (used for key revocation on deletion) |
| `status.registrySecretName` | string | Name of the K8s Secret holding the registry credentials |
| `status.lastError` | string | Most recent error message |
| `status.retryCount` | int | Consecutive failure count |

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: PlatformUser
metadata:
  name: alice
spec:
  username: alice
  email: alice@example.com
  fullName: Alice Smith
  sshPublicKey: "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIG..."
  serviceAccount: false
  deletionPolicy: Retain
```

---

## TeamMember

| Property | Value |
|---|---|
| **Kind** | `TeamMember` |
| **Plural** | `teammembers` |
| **Group** | `metapatrol.local/v1alpha1` |
| **Scope** | Cluster |

Junction table that assigns a `PlatformUser` to a `ForgeOrganization` and optionally a
`ForgeTeam`. The controller waits for the referenced `PlatformUser` to be `Ready` before
attempting to sync the membership.

### Spec Fields

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.userRef` | string | ✅ | `metadata.name` of the referenced `PlatformUser` CR |
| `spec.organization` | string | ✅ | `metadata.name` of the `ForgeOrganization` to add the user to |
| `spec.team` | string | ❌ | `metadata.name` of the `ForgeTeam` within the organization |
| `spec.role` | `member` \| `admin` | ❌ | Membership role in the organization (default: `member`) |
| `spec.deletionPolicy` | `Retain` \| `Delete` | ❌ | What to do with external resources on CR deletion (default: `Retain`) |

### Status Fields

| Field | Type | Description |
|---|---|---|
| `status.phase` | string | `Ready` \| `Error` \| `Pending` |
| `status.conditions` | []Condition | Standard K8s conditions (`Synced`) |
| `status.lastSyncedAt` | Time | Timestamp of last successful reconcile |
| `status.lastError` | string | Most recent error message |
| `status.retryCount` | int | Consecutive failure count |

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: TeamMember
metadata:
  name: alice-my-org
spec:
  userRef: alice
  ownerRef:
    name: my-org
  team: dev-team       # optional
  role: member
  deletionPolicy: Retain
```

---

## ForgeOrganization

| Property | Value |
|---|---|
| **Kind** | `ForgeOrganization` |
| **Plural** | `forgeorganizations` |
| **Group** | `metapatrol.local/v1alpha1` |
| **Scope** | Cluster |

### Spec Fields

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.displayName` | string | ❌ | Human-readable organization name |
| `spec.visibility` | `public` \| `limited` \| `private` | ❌ | Organization visibility (default: `public`) |
| `spec.deletionPolicy` | `Retain` \| `Delete` | ❌ | Cleanup policy on CR deletion (default: `Retain`) |

### Status Fields

| Field | Type | Description |
|---|---|---|
| `status.phase` | string | `Ready` \| `Error` |
| `status.conditions` | []Condition | Standard K8s conditions (`Synced`) |
| `status.lastSyncedAt` | Time | Timestamp of last successful reconcile |
| `status.lastError` | string | Most recent error message |
| `status.retryCount` | int | Consecutive failure count |

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: ForgeOrganization
metadata:
  name: my-org
spec:
  displayName: My Organization
  visibility: public
  deletionPolicy: Retain
```

---

## ForgeTeam

| Property | Value |
|---|---|
| **Kind** | `ForgeTeam` |
| **Plural** | `forgeteams` |
| **Group** | `metapatrol.local/v1alpha1` |
| **Scope** | Cluster |

### Spec Fields

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.organization` | string | ✅ | `metadata.name` of the `ForgeOrganization` this team belongs to |
| `spec.permission` | `read` \| `write` \| `admin` \| `owner` | ✅ | Access level granted to team members (default: `read`) |
| `spec.members` | []string | ❌ | List of Forgejo usernames to include in the team |
| `spec.deletionPolicy` | `Retain` \| `Delete` | ❌ | Cleanup policy on CR deletion (default: `Retain`) |

### Status Fields

| Field | Type | Description |
|---|---|---|
| `status.phase` | string | `Ready` \| `Error` |
| `status.conditions` | []Condition | Standard K8s conditions (`Synced`) |
| `status.lastSyncedAt` | Time | Timestamp of last successful reconcile |
| `status.lastError` | string | Most recent error message |
| `status.retryCount` | int | Consecutive failure count |

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: ForgeTeam
metadata:
  name: my-org-developers
spec:
  ownerRef:
    name: my-org
  permission: write
  members:
    - alice
    - bob
  deletionPolicy: Retain
```

---

## ForgeRepository

| Property | Value |
|---|---|
| **Kind** | `ForgeRepository` |
| **Plural** | `forgerepositories` |
| **Group** | `metapatrol.local/v1alpha1` |
| **Scope** | Cluster |

### Spec Fields

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.organization` | string | ✅ | `metadata.name` of the owning `ForgeOrganization` |
| `spec.description` | string | ❌ | Short repository description |
| `spec.private` | bool | ❌ | Whether the repository is private (default: `false`) |
| `spec.ci.enabled` | bool | ❌ | Activate repository in Woodpecker CI (default: `true` when block is present) |
| `spec.deletionPolicy` | `Retain` \| `Delete` | ❌ | Cleanup policy on CR deletion (default: `Retain`) |

### Status Fields

| Field | Type | Description |
|---|---|---|
| `status.phase` | string | `Ready` \| `Syncing` \| `Error` |
| `status.conditions` | []Condition | Standard K8s conditions (`Synced`) |
| `status.lastSyncedAt` | Time | Timestamp of last successful reconcile |
| `status.forgeRepoID` | int64 | Numeric Forgejo repository ID (used for Woodpecker activation) |
| `status.htmlURL` | string | Web URL of the Forgejo repository |
| `status.lastError` | string | Most recent error message |
| `status.retryCount` | int | Consecutive failure count |

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: ForgeRepository
metadata:
  name: my-org-my-service
spec:
  ownerRef:
    name: my-org
  description: My service repository
  private: false
  ci:
    enabled: true
  deletionPolicy: Retain
```

---

## CIOrganizationSecret

| Property | Value |
|---|---|
| **Kind** | `CIOrganizationSecret` |
| **Plural** | `ciorganizationsecrets` |
| **Group** | `metapatrol.local/v1alpha1` |
| **Scope** | Cluster |

Syncs a Kubernetes Secret value to a Woodpecker organization-scoped secret. Uses SHA-256 hash
comparison to avoid unnecessary Woodpecker API calls.

### Spec Fields

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.organization` | string | ✅ | Woodpecker organization name |
| `spec.secretRef` | SecretKeySelector | ✅ | K8s Secret containing the secret value |
| `spec.woodpecker.name` | string | ✅ | Secret name as it appears in Woodpecker pipelines |
| `spec.woodpecker.events` | []string | ❌ | Restrict to specific pipeline events (`push`, `tag`, `pull_request`, `deploy`, `manual`, `cron`) |

### Status Fields

| Field | Type | Description |
|---|---|---|
| `status.phase` | string | `Ready` \| `Error` |
| `status.conditions` | []Condition | Standard K8s conditions (`Synced`) |
| `status.lastSyncedAt` | Time | Timestamp of last successful sync |
| `status.secretHash` | string | SHA-256 hash prefix of synced value (change detection) |
| `status.syncedTo` | string | Woodpecker URL this secret was last synced to |
| `status.lastError` | string | Most recent error message |
| `status.retryCount` | int | Consecutive failure count |

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: CIOrganizationSecret
metadata:
  name: my-org-registry-creds
spec:
  ownerRef:
    name: my-org
  secretRef:
    name: registry-push-token
    key: token
  woodpecker:
    name: REGISTRY_TOKEN
    events:
      - push
      - tag
```

---

## CIRepositorySecret

| Property | Value |
|---|---|
| **Kind** | `CIRepositorySecret` |
| **Plural** | `cirepositorysecrets` |
| **Group** | `metapatrol.local/v1alpha1` |
| **Scope** | Cluster |

Syncs a Kubernetes Secret value to a Woodpecker repository-scoped secret.

### Spec Fields

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.repository` | string | ✅ | Full repository name (`owner/name`), matching a `ForgeRepository` resource name |
| `spec.secretRef` | SecretKeySelector | ✅ | K8s Secret containing the secret value |
| `spec.woodpecker.name` | string | ✅ | Secret name as it appears in Woodpecker pipelines |
| `spec.woodpecker.events` | []string | ❌ | Restrict to specific pipeline events |

### Status Fields

Same as `CIOrganizationSecret`.

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: CIRepositorySecret
metadata:
  name: my-org-my-service-deploy-key
spec:
  repositoryRef: my-org/my-service
  secretRef:
    name: deploy-key
    key: private-key
  woodpecker:
    name: DEPLOY_KEY
    events:
      - push
      - tag
```

---

## CIGlobalSecret

| Property | Value |
|---|---|
| **Kind** | `CIGlobalSecret` |
| **Plural** | `ciglobalsecrets` |
| **Group** | `metapatrol.local/v1alpha1` |
| **Scope** | Cluster |

Syncs one or more secrets to Woodpecker as instance-level (global) secrets. Supports
resolving values from Kubernetes Secrets or from `PlatformUser` fields (e.g. `registryToken`).

### Spec Fields

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.platform` | string | ✅ | `metadata.name` of the `Platform` CR to use for Woodpecker connection |
| `spec.secrets` | []SecretEntry | ✅ | List of global secrets to sync (minimum 1) |
| `spec.secrets[].name` | string | ✅ | Secret name as it appears in Woodpecker pipelines |
| `spec.secrets[].value` | string | ❌ | Inline plaintext value |
| `spec.secrets[].valueFrom.secretRef` | SecretKeySelector | ❌ | Resolve value from a K8s Secret |
| `spec.secrets[].valueFrom.platformUserRef.name` | string | ❌ | `PlatformUser` CR name to read value from |
| `spec.secrets[].valueFrom.platformUserRef.field` | `username` \| `registryToken` \| `registrySecretName` | ❌ | Field to extract from the `PlatformUser` |

### Status Fields

| Field | Type | Description |
|---|---|---|
| `status.conditions` | []Condition | Standard K8s conditions (`Synced`) |
| `status.lastError` | string | Most recent error message |
| `status.retryCount` | int32 | Consecutive failure count |

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: CIGlobalSecret
metadata:
  name: platform-registry-secrets
  namespace: platform-system
spec:
  platform: default
  secrets:
    - name: REGISTRY_URL
      value: https://registry.example.com
    - name: CI_REGISTRY_TOKEN
      valueFrom:
        platformUserRef:
          name: ci-bot
          field: registryToken
    - name: DEPLOY_KEY
      valueFrom:
        secretRef:
          name: platform-deploy-key
          key: private-key
```

---

## DeletionPolicy

Most CRDs support a `spec.deletionPolicy` field:

| Value | Behaviour |
|---|---|
| `Retain` (default) | External resource is kept when the CR is deleted |
| `Delete` | External resource is deleted when the CR is deleted |

Use `Delete` with caution — it permanently removes the resource from the external system.
