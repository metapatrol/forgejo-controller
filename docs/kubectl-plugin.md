# `kubectl forgejo` — the kubectl plugin

`kubectl-forgejo` is the controller's only client, and it reaches it the way
everything else does — through the **Kubernetes API**. The controller exposes no
other one.

That falls out of the design rather than being a feature of the plugin:

- **Authentication is the kubeconfig.** The plugin holds no credentials, needs no
  API key and no OAuth client. Whoever runs it is whoever the cluster already
  knows.
- **Authorization is RBAC.** A command can never show more than its caller may
  read; a kind the caller cannot list is reported as a warning, not a failure.
- **Coverage is complete by construction.** Every kind is a custom resource, so
  there is no second surface that could expose a different subset.

It follows kubectl's own shape: `get` and `describe` mean what they always mean,
and `get`'s columns are literally kubectl's, because the API server renders them.
What the plugin adds is the part kubectl cannot reach — short resource names,
questions that span several kinds, and the controller-specific knowledge that lives
nowhere in the API.

It talks to the Kubernetes API and authenticates with the kubeconfig, like any
other kubectl command — the controller exposes no other API to talk to.

---

## Install

kubectl discovers plugins by filename: an executable called `kubectl-forgejo`
anywhere on `PATH` becomes `kubectl forgejo`.

```bash
# From a release — pick the version on the releases page
VERSION=v0.12.0
curl -fsSLo kubectl-forgejo \
  https://github.com/metapatrol/forgejo-controller/releases/download/$VERSION/kubectl-forgejo-linux-amd64
chmod +x kubectl-forgejo
sudo mv kubectl-forgejo /usr/local/bin/

# From a checkout
make build-kubectl-forgejo && sudo install bin/kubectl-forgejo /usr/local/bin/

kubectl plugin list | grep forge
kubectl forgejo status
```

Shell completion completes subcommands, flags, `-n` namespaces, `-o` formats
and resource names, read from the cluster with the same kubeconfig. kubectl
(1.26 and later) completes a plugin's arguments by running an executable called
`kubectl_complete-forgejo` from `PATH`, so install that next to the plugin:

```bash
cat > ~/.local/bin/kubectl_complete-forgejo <<'SH'
#!/bin/sh
exec kubectl forgejo __complete "$@"
SH
chmod +x ~/.local/bin/kubectl_complete-forgejo
```

For the binary invoked on its own, `source <(kubectl-forgejo completion bash)`
works too.

Every command accepts `--kubeconfig`, `--context` and `-n/--namespace`.

---

## Commands

### `get` — display resources

The columns come from the API server: it renders the CRDs' `additionalPrinterColumns`
into a `Table`, which is the same request kubectl makes. The output is therefore
identical to `kubectl get`, with no second copy of the column definitions to drift.

```console
$ kubectl forgejo get orgs
NAME    VISIBILITY   PHASE   AGE
bots    public       Ready   154d
games   public       Ready   129d
virt    private      Ready   3d1h
```

What it adds over plain kubectl:

- **Short names.** The CRDs declare no `shortNames`, so kubectl needs
  `oauthapplications` spelled out. Here `oauthapp`, `orgs`, `repos`,
  `teams`, `members`, `users`, `bp` and the rest all resolve.
- **Several kinds at once** — `kubectl forgejo get orgs,repos,teams`.
- **`all` means all eleven forge kinds**, which kubectl's own `all` never
  includes. A kind the caller cannot read becomes a warning, not a failure.

Namespaces work as in kubectl: `get` reads the namespace `-n` names, or the
kubeconfig's current one, and `-A` reads all of them and adds a `NAMESPACE`
column. A single resource cannot be fetched by name across all namespaces.

Every argument shape kubectl accepts works:

```bash
kubectl forgejo get orgs
kubectl forgejo get oauthapp envoy-gateway
kubectl forgejo get repository/forgejo-controller -o yaml
kubectl forgejo get all
kubectl forgejo get repos -A
kubectl forgejo get users -l app.kubernetes.io/part-of=platform
```

`-o` takes `table` (default), `wide`, `json`, `yaml` and `name`; `--no-headers`
and `-l/--selector` behave as in kubectl. A column the CRD marks with a non-zero
priority is hidden until `-o wide`, exactly as kubectl hides it. `list` is
accepted as an alias for muscle memory, though kubectl itself has no such verb.

### `status` — is the forge healthy?

Where `get all` shows each kind with its own columns, `status` flattens all
eleven into one table with the controller's last error inline — the difference
between "what is there" and "what is broken".

```console
$ kubectl forgejo status
KIND                    NAME                    PHASE   AGE    MESSAGE
Forgejo                default                 Ready   154d
User            automation              Ready   129d
Organization       games                   Ready   129d
Repository         apex-frontier           Error   129d   EnsureRepo failed: 404 Not Found
OAuthApplication   envoy-gateway           Ready   2d7h

11 resources across 8 kinds — 10 Ready, 1 not Ready.
```

- It spans every namespace unless `-n` names one, and names each resource's
  namespace and instance when there is more than one (see
  [Namespaces and several instances](#namespaces-and-several-instances)).
- `--problems` lists only what is not `Ready`; the summary still counts
  everything.
- `--exit-code` exits 1 when anything is not `Ready`, for use in a health check.
- `-o json|yaml` for machine consumption.

The eleven list calls run concurrently, so a run costs one round trip rather
than eleven — which matters over a high-latency link, and turns a kubeconfig
pointed at an unreachable cluster into one connect timeout instead of ten.
Warnings are sorted afterwards, so the output does not shift between runs.

A resource that is waiting rather than failing shows what its condition says it
waits for, and one the controller has not reconciled yet shows the state of its
instance when that is the likely reason (`Forgejo other/broken is Error`).

### `tree` — how do these resources relate?

The CRDs reference each other by plain name strings — a `Team` names an
organization, a `Membership` names a team, a `OAuthApplication` names
the `User` that owns it. No label selector or `ownerReference`
reconstructs that shape. This walks it.

```console
$ kubectl forgejo tree
RESOURCE                                    DETAIL                                  PHASE
Forgejo/default                            https://forgejo.example.com        Ready
├─ User/automation                  automation (service account)            Ready
│  └─ OAuthApplication/envoy-gateway   92833fcf-ae2d-4b78-b8ea-3858da885201    Ready
├─ Organization/games                  public                                  Ready
│  ├─ Team/games-automation            admin                                   Ready
│  │  └─ Membership/games-automation-user   automation                              Ready
│  └─ Repository/apex-frontier         public, CI                              Ready
(external)/references no CR declares        -                                       -
├─ ActionSecret/ci-credentials         2 secrets — organization "platform"     Ready
└─ ActionVariable/ci-config            2 variables — organization "nerva"      Ready
```

The `(external)` section is the useful part: those references resolve to
something that exists in Forgejo but that no CR declares. That is legal — the
CRDs accept the name of an organization created by hand, and Forgejo's built-in
`Owners` team needs no `Team` — but it is worth seeing rather than guessing.

Each Forgejo gets a tree of its own, and resources hang from the instance they
are bound to, wherever they live (see
[Namespaces and several instances](#namespaces-and-several-instances)).

Pass a resource to render only its subtree:

```bash
kubectl forgejo tree organization/games
kubectl forgejo tree user/automation
```

An Actions secret or variable appears once under **each** scope it writes to,
because that is what the CR actually does.

### `describe` — one resource, in full

Spec and status as YAML, the conditions as a table, the resource's place in the
reference graph, and every Kubernetes Secret its spec or status names — with
whether that Secret exists and which keys it holds.

```console
$ kubectl forgejo describe user/automation
...
Secrets:
  SECRET                                        KEY   STATE   KEYS PRESENT
  forge-system/automation-credentials        -     found   password, username
  forge-system/automation-forgejo-token      -     found   token
  (key names only — this plugin never prints Secret values)

Related:
  belongs to   Forgejo/default                      Ready
  owns         OAuthApplication/envoy-gateway   Ready
```

Secret **values are never read into the output**. Only key names, and whether the
Secret is there at all — a `MISSING` row is usually the answer to "why is this
resource stuck?".

### `oidc` — a client configuration, ready to paste

A `OAuthApplication`'s configuration lives in two objects: the client ID and
the Forgejo endpoints in the generated Secret, the application's identity in the
CR's status. The Secret's key names are configurable, so even reading it by hand
means checking the mapping first.

```console
$ kubectl forgejo oidc envoy-gateway
APPLICATION         envoy-gateway
OWNER               automation
SECRET              envoy-gateway-system/envoy-gateway-oidc
CLIENT ID           92833fcf-ae2d-4b78-b8ea-3858da885201
CLIENT SECRET       <redacted — pass --show-secret>
ISSUER              https://forgejo.example.com
AUTHORIZATION URL   https://forgejo.example.com/login/oauth/authorize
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
$ kubectl forgejo oidc envoy-gateway -o securitypolicy > policy.yaml
warning: Envoy Gateway reads the client ID from key "client-id", but the Secret
uses "clientID" — set spec.secretRef.keys.clientID
```

### `rotate` — regenerate a credential on purpose

The controller treats its generated Secret as the single copy of a credential and
reissues the credential when the Secret goes missing. Deleting the Secret is
therefore the supported way to rotate deliberately; these subcommands do exactly
that, against the right Secret, after saying what will break.

```bash
kubectl forgejo rotate oauth envoy-gateway
kubectl forgejo rotate forgejo-token automation
```

Both prompt for confirmation (`-y` skips it) and both **refuse to touch a Secret
that is not labelled `app.kubernetes.io/managed-by: forgejo-controller`**, so a
typo cannot destroy a hand-written one. Rotation is immediate and one-way: the
previous credential stops working the moment the controller writes the new one, so
every consumer has to be restarted or reloaded afterwards.

---

## Namespaces and several instances

Every forge CRD is namespaced, and the controller serves the whole cluster: one
controller can manage several Forgejo instances, and a resource may live in a
different namespace from the instance it belongs to. Which instance that is, is
recorded on the resource itself (`status.forgejoRef`, decided once from
`spec.forgejoRef` or the instance marked `spec.default`). The plugin reads it
from there and never guesses from where things happen to sit.

- **`status` and `tree` span every namespace** unless `-n` names one. They do
  not fall back to the kubeconfig's current namespace the way `kubectl get`
  does, because the resources of one instance need not share a namespace, and a
  view of half of them would look complete. Only a caller who may not list
  across namespaces gets the kubeconfig's namespace instead, with a warning
  saying so.
- **`tree` draws one tree per instance.** A resource hangs from the instance it
  is bound to. Organisations, teams and repositories are looked up within that
  instance, and Users within the resource's namespace, which is where the
  controller resolves them too, and only if the User is bound to the same
  instance. So two instances can use the same names, whether they live in two
  namespaces or side by side in one. A reference to a CR that belongs to the
  other instance is listed under `(external)`, and so is a repository whose
  `ownerRef` names an organisation in another namespace: the controller looks
  for the owner in the repository's own namespace only. When `-n` leaves an
  instance out, its resources still group under it, marked `not in this
  listing`; an instance that is missing from a listing that would include it is
  marked `does not exist`. A resource no instance can be named for, with
  several instances and none marked default, sits under `(no Forgejo)`.
- **`status` adds `NAMESPACE` and `FORGEJO` columns** once the listing spans
  more than one namespace or instance.
- **`describe`, `oidc` and `rotate` act on one resource**, and find it alike. An
  explicit `-n` is binding. Otherwise they look in the kubeconfig's namespace,
  then across the cluster, and take the resource if the name is unique there; a
  name in several namespaces asks for `-n`. `oidc` and `rotate` also accept the
  `kind/name` form, such as `oauthapp/grafana`.
- **`-A` and `-n` together are rejected** rather than one silently winning.

```console
$ kubectl forgejo tree
RESOURCE                                   NAMESPACE   DETAIL                                     PHASE
Forgejo/default                            forgejo-a   http://forgejo-http.forgejo-a.svc.clust…   Ready
├─ Organization/platform                   forgejo-a   public                                     Ready
│  └─ Repository/app                       forgejo-a   public                                     Ready
└─ Organization/shared-a                   apps        public                                     Ready
Forgejo/default                            forgejo-b   http://forgejo-http.forgejo-b.svc.clust…   Ready
└─ Organization/platform                   forgejo-b   public                                     Ready
   └─ Repository/app                       forgejo-b   public                                     Ready
```

A Secret a resource names without a namespace is looked up in the resource's
own namespace, as the controller looks it up.

## RBAC

Read-only for everything except `rotate`, which deletes one Secret:

```yaml
rules:
  - apiGroups: ["forgejo.metapatrol.com"]
    resources: ["*"]
    verbs: ["get", "list"]
  - apiGroups: [""]
    resources: ["secrets"]
    verbs: ["get"]            # add "delete" only for rotate
```

A caller without one of these still gets a useful answer: `status`, `tree` and
`get all` name the kinds they could not list in one warning and render the
rest, and a caller whose RBAC ends at a namespace gets that namespace.
