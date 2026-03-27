# platform-operator

Kubernetes operator for managing platform-level resources as Kubernetes CRDs.

Declaratively define your entire developer platform — code forge, CI, registry, users, teams,
secrets, webhooks, and cron jobs — and have the operator reconcile them into reality.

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
    end

    subgraph CI
        CGS["CIGlobalSecret"]
        COS["CIOrganizationSecret"]
        CRS["CIRepositorySecret"]
        CCJ["CICronJob"]
    end

    subgraph "External Systems"
        Forgejo["Forgejo"]
        Woodpecker["Woodpecker CI"]
        Zot["Zot Registry"]
    end

    Platform --> PU
    Platform --> FO
    Platform --> CGS
    Platform --> COS
    Platform --> CRS

    PU -->|"user + SSH key"| Forgejo
    PU -->|"registry API key"| Zot
    TM -->|"org membership"| FO
    TM -->|"team membership"| FT
    FO -->|"org"| Forgejo
    FT -->|"team + members"| Forgejo
    FR -->|"repo + CI activation"| Forgejo
    FR -->|"activate repo"| Woodpecker
    FW -->|"webhook"| Forgejo
    CGS -->|"global secret"| Woodpecker
    COS -->|"org secret"| Woodpecker
    CRS -->|"repo secret"| Woodpecker
    CCJ -->|"cron job"| Woodpecker
```

## CRDs (11)

| CRD | Scope | Description |
|---|---|---|
| **Platform** | Cluster | Singleton root config — Forgejo, Woodpecker, Zot connection details |
| **PlatformUser** | Cluster | User identity across all services (Forgejo account, SSH keys, registry keys) |
| **TeamMember** | Cluster | Assigns a PlatformUser to an organization (and optionally a team) |
| **ForgeOrganization** | Cluster | Forgejo organization |
| **ForgeTeam** | Cluster | Team within a Forgejo organization (permissions, units, members) |
| **ForgeRepository** | Cluster | Forgejo repository (org or personal, with CI activation and collaborators) |
| **ForgeWebhook** | Cluster | Forgejo webhook on a repository or organization |
| **CIGlobalSecret** | Cluster | Woodpecker global (instance-level) secrets |
| **CIOrganizationSecret** | Cluster | Woodpecker organization-scoped secret |
| **CIRepositorySecret** | Cluster | Woodpecker repository-scoped secret |
| **CICronJob** | Cluster | Woodpecker cron pipeline |

→ Full field reference: **[CRD Reference](./docs/crd-reference.md)**

## Quick Start

### 1. Install the operator

```bash
helm install platformd oci://zot.metapatrol.local/charts/platform/platformd \
  --namespace platform-system --create-namespace \
  --set image.tag=2.2.2
```

### 2. Create Platform secrets

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: forgejo-admin-credentials
  namespace: platform-system
stringData:
  username: admin
  password: <your-forgejo-admin-password>
---
apiVersion: v1
kind: Secret
metadata:
  name: platform-woodpecker-token
  namespace: platform-system
stringData:
  token: <your-woodpecker-api-token>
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
  woodpecker:
    url: https://woodpecker.example.com
    insecure: true
    tokenSecretRef:
      name: platform-woodpecker-token
      key: token
```

### 4. Create resources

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
  name: alice
spec:
  username: alice
  email: alice@example.com
  fullName: Alice Smith
  credentials:
    secretRef: alice-credentials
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
  collaborators:
    - userRef: alice
      permission: admin
```

## Auth Modes

**Forgejo:**
- `tokenSecretRef` — API token (classic)
- `credentialsSecretRef` — username/password (Basic Auth, for SOPS secrets)

**Woodpecker:** `tokenSecretRef` only (Personal API Token)

**Zot Registry:** `adminSecretRef` (optional, for API key provisioning)

## Components

| Binary | Description |
|---|---|
| `platformd` | The operator daemon (controller-manager) |
| `platformctl` | CLI for interacting with the operator's REST API |

## Known Limitations

### Woodpecker Token Sharing

When the operator provisions Woodpecker tokens for service accounts (`spec.serviceAccount: true`), all service accounts receive a **copy of the Woodpecker admin token** from `spec.woodpecker.tokenSecretRef`. This is because Woodpecker does not expose an API for per-user token generation (`user.Hash` is `json:"-"`).

**Impact:** Every service account Secret `<username>-woodpecker-token` contains an admin-level Woodpecker token. Restrict Secret access via RBAC.

See [CRD Reference — Service Account Behaviour](docs/crd-reference.md#service-account-behaviour) for details.

## Development

```bash
make generate          # deepcopy + API types
make generate-crds     # CRD manifests → charts/platformd/crds/
make build             # compile all binaries
make test              # run all tests
make lint              # golangci-lint
make helm-docs         # regenerate chart READMEs
```

## License

Apache License 2.0
