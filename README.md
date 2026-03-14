# platform-operator

Kubernetes operator for managing platform-level resources as Kubernetes CRDs.

Declaratively define your entire developer platform — code forge, CI, registry, users, teams,
and secrets — and have the operator reconcile them into reality.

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
    end

    subgraph CI Secrets
        CGS["CIGlobalSecret"]
        COS["CIOrganizationSecret"]
        CRS["CIRepositorySecret"]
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
    CGS -->|"global secret"| Woodpecker
    COS -->|"org secret"| Woodpecker
    CRS -->|"repo secret"| Woodpecker
```

---

## CRDs

| Kind | API Group | Scope | Description |
|---|---|---|---|
| `Platform` | `metapatrol.local/v1alpha1` | Cluster | Root config — Forgejo, Woodpecker, Zot connection details |
| `PlatformUser` | `metapatrol.local/v1alpha1` | Cluster | User identity: Forgejo account + SSH key + Zot registry key |
| `TeamMember` | `metapatrol.local/v1alpha1` | Cluster | Assigns a PlatformUser to a ForgeOrganization / ForgeTeam |
| `ForgeOrganization` | `metapatrol.local/v1alpha1` | Cluster | Forgejo organization |
| `ForgeTeam` | `metapatrol.local/v1alpha1` | Cluster | Forgejo team within an organization |
| `ForgeRepository` | `metapatrol.local/v1alpha1` | Cluster | Forgejo repository with optional CI activation |
| `CIOrganizationSecret` | `metapatrol.local/v1alpha1` | Cluster | Woodpecker org-scoped secret |
| `CIRepositorySecret` | `metapatrol.local/v1alpha1` | Cluster | Woodpecker repo-scoped secret |
| `CIGlobalSecret` | `metapatrol.local/v1alpha1` | Namespaced | Woodpecker instance-level global secret |

See [docs/crd-reference.md](./docs/crd-reference.md) for full field documentation.

---

## Components

- **platformd** — operator daemon (controller-manager), runs all controllers
- **platformctl** — CLI client for interacting with the operator (including self-update)

---

## Quickstart

### 1. Install via Helm

```bash
helm repo add platform-operator https://forgejo.metapatrol.local/platform/platform-operator/releases/download
helm upgrade --install platform-operator platform-operator/platform-operator \
  --namespace platform-system \
  --create-namespace
```

### 2. Create the admin token secrets

```bash
kubectl create secret generic platform-forgejo-token \
  --from-literal=token=<forgejo-admin-token> \
  --namespace platform-system

kubectl create secret generic platform-woodpecker-token \
  --from-literal=token=<woodpecker-admin-token> \
  --namespace platform-system
```

### 3. Apply the Platform CR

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
```

### 4. Create a user

```yaml
apiVersion: metapatrol.local/v1alpha1
kind: PlatformUser
metadata:
  name: alice
spec:
  username: alice
  email: alice@example.com
  fullName: Alice Smith
  sshPublicKey: "ssh-ed25519 AAAA..."
  deletionPolicy: Retain
```

### 5. Create an organization and add the user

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
kind: TeamMember
metadata:
  name: alice-my-org
spec:
  userRef: alice
  organization: my-org
  role: member
  deletionPolicy: Retain
```

---

## Documentation

| Document | Description |
|---|---|
| [VISION.md](./docs/VISION.md) | Project vision, scope, and design principles |
| [docs/architecture.md](./docs/architecture.md) | Component diagram and controller overview |
| [docs/crd-reference.md](./docs/crd-reference.md) | Full CRD field reference with examples |
| [docs/sequences/](./docs/sequences/) | Mermaid sequence diagrams for all controller reconcile flows |
| [CHANGELOG.md](./CHANGELOG.md) | Release history |

---

## Status

Active development — API group `metapatrol.local/v1alpha1` (pre-stable).
