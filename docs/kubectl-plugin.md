# `kubectl platform` — the kubectl plugin

`kubectl-platform` is a second CLI in this repository. It answers questions that
span the operator's resources, and it does so through the **Kubernetes API**, not
through platformd's REST API.

That choice is the whole design:

- **Authentication is the kubeconfig.** The plugin holds no credentials, needs no
  API key and no OAuth client. Whoever runs it is whoever the cluster already
  knows.
- **Authorization is RBAC.** A command can never show more than its caller may
  read; a kind the caller cannot list is reported as a warning, not a failure.
- **Coverage is complete.** platformd's REST API exposes 8 of the 14 kinds. The
  Kubernetes API exposes all of them, including `ForgeOAuthApplication`.

It follows kubectl's own shape: `get` and `describe` mean what they always mean,
and `get`'s columns are literally kubectl's, because the API server renders them.
What the plugin adds is the part kubectl cannot reach — short resource names,
questions that span several kinds, and the operator-specific knowledge that lives
nowhere in the API.

| Binary | Talks to | Authenticates with | Use it for |
|---|---|---|---|
| `kubectl-platform` | Kubernetes API | kubeconfig | humans and operators at a terminal |
| `platformctl` | platformd REST API | API key or OAuth client credentials | agents and scripts with no kubeconfig |

---

## Install

kubectl discovers plugins by filename: an executable called `kubectl-platform`
anywhere on `PATH` becomes `kubectl platform`.

```bash
# From a release
curl -fsSLo kubectl-platform \
  https://forgejo.metapatrol.local/api/packages/platform/generic/kubectl-platform/v4.9.0/kubectl-platform-linux-amd64
chmod +x kubectl-platform
sudo mv kubectl-platform /usr/local/bin/

# From a checkout
make build-kubectl-platform && sudo install bin/kubectl-platform /usr/local/bin/

kubectl plugin list | grep platform
kubectl platform status
```

Shell completion covers the subcommands and flags that kubectl's own completion
does not reach:

```bash
source <(kubectl platform completion bash)
```

Every command accepts `--kubeconfig`, `--context` and `-n/--namespace`.

---

## Commands

### `get` — display resources

The columns come from the API server: it renders the CRDs' `additionalPrinterColumns`
into a `Table`, which is the same request kubectl makes. The output is therefore
identical to `kubectl get`, with no second copy of the column definitions to drift.

```console
$ kubectl platform get orgs
NAME    VISIBILITY   PHASE   AGE
bots    public       Ready   154d
games   public       Ready   129d
virt    private      Ready   3d1h
```

What it adds over plain kubectl:

- **Short names.** The CRDs declare no `shortNames`, so kubectl needs
  `forgeoauthapplications` spelled out. Here `oauthapp`, `orgs`, `repos`,
  `teams`, `members`, `users`, `crons` and the rest all resolve.
- **Several kinds at once** — `kubectl platform get orgs,repos,teams`.
- **`all` means all fourteen platform kinds**, which kubectl's own `all` never
  includes. A kind the caller cannot read becomes a warning, not a failure.

Every argument shape kubectl accepts works:

```bash
kubectl platform get orgs
kubectl platform get oauthapp envoy-gateway
kubectl platform get forgerepository/platform-operator -o yaml
kubectl platform get all
kubectl platform get users -l app.kubernetes.io/part-of=platform
```

`-o` takes `table` (default), `wide`, `json`, `yaml` and `name`; `--no-headers`
and `-l/--selector` behave as in kubectl. A column the CRD marks with a non-zero
priority is hidden until `-o wide`, exactly as kubectl hides it. `list` is
accepted as an alias for muscle memory, though kubectl itself has no such verb.

### `status` — is the platform healthy?

Where `get all` shows each kind with its own columns, `status` flattens all
fourteen into one table with the operator's last error inline — the difference
between "what is there" and "what is broken".

```console
$ kubectl platform status
KIND                    NAME                    PHASE   AGE    MESSAGE
----                    ----                    -----   ---    -------
Platform                default                 Ready   154d
PlatformUser            automation              Ready   129d
ForgeOrganization       games                   Ready   129d
ForgeRepository         apex-frontier           Error   129d   EnsureRepo failed: 404 Not Found
ForgeOAuthApplication   envoy-gateway           Ready   2d7h

14 resources across 10 kinds — 13 Ready, 1 not Ready.
```

- `--problems` lists only what is not `Ready`; the summary still counts
  everything.
- `--exit-code` exits 1 when anything is not `Ready`, for use in a health check.
- `-o json|yaml` for machine consumption.

`CIGlobalSecret` has no `status.phase`; its phase is derived from the `Synced`
condition so it does not read as permanently unhealthy.

The fourteen list calls run concurrently, so a run costs one round trip rather
than fourteen — which matters over a high-latency link, and turns a kubeconfig
pointed at an unreachable cluster into one connect timeout instead of fourteen.
Warnings are sorted afterwards, so the output does not shift between runs.

### `tree` — how do these resources relate?

The CRDs reference each other by plain name strings — a `ForgeTeam` names an
organization, a `CICronJob` names a repository, a `ForgeOAuthApplication` names
the `PlatformUser` that owns it. No label selector or `ownerReference`
reconstructs that shape. This walks it.

```console
$ kubectl platform tree
RESOURCE                                    DETAIL                                  PHASE
Platform/default                            https://forgejo.metapatrol.local        Ready
├─ PlatformUser/automation                  automation (service account)            Ready
│  └─ ForgeOAuthApplication/envoy-gateway   92833fcf-ae2d-4b78-b8ea-3858da885201    Ready
├─ ForgeOrganization/games                  public                                  Ready
│  ├─ ForgeTeam/games-automation            admin                                   Ready
│  │  └─ TeamMember/games-automation-user   automation                              Ready
│  └─ ForgeRepository/apex-frontier         public, CI                              Ready
└─ CIGlobalSecret/woodpecker                1 secret                                Ready
(external)/references no CR declares        -                                       -
├─ ForgeActionSecret/ci-credentials         2 secrets — organization "platform"     Ready
└─ ForgeActionVariable/ci-config            2 variables — organization "nerva"      Ready
```

The `(external)` section is the useful part: those references resolve to
something that exists in Forgejo but that no CR declares. That is legal — the
CRDs accept the name of an organization created by hand, and Forgejo's built-in
`Owners` team needs no `ForgeTeam` — but it is worth seeing rather than guessing.

Pass a resource to render only its subtree:

```bash
kubectl platform tree forgeorganization/games
kubectl platform tree platformuser/automation
```

An Actions secret or variable appears once under **each** scope it writes to,
because that is what the CR actually does.

### `describe` — one resource, in full

Spec and status as YAML, the conditions as a table, the resource's place in the
reference graph, and every Kubernetes Secret its spec or status names — with
whether that Secret exists and which keys it holds.

```console
$ kubectl platform describe platformuser/automation
...
Secrets:
  SECRET                                        KEY   STATE   KEYS PRESENT
  platform-system/automation-credentials        -     found   password, username
  platform-system/automation-forgejo-token      -     found   token
  platform-system/automation-woodpecker-token   -     found   token
  (key names only — this plugin never prints Secret values)

Related:
  belongs to   Platform/default                      Ready
  owns         ForgeOAuthApplication/envoy-gateway   Ready
```

Secret **values are never read into the output**. Only key names, and whether the
Secret is there at all — a `MISSING` row is usually the answer to "why is this
resource stuck?".

### `oidc` — a client configuration, ready to paste

A `ForgeOAuthApplication`'s configuration lives in two objects: the client ID and
the Forgejo endpoints in the generated Secret, the application's identity in the
CR's status. The Secret's key names are configurable, so even reading it by hand
means checking the mapping first.

```console
$ kubectl platform oidc envoy-gateway
APPLICATION         envoy-gateway
OWNER               automation
SECRET              envoy-gateway-system/envoy-gateway-oidc
CLIENT ID           92833fcf-ae2d-4b78-b8ea-3858da885201
CLIENT SECRET       <redacted — pass --show-secret>
ISSUER              https://forgejo.metapatrol.local
AUTHORIZATION URL   https://forgejo.metapatrol.local/login/oauth/authorize
...
```

| Flag | Effect |
|---|---|
| `--show-secret` | include the client secret; it is redacted in every format otherwise |
| `-o env` | shell assignments, values single-quoted (`--env-prefix` to rename) |
| `-o json`, `-o yaml` | structured |
| `-o securitypolicy` | an Envoy Gateway `SecurityPolicy` skeleton wired to the Secret |

Forgejo hands the client secret out exactly once, so the value in the Secret is
the only copy that exists anywhere.

`-o securitypolicy` also **warns when the key mapping cannot work**. Envoy
Gateway reads `clientIDRef` and `clientSecret` as bare `SecretObjectReference`s
with no key field, so it only ever looks under `client-id` and `client-secret`.
An application that maps its keys elsewhere is fine for other consumers and
silently never authenticates for Envoy:

```console
$ kubectl platform oidc envoy-gateway -o securitypolicy > policy.yaml
warning: Envoy Gateway reads the client ID from key "client-id", but the Secret
uses "clientID" — set spec.secretRef.keys.clientID
```

### `rotate` — regenerate a credential on purpose

The operator treats its generated Secret as the single copy of a credential and
reissues the credential when the Secret goes missing. Deleting the Secret is
therefore the supported way to rotate deliberately; these subcommands do exactly
that, against the right Secret, after saying what will break.

```bash
kubectl platform rotate oauth envoy-gateway
kubectl platform rotate forgejo-token automation
```

Both prompt for confirmation (`-y` skips it) and both **refuse to touch a Secret
that is not labelled `app.kubernetes.io/managed-by: platform-operator`**, so a
typo cannot destroy a hand-written one. Rotation is immediate and one-way: the
previous credential stops working the moment the operator writes the new one, so
every consumer has to be restarted or reloaded afterwards.

---

## Namespaces

Every platform CRD is cluster-scoped, so the kubeconfig's current namespace says
nothing about where the operator runs — and is deliberately ignored. Secrets that
carry no namespace of their own are looked up in the namespace of the operator's
own Deployment (found by its `app.kubernetes.io/name: platformd` label), falling
back to `platform-system`. `-n` overrides both.

## RBAC

Read-only for everything except `rotate`, which deletes one Secret:

```yaml
rules:
  - apiGroups: ["metapatrol.local"]
    resources: ["*"]
    verbs: ["get", "list"]
  - apiGroups: [""]
    resources: ["secrets"]
    verbs: ["get"]            # add "delete" only for rotate
  - apiGroups: ["apps"]
    resources: ["deployments"]
    verbs: ["list"]           # to locate the operator's namespace
```

A caller without one of these still gets a useful answer: `status` and `tree`
report the kinds they could not list as warnings and render the rest.
