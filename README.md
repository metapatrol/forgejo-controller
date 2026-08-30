# forge-operator

Kubernetes operator for managing platform-level resources as Kubernetes CRDs.

Declaratively define your entire developer platform — code forge, CI, users, teams,
service-account tokens, secrets, webhooks, and cron jobs — and have the operator
reconcile them into reality.

→ Read the full **[Vision](./docs/VISION.md)** for the big picture.

---

## Architecture

```mermaid
graph TD
    Forgejo["🔧 Forgejo CR\n(root config)"]

    subgraph Identity
        PU["User"]
        TM["Membership"]
    end

    subgraph Forge
        FO["Organization"]
        FT["Team"]
        FR["Repository"]
        FW["Webhook"]
        FAS["ActionSecret"]
        FAV["ActionVariable"]
        FOA["OAuthApplication"]
    end

    subgraph "External Systems"
        Forgejo["Forgejo"]
    end

    Forgejo --> PU
    Forgejo --> FO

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
| **Forgejo** | Cluster | Singleton root config — Forgejo connection details |
| **User** | Cluster | User identity (Forgejo account, SSH keys, optional auto-provisioned Forgejo PAT) |
| **Membership** | Cluster | Authoritative association: adds a User to a named Forgejo team (which grants org membership) |
| **Organization** | Cluster | Forgejo organization |
| **Team** | Cluster | Team declaration in a Forgejo organization (permission, units, repo access). Membership is owned by Membership CRs. |
| **Repository** | Cluster | Forgejo repository (org or personal, with the Forgejo Actions unit and collaborators) |
| **Webhook** | Cluster | Forgejo webhook on a repository or organization |
| **ActionSecret** | Cluster | Forgejo Actions secrets (`${{ secrets.NAME }}`) at user, organization or repository scope |
| **ActionVariable** | Cluster | Forgejo Actions variables (`${{ vars.NAME }}`) — the non-secret, readable counterpart |
| **OAuthApplication** | Cluster | Forgejo OAuth2 application (Forgejo as an OIDC provider); publishes client ID, client secret and the OIDC endpoints as a K8s Secret |

→ Full field reference: **[CRD Reference](./docs/crd-reference.md)**

## Quick Start

### 1. Install the operator

```bash
helm install forge-operator oci://zot.metapatrol.local/charts/platform/forge-operator \
  --namespace forge-system --create-namespace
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
  namespace: forge-system
stringData:
  username: admin
  password: <your-forgejo-admin-password>
```

### 3. Create the Forgejo singleton

```yaml
apiVersion: forge.metapatrol.com/v1alpha1
kind: Forgejo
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
apiVersion: forge.metapatrol.com/v1alpha1
kind: Organization
metadata:
  name: my-org
spec:
  displayName: My Organization
  visibility: public
---
apiVersion: forge.metapatrol.com/v1alpha1
kind: User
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
apiVersion: forge.metapatrol.com/v1alpha1
kind: Team
metadata:
  name: my-org-admins
spec:
  organizationRef: my-org
  permission: admin
---
apiVersion: forge.metapatrol.com/v1alpha1
kind: Membership
metadata:
  name: ci-bot-in-admins
spec:
  userRef: ci-bot
  organizationRef: my-org
  team: my-org-admins      # use "Owners" for the built-in admin team
---
apiVersion: forge.metapatrol.com/v1alpha1
kind: Repository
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
- `Forgejo.spec.forgejo.tokenSecretRef` — admin API token (classic). Managing
  `OAuthApplication` additionally requires the **`write:user`** scope on that token.
- `Forgejo.spec.forgejo.credentialsSecretRef` — admin username/password (Basic Auth, for SOPS secrets)

**User → Forgejo (per-user PAT):** see [Service Account Tokens](docs/crd-reference.md#forgejo-personal-access-token-specforgejotoken). Requires `spec.credentials.secretRef` (Forgejo's per-user token endpoint accepts no admin sudo).

## Components

| Binary | Description |
|---|---|
| `forge-operator` | The operator daemon (controller-manager) |
| `kubectl-forge` | kubectl plugin (`kubectl forge ...`) — reads the CRDs through the Kubernetes API, authenticated by the kubeconfig |

The Kubernetes API is the only API. There is no REST endpoint and no separate
CLI: what the operator can be asked to do is what a custom resource can express,
and `kubectl` is the client.

### `kubectl forge`

Drop the `kubectl-forge` binary on `PATH` and kubectl exposes it as a
subcommand. It answers the questions that span resources, which is what plain
`kubectl get` cannot do:

```bash
kubectl forge get orgs                     # kubectl's columns, plus short names
kubectl forge get all                      # all 10 kinds — kubectl's "all" has none of them
kubectl forge status                       # health of all 10 kinds in one flat table
kubectl forge tree                         # the reference graph, Forgejo down to leaves
kubectl forge describe user/automation
kubectl forge oidc envoy-gateway -o securitypolicy
kubectl forge rotate oauth envoy-gateway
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
make generate-crds          # CRD manifests → charts/forge-operator/crds/
make build                  # compile all binaries
make build-kubectl-forge # the kubectl plugin → bin/kubectl-forge
make test                   # run all tests
make lint                   # golangci-lint
make helm-docs              # regenerate chart READMEs
```

## License

Apache License 2.0
