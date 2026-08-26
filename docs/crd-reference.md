# CRD Reference — platform-operator

All CRDs belong to the API group `metapatrol.local/v1alpha1`. All are cluster-scoped.

---

## Platform

Singleton root configuration (name: `default`). Holds connection details for all integrated services.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.forgejo.url` | string (URI) | ✅ | Base URL of the Forgejo instance |
| `spec.forgejo.tokenSecretRef` | *SecretKeySelector | ❌ | K8s Secret with Forgejo admin API token |
| `spec.forgejo.credentialsSecretRef` | *SecretKeySelector | ❌ | K8s Secret with `username` + `password` keys (Basic Auth) |
| `spec.forgejo.insecure` | bool | ❌ | Skip TLS verification |
| `spec.woodpecker.url` | string (URI) | ✅ | Base URL of Woodpecker CI |
| `spec.woodpecker.tokenSecretRef` | SecretKeySelector | ✅ | K8s Secret with Woodpecker admin API token |
| `spec.woodpecker.insecure` | bool | ❌ | Skip TLS verification |

> Forgejo auth: exactly one of `tokenSecretRef` or `credentialsSecretRef` must be set.

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: Platform
metadata:
  name: default
spec:
  forgejo:
    url: https://forgejo.example.com
    insecure: true
    credentialsSecretRef:
      name: forgejo-admin-credentials
  woodpecker:
    url: https://woodpecker.example.com
    insecure: true
    tokenSecretRef:
      name: platform-woodpecker-token
      key: token
```

---

## PlatformUser

Provisions a user identity in Forgejo (and Woodpecker for service accounts).

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.username` | string | ✅ | Login name across all services |
| `spec.email` | string (email) | ✅ | User email |
| `spec.fullName` | string | ❌ | Display name |
| `spec.sshPublicKey` | string | ❌ | SSH public key to register in Forgejo (mutually exclusive with `ssh`) |
| `spec.ssh.autoGenerate` | bool | ❌ | Auto-generate ed25519 keypair (for service accounts) |
| `spec.ssh.privateKeySecretRef.name` | string | ❌ | Secret name for storing the generated private key |
| `spec.ssh.privateKeySecretRef.key` | string | ❌ | Key within the Secret (default: `id_ed25519`) |
| `spec.serviceAccount` | bool | ❌ | Whether this is a bot/service account |
| `spec.credentials.secretRef` | string | ❌ | Secret name to store generated username + password |
| `spec.forgejoToken` | object | ❌ | Provision a Forgejo PAT for the user (requires `credentials.secretRef`) |
| `spec.forgejoToken.scopes` | []string | ❌ | OAuth2 scopes; default: `write:repository write:issue write:package read:user read:organization` |
| `spec.forgejoToken.secretRef.name` | string | ❌ | Target Secret name (default: `<username>-forgejo-token`) |
| `spec.forgejoToken.secretRef.key` | string | ❌ | Key within the Secret (default: `token`) |
| `spec.deletionPolicy` | `Retain` / `Delete` | ❌ | What happens to the Forgejo user on CR deletion |

Changing `spec.forgejoToken.scopes` on an existing user **rotates the token**: Forgejo offers no
way to edit a token's scopes, so the operator revokes the old one and issues a replacement, and
every consumer of the Secret picks the new value up on its own schedule. The comparison runs
against `status.forgejoTokenScopes` rather than against what Forgejo reports, because Forgejo
normalises a scope set on creation (dropping entries implied by others) and a live comparison
could therefore differ forever and rotate on every reconcile. Re-ordering the list changes
nothing. A token issued before the operator tracked scopes adopts the current spec once without
rotating, so upgrading cannot invalidate a live token.


### Forgejo Administrator Flag (`spec.admin`)

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.admin` | bool | ❌ | Forgejo administrator flag. Omit the field to leave the flag untouched; set it to enforce the value in both directions |

Forgejo checks the administrator flag and a token's scopes **independently**. A token carrying
`read:admin` still gets a 403 from the admin API when its owner is not an administrator, and an
administrator's token without `read:admin` is rejected just the same. `spec.forgejoToken.scopes`
covers one half, `spec.admin` the other.

Two safeguards are built in:

- **Steady state does not write.** The operator reads the current flag and only patches on a
  difference — and the edit carries the account's `login_name` and `source_id` back unchanged,
  because Forgejo's user PATCH overwrites those fields with whatever the request contains
  (an omitted `login_name` silently clears the stored one).
- **The last administrator cannot be demoted.** Doing so would lock the instance out of its own
  admin API, including the operator. The reconcile fails with a clear error instead.

`status.admin` reports the observed flag while the field is managed, and stays `null` otherwise.

### Service Account Behaviour

When `spec.serviceAccount: true`:

1. **Forgejo**: User is created as usual (username + email + password)
2. **Woodpecker**: User is created via Woodpecker API (`EnsureUser`)
3. **Woodpecker Token**: A Secret `<username>-woodpecker-token` is created containing a Woodpecker API token

### Forgejo Personal Access Token (`spec.forgejoToken`)

If `spec.forgejoToken` is set, the operator provisions a Forgejo PAT for the user
and stores it in a K8s Secret (default name `<username>-forgejo-token`, key `token`).

**Requires `spec.credentials.secretRef`** — Forgejo's per-user token endpoint
(`POST /api/v1/users/{user}/tokens`) only accepts Basic Auth as the target user
and there is no admin sudo. The operator therefore needs the user's password to
be persisted in the K8s Secret you provide.

Rotation: delete the target Secret. On the next reconcile the operator revokes
the orphaned PAT in Forgejo (using the stored password) and issues a fresh one.

> ⚠️ **Security Warning — Shared Admin Token**
>
> The Woodpecker token stored in `<username>-woodpecker-token` is a **copy of the Woodpecker admin token** from the Platform CR (`spec.woodpecker.tokenSecretRef`). All service accounts share the same admin-level token.
>
> This is a workaround because Woodpecker does not expose an API to generate per-user tokens (`user.Hash` is not accessible via API). If Woodpecker adds `POST /api/users/{login}/token` in the future, this should be replaced with per-user token generation.
>
> **Implications:** Any service account with access to its Woodpecker token Secret has full Woodpecker admin privileges. Restrict Secret access via RBAC accordingly.

### Example — full service account with operator-managed PAT

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: PlatformUser
metadata:
  name: bot-ci
spec:
  username: bot-ci
  email: bot-ci@example.com
  serviceAccount: true
  credentials:
    secretRef: bot-ci-credentials       # required for forgejoToken
  forgejoToken: {}                      # default CI scopes
  ssh:
    autoGenerate: true
    privateKeySecretRef:
      name: bot-ci-ssh-key
  deletionPolicy: Delete
```

After reconcile the operator creates (or updates) these Secrets in the operator
namespace, all labelled `app.kubernetes.io/managed-by=platform-operator`:

- `bot-ci-credentials` — `username`, `password` (auto-generated if not pre-populated)
- `bot-ci-forgejo-token` — `token` (Forgejo PAT)
- `bot-ci-ssh-key` — `id_ed25519`, `id_ed25519.pub`
- `bot-ci-woodpecker-token` — `token` (copied Woodpecker admin token, see warning above)

### Example — narrow PAT scopes + custom Secret target

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: PlatformUser
metadata:
  name: monitor
spec:
  username: monitor
  email: monitor@example.com
  serviceAccount: true
  credentials:
    secretRef: monitor-credentials
  forgejoToken:
    scopes:
      - read:repository
      - read:organization
    secretRef:
      name: monitor-pat
      key: token
  deletionPolicy: Delete
```

---

## ForgeOrganization

Creates and manages a Forgejo organization.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.displayName` | string | ❌ | Display name |
| `spec.visibility` | `public` / `private` | ❌ | Organization visibility |
| `spec.deletionPolicy` | `Retain` / `Delete` | ❌ | Delete org in Forgejo on CR deletion |

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: ForgeOrganization
metadata:
  name: my-org
spec:
  displayName: My Organization
  visibility: public
```

---

## ForgeTeam

Declares a team within a Forgejo organization. **Team membership is owned by
`TeamMember` CRs** — `ForgeTeam` only declares the team itself (permission,
units, repository access) and never touches the member list.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.organizationRef` | string | ✅ | Name of the ForgeOrganization CR |
| `spec.permission` | `read` / `write` / `admin` / `owner` | ✅ | Access level (default: `read`) |
| `spec.units` | []string | ❌ | Repo units: `code`, `issues`, `pulls`, `releases`, `wiki`, `projects`, `packages` (default: code, issues, pulls, releases, wiki) |
| `spec.includesAllRepositories` | *bool | ❌ | Access to all repos in the org (default: `true`) |
| `spec.deletionPolicy` | `Retain` / `Delete` | ❌ | Delete team in Forgejo on CR deletion |

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: ForgeTeam
metadata:
  name: my-org-developers
spec:
  organizationRef: my-org
  permission: write
  units:
    - code
    - issues
    - pulls
  includesAllRepositories: true
```

---

## ForgeRepository

Creates a Forgejo repository under an organization or a user.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.ownerRef.name` | string | ✅ | Name of ForgeOrganization or PlatformUser CR |
| `spec.ownerRef.kind` | `ForgeOrganization` / `PlatformUser` | ❌ | If omitted, auto-lookup (org first, then user) |
| `spec.description` | string | ❌ | Repository description |
| `spec.private` | bool | ❌ | Private repository |
| `spec.defaultBranch` | string | ❌ | Default branch (default: `main`) |
| `spec.autoInit` | bool | ❌ | Initialize with README (default: `false`) |
| `spec.topics` | []string | ❌ | Repository topics/labels |
| `spec.ci.enabled` | bool | ❌ | Activate in Woodpecker CI |
| `spec.actions.enabled` | bool | ❌ | Forgejo Actions unit (`has_actions`). Omit the whole `actions` block to leave the unit untouched |
| `spec.collaborators[].userRef` | string | ❌ | PlatformUser CR name |
| `spec.collaborators[].permission` | `read` / `write` / `admin` | ❌ | Access level |
| `spec.deletionPolicy` | `Retain` / `Delete` | ❌ | Delete repo in Forgejo on CR deletion |

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: ForgeRepository
metadata:
  name: my-org-my-service
spec:
  ownerRef:
    name: my-org
  description: My service
  defaultBranch: main
  autoInit: false
  topics:
    - golang
    - platform
  ci:
    enabled: true
  # Forgejo Actions unit. Required before a ForgeActionSecret or
  # ForgeActionVariable can target this repository — Forgejo answers 404 on the
  # repo's Actions endpoints while the unit is off.
  actions:
    enabled: true
  collaborators:
    - userRef: alice
      permission: admin
```

`spec.actions` is opt-in in both directions: omitting it leaves the unit as it is (so a
repository switched on by hand keeps working), while `enabled: false` actively turns Actions
off. `status.actionsEnabled` always reports the observed state, managed or not.

---

## ForgeWebhook

Creates a Forgejo webhook on a repository or organization.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.ownerRef.name` | string | ❌ | Org name (for org-level webhooks) |
| `spec.ownerRef.kind` | string | ❌ | Owner kind |
| `spec.repositoryRef` | string | ❌ | Full repo name `owner/repo` (for repo-level webhooks) |
| `spec.url` | string (URI) | ✅ | Webhook target URL |
| `spec.contentType` | `json` / `form` | ❌ | Payload format (default: `json`) |
| `spec.events` | []string | ❌ | Forgejo events (default: `["push"]`) |
| `spec.active` | bool | ❌ | Enabled (default: `true`) |
| `spec.secretRef` | *SecretKeySelector | ❌ | K8s Secret with webhook token |

> Exactly one of `ownerRef` or `repositoryRef` must be set.

### Supported Events

`create`, `delete`, `fork`, `push`, `issues`, `issue_assign`, `issue_label`, `issue_milestone`, `issue_comment`, `pull_request`, `pull_request_assign`, `pull_request_label`, `pull_request_milestone`, `pull_request_comment`, `pull_request_review`, `pull_request_sync`, `repository`, `release`, `package`, `wiki`

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: ForgeWebhook
metadata:
  name: my-org-ci-webhook
spec:
  ownerRef:
    name: my-org
    kind: ForgeOrganization
  url: https://woodpecker.example.com/hook
  events:
    - push
    - pull_request
    - tag
  secretRef:
    name: webhook-secret
    key: token
```

---

## TeamMember

Authoritative association between a `PlatformUser` and a Forgejo team. Adding a
user to a team is what grants them org membership in Forgejo — there is no
separate "org membership" call. To make a user an org admin, reference the
built-in `Owners` team.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.userRef` | string | ✅ | PlatformUser CR name |
| `spec.organizationRef` | string | ✅ | ForgeOrganization CR name |
| `spec.team` | string | ✅ | Forgejo team name (use `Owners` for org-admin) |
| `spec.deletionPolicy` | `Retain` / `Delete` | ❌ | Remove team membership on CR deletion |

### Example — regular team member

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: TeamMember
metadata:
  name: alice-my-org-developers
spec:
  userRef: alice
  organizationRef: my-org
  team: developers
```

### Example — grant org-admin

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: TeamMember
metadata:
  name: alice-my-org-owners
spec:
  userRef: alice
  organizationRef: my-org
  team: Owners
  deletionPolicy: Delete
```

---

## CIGlobalSecret

Manages Woodpecker global (instance-level) secrets. A single CR can hold multiple secret entries.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.secrets[].name` | string | ✅ | Secret name in Woodpecker pipelines |
| `spec.secrets[].value` | string | ❌ | Inline value |
| `spec.secrets[].valueFrom.secretRef` | SecretKeySelector | ❌ | K8s Secret reference |
| `spec.secrets[].valueFrom.platformUserRef.name` | string | ❌ | PlatformUser CR name |
| `spec.secrets[].valueFrom.platformUserRef.field` | string | ❌ | User field (`username`) |

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: CIGlobalSecret
metadata:
  name: global-secrets
spec:
  secrets:
    - name: SHARED_API_TOKEN
      valueFrom:
        secretRef:
          name: shared-api-credentials
          key: token
```

---

## CIOrganizationSecret

Manages a Woodpecker organization-scoped secret.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.organizationRef` | string | ✅ | Woodpecker organization name |
| `spec.secretRef` | SecretKeySelector | ✅ | K8s Secret containing the value |
| `spec.woodpecker.name` | string | ✅ | Secret name in Woodpecker |
| `spec.woodpecker.events` | []string | ❌ | Pipeline events (default: all) |

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: CIOrganizationSecret
metadata:
  name: my-org-deploy-token
spec:
  organizationRef: my-org
  secretRef:
    name: deploy-credentials
    key: token
  woodpecker:
    name: DEPLOY_TOKEN
    events:
      - push
      - tag
```

---

## CIRepositorySecret

Manages a Woodpecker repository-scoped secret.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.repositoryRef` | string | ✅ | Full repo name (`owner/repo`) |
| `spec.secretRef` | SecretKeySelector | ✅ | K8s Secret containing the value |
| `spec.woodpecker.name` | string | ✅ | Secret name in Woodpecker |
| `spec.woodpecker.events` | []string | ❌ | Pipeline events (default: all) |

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

## CICronJob

Manages a Woodpecker cron pipeline.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.repositoryRef` | string | ✅ | Full repo name (`owner/repo`) |
| `spec.name` | string | ✅ | Cron job name in Woodpecker |
| `spec.schedule` | string (cron) | ✅ | Cron expression (e.g. `0 2 * * *`) |
| `spec.branch` | string | ❌ | Branch to run on (default: `main`) |

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: CICronJob
metadata:
  name: nightly-build
spec:
  repositoryRef: my-org/my-service
  name: nightly-build
  schedule: "0 2 * * *"
  branch: main
```

---

## ForgeActionSecret

Manages **Forgejo Actions** secrets (`${{ secrets.NAME }}`). Unrelated to the `CI*`
CRDs, which target Woodpecker.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.scopes` | []Scope | ✅ | One or more scopes to write the secrets to (min 1) |
| `spec.scopes[].organizationRef` | string | ❌ | Forgejo organization name |
| `spec.scopes[].repositoryRef` | string | ❌ | Full repo name (`owner/name`) |
| `spec.scopes[].userRef` | string | ❌ | `PlatformUser` name (falls back to a literal Forgejo username) |
| `spec.secrets[].name` | string | ✅ | Secret name; Forgejo stores it upper-cased |
| `spec.secrets[].value` | string | ❌ | Inline plaintext value |
| `spec.secrets[].valueFrom.secretRef` | SecretKeySelector | ❌ | K8s Secret in the operator namespace |
| `spec.secrets[].valueFrom.platformUserRef` | PlatformUserField | ❌ | Field of a `PlatformUser` (`username`) |
| `spec.deletionPolicy` | Retain \| Delete | ❌ | Default `Delete` — a credential should not outlive its declaration |

Exactly one reference per scope entry, and exactly one of `value` / `valueFrom`
per secret entry; both are enforced by CEL rules in the CRD schema.

### Scopes

Forgejo offers Actions secrets at **user**, **organization** and **repository**
scope — there is **no instance-wide secret** (unlike `CIGlobalSecret` in
Woodpecker). A value that every pipeline needs is therefore expressed as one CR
listing every organization; the operator writes the same set to each.

| Scope | Endpoint | Notes |
|---|---|---|
| `organizationRef` | `/orgs/{org}/actions/secrets/{name}` | — |
| `repositoryRef` | `/repos/{owner}/{repo}/actions/secrets/{name}` | Requires the repository's **Actions unit** to be enabled — Forgejo answers 404 otherwise |
| `userRef` | `/user/actions/secrets/{name}` + `Sudo` header | The endpoint always acts on the caller, so the operator sudoes as the target user |

### Behaviour

- **Write-only.** Forgejo never returns secret values, so the operator stores a
  hash per entry in `status.syncedScopes[].secrets[].hash` and rewrites only when
  it changes — plus once every 15 minutes, which repairs secrets deleted out of
  band in the web UI.
- **Names are upper-cased** server-side, so `my_token` becomes `MY_TOKEN`. Two
  entries differing only in case are rejected as duplicates.
- **The CR owns what it lists.** Removing an entry deletes that secret in Forgejo;
  removing a scope deletes everything this CR wrote there.
- **Rotation is picked up.** The controller watches Kubernetes Secrets in the
  operator namespace and re-syncs the resources referencing a changed one.

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: ForgeActionSecret
metadata:
  name: shared-bot-token
spec:
  scopes:
    - organizationRef: platform
    - organizationRef: games
    - userRef: automation
  secrets:
    - name: BOT_TOKEN
      valueFrom:
        secretRef:
          name: automation-forgejo-token
          key: token
    - name: BOT_USERNAME
      valueFrom:
        platformUserRef:
          name: automation
          field: username
```

---

## ForgeActionVariable

Manages **Forgejo Actions** variables (`${{ vars.NAME }}`) — the non-secret counterpart to
`ForgeActionSecret`.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.scopes` | []Scope | ✅ | Same scope shape as `ForgeActionSecret` (min 1) |
| `spec.variables[].name` | string | ✅ | Variable name; Forgejo stores it upper-cased |
| `spec.variables[].value` | string | ❌ | Inline value — the common case |
| `spec.variables[].valueFrom.configMapRef` | ConfigMapKeySelector | ❌ | ConfigMap in the operator namespace |
| `spec.variables[].valueFrom.platformUserRef` | PlatformUserField | ❌ | Field of a `PlatformUser` (`username`) |
| `spec.deletionPolicy` | Retain \| Delete | ❌ | Default `Delete` |

There is deliberately **no `secretRef`**: a variable's value is readable through the API and
printed in plain text in job logs. Anything that must not be readable belongs in a
`ForgeActionSecret`.

### Secrets vs. Variables

The two APIs behave differently, which is why they are separate CRDs (verified against
Forgejo 15.0.6):

| | `ForgeActionSecret` | `ForgeActionVariable` |
|---|---|---|
| Workflow reference | `${{ secrets.NAME }}` | `${{ vars.NAME }}` |
| Create | `PUT` → 201 | `POST` → 204, **409** if it exists |
| Update | `PUT` → 204 | `PUT` → 204, **404** if it does not exist |
| Read value | impossible | `GET` → `{name, data}` |
| Drift detection | hash in status + rewrite every 15 min | exact compare against the stored value |
| Log output | masked | plain text |

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: ForgeActionVariable
metadata:
  name: platform-build-config
spec:
  scopes:
    - organizationRef: platform
    - organizationRef: games
  variables:
    - name: REGISTRY
      value: zot.metapatrol.local
    - name: REGION
      valueFrom:
        configMapRef:
          name: build-settings
          key: region
```

---

## ForgeOAuthApplication

Manages a **Forgejo OAuth2 application** — the client registration that lets another service
use Forgejo as its OAuth2/OIDC provider (Grafana, oauth2-proxy, Woodpecker, Mattermost, …) —
and publishes the resulting credentials as a Kubernetes Secret.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.name` | string | ❌ | Application name in Forgejo. Defaults to `metadata.name` |
| `spec.ownerRef.name` | string | ❌ | `PlatformUser` whose account owns the application. Defaults to the account the operator authenticates as |
| `spec.redirectURIs` | []string | ✅ | Allowed OAuth2 callback URLs (min 1, max 32) |
| `spec.confidentialClient` | bool | ❌ | Default `true`. `false` for public clients (SPA, CLI, mobile) that use PKCE |
| `spec.secretRef.name` | string | ❌ | Secret holding the credentials. Defaults to `<metadata.name>-oauth` |
| `spec.secretRef.namespace` | string | ❌ | Namespace to write it to. Defaults to the operator's namespace |
| `spec.secretRef.keys.<key>` | string | ❌ | Renames a single data key. Left out keys keep their default name |
| `spec.deletionPolicy` | Retain \| Delete | ❌ | Default `Delete` |

| Status field | Description |
|---|---|
| `status.owner` | Forgejo account the application belongs to (empty = the operator's own) |
| `status.applicationID` | Numeric Forgejo application ID |
| `status.clientID` | Public OAuth2 client ID (not a secret) |
| `status.secretName` | Secret holding the credentials |
| `status.secretNamespace` | Namespace that Secret lives in |
| `status.secretKeys` | Credential key names last written, so a rename carries the secret over |
| `status.clientSecretRotatedAt` | When the client secret was last regenerated |

### The Generated Secret

The Secret is created in the operator namespace with a fixed set of keys, so a consumer can
pick what it needs with a `secretKeyRef` without having to learn the Forgejo URL separately:

| Key | Content |
|---|---|
| `clientID` | OAuth2 client ID |
| `clientSecret` | OAuth2 client secret |
| `issuer` | Forgejo base URL from `Platform.spec.forgejo.url` |
| `authorizationURL` | `<issuer>/login/oauth/authorize` |
| `tokenURL` | `<issuer>/login/oauth/access_token` |
| `userinfoURL` | `<issuer>/login/oauth/userinfo` |
| `jwksURL` | `<issuer>/login/oauth/keys` |
| `discoveryURL` | `<issuer>/.well-known/openid-configuration` |

### Remapping Keys and Namespace

Consumers that read a Secret through a bare reference cannot adapt to the operator's
spelling — Envoy Gateway's `SecurityPolicy` takes `oidc.clientIDRef` and `oidc.clientSecret` as
`SecretObjectReference`s with no key field and expects `client-id` and `client-secret`. So the
operator adapts to theirs, per key:

```yaml
spec:
  secretRef:
    name: envoy-gateway-oidc
    namespace: envoy-gateway-system   # optional, saves a ReferenceGrant
    keys:                             # optional, per key
      clientID: client-id
      clientSecret: client-secret
```

Every key is remappable (`clientID`, `clientSecret`, `issuer`, `authorizationURL`, `tokenURL`,
`userinfoURL`, `jwksURL`, `discoveryURL`), and anything left out keeps its default name — the
defaults are exactly the names above, so an existing resource is unaffected. A mapping that
points two values at the same key is rejected rather than silently dropping one.

**Renaming a key does not rotate.** The operator records the credential key names in
`status.secretKeys` and carries the stored secret over to the new name, leaving no copy behind
under the old one. Adopting the Envoy spelling on a running application therefore costs
nothing.

Writing into another namespace is a convenience, not a requirement: Envoy Gateway reads the
Secret from `platform-system` just as well given a `ReferenceGrant` for SecurityPolicy → Secret.
Where the Secret goes, its lifecycle follows — `deletionPolicy: Delete` removes it from the
target namespace, `Retain` leaves it. The operator deliberately does **not** set an
`ownerReference` on it: garbage collection would delete the Secret with the CR regardless of
`Retain`, which would strand a client that is still working. Changing `name` or `namespace`
cleans up the previously written Secret, so no live client secret is orphaned.

### Client Secret Lifecycle

Forgejo returns the client secret **exactly once**, in the response to the create and update
calls — a read returns it empty. Its update endpoint is documented as *"this includes
regenerating the client secret"*, so **every update is a rotation** that invalidates the value
consumers currently hold.

The operator therefore treats the generated Secret as the only copy and writes to Forgejo only
when it has to:

| Situation | Operator action | Secret rotated |
|---|---|---|
| Application does not exist | create | yes (first issue) |
| Application exists, spec matches, Secret intact | nothing | no |
| `spec` changed (name, redirect URIs, confidential flag) | update | **yes** |
| Application edited in the Forgejo web UI | update, correcting the drift | **yes** |
| Credentials Secret deleted | update, to obtain a fresh secret | **yes** |
| `Platform.spec.forgejo.url` changed | rewrite the endpoint keys only | no |
| `spec.secretRef.name`/`.namespace` changed | write the new Secret, delete the previous one | no |
| `spec.secretRef.keys` changed | rewrite the same Secret under the new key names | no |
| `spec.ownerRef` changed | delete under the old owner, create under the new one | **yes** (new registration) |

A steady-state reconcile never rotates. Redirect URIs are compared as a set, so reordering
them costs nothing. Deleting the credentials Secret is the supported way to rotate on
purpose — the operator notices immediately (it watches the Secret) and writes a new one.

Drift is re-checked every 30 minutes.

### Ownership and Adoption

Forgejo exposes OAuth2 applications only under `/user/applications/oauth2`, so an application
always belongs to an account. There is **no instance-wide API**: the global applications of the
admin UI carry `uid 0` and the API neither lists nor creates them, so an application the
operator manages is necessarily owned by some account. Requests for that API are open upstream
without progress ([gitea#22779](https://github.com/go-gitea/gitea/issues/22779),
[gitea#38093](https://github.com/go-gitea/gitea/issues/38093)), and neither Forgejo 16 nor
Gitea 1.27 has it.

Without `spec.ownerRef` the owner is whichever account `Platform.spec.forgejo` names — which
makes ownership an accident of the operator's credentials. Point them at a different admin and
the operator stops seeing its own applications and starts creating duplicates. `spec.ownerRef`
pins it instead:

```yaml
spec:
  ownerRef:
    name: automation      # a PlatformUser; its spec.username owns the application
```

The operator reaches that account through the **`Sudo` header** with its own admin credentials,
so the referenced user needs **no stored password** and no `credentials.secretRef` — unlike the
per-user PAT endpoints, which have no sudo and do require one. Both admin authentication modes
work here, token as well as Basic Auth.

Retargeting `spec.ownerRef` is **not an update**: Forgejo cannot move an application between
accounts, and the old owner's copy would linger invisible to the new one. The operator therefore
deletes the application under its previous owner (recorded in `status.owner`) and creates a
fresh one — new client ID, new client secret. Plan that like any other rotation.

> **Token scope:** a Platform configured with `spec.forgejo.tokenSecretRef` needs
> **`write:user`** on that admin token. Without it Forgejo answers
> `token does not have at least one of required scope(s): [write:user]` on create and update,
> while reads still succeed — the resource goes to `phase: Error` with that message in
> `status.lastError`. `credentialsSecretRef` (Basic Auth) carries no scope restriction.

Two resources claiming the same application name are **both** rejected with
`phase: Error` — whichever reconciles first is arbitrary, and letting either win would leave
the two rotating each other's client secret away on every pass.

Adoption is scoped to the owning account for the same reason: an application owned by anyone
else — including every global one from the admin UI — is invisible to the lookup and will be
duplicated rather than adopted. If a global application already covers the same redirect URIs,
remove it once the operator-managed one is live.

On first reconcile the operator adopts an existing application whose name matches `spec.name`
instead of creating a duplicate. Because Forgejo will not hand out the existing secret again,
**adoption rotates it once**; the consumer has to be pointed at the operator-managed Secret as
part of that one-time migration. An application deleted in the web UI is recreated on the next
reconcile, with a new client ID.

### Example

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: ForgeOAuthApplication
metadata:
  name: grafana
spec:
  name: Grafana
  redirectURIs:
    - https://grafana.metapatrol.local/login/generic_oauth
  confidentialClient: true
  secretRef:
    name: grafana-oidc
```

Consumed by a Grafana deployment:

```yaml
env:
  - name: GF_AUTH_GENERIC_OAUTH_CLIENT_ID
    valueFrom:
      secretKeyRef: { name: grafana-oidc, key: clientID }
  - name: GF_AUTH_GENERIC_OAUTH_CLIENT_SECRET
    valueFrom:
      secretKeyRef: { name: grafana-oidc, key: clientSecret }
  - name: GF_AUTH_GENERIC_OAUTH_AUTH_URL
    valueFrom:
      secretKeyRef: { name: grafana-oidc, key: authorizationURL }
  - name: GF_AUTH_GENERIC_OAUTH_TOKEN_URL
    valueFrom:
      secretKeyRef: { name: grafana-oidc, key: tokenURL }
  - name: GF_AUTH_GENERIC_OAUTH_API_URL
    valueFrom:
      secretKeyRef: { name: grafana-oidc, key: userinfoURL }
```

Consumed by an Envoy Gateway `SecurityPolicy`, which reads fixed key names:

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: ForgeOAuthApplication
metadata:
  name: envoy-gateway
spec:
  redirectURIs:
    - https://id.metapatrol.local/platform/oauth2/callback
  secretRef:
    name: envoy-gateway-oidc
    namespace: envoy-gateway-system
    keys:
      clientID: client-id
      clientSecret: client-secret
---
apiVersion: gateway.envoyproxy.io/v1alpha1
kind: SecurityPolicy
metadata:
  name: platform-oidc
  namespace: envoy-gateway-system
spec:
  oidc:
    provider:
      issuer: https://forgejo.metapatrol.local
    clientIDRef:
      name: envoy-gateway-oidc     # reads key client-id
    clientSecret:
      name: envoy-gateway-oidc     # reads key client-secret
```

A public client — no usable secret, PKCE instead:

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: ForgeOAuthApplication
metadata:
  name: platform-cli
spec:
  redirectURIs:
    - http://127.0.0.1:8085/callback
  confidentialClient: false
```
