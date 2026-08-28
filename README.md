# platform-operator

Kubernetes operator for managing platform-level resources as Kubernetes CRDs.

Declaratively define your entire developer platform — code forge, CI, users, teams,
service-account tokens, secrets, webhooks, and cron jobs — and have the operator
reconcile them into reality.

→ Read the full **[Vision](./docs/VISION.md)** for the big picture.

---

## Architecture

```mermaid
graph TD
    Platform["🔧 Platform CR\n(root config)"]

    subgraph Identity
        PU["PlatformUser"]
        TM["TeamMember"]
    end

    subgraph Forge
        FO["ForgeOrganization"]
        FT["ForgeTeam"]
        FR["ForgeRepository"]
        FW["ForgeWebhook"]
        FAS["ForgeActionSecret"]
        FAV["ForgeActionVariable"]
        FOA["ForgeOAuthApplication"]
    end

    subgraph "External Systems"
        Forgejo["Forgejo"]
    end

    Platform --> PU
    Platform --> FO

    PU -->|"user + SSH key + PAT"| Forgejo
    TM -->|"team membership"| FT
    FO -->|"org"| Forgejo
    FT -->|"team + members"| Forgejo
    FR -->|"repo + Actions unit"| Forgejo
    FW -->|"webhook"| Forgejo
    FAS -->|"Actions secrets"| Forgejo
    FAV -->|"Actions variables"| Forgejo
    FOA -->|"OAuth2 app + client secret"| Forgejo
```

## CRDs (10)

| CRD | Scope | Description |
|---|---|---|
| **Platform** | Cluster | Singleton root config — Forgejo connection details |
| **PlatformUser** | Cluster | User identity (Forgejo account, SSH keys, optional auto-provisioned Forgejo PAT) |
| **TeamMember** | Cluster | Authoritative association: adds a PlatformUser to a named Forgejo team (which grants org membership) |
| **ForgeOrganization** | Cluster | Forgejo organization |
| **ForgeTeam** | Cluster | Team declaration in a Forgejo organization (permission, units, repo access). Membership is owned by TeamMember CRs. |
| **ForgeRepository** | Cluster | Forgejo repository (org or personal, with the Forgejo Actions unit and collaborators) |
| **ForgeWebhook** | Cluster | Forgejo webhook on a repository or organization |
| **ForgeActionSecret** | Cluster | Forgejo Actions secrets (`${{ secrets.NAME }}`) at user, organization or repository scope |
| **ForgeActionVariable** | Cluster | Forgejo Actions variables (`${{ vars.NAME }}`) — the non-secret, readable counterpart |
| **ForgeOAuthApplication** | Cluster | Forgejo OAuth2 application (Forgejo as an OIDC provider); publishes client ID, client secret and the OIDC endpoints as a K8s Secret |

→ Full field reference: **[CRD Reference](./docs/crd-reference.md)**

## Quick Start

### 1. Install the operator

```bash
helm install platformd oci://zot.metapatrol.local/charts/platform/platformd \
  --namespace platform-system --create-namespace
# Pin to a specific tag with --version <chart-version>; the chart bakes the
# matching image tag. The latest released version is shown on the project
# repository.
```

### 2. Create the Forgejo admin credentials

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: forgejo-admin-credentials
  namespace: platform-system
stringData:
  username: admin
  password: <your-forgejo-admin-password>
```

### 3. Create the Platform singleton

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
```

### 4. Create resources

A typical service-account setup — Forgejo user, SSH key, auto-managed Forgejo PAT
and a repository:

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: ForgeOrganization
metadata:
  name: my-org
spec:
  displayName: My Organization
  visibility: public
---
apiVersion: metapatrol.local/v1alpha1
kind: PlatformUser
metadata:
  name: ci-bot
spec:
  username: ci-bot
  email: ci-bot@example.com
  fullName: CI Bot
  serviceAccount: true
  # Persist the user's Forgejo password so the operator can issue per-user PATs.
  credentials:
    secretRef: ci-bot-credentials
  # Opt in to operator-managed Forgejo Personal Access Token.
  # Default scopes: write:repository, write:issue, write:package, read:user, read:organization.
  forgejoToken: {}
  # Optional: also generate an ed25519 SSH keypair.
  ssh:
    autoGenerate: true
    privateKeySecretRef:
      name: ci-bot-ssh-key
---
apiVersion: metapatrol.local/v1alpha1
kind: ForgeTeam
metadata:
  name: my-org-admins
spec:
  organizationRef: my-org
  permission: admin
---
apiVersion: metapatrol.local/v1alpha1
kind: TeamMember
metadata:
  name: ci-bot-in-admins
spec:
  userRef: ci-bot
  organizationRef: my-org
  team: my-org-admins      # use "Owners" for the built-in admin team
---
apiVersion: metapatrol.local/v1alpha1
kind: ForgeRepository
metadata:
  name: my-org-my-service
spec:
  ownerRef:
    name: my-org
  description: My service
  autoInit: false
  defaultBranch: main
  ci:
    enabled: true
```

After reconcile the operator creates these Secrets in the operator namespace:

| Secret | Source | Content |
|---|---|---|
| `ci-bot-credentials` | operator (if not pre-populated) | `username`, `password` |
| `ci-bot-forgejo-token` | operator | `token` — Forgejo PAT for the user |
| `ci-bot-ssh-key` | operator | `id_ed25519`, `id_ed25519.pub` |

## Auth Modes

**Operator → Forgejo (admin):**
- `Platform.spec.forgejo.tokenSecretRef` — admin API token (classic). Managing
  `ForgeOAuthApplication` additionally requires the **`write:user`** scope on that token.
- `Platform.spec.forgejo.credentialsSecretRef` — admin username/password (Basic Auth, for SOPS secrets)

**PlatformUser → Forgejo (per-user PAT):** see [Service Account Tokens](docs/crd-reference.md#forgejo-personal-access-token-specforgejotoken). Requires `spec.credentials.secretRef` (Forgejo's per-user token endpoint accepts no admin sudo).

## Components

| Binary | Description |
|---|---|
| `platformd` | The operator daemon (controller-manager) |
| `platformctl` | CLI for the operator's REST API — for agents and scripts with no kubeconfig |
| `kubectl-platform` | kubectl plugin (`kubectl platform ...`) — reads the CRDs through the Kubernetes API, authenticated by the kubeconfig |

### `kubectl platform`

Drop the `kubectl-platform` binary on `PATH` and kubectl exposes it as a
subcommand. It answers the questions that span resources, which is what plain
`kubectl get` cannot do:

```bash
kubectl platform get orgs                     # kubectl's columns, plus short names
kubectl platform get all                      # all 10 kinds — kubectl's "all" has none of them
kubectl platform status                       # health of all 10 kinds in one flat table
kubectl platform tree                         # the reference graph, Platform down to leaves
kubectl platform describe platformuser/automation
kubectl platform oidc envoy-gateway -o securitypolicy
kubectl platform rotate oauth envoy-gateway
```

`get` asks the API server to render the CRDs' printer columns, so its output is
identical to `kubectl get` — what it adds is short resource names, several kinds
at once, and `all`. Authentication is the kubeconfig, so the plugin holds no
credentials of its own and is bound by the caller's RBAC.

→ **[kubectl plugin reference](./docs/kubectl-plugin.md)**

## Service Account Token Provisioning

For service accounts (`spec.serviceAccount: true`) the operator provisions a
Forgejo PAT on opt-in:

| Token | Triggered by | Stored in | Lifecycle |
|---|---|---|---|
| **Forgejo PAT** | `spec.forgejoToken: {}` (+ requires `credentials.secretRef`) | `<username>-forgejo-token` | Operator creates/revokes via the user's own Basic Auth. Rotates when the K8s Secret is deleted. |

## Known Limitations

### Forgejo PAT Requires a Persisted Password

Forgejo's per-user token endpoint (`POST /api/v1/users/{user}/tokens`) only accepts Basic Auth as the target user — there is no admin sudo. Consequently `spec.forgejoToken` requires `spec.credentials.secretRef` so the operator has a password to authenticate with.

For existing users created without `spec.credentials.secretRef`, migration is a documented one-time manual step (reset password via admin API, populate K8s Secret, then add `credentials.secretRef` + `forgejoToken` to the CR). The operator itself never resets user passwords.

## Development

```bash
make generate               # deepcopy + API types
make generate-crds          # CRD manifests → charts/platformd/crds/
make build                  # compile all binaries
make build-kubectl-platform # the kubectl plugin → bin/kubectl-platform
make test                   # run all tests
make lint                   # golangci-lint
make helm-docs              # regenerate chart READMEs
```

## License

Apache License 2.0
