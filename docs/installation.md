# Installation

From nothing to a first reconciled resource.

The controller is one Deployment with no storage of its own: everything it knows
is in its custom resources and in Forgejo. It needs a Kubernetes cluster, a
Forgejo the cluster can reach over HTTP(S), and an administrator account in
that Forgejo.

The examples use a Forgejo at `forgejo.example.com`, running in the namespace
`forgejo` of the same cluster. Nothing requires that — the controller can manage
a Forgejo anywhere it can reach.

**Contents**

- [1. Install the controller](#1-install-the-controller)
- [2. The administrator account](#2-the-administrator-account)
- [3. The Forgejo resource](#3-the-forgejo-resource)
- [4. Declare resources](#4-declare-resources)
- [5. Several instances, several namespaces](#5-several-instances-several-namespaces)
- [6. The kubectl plugin](#6-the-kubectl-plugin)
- [7. Verify](#7-verify)
- [Admission webhooks](#admission-webhooks)
- [Upgrading](#upgrading)
- [Uninstalling](#uninstalling)

## 1. Install the controller

The chart is published as an OCI artifact on ghcr.io. It installs the CRDs, a
ServiceAccount with a ClusterRole, the Deployment and a Service for metrics.

```bash
helm upgrade --install forgejo-controller \
  oci://ghcr.io/metapatrol/charts/forgejo-controller \
  --namespace forge-system --create-namespace \
  --version 0.12.0
```

Pin `--version` to a release from the
[releases page](https://github.com/metapatrol/forgejo-controller/releases); the
chart's version and the image tag it deploys are the same number.

The values most installations touch:

| Value | Default | |
|---|---|---|
| `image.repository` | `ghcr.io/metapatrol/forgejo-controller` | point at a mirror if the cluster cannot pull from ghcr.io |
| `manager.leaderElect` | `false` | set to `true` before running more than one replica |
| `logging.format` | `json` | `text` for reading logs by eye |
| `serviceMonitor.enabled` | `false` | needs the Prometheus operator's CRDs — see [Operations](operations.md#metrics) |
| `networkPolicy.enabled` | `false` | restricts who reaches the Pod; `networkPolicy.egress` also what it reaches — see [Operations](operations.md#network-policy) |
| `resources` | 50m / 64Mi requested, 500m / 256Mi limit | |

Every value is listed in the [chart's README](../charts/forgejo-controller/README.md).

With **Flux**, the same chart through an `OCIRepository` and a `HelmRelease`.
Set `install.crds` and `upgrade.crds` to `CreateReplace`, or Helm installs the
CRDs once and never updates them:

```yaml
apiVersion: source.toolkit.fluxcd.io/v1
kind: OCIRepository
metadata:
  name: forgejo-controller
  namespace: forge-system
spec:
  interval: 1h
  url: oci://ghcr.io/metapatrol/charts/forgejo-controller
  ref:
    semver: "0.x"
  layerSelector:
    mediaType: application/vnd.cncf.helm.chart.content.v1.tar+gzip
    operation: copy
---
apiVersion: helm.toolkit.fluxcd.io/v2
kind: HelmRelease
metadata:
  name: forgejo-controller
  namespace: forge-system
spec:
  interval: 1h
  chartRef:
    kind: OCIRepository
    name: forgejo-controller
  install:
    crds: CreateReplace
  upgrade:
    crds: CreateReplace
```

## 2. The administrator account

The controller acts in Forgejo as an administrator: it creates users and
organizations, and acts on behalf of users through Forgejo's `Sudo` header.
Create a dedicated account for it and make it an administrator — in the web UI
under *Site administration → User accounts*, or with the Forgejo CLI:

```bash
forgejo admin user create --admin --username forgejo-controller \
  --email forgejo-controller@example.com --random-password
```

Then give the controller its credentials, in one of two forms:

- **Username and password** (`credentialsSecretRef`) — the form used in
  production, and the one to prefer. The controller authenticates with Basic
  Auth, and nothing expires.
- **An access token** (`tokenSecretRef`) — a token of that account with every
  write scope; `OAuthApplication` in particular needs `write:user`.

The Secret goes into the namespace of the `Forgejo` resource that reads it,
not the controller's:

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: forgejo-admin
  namespace: forgejo
stringData:
  username: forgejo-controller
  password: <password>
```

Keep it out of Git in plain text — SOPS, Sealed Secrets or External Secrets
all produce an ordinary Secret the controller can read.

## 3. The Forgejo resource

A `Forgejo` tells the controller where an instance is and how to log in. It
creates nothing in Forgejo itself.

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Forgejo
metadata:
  name: default
  namespace: forgejo
spec:
  # The address the controller's own requests take. In the same cluster, the
  # Service is best: no ingress hairpin, no private CA to trust.
  url: http://forgejo-http.forgejo.svc.cluster.local:3000
  # The address a browser uses, when it differs. Only the OIDC endpoints an
  # OAuthApplication publishes are built from it.
  publicURL: https://forgejo.example.com
  # Resources that name no instance bind to this one.
  default: true
  credentialsSecretRef:
    name: forgejo-admin
```

```bash
kubectl apply -f forgejo.yaml
kubectl get forgejo -n forgejo
```

It turns `Ready` once the controller has logged in. If it goes to `Error`,
`status.lastError` says why — usually an unreachable URL, a certificate the
controller does not trust (`spec.insecure: true` skips verification, for a
private CA while you set it up), or wrong credentials.

## 4. Declare resources

From here on, everything is a resource. A service account with its own token
and SSH key, an organization it belongs to, and a repository:

```yaml
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Organization
metadata:
  name: platform
  namespace: forgejo
spec:
  displayName: Platform
  visibility: private
---
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Team
metadata:
  name: platform-ci
  namespace: forgejo
spec:
  organizationRef: platform
  permission: write
---
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: User
metadata:
  name: ci-bot
  namespace: forgejo
spec:
  username: ci-bot
  email: ci-bot@example.com
  serviceAccount: true
  # The account's password, kept so that the controller can issue its token.
  credentials:
    secretRef: ci-bot-credentials
  # A controller-managed personal access token.
  forgejoToken: {}
  # An ed25519 key pair, the public half registered with the account.
  ssh:
    autoGenerate: true
    privateKeySecretRef:
      name: ci-bot-ssh-key
---
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Membership
metadata:
  name: ci-bot-in-platform-ci
  namespace: forgejo
spec:
  userRef: ci-bot
  organizationRef: platform
  team: platform-ci          # "Owners" for the built-in admin team
---
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Repository
metadata:
  name: website              # the repository's name in Forgejo
  namespace: forgejo
spec:
  ownerRef:
    name: platform
  defaultBranch: main
  # Units are opt-in: one that is left out is left as it is.
  units:
    actions: true
```

The controller writes these Secrets into the User's namespace, owned by the User
so that they go when it does:

| Secret | Content |
|---|---|
| `ci-bot-credentials` | `username`, `password` — generated unless you created it first |
| `ci-bot-forgejo-token` | `token` — the personal access token |
| `ci-bot-ssh-key` | `id_ed25519`, `id_ed25519.pub` |

Every kind, every field and more examples are in the
[CRD reference](crd-reference.md); [samples/](../samples/) has one file per
kind.

## 5. Several instances, several namespaces

Every kind is namespaced, and every Secret it reads is read from its own
namespace. What decides which Forgejo a resource acts on is its **binding**:

- `spec.forgejoRef: {name: …, namespace: …}` names an instance; the namespace
  defaults to the resource's own.
- Without it, the resource binds to the `Forgejo` marked `spec.default`. With
  two defaults, neither serves, and both say so.
- The binding is recorded in `status.forgejoRef` and never changes afterwards,
  so moving the default later does not move existing resources with it.

An instance decides who may bind to it with `spec.allowedFrom`. Without it,
every namespace may. To let only labelled namespaces declare resources:

```yaml
spec:
  allowedFrom:
    namespaceSelector:
      matchLabels:
        forgejo.metapatrol.com/attach: "true"
```

A resource in another namespace goes to `Error`, naming the instance that
refused it. Together with Kubernetes RBAC on the forge kinds, this is how a
team is given its own namespace to declare its repositories and secrets in,
and nothing else.

Two resources that name the same Forgejo object — the same organization on
the same instance, say — do not fight over it: the older one keeps it, and the
younger goes to `Error` naming the owner. See
[Architecture](architecture.md#binding-and-claims).

## 6. The kubectl plugin

Optional, and worth it: `kubectl forgejo status` shows the health of every
resource in one table, `kubectl forgejo tree` how they relate.

```bash
VERSION=v0.12.0
curl -fsSLo kubectl-forgejo \
  https://github.com/metapatrol/forgejo-controller/releases/download/$VERSION/kubectl-forgejo-linux-amd64
chmod +x kubectl-forgejo && sudo mv kubectl-forgejo /usr/local/bin/
```

See [kubectl plugin](kubectl-plugin.md).

## 7. Verify

```bash
kubectl forgejo status -A
```

or, without the plugin:

```bash
kubectl get forgejos,organizations,teams,users,memberships,repositories -A
```

Every resource should be `Ready`. The other phases:

| Phase | Meaning |
|---|---|
| *(empty)* | not reconciled yet |
| `Waiting` | something it depends on is not there yet — a Membership whose User is being created, a Repository whose owner is not `Ready`. It resolves itself |
| `Error` | the last attempt failed; `status.lastError` says why, and the controller retries with backoff up to every ten minutes |

[Operations](operations.md#troubleshooting) has the common errors and what to
do about them.

## Admission webhooks

Optional. With them, the API server refuses a malformed `Forgejo`, `User`,
`Repository` or `Membership` at apply time — a `User` asking for a token
without stored credentials, a `Forgejo` with both a token and a password —
instead of accepting it and leaving the controller to report the problem.

The API server calls a webhook only over TLS. With
[cert-manager](https://cert-manager.io) in the cluster, the chart does the rest:

```yaml
webhook:
  enabled: true
  certManager:
    enabled: true
    # issuerRef: {name: my-ca, kind: ClusterIssuer}   # default: a self-signed Issuer
```

Without it, provide a `kubernetes.io/tls` Secret in the release namespace,
valid for the webhook Service — `forgejo-controller-webhook-service.forge-system.svc`
for the release above — and the CA that signed it:

```yaml
webhook:
  enabled: true
  secretName: forgejo-controller-webhook-tls
  caBundle: <base64-encoded PEM of the CA>
```

`webhook.failurePolicy` is `Fail`: while the controller is unreachable — also for
a few seconds during its own rollout — applies of those four kinds are refused,
and a retry gets past it. `Ignore` lets them through unchecked instead.

## Upgrading

```bash
helm upgrade forgejo-controller oci://ghcr.io/metapatrol/charts/forgejo-controller \
  --namespace forge-system --version <new version>
```

**Helm does not upgrade CRDs.** It installs `crds/` on the first install and
leaves them alone afterwards. Apply them yourself before upgrading the chart:

```bash
helm pull oci://ghcr.io/metapatrol/charts/forgejo-controller --version <new version> --untar
kubectl apply --server-side -f forgejo-controller/crds/
```

With Flux and `crds: CreateReplace`, as above, this happens by itself. Read the
[changelog](../CHANGELOG.md) before a minor version: in 0.x, a minor version
may change the API.

### From forge-operator (0.16 and older)

The project was called forge-operator until 0.16. Everything carries a new
name, the API group included:

| | Before | Now |
|---|---|---|
| API group, finalizers, label and annotation prefix | `forge.metapatrol.com` | `forgejo.metapatrol.com` |
| Image, charts, binary | `forge-operator` | `forgejo-controller` |
| kubectl plugin | `kubectl forge` | `kubectl forgejo` |
| Metrics | `forge_operator_*` | `forgejo_controller_*` |
| Label on Secrets the controller owns | `app.kubernetes.io/managed-by: forge-operator` | `app.kubernetes.io/managed-by: forgejo-controller` |
| Leader election Lease | `forge-operator.metapatrol.com` | `forgejo-controller.metapatrol.com` |

Kubernetes cannot rename an API group. Every resource is created again under
the new one, and the old one is removed afterwards. The new controller reads
nothing written under the old names, so what it has to find must be carried
over first:

- **Stop the old controller before anything else**, and keep it stopped. The
  Lease has a new name, so the two do not exclude each other. An old controller
  that sees a resource deleted acts on its `deletionPolicy`.
- **Remove the owner references to the old group from every Secret before
  deleting an old resource.** The Secrets are owned by their User or Repository,
  and Kubernetes collects them with it: passwords, tokens and deploy keys.
- **Relabel the Secrets**: the `managed-by` value, and every
  `forge.metapatrol.com/` label under the new prefix. An OAuthApplication or
  a push mirror refuses a Secret that is not labelled as its own.
- **Carry over `status`**, through the status subresource, before the new
  controller starts. Without it a User with a `forgejoToken` asks Forgejo for
  a second token under a name that is taken, and ActionSecrets and
  ActionVariables no longer know what they synchronised.
- **Old resources keep their finalizers.** With the old controller gone, nothing
  removes them: take them off by hand, which leaves Forgejo untouched.
- Namespace labels named in a Forgejo's `namespaceSelector`, or
  anything else that refers to `forge.metapatrol.com`, such as RBAC and Flux
  health checks, need the new name too.

[`hack/migrate-forge-group.sh`](../hack/migrate-forge-group.sh) does the
Secret, status and finalizer steps, takes the backup, and has a `--dry-run`
and a read-only `verify`. Applying the manifests under the new group is left
to whatever applies them.

Rehearse it on a copy, and keep a backup of the Secrets.

## Uninstalling

```bash
helm uninstall forgejo-controller --namespace forge-system
```

This removes the controller, not the CRDs and not your resources — nothing in
Forgejo changes.

To remove everything, delete the resources **while the controller still runs**:
every kind but `Forgejo` carries a finalizer, and the controller applies its
`deletionPolicy` — `Retain` leaves the object in Forgejo, `Delete` removes it.
Then uninstall the chart, then delete the CRDs. In the other order, the finalizers have nobody
left to remove them, and the deletion hangs.
