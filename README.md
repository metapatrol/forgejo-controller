<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".metapatrol/forge-operator-lockup-dark.png">
    <img alt="metapatrol / forge-operator" src=".metapatrol/forge-operator-lockup-light.png" width="420">
  </picture>
</p>

<p align="center">
  <strong>Forgejo as Kubernetes resources: organisations, teams, users, repositories and their secrets, reconciled by an operator.</strong>
</p>

<p align="center">
  <a href="https://github.com/metapatrol/forge-operator/tags"><img alt="Version" src="https://img.shields.io/github/v/tag/metapatrol/forge-operator?sort=semver&label=version"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-Apache--2.0-blue"></a>
  <img alt="Go" src="https://img.shields.io/badge/go-1.26-00add8">
  <img alt="CRDs" src="https://img.shields.io/badge/CRDs-11-326ce5">
</p>

<p align="center">
  <a href="docs/VISION.md">Vision</a> ·
  <a href="docs/README.md">Documentation</a> ·
  <a href="docs/crd-reference.md">CRD reference</a> ·
  <a href="docs/kubectl-plugin.md">kubectl forge</a> ·
  <a href="CONTRIBUTING.md">Contributing</a> ·
  <a href="SECURITY.md">Security</a>
</p>

---

Declaratively define your entire developer platform — code forge, CI, users, teams,
service-account tokens, secrets, webhooks, and cron jobs — and have the operator
reconcile them into reality.

→ Read the full **[Vision](./docs/VISION.md)** for the big picture.

---

## Architecture

```mermaid
graph TD
    FJ["Forgejo CR\n(instance + binding)"]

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
        FBP["BranchProtection"]
    end

    subgraph "External Systems"
        Forgejo["Forgejo"]
    end

    FJ -.->|"binds"| PU
    FJ -.->|"binds"| FO

    PU -->|"user + SSH key + PAT"| Forgejo
    TM -->|"team membership"| FT
    FO -->|"org"| Forgejo
    FT -->|"team + members"| Forgejo
    FR -->|"repo, units, mirrors, keys"| Forgejo
    FBP -->|"branch rule"| Forgejo
    FW -->|"webhook"| Forgejo
    FAS -->|"Actions secrets"| Forgejo
    FAV -->|"Actions variables"| Forgejo
    FOA -->|"OAuth2 app + client secret"| Forgejo
```

## CRDs (11)

Every kind is **namespaced**. A resource names the instance it belongs to with
`spec.forgejoRef`, or leaves it out and binds to the `Forgejo` marked
`spec.default` — see [Binding](./docs/architecture.md#binding-and-claims).

| CRD | Description |
|---|---|
| **Forgejo** | An instance this operator talks to. Several may coexist; `spec.default` picks the one resources bind to when they name none, and `spec.allowedFrom` limits which namespaces may |
| **User** | User identity (Forgejo account, SSH keys, account policy, optional operator-managed Forgejo PAT) |
| **Membership** | Authoritative association: adds a User to a named Forgejo team (which grants org membership) |
| **Organization** | Forgejo organization, including the description, website, location and email it would otherwise only keep |
| **Team** | Team declaration in a Forgejo organization (permission, units, repo access). Membership is owned by Membership CRs |
| **Repository** | Forgejo repository — units, merge behaviour, collaborators, teams, push mirrors, deploy keys, and the archived flag |
| **BranchProtection** | The rule about what may reach a branch: who pushes, who merges, whose approval counts |
| **Webhook** | Forgejo webhook on a repository or organization, in any of Forgejo's hook flavours |
| **ActionSecret** | Forgejo Actions secrets (`${{ secrets.NAME }}`) at user, organization or repository scope |
| **ActionVariable** | Forgejo Actions variables (`${{ vars.NAME }}`) — the non-secret, readable counterpart |
| **OAuthApplication** | Forgejo OAuth2 application (Forgejo as an OIDC provider); publishes client ID, client secret and the OIDC endpoints as a K8s Secret |

→ Full field reference: **[CRD Reference](./docs/crd-reference.md)**

## Quick Start

### 1. Install the operator

Inside the metapatrol network, the chart and its image come from the
internal registry:

```bash
helm install forge-operator oci://zot.metapatrol.local/charts/platform/forge-operator \
  --namespace forge-system --create-namespace
# Pin to a specific tag with --version <chart-version>; the chart bakes the
# matching image tag. The latest released version is shown on the project
# repository.
```

Outside it, images and charts are not published yet: build the image from a
checkout of a release tag and install the chart from it.

```bash
git clone --branch v0.11.2 https://github.com/metapatrol/forge-operator.git && cd forge-operator
docker build --build-arg GO_IMAGE=docker.io/library/golang:1.26-alpine \
  -t <registry>/forge-operator:v0.11.2 . && docker push <registry>/forge-operator:v0.11.2
helm install forge-operator ./charts/forge-operator \
  --namespace forge-system --create-namespace \
  --set image.repository=<registry>/forge-operator --set image.tag=v0.11.2
```

Everything below lives in namespaces on purpose. `credentialsSecretRef` and
every other input reference resolves in the referring object's **own** namespace
— there is no `namespace` field on one — so the `Forgejo` object and the Secret
it reads sit together, and what a team owns sits with the team.

### 2. Create the Forgejo admin credentials

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: forgejo-admin-credentials
  namespace: forgejo          # beside the instance, not beside the operator
stringData:
  username: admin
  password: <your-forgejo-admin-password>
```

### 3. Create a Forgejo

```yaml
apiVersion: forge.metapatrol.com/v1alpha1
kind: Forgejo
metadata:
  name: default
  namespace: forgejo          # the Secret above is read from here
spec:
  url: https://forgejo.example.com
  insecure: true
  # Marks this the instance resources bind to when they name none.
  default: true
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
  # Units are opt-in per unit: omit one and it is left as it is, set it to
  # false and it is actively switched off.
  units:
    actions: true
```

After reconcile the operator creates these Secrets **in the User's own
namespace**, owned by the User so they go when it does:

| Secret | Source | Content |
|---|---|---|
| `ci-bot-credentials` | operator (if not pre-populated) | `username`, `password` |
| `ci-bot-forgejo-token` | operator | `token` — Forgejo PAT for the user |
| `ci-bot-ssh-key` | operator | `id_ed25519`, `id_ed25519.pub` |

## Auth Modes

**Operator → Forgejo (admin):**
- `Forgejo.spec.tokenSecretRef` — admin API token (classic). Managing
  `OAuthApplication` additionally requires the **`write:user`** scope on that token.
- `Forgejo.spec.credentialsSecretRef` — admin username/password (Basic Auth, for SOPS secrets)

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

## Observability

The manager serves Prometheus metrics on `manager.metricsBindAddress` (`:8080`).
The chart always creates a Service for it and renders a `ServiceMonitor` when
`serviceMonitor.enabled` is set — off by default, because it needs the Prometheus
operator's CRDs and the apply fails outright without them.

| Metric | What it answers |
|---|---|
| `forge_operator_resources{kind,phase}` | How many managed objects work. `phase="Error"` reports zero rather than disappearing when a kind recovers, so it can be alerted on |
| `forge_operator_managed_objects{kind}` | How many there are |
| `forge_operator_forgejo_requests_total{host,method,operation,code}` | Every call to a Forgejo API. `operation` is the path with owner, repository and name folded into `*`, so the series stay bounded |
| `forge_operator_forgejo_request_duration_seconds` | How long Forgejo takes to answer |
| `forge_operator_auth_errors_total{reason}` | 401s and 403s, counted where they happen |
| `forge_operator_build_info` | Version, commit, build time, Go version |

controller-runtime's own `controller_runtime_*` and `workqueue_*` families come
with it. A Grafana dashboard built on all of them ships as a second chart,
`charts/forge-operator-grafana-dashboard`.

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
make build-kubectl-forge    # the kubectl plugin → bin/kubectl-forge
make test                   # run all tests
make cluster-test           # system tests against a live cluster (needs KUBECONFIG)
make lint                   # golangci-lint
make helm-docs              # regenerate chart READMEs
```

CI fails when generated files — deepcopy, CRDs, chart READMEs — are out of date.
How to contribute: [CONTRIBUTING.md](CONTRIBUTING.md).

## License

[Apache License 2.0](LICENSE).
