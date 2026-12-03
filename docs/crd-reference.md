# CRD Reference — forgejo-controller

All CRDs belong to the API group `forgejo.metapatrol.com/v1alpha1`. All are namespaced.

---

## Deletion policy

Most kinds carry `spec.deletionPolicy`, and the default is not the same for all
of them:

| Default | Kinds | Why |
|---|---|---|
| `Retain` | User, Organization, Team, Repository, Membership, BranchProtection | Dropping a manifest should not delete something people are using |
| `Delete` | ActionSecret, ActionVariable, OAuthApplication | A credential should not outlive the declaration that created it |

Two kinds have no policy at all. A **Webhook** is always removed from Forgejo
with its CR: a delivery target whose declaration is gone is not something to
keep. A **Forgejo** is a reference to an instance the controller did not create —
it carries no finalizer, and deleting it takes nothing with it but the binding.

The default is written into the CRD, so `kubectl get <kind> <name> -o yaml`
always shows which one applies rather than an absent field you have to look up.
Note that the policy governs the resource in Forgejo, not the Kubernetes Secrets
the controller made along the way: those carry
`app.kubernetes.io/managed-by: forgejo-controller` and go with the CR either way.

---

## Forgejo

An instance this controller talks to: its address and the admin credentials to
use. Several may coexist, in any namespaces; other resources bind to one — see
[Binding](./architecture.md#binding-and-claims).

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.url` | string (URI) | ✅ | Base URL of the Forgejo instance |
| `spec.publicURL` | string (URI) | ❌ | The address a **browser** reaches the instance at, when that is not `spec.url`. Governs only the OIDC endpoints an `OAuthApplication` writes |
| `spec.tokenSecretRef` | *SecretKeySelector | ❌ | K8s Secret with Forgejo admin API token |
| `spec.credentialsSecretRef.name` | string | ❌ | K8s Secret holding the account for Basic Auth |
| `spec.credentialsSecretRef.usernameKey` `.passwordKey` | string | ❌ | The data keys the two halves live under. Default to `username` and `password` |
| `spec.credentialsSecretRef.key` | string | ❌ | Deprecated alias for `passwordKey`, kept so manifests written against the old shape keep applying |
| `spec.insecure` | bool | ❌ | Skip TLS verification |
| `spec.default` | bool | ❌ | Marks the instance resources bind to when they name none. At most one may set it |
| `spec.allowedFrom.namespaceSelector` | *LabelSelector | ❌ | Which namespaces may bind to this instance. Absent means every namespace may |

> Forgejo auth: exactly one of `tokenSecretRef` or `credentialsSecretRef` must be set.

`spec.url` is the address this controller's own API traffic takes, and in-cluster
that is best served by the Service: no ingress hairpin, no gateway route
timeout, no private CA to trust in the controller's namespace. The six OIDC values
an `OAuthApplication` writes into its Secret — `issuer`, `authorizationURL`,
`tokenURL`, `userinfoURL`, `jwksURL`, `discoveryURL` — are followed by a user
agent instead, so they need an address a browser can resolve, and an `issuer`
that matches what the token carries. `spec.publicURL` is where the two part
company; leave it out and they are the same address, which is the ordinary case.

```yaml
spec:
  url: http://forgejo-http.forgejo.svc.cluster.local:3000   # the controller talks here
  publicURL: https://forgejo.example.com                    # the browser goes here
```

`credentialsSecretRef` is not a `SecretKeySelector`, and that is deliberate: that
type names exactly one key, credentials are two. It used to be one, which meant
its required `key` had to be filled in and was then ignored — a Secret storing
the halves under other names failed with an error about a key nobody had
written. Leave the two key fields out and the defaults apply, which is what
every existing manifest was already relying on.

The old `key` still applies and now means the password key — which is what it
always looked like it meant. It is kept because removing it is not a quiet
change: an undeclared field is refused outright, by kubectl and by the
server-side apply Flux uses (`.spec.credentialsSecretRef.key: field not declared
in schema`), so every manifest carrying it would stop applying the moment the
CRD updated. Write `passwordKey` in new manifests; it wins when both are set.

`spec.allowedFrom` is the instance's side of the binding. Without it any
namespace may bind; with it, only namespaces the selector matches, and a
resource elsewhere goes to `Error` naming the instance that refused it rather
than failing somewhere in the Forgejo API. Tightening it takes effect
immediately — the instance's controller wakes everything bound to it, so a
resource that may no longer bind says so without waiting to be touched.

```yaml
spec:
  allowedFrom:
    namespaceSelector:
      matchLabels:
        forgejo.metapatrol.com/attach: "true"
```

### Example

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Forgejo
metadata:
  name: default
spec:
  url: https://forgejo.example.com
  insecure: true
  credentialsSecretRef:
    name: forgejo-admin-credentials
    # usernameKey: username   # the defaults; name them only if the
    # passwordKey: password   # Secret calls them something else
```

---

## User

Provisions a user identity in Forgejo.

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
| `spec.policy.active` `.prohibitLogin` `.restricted` `.allowCreateOrganization` `.maxRepoCreation` `.visibility` | | ❌ | Account policy. `prohibitLogin` is offboarding without deletion. Forgejo reports none of these, so they cannot be compared before writing — the block is opt-in for that reason |
| `spec.deletionPolicy` | `Retain` / `Delete` | ❌ | What happens to the Forgejo **account** on CR deletion. Defaults to `Retain` |

Deleting the CR under `Retain` leaves the account and removes what the controller
owns around it: the SSH keypair, the PAT Secret and a generated credentials
Secret all go, but only if they carry
`app.kubernetes.io/managed-by: forgejo-controller` — a Secret you created by hand
under the same name is never touched. The PAT itself is **revoked** in Forgejo
at the same time. `Retain` is a statement about the account, and a token that
nobody holds a copy of and nobody can rotate is not something to leave running;
revocation happens before the credentials Secret goes, because Forgejo's token
endpoint authenticates with the account password and nothing else. If that
password is not stored, the revocation is skipped with a log line rather than
holding the finalizer.

Changing `spec.forgejoToken.scopes` on an existing user **rotates the token**: Forgejo offers no
way to edit a token's scopes, so the controller revokes the old one and issues a replacement, and
every consumer of the Secret picks the new value up on its own schedule. The comparison runs
against `status.forgejoTokenScopes` rather than against what Forgejo reports, because Forgejo
normalises a scope set on creation (dropping entries implied by others) and a live comparison
could therefore differ forever and rotate on every reconcile. Re-ordering the list changes
nothing. A token issued before the controller tracked scopes adopts the current spec once without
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

- **Steady state does not write.** The controller reads the current flag and only patches on a
  difference — and the edit carries the account's `login_name` and `source_id` back unchanged,
  because Forgejo's user PATCH overwrites those fields with whatever the request contains
  (an omitted `login_name` silently clears the stored one).
- **The last administrator cannot be demoted.** Doing so would lock the instance out of its own
  admin API, including the controller. The reconcile fails with a clear error instead.

`status.admin` reports the observed flag while the field is managed, and stays `null` otherwise.

### Service Account Behaviour

When `spec.serviceAccount: true`:

The user is created in Forgejo as usual (username + email + password); the
account is additionally eligible for a controller-managed Forgejo PAT via
`spec.forgejoToken`.

### Forgejo Personal Access Token (`spec.forgejoToken`)

If `spec.forgejoToken` is set, the controller provisions a Forgejo PAT for the user
and stores it in a K8s Secret (default name `<username>-forgejo-token`, key `token`).

**Requires `spec.credentials.secretRef`** — Forgejo's per-user token endpoint
(`POST /api/v1/users/{user}/tokens`) only accepts Basic Auth as the target user
and there is no admin sudo. The controller therefore needs the user's password to
be persisted in the K8s Secret you provide.

Rotation: delete the target Secret. On the next reconcile the controller revokes
the orphaned PAT in Forgejo (using the stored password) and issues a fresh one.

### Example — full service account with controller-managed PAT

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: User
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

After reconcile the controller creates (or updates) these Secrets in the controller
namespace, all labelled `app.kubernetes.io/managed-by=forgejo-controller`:

- `bot-ci-credentials` — `username`, `password` (auto-generated if not pre-populated)
- `bot-ci-forgejo-token` — `token` (Forgejo PAT)
- `bot-ci-ssh-key` — `id_ed25519`, `id_ed25519.pub`

### Example — narrow PAT scopes + custom Secret target

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: User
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

## Organization

Creates and manages a Forgejo organization.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.displayName` | string | ❌ | Display name |
| `spec.description` `.website` `.location` `.email` | *string | ❌ | Omit one and Forgejo keeps what it has — which is what lets an organization be adopted without losing a description nobody declared |
| `spec.visibility` | `public` / `private` | ❌ | Organization visibility. Applied when the organization is created; Forgejo answers 200 to a later change and does not make it, so a mismatch is reported as `Error` rather than passed off as Ready |
| `spec.deletionPolicy` | `Retain` / `Delete` | ❌ | Delete org in Forgejo on CR deletion |

### Example

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Organization
metadata:
  name: my-org
spec:
  displayName: My Organization
  visibility: public
```

---

## Team

Declares a team within a Forgejo organization. **Team membership is owned by
`Membership` CRs** — `Team` only declares the team itself (permission,
units, repository access) and never touches the member list.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.organizationRef` | string | ✅ | Name of the Organization CR |
| `spec.permission` | `read` / `write` / `admin` / `owner` | ✅ | Access level (default: `read`) |
| `spec.units` | []string | ❌ | Repo units: `code`, `issues`, `pulls`, `releases`, `wiki`, `projects`, `packages` (default: code, issues, pulls, releases, wiki) |
| `spec.description` | *string | ❌ | The team's description |
| `spec.canCreateOrgRepo` | *bool | ❌ | Members may create repositories in the organization |
| `spec.includesAllRepositories` | *bool | ❌ | Access to all repos in the org (default: `true`) |
| `spec.deletionPolicy` | `Retain` / `Delete` | ❌ | Delete team in Forgejo on CR deletion |

### Example

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Team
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

## Repository

Creates a Forgejo repository under an organization or a user.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.name` | string | ❌ | The repository's name in Forgejo (default: `metadata.name`). For a name Kubernetes cannot hold, like `.github`. Immutable |
| `spec.ownerRef.name` | string | ✅ | Name of Organization or User CR |
| `spec.ownerRef.kind` | `Organization` / `User` | ❌ | If omitted, auto-lookup (org first, then user) |
| `spec.description` | string | ❌ | Repository description |
| `spec.private` | bool | ❌ | Private repository |
| `spec.defaultBranch` | string | ❌ | Default branch (default: `main`) |
| `spec.autoInit` | bool | ❌ | Initialize with README (default: `false`) |
| `spec.topics` | []string | ❌ | Repository topics/labels |
| `spec.units.actions` | *bool | ❌ | Forgejo Actions unit. Omit to leave it untouched |
| `spec.units.issues` `.wiki` `.pullRequests` `.projects` `.releases` `.packages` | *bool | ❌ | The other feature units, same rule |
| `spec.merge.*` | | ❌ | `allowMerge`, `allowRebase`, `allowRebaseMerge`, `allowSquash`, `allowFastForwardOnly`, `defaultStyle`, `deleteBranchAfterMerge`, `ignoreWhitespaceConflicts`. Each one omitted is left as Forgejo has it |
| `spec.merge.allowRebaseUpdate` | *bool | ❌ | Allow "Update branch" on a pull request to rebase it onto its base |
| `spec.merge.defaultUpdateStyle` | `merge` / `rebase` | ❌ | The update offered first when a pull request is behind its base |
| `spec.website` | *string | ❌ | Repository link. Omit to leave untouched |
| `spec.archived` | *bool | ❌ | Read-only in Forgejo without deleting. Nothing else can be edited while archived |
| `spec.pushMirrors[].remoteAddress` | string | ✅ | The URL pushed to, and what a mirror is matched on — Forgejo names mirrors itself |
| `spec.pushMirrors[].interval` `.syncOnCommit` | | ❌ | Schedule. The interval is compared as a duration, so `8h` and Forgejo's `8h0m0s` are the same |
| `spec.pushMirrors[].branchFilter` | string | ❌ | Branches to push, comma-separated names or globs: `main, develop`. Empty pushes every branch — for a public remote, every internal one too |
| `spec.pushMirrors[].ssh` | bool | ❌ | Push over SSH with a key pair Forgejo generates. The public half is written to a Secret and to `status.pushMirrors[].publicKey`. Excludes `username` and `passwordSecretRef` |
| `spec.pushMirrors[].publicKeySecret.name` `.labels` `.annotations` | | ❌ | The Secret holding an SSH mirror's public key (`publicKey`, `remoteAddress`). Name defaults to `<repository>-push-mirror-<8 hex>`; the name used is in `status.pushMirrors[].publicKeySecretName` |
| `spec.pushMirrors[].username` `.passwordSecretRef` | | ❌ | Remote credential for HTTPS. Never readable back, so a hash in status decides when to replace the mirror |
| `spec.deployKeys[].title` | string | ✅ | Identifies the key; Forgejo rejects two with the same title |
| `spec.deployKeys[].publicKey` | string | ❌ | Exactly one of this or `generate` |
| `spec.deployKeys[].generate.secretName` `.key` | | ❌ | The controller makes an ed25519 pair and owns the Secret |
| `spec.deployKeys[].readOnly` | *bool | ❌ | Defaults to `true` |
| `spec.collaborators[].userRef` | string | ❌ | User CR name |
| `spec.collaborators[].permission` | `read` / `write` / `admin` | ❌ | Access level |
| `spec.teams[].teamRef` | string | ❌ | Team CR name; the team has to belong to the owning organization |
| `spec.deletionPolicy` | `Retain` / `Delete` | ❌ | Delete repo in Forgejo on CR deletion |

A Repository with `deletionPolicy: Delete` is deleted under the owner recorded
in `status.owner` — the Forgejo account it was synced under, which for a User
is its `spec.username` rather than the resource name. Deleting the owner
resource first therefore does not stop the repository from being deleted. A
resource with no recorded owner resolves it at deletion time; if that fails
too, the repository is left in Forgejo rather than deleted under a guessed
name, and the controller logs it.

The repository is created, or an existing one adopted, by its Forgejo name:
`spec.name`, or `metadata.name` when that is not set. Set `spec.name` when the
Forgejo name is not a valid Kubernetes name — a leading dot, uppercase letters,
underscores:

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Repository
metadata:
  name: github-profile
spec:
  name: .github
  ownerRef:
    name: example-org
```

The name cannot change afterwards — a different name is a different
repository, and the controller does not rename. Setting `spec.name` later to the
name already in effect is allowed, so an existing resource can spell it out.
Everything on the Kubernetes side keeps `metadata.name`: the default name of an
SSH mirror's key Secret, and the labels the controller sets on it. A
BranchProtection, Webhook, ActionSecret or ActionVariable names the repository
as Forgejo does, `example-org/.github`.

A deploy key that Forgejo has and the manifest does not name is removed: the
manifest is the list, not a starting set. Push mirrors follow the rule teams
do below: only a mirror this resource created or adopted — one that stands in
`status.pushMirrors` — is removed when the manifest stops naming it, and a
mirror made by hand on the same repository is left alone. A mirror that already
exists at a declared address is adopted as it is, credential and key included;
from then on its credential is tracked, so rotating the Secret replaces it.

Neither mirrors nor keys have an update endpoint, so a changed one is deleted
and created again. For an SSH mirror that means a new key, which the remote has
to be given again — change its settings deliberately.

An SSH mirror to GitHub:

```yaml
spec:
  pushMirrors:
    - remoteAddress: ssh://git@github.com/example-org/website.git
      ssh: true
      branchFilter: main, develop
      syncOnCommit: true
      interval: 8h
```

The public key is written to a Secret in the Repository's namespace — data keys
`publicKey` and `remoteAddress` — for whatever installs it on the remote as a
deploy key with write access. Name it, and label it for a tool that selects
Secrets by label:

```yaml
      publicKeySecret:
        name: website-github-deploy-key
        labels:
          example.com/install-as: github-deploy-key
```

```bash
kubectl get secret website-github-deploy-key -n forgejo -o jsonpath='{.data.publicKey}' | base64 -d
```

The controller manages that Secret entirely. It is owned by the Repository and
carries `app.kubernetes.io/managed-by: forgejo-controller`; it follows the key when
the mirror is replaced and goes when the mirror does. Its labels and
annotations are exactly the declared ones plus the controller's own, which win
on a clash — one removed from the spec is removed from the Secret. A Secret of
that name the controller did not write is refused, not overwritten.

`status.pushMirrors[]` carries `lastUpdate` and `lastError` from Forgejo. A
mirror that has been failing for days is otherwise invisible — the repository is
fine, the resource is Ready, and nothing is arriving at the far end.

`spec.teams` grants an organization team access to this one repository — the
other half of `Team.spec.includesAllRepositories`, which is all of them or none.
The level is the team's own: Forgejo's endpoint takes a team name and nothing
else, so set `permission` and `units` on the Team.

Revoking is deliberately narrower than for deploy keys. Only a team that
stands in `status.teams` is ever taken off again — a team that was granted by
hand or by an older manifest survives adoption, and a team with
`includesAllRepositories` is recorded but never fought over, because Forgejo will
not let one repository opt out of an organization-wide grant. A team that cannot
be resolved right now (its CR missing, or not yet `Ready`) is reported in
`status.lastError` and **keeps** the access it already has: a Team briefly
leaving `Ready` must not cost every repository that names it. On a repository
owned by a User the field is refused outright — a user's repository has no teams.

Mirrors, deploy keys, teams and collaborators are reconciled independently of one
another. A remote that refuses the connection puts the repository in `Error`
and its reason in `status.lastError`, but the deploy keys and collaborators are
still applied, and a second mirror beside the failing one is still configured.
Whatever succeeded is recorded, so `status` shows the part that worked rather
than nothing at all. Several failures are reported together, separated by `;`.

### Example

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Repository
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
  # Forgejo Actions unit. Required before an ActionSecret or ActionVariable can
  # target this repository — Forgejo answers 404 on the repo's Actions endpoints
  # while the unit is off.
  units:
    actions: true
  collaborators:
    - userRef: alice
      permission: admin
  # The team's own permission and units apply; this only says which
  # repository it reaches.
  teams:
    - teamRef: reviewers
```

`spec.units` is opt-in per unit: omitting one leaves it as it is (so a
repository switched on by hand keeps working), while `enabled: false` actively turns Actions
off. `status.actionsEnabled` always reports the observed state, managed or not.

---

## Webhook

Creates a Forgejo webhook on a repository, an organization, or the whole instance.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.system` | bool | ❌ | Instance-wide: fires for every repository, user-owned ones and later ones included |
| `spec.ownerRef.name` | string | ❌ | Org name (for org-level webhooks) |
| `spec.ownerRef.kind` | string | ❌ | Owner kind |
| `spec.repositoryRef` | string | ❌ | Full repo name `owner/repo` (for repo-level webhooks) |
| `spec.url` | string (URI) | ✅ | Webhook target URL |
| `spec.contentType` | `json` / `form` | ❌ | Payload format (default: `json`) |
| `spec.events` | []string | ❌ | Forgejo events (default: `["push"]`); `["*"]` is every event below |
| `spec.active` | bool | ❌ | Enabled (default: `true`) |
| `spec.type` | string | ❌ | Hook flavour: gitea (default), forgejo, slack, matrix, discord, … |
| `spec.branchFilter` | string | ❌ | Glob limiting which branches fire it |
| `spec.authorizationHeaderRef` | *SecretKeySelector | ❌ | Value sent as the Authorization header, from a Secret in this namespace |
| `spec.secretRef` | *SecretKeySelector | ❌ | K8s Secret with webhook token |

> Exactly one of `system`, `ownerRef` or `repositoryRef` must be set.

### Supported Events

As Forgejo 17 accepts them through its API:

`create` (branches and tags), `delete`, `fork`, `push`, `issues`, `issue_assign`, `issue_label`, `issue_milestone`, `issue_comment`, `pull_request`, `pull_request_assign`, `pull_request_label`, `pull_request_milestone`, `pull_request_comment`, `pull_request_review_approved`, `pull_request_review_rejected`, `pull_request_review_comment`, `pull_request_sync`, `pull_request_review_request`, `wiki`, `repository`, `release`, `package`, `action_run_failure`, `action_run_success`, `workflow_run_blocked`, `workflow_run_cancelled`, `workflow_run_failure`, `workflow_run_running`, `workflow_run_skipped`, `workflow_run_success`, `workflow_run_waiting`, `workflow_job_blocked`, `workflow_job_cancelled`, `workflow_job_failure`, `workflow_job_running`, `workflow_job_skipped`, `workflow_job_success`, `workflow_job_waiting`

`issues` and `pull_request` also switch on their sub-events. Forgejo
**silently ignores** a name it does not know. A hook whose events are all
unknown fires on nothing, and nothing reports it.

`["*"]` stands for the whole list above. The controller writes it out, because
Forgejo has no "all events" through its API and reads `*` as no event at all.
It stands alone: `["*", "push"]` is refused. An event that a newer Forgejo
adds reaches a `*` hook only once the controller's list includes it.

### System webhooks

`spec.system: true` makes the hook instance-wide. It is what a service needs
that has to hear about every repository, such as an inventory or a search
index. One hook per organization would miss user-owned repositories and would
need a new hook for each new organization.

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Webhook
metadata:
  name: inventory-all-events
spec:
  system: true
  url: http://inventory.inventory.svc.cluster.local:8080/hooks/forgejo
  type: forgejo
  events: ["*"]
  secretRef:
    name: inventory-forgejo-webhook
    key: secret
```

It is managed through Forgejo's admin API, so the controller's credentials for
the instance have to be an administrator's. They usually are already, because
the controller manages users. The hook is matched by URL among the instance's
system hooks.

Forgejo also has *default* hooks, which the same admin endpoint creates unless
told otherwise. A default hook is copied into each repository created after it
and never fires for the existing ones. The controller always asks for a system
hook and checks that it got one. An instance that answers with a default hook
anyway, such as one older than Forgejo 1.21.4, gets that hook removed again,
and the Webhook goes to `Error` and says why.

### Example

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Webhook
metadata:
  name: my-org-ci-webhook
spec:
  ownerRef:
    name: my-org
    kind: Organization
  url: https://ci.example.com/hook
  events:
    - push
    - pull_request
    - create
  secretRef:
    name: webhook-secret
    key: token
```

---

## Membership

Authoritative association between a `User` and a Forgejo team. Adding a
user to a team is what grants them org membership in Forgejo — there is no
separate "org membership" call. To make a user an org admin, reference the
built-in `Owners` team.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.userRef` | string | ✅ | User CR name |
| `spec.organizationRef` | string | ✅ | Organization CR name |
| `spec.team` | string | ✅ | Forgejo team name (use `Owners` for org-admin) |
| `spec.deletionPolicy` | `Retain` / `Delete` | ❌ | Remove team membership on CR deletion |

Membership visibility is deliberately absent. Forgejo's publicize and
conceal endpoints answer 403 to anyone but the member themselves — an
organisation owner and a site admin are both refused, which the test
cluster confirmed: 204 for the caller's own membership, 403 for another's.
The controller holds an admin credential, not each user's, so it cannot set
this. A field that silently never works is worse than no field.

### Example — regular team member

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Membership
metadata:
  name: alice-my-org-developers
spec:
  userRef: alice
  organizationRef: my-org
  team: developers
```

### Example — grant org-admin

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Membership
metadata:
  name: alice-my-org-owners
spec:
  userRef: alice
  organizationRef: my-org
  team: Owners
  deletionPolicy: Delete
```

---

## ActionSecret

Manages **Forgejo Actions** secrets (`${{ secrets.NAME }}`).

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.scopes` | []Scope | ✅ | One or more scopes to write the secrets to (min 1) |
| `spec.scopes[].organizationRef` | string | ❌ | Forgejo organization name |
| `spec.scopes[].repositoryRef` | string | ❌ | Full repo name (`owner/name`) |
| `spec.scopes[].userRef` | string | ❌ | `User` name (falls back to a literal Forgejo username) |
| `spec.secrets[].name` | string | ✅ | Secret name; Forgejo stores it upper-cased |
| `spec.secrets[].value` | string | ❌ | Inline plaintext value |
| `spec.secrets[].valueFrom.secretRef` | SecretKeySelector | ❌ | K8s Secret in the controller namespace |
| `spec.secrets[].valueFrom.userRef` | UserField | ❌ | Field of a `User` (`username`) |
| `spec.deletionPolicy` | Retain \| Delete | ❌ | Default `Delete` — a credential should not outlive its declaration |

Exactly one reference per scope entry, and exactly one of `value` / `valueFrom`
per secret entry; both are enforced by CEL rules in the CRD schema.

### Scopes

Forgejo offers Actions secrets at **user**, **organization** and **repository**
scope — there is **no instance-wide secret**. A value that every pipeline needs
is therefore expressed as one CR
listing every organization; the controller writes the same set to each.

| Scope | Endpoint | Notes |
|---|---|---|
| `organizationRef` | `/orgs/{org}/actions/secrets/{name}` | — |
| `repositoryRef` | `/repos/{owner}/{repo}/actions/secrets/{name}` | Requires the repository's **Actions unit** to be enabled — Forgejo answers 404 otherwise |
| `userRef` | `/user/actions/secrets/{name}` + `Sudo` header | The endpoint always acts on the caller, so the controller sudoes as the target user |

### Behaviour

- **Write-only.** Forgejo never returns secret values, so the controller stores a
  hash per entry in `status.syncedScopes[].secrets[].hash` and rewrites only when
  it changes — plus once every 15 minutes, which repairs secrets deleted out of
  band in the web UI.
- **Names are upper-cased** server-side, so `my_token` becomes `MY_TOKEN`. Two
  entries differing only in case are rejected as duplicates.
- **The CR owns what it lists.** Removing an entry deletes that secret in Forgejo;
  removing a scope deletes everything this CR wrote there.
- **Rotation is picked up.** The controller watches Kubernetes Secrets in the
  controller namespace and re-syncs the resources referencing a changed one.

### Example

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: ActionSecret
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
        userRef:
          name: automation
          field: username
```

---

## ActionVariable

Manages **Forgejo Actions** variables (`${{ vars.NAME }}`) — the non-secret counterpart to
`ActionSecret`.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.scopes` | []Scope | ✅ | Same scope shape as `ActionSecret` (min 1) |
| `spec.variables[].name` | string | ✅ | Variable name; Forgejo stores it upper-cased |
| `spec.variables[].value` | string | ❌ | Inline value — the common case |
| `spec.variables[].valueFrom.configMapRef` | ConfigMapKeySelector | ❌ | ConfigMap in the controller namespace |
| `spec.variables[].valueFrom.userRef` | UserField | ❌ | Field of a `User` (`username`) |
| `spec.deletionPolicy` | Retain \| Delete | ❌ | Default `Delete` |

There is deliberately **no `secretRef`**: a variable's value is readable through the API and
printed in plain text in job logs. Anything that must not be readable belongs in a
`ActionSecret`.

### Secrets vs. Variables

The two APIs behave differently, which is why they are separate CRDs (verified against
Forgejo 15.0.6):

| | `ActionSecret` | `ActionVariable` |
|---|---|---|
| Workflow reference | `${{ secrets.NAME }}` | `${{ vars.NAME }}` |
| Create | `PUT` → 201 | `POST` → 204, **409** if it exists |
| Update | `PUT` → 204 | `PUT` → 204, **404** if it does not exist |
| Read value | impossible | `GET` → `{name, data}` |
| Drift detection | hash in status + rewrite every 15 min | exact compare against the stored value |
| Log output | masked | plain text |

### Example

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: ActionVariable
metadata:
  name: forge-build-config
spec:
  scopes:
    - organizationRef: platform
    - organizationRef: games
  variables:
    - name: REGISTRY
      value: registry.example.com
    - name: REGION
      valueFrom:
        configMapRef:
          name: build-settings
          key: region
```

---

## OAuthApplication

Manages a **Forgejo OAuth2 application** — the client registration that lets another service
use Forgejo as its OAuth2/OIDC provider (Grafana, oauth2-proxy, Envoy Gateway, …) —
and publishes the resulting credentials as a Kubernetes Secret.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.name` | string | ❌ | Application name in Forgejo. Defaults to `metadata.name` |
| `spec.ownerRef.name` | string | ❌ | `User` whose account owns the application. Defaults to the account the controller authenticates as |
| `spec.redirectURIs` | []string | ✅ | Allowed OAuth2 callback URLs (min 1, max 32) |
| `spec.confidentialClient` | bool | ❌ | Default `true`. `false` for public clients (SPA, CLI, mobile) that use PKCE |
| `spec.secretRef.name` | string | ❌ | Secret holding the credentials. Defaults to `<metadata.name>-oauth` |
| `spec.secretRef.namespace` | string | ❌ | Namespace to write it to. Defaults to the OAuthApplication's own namespace |
| `spec.secretRef.keys.<key>` | string | ❌ | Renames a single data key. Left out keys keep their default name |
| `spec.deletionPolicy` | Retain \| Delete | ❌ | Default `Delete` |

| Status field | Description |
|---|---|
| `status.owner` | Forgejo account the application belongs to (empty = the controller's own) |
| `status.applicationID` | Numeric Forgejo application ID |
| `status.clientID` | Public OAuth2 client ID (not a secret) |
| `status.secretName` | Secret holding the credentials |
| `status.secretNamespace` | Namespace that Secret lives in |
| `status.secretKeys` | Credential key names last written, so a rename carries the secret over |
| `status.clientSecretRotatedAt` | When the client secret was last regenerated |

### The Generated Secret

The Secret is created in the OAuthApplication's namespace with a fixed set of keys, so a consumer can
pick what it needs with a `secretKeyRef` without having to learn the Forgejo URL separately:

| Key | Content |
|---|---|
| `clientID` | OAuth2 client ID |
| `clientSecret` | OAuth2 client secret |
| `issuer` | Forgejo base URL from `Forgejo.spec.url` |
| `authorizationURL` | `<issuer>/login/oauth/authorize` |
| `tokenURL` | `<issuer>/login/oauth/access_token` |
| `userinfoURL` | `<issuer>/login/oauth/userinfo` |
| `jwksURL` | `<issuer>/login/oauth/keys` |
| `discoveryURL` | `<issuer>/.well-known/openid-configuration` |

### Remapping Keys and Namespace

Consumers that read a Secret through a bare reference cannot adapt to the controller's
spelling — Envoy Gateway's `SecurityPolicy` takes `oidc.clientIDRef` and `oidc.clientSecret` as
`SecretObjectReference`s with no key field and expects `client-id` and `client-secret`. So the
controller adapts to theirs, per key:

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

**Renaming a key does not rotate.** The controller records the credential key names in
`status.secretKeys` and carries the stored secret over to the new name, leaving no copy behind
under the old one. Adopting the Envoy spelling on a running application therefore costs
nothing.

Writing into another namespace is a convenience, not a requirement: Envoy Gateway reads the
Secret from the OAuthApplication's namespace just as well given a `ReferenceGrant` for
SecurityPolicy → Secret.
Where the Secret goes, its lifecycle follows — `deletionPolicy: Delete` removes it from the
target namespace, `Retain` leaves it. The controller deliberately does **not** set an
`ownerReference` on it: garbage collection would delete the Secret with the CR regardless of
`Retain`, which would strand a client that is still working. Changing `name` or `namespace`
cleans up the previously written Secret, so no live client secret is orphaned.

**The controller writes only Secrets it wrote for this application.** It writes with its own,
cluster-wide rights, so a target Secret that already exists is checked first: it must carry
`forgejo.metapatrol.com/oauth-app` and `forgejo.metapatrol.com/oauth-app-namespace` naming this
application. Anything else — a hand-written Secret, a User's token, another application's
credentials — is refused, the application goes to `Error`, and Forgejo is not touched, so the
client secret does not rotate. Deletion follows the same rule. A Secret written before the
namespace label existed is accepted when the application's own `status.secretName` and
`status.secretNamespace` already record it, and gets the label on the next write.

### Client Secret Lifecycle

Forgejo returns the client secret **exactly once**, in the response to the create and update
calls — a read returns it empty. Its update endpoint is documented as *"this includes
regenerating the client secret"*, so **every update is a rotation** that invalidates the value
consumers currently hold.

The controller therefore treats the generated Secret as the only copy and writes to Forgejo only
when it has to:

| Situation | Controller action | Secret rotated |
|---|---|---|
| Application does not exist | create | yes (first issue) |
| Application exists, spec matches, Secret intact | nothing | no |
| `spec` changed (name, redirect URIs, confidential flag) | update | **yes** |
| Application edited in the Forgejo web UI | update, correcting the drift | **yes** |
| Credentials Secret deleted | update, to obtain a fresh secret | **yes** |
| `Forgejo.spec.url` changed | rewrite the endpoint keys only | no |
| `spec.secretRef.name`/`.namespace` changed | write the new Secret, delete the previous one | no |
| `spec.secretRef.keys` changed | rewrite the same Secret under the new key names | no |
| `spec.ownerRef` changed | delete under the old owner, create under the new one | **yes** (new registration) |

A steady-state reconcile never rotates. Redirect URIs are compared as a set, so reordering
them costs nothing. Deleting the credentials Secret is the supported way to rotate on
purpose — the controller notices immediately (it watches the Secret) and writes a new one.

Drift is re-checked every 30 minutes.

### Ownership and Adoption

Forgejo exposes OAuth2 applications only under `/user/applications/oauth2`, so an application
always belongs to an account. There is **no instance-wide API**: the global applications of the
admin UI carry `uid 0` and the API neither lists nor creates them, so an application the
controller manages is necessarily owned by some account. Requests for that API are open upstream
without progress ([gitea#22779](https://github.com/go-gitea/gitea/issues/22779),
[gitea#38093](https://github.com/go-gitea/gitea/issues/38093)), and neither Forgejo 16 nor
Gitea 1.27 has it.

Without `spec.ownerRef` the owner is whichever account `Forgejo.spec` names — which
makes ownership an accident of the controller's credentials. Point them at a different admin and
the controller stops seeing its own applications and starts creating duplicates. `spec.ownerRef`
pins it instead:

```yaml
spec:
  ownerRef:
    name: automation      # a User; its spec.username owns the application
```

The controller reaches that account through the **`Sudo` header** with its own admin credentials,
so the referenced user needs **no stored password** and no `credentials.secretRef` — unlike the
per-user PAT endpoints, which have no sudo and do require one. Both admin authentication modes
work here, token as well as Basic Auth.

Retargeting `spec.ownerRef` is **not an update**: Forgejo cannot move an application between
accounts, and the old owner's copy would linger invisible to the new one. The controller therefore
deletes the application under its previous owner (recorded in `status.owner`) and creates a
fresh one — new client ID, new client secret. Plan that like any other rotation.

> **Token scope:** a Forgejo configured with `spec.tokenSecretRef` needs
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
remove it once the controller-managed one is live.

On first reconcile the controller adopts an existing application whose name matches `spec.name`
instead of creating a duplicate. Because Forgejo will not hand out the existing secret again,
**adoption rotates it once**; the consumer has to be pointed at the controller-managed Secret as
part of that one-time migration. An application deleted in the web UI is recreated on the next
reconcile, with a new client ID.

### Example

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: OAuthApplication
metadata:
  name: grafana
spec:
  name: Grafana
  redirectURIs:
    - https://grafana.example.com/login/generic_oauth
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
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: OAuthApplication
metadata:
  name: envoy-gateway
spec:
  redirectURIs:
    - https://id.example.com/platform/oauth2/callback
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
      issuer: https://forgejo.example.com
    clientIDRef:
      name: envoy-gateway-oidc     # reads key client-id
    clientSecret:
      name: envoy-gateway-oidc     # reads key client-secret
```

A public client — no usable secret, PKCE instead:

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: OAuthApplication
metadata:
  name: forge-cli
spec:
  redirectURIs:
    - http://127.0.0.1:8085/callback
  confidentialClient: false
```

---

## BranchProtection

A rule about what may reach a branch. A kind rather than a field on Repository:
the person who owns the policy is not always the person who declares the
repository, so it can live in another namespace under different RBAC.

| Field | Type | Required | Description |
|---|---|---|---|
| `spec.forgejoRef` | *ForgejoRef | ❌ | Instance this belongs to; the default when omitted |
| `spec.repositoryRef` | string | ✅ | `owner/name` |
| `spec.ruleName` | string | ✅ | A branch name, or a glob such as `release/*`. Also the rule's identity in Forgejo |
| `spec.push.enabled` | *bool | ❌ | Whether direct pushes are allowed at all. `false` means every change arrives through a pull request |
| `spec.push.users` `.teams` | []string | ❌ | Who may push regardless. Naming anyone turns the whitelist on |
| `spec.push.deployKeys` | *bool | ❌ | Whether a deploy key may push |
| `spec.merge.users` `.teams` | []string | ❌ | Who may merge |
| `spec.statusChecks.contexts` | []string | ❌ | Checks that must pass. Naming any turns the requirement on |
| `spec.approvals.required` | *int64 | ❌ | How many approving reviews a pull request needs |
| `spec.approvals.users` `.teams` | []string | ❌ | Whose approval counts — naming anyone stops everyone else's from counting |
| `spec.approvals.blockOnRejectedReviews` | *bool | ❌ | Refuse a merge while a review requests changes |
| `spec.approvals.blockOnOfficialReviewRequests` | *bool | ❌ | Refuse while a requested review is outstanding |
| `spec.approvals.dismissStale` | *bool | ❌ | Drop approvals when new commits arrive |
| `spec.blockOnOutdatedBranch` | *bool | ❌ | Refuse while the branch is behind its base |
| `spec.requireSignedCommits` | *bool | ❌ | Refuse unsigned commits |
| `spec.protectedFilePatterns` | string | ❌ | Globs nobody may change, even with push rights |
| `spec.unprotectedFilePatterns` | string | ❌ | Globs anyone with push rights may change |
| `spec.deletionPolicy` | string | ❌ | `Retain` (default) or `Delete` |

The three whitelists derive their enable flags from their contents. Carrying both
a list and a flag would let them disagree, and a populated whitelist that is
switched off is a rule that silently does nothing.

`deletionPolicy` defaults to `Retain`, and here that is the point rather than a
convention: dropping a manifest must not quietly unprotect a branch.

Unlike push mirrors and deploy keys, Forgejo gives branch protection a full CRUD,
so a change is an edit. Deleting a rule to recreate it would leave the branch
open in between.

### Example

See `samples/branchprotection.yaml`.
