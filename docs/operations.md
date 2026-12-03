# Operations

Running forgejo-controller day to day: how to tell it is healthy, what it
measures, what to do when something is stuck, and how to rotate what it
issued.

**Contents**

- [Health](#health)
- [Metrics](#metrics)
- [The Grafana dashboard](#the-grafana-dashboard)
- [Alerts](#alerts)
- [Logs](#logs)
- [Troubleshooting](#troubleshooting)
- [Rotating credentials](#rotating-credentials)
- [Drift](#drift)
- [Replicas and leader election](#replicas-and-leader-election)
- [Upgrades](#upgrades)

## Health

Every resource reports a `status.phase` — `Ready`, `Waiting` or `Error` — and,
when it is not `Ready`, the reason in `status.lastError`. The quickest view of
all of them:

```bash
kubectl forgejo status -A              # every resource, one table, last error inline
kubectl forgejo status -A --problems   # only what is not Ready
```

`Waiting` resolves itself: something the resource depends on is not there
yet. `Error` is retried with exponential backoff — 10 seconds, doubling, at
most every ten minutes — and the counter is in `status.retryCount`. A change
to the resource's spec is reconciled at once, whatever the backoff.

The controller's own Pod has liveness and readiness probes on `:8081`
(`/healthz`, `/readyz`).

## Metrics

The manager serves Prometheus metrics on `:8080` (`manager.metricsBindAddress`).
The chart always creates a Service for it and renders a `ServiceMonitor` when
`serviceMonitor.enabled` is set — off by default, because it needs the
Prometheus operator's CRDs and the apply fails outright without them. Most
Prometheus installations select ServiceMonitors by a label; set it in
`serviceMonitor.additionalLabels` (kube-prometheus-stack uses
`release: <its release name>`).

| Metric | What it answers |
|---|---|
| `forgejo_controller_resources{kind,phase}` | How many managed objects work. `phase="Error"` reports zero rather than disappearing when a kind recovers, so it can be alerted on |
| `forgejo_controller_managed_objects{kind}` | How many there are |
| `forgejo_controller_forgejo_requests_total{host,method,operation,code}` | Every call to a Forgejo API. `operation` is the path with owner, repository and name folded into `*`, so the series stay bounded |
| `forgejo_controller_forgejo_request_duration_seconds` | How long Forgejo takes to answer |
| `forgejo_controller_auth_errors_total{reason}` | 401s and 403s, counted where they happen |
| `forgejo_controller_build_info` | Version, commit, build time, Go version |

controller-runtime's own `controller_runtime_*` and `workqueue_*` families come
with it.

## The Grafana dashboard

A second chart ships a dashboard built on these metrics as a ConfigMap for
Grafana's dashboard sidecar:

```bash
helm upgrade --install forgejo-controller-grafana-dashboard \
  oci://ghcr.io/metapatrol/charts/forgejo-controller-grafana-dashboard \
  --namespace monitoring
```

It shows reconcile rate, errors and latency per controller, the work queues,
the Kubernetes and Forgejo API traffic, authentication errors, and resources by
phase. The labels the sidecar selects on are values of the chart — see its
[README](../charts/forgejo-controller-grafana-dashboard/README.md).

## Alerts

Two cover most of what goes wrong:

```yaml
- alert: ForgejoControllerResourcesInError
  expr: sum by (kind) (forgejo_controller_resources{phase="Error"}) > 0
  for: 15m
  annotations:
    summary: "{{ $value }} {{ $labels.kind }} resources in Error"
    description: "kubectl forgejo status -A --problems shows which, and why."

- alert: ForgejoControllerForgejoAuthErrors
  expr: sum(increase(forgejo_controller_auth_errors_total[15m])) > 0
  for: 15m
  annotations:
    summary: "forgejo-controller is being refused by Forgejo"
    description: "The admin credentials, or a user's stored password, no longer work."
```

## Logs

```bash
kubectl logs -n forge-system deploy/forgejo-controller -f
```

Logs are JSON by default (`logging.format: text` for reading by eye). The
first line names the version and commit. Every reconcile logs the resource's
kind, namespace and name, so one resource's history is a `grep` away.

## Troubleshooting

The message in `status.lastError` names the problem. The ones that come up:

**`no spec.forgejoRef and no Forgejo marked spec.default`** — nothing to bind
to. Mark one `Forgejo` as `spec.default: true`, or name one in
`spec.forgejoRef`.

**`… Forgejos claim spec.default (…): exactly one may`** — two instances are
marked default. Resources that name none refuse to guess; unmark one.

**`namespace "…" may not bind to Forgejo …: it does not match spec.allowedFrom.namespaceSelector`**
— the instance does not accept resources from this namespace. Label the
namespace, or widen the selector.

**`spec.forgejoRef names … but this resource is bound to …`** — a binding is
recorded once and never moved, so that changing the default cannot silently
redirect existing resources. To move a resource to another instance, delete it
and create it again (with `deletionPolicy: Retain`, nothing in Forgejo is
lost).

**`conflict: the same Forgejo object is already claimed by …`** — two resources
declare the same object, the same organization on the same instance for
example. The older keeps it. Delete the duplicate manifest; its deletion does
not touch the object, because the loser holds no finalizer.

**`the bound Forgejo has not reconciled yet`** — the `Forgejo` itself is not
`Ready`. Look at it first: its `status.lastError` usually names an unreachable
URL, an untrusted certificate or refused credentials.

**`key "password" not found in secret …`** — the credentials Secret stores its
values under other keys. Name them with `credentialsSecretRef.usernameKey` and
`.passwordKey`.

**`spec.forgejoToken requires spec.credentials.secretRef to be set`** —
Forgejo issues a user's tokens only to that user, with its password; there is
no admin shortcut. See the [FAQ](faq.md#why-does-a-user-token-need-the-users-password).

**A resource stays `Waiting`** — it names something that does not exist yet
or is not `Ready`: a Membership's User, a Repository's owner, a Team's
organization. `kubectl forgejo tree -A` shows references that point at nothing
in a separate *undeclared* branch.

When the message does not explain it, the controller's log for that resource
does, and the Forgejo request metrics show which API call failed with which
code.

## Rotating credentials

The controller treats a Secret it generated as the only copy of a credential and
reissues the credential when the Secret disappears. Deleting the Secret is
therefore the way to rotate:

```bash
kubectl forgejo rotate forgejo-token ci-bot       # a User's personal access token
kubectl forgejo rotate oauth grafana              # an OAuthApplication's client secret
```

Both refuse to touch a Secret the controller did not create. The old credential
stops working as soon as the new one is written, so restart or reload what
uses it.

The admin credentials the `Forgejo` resource reads are yours to rotate: change
the password or token in Forgejo, then update the Secret. The controller picks
up the change without a restart.

## Drift

A change made by hand in Forgejo is corrected the next time the resource is
reconciled — on any change to it, after a restart of the controller, and
periodically: Actions secrets and variables every 15 minutes, OAuth
applications every 30, everything else with controller-runtime's periodic
resync (ten hours by default).

A field a resource leaves out is, as a rule, left as Forgejo has it — units,
an organization's description, a repository's website. Lists a repository
declares are the exception: a deploy key in Forgejo that the manifest does not
name is removed, and so is a push mirror the resource itself created or
adopted. The [CRD reference](crd-reference.md) says
which applies to each field.

## Network policy

`networkPolicy.enabled` renders a NetworkPolicy for the controller Pod. On its own
it restricts **ingress** to the Pod's ports: `health` for the kubelet's probes,
`metrics` (from any source, or from `networkPolicy.metrics.from`), and
`webhook` when the admission webhooks are on. The webhook port admits any
source, because the API server calls it from an address that depends on the
distribution.

**Egress** is restricted only with `networkPolicy.egress.enabled`, and then
needs to know what the controller talks to:

```yaml
networkPolicy:
  enabled: true
  egress:
    enabled: true
    apiServer:
      cidrs: ["10.0.0.10/32"]   # the API server's own addresses
    to:
      - to:
          - namespaceSelector:
              matchLabels: {kubernetes.io/metadata.name: forgejo}
        ports:
          - {port: 3000, protocol: TCP}
```

DNS to CoreDNS in `kube-system` is admitted by default. The API server has to be
named by its own addresses: the `kubernetes` Service address is rewritten to
them before the policy is applied, so allowing the Service IP alone does not
let the controller through. The chart refuses to render egress without them.
Every Forgejo the controller manages has to be added under `to`, including one
outside the cluster. A controller that cannot reach a Forgejo shows it as
`Waiting` on that Forgejo resource and in its log.

## Replicas and leader election

One replica is enough: reconciles are short and the controller holds no state
between them. For a second replica during node maintenance, set
`manager.leaderElect: true` first — without it both would reconcile, and
write, at the same time.

## Upgrades

See [Installation → Upgrading](installation.md#upgrading). In short: apply the
new CRDs, then upgrade the chart, and read the changelog before a minor
version.
