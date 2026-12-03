# Namespaced resource model

**Status:** implemented in forge-operator (now forgejo-controller) 0.2.0. This is the design record, kept
for its reasons; the [CRD reference](../crd-reference.md) describes the API as it is.
It was written for the hard fork from platform-operator, whose cluster-scoped
`metapatrol.local/v1alpha1` API it replaced; backwards compatibility with that was
explicitly not a goal.

## What changes, and why

Today every CRD is cluster-scoped and every Secret resolves in the controller's own
namespace, read from `OPERATOR_NAMESPACE`. That single rule is the source of most
of the friction:

- Anyone who wants to declare an Actions secret needs write access to the
  controller's namespace, which is effectively cluster-admin.
- The `Forgejo` CR sits nowhere near the Forgejo instance it describes.
- The shared `clients.Store` holds exactly one client with a `ready` flag. Nothing
  enforces the singleton it assumes — two `Forgejo` CRs both reconcile, both
  report `Ready`, and every other controller talks to whichever refreshed last.

The new model makes every kind namespaced and replaces that rule with one that is
both simpler and stricter:

> **Every Secret reference resolves in the referring object's own namespace.**

There is exactly one deliberate exception, described under
[Secrets](#secrets).

## Namespace layout

The instance and everything that authenticates against it live together. What a
team owns lives with the team.

```
forgejo/          Forgejo instance: StatefulSet, Service, ConfigMap, admin Secret
                  Forgejo/forgejo          — the binding, next to what it binds to
                  User/automation          — its token Secret lands here

forge-system/     the controller

games/            Organization/games
                  Team/games-automation
                  Membership/games-automation-automation
                  Repository/apex-frontier
                  ActionSecret/registry-credentials
```

`Forgejo` being namespaced is the load-bearing decision. A cluster-scoped
instance CR needs a `{namespace, name}` reference to its credentials, and that
hands everyone who may create one the ability to read any Secret in the cluster —
the same escalation `ClusterIssuer` has in cert-manager. Co-locating the CR with
the instance makes the reference name-only, and `OperatorNamespace()` disappears
from the codebase entirely.

## Kinds

| Kind | Was | Natural key in Forgejo |
| --- | --- | --- |
| `Forgejo` | `Forgejo` | — (the instance itself) |
| `User` | `User` | username |
| `Organization` | `Organization` | org name |
| `Team` | `Team` | org + team |
| `Membership` | `Membership` | org + team + user |
| `Repository` | `Repository` | owner + name |
| `Webhook` | `Webhook` | target + URL |
| `ActionSecret` | `ActionSecret` | scope + name |
| `ActionVariable` | `ActionVariable` | scope + name |
| `OAuthApplication` | `OAuthApplication` | app name |
| `BranchProtection` | repository + rule name |

The `Forge` prefix goes because the API group carries the domain now —
`organizations.forge.<domain>`, not `Organization`. This follows
cert-manager (`certificates.cert-manager.io`, not `CertManagerCertificate`)
rather than the operator-prefix convention.

The cost is that `User`, `Team` and `Organization` are generic names for
cluster-visible kinds. Discoverability is handled by the kubectl plugin and by
`shortNames`, not by re-prefixing.

## Binding

A namespaced object in `games/` has to say which Forgejo it belongs to. Making
every manifest carry a `forgejoRef` is noise in the common case of a single
instance, so the reference is optional and resolves against a default.

```yaml
kind: Forgejo
metadata: {name: forgejo, namespace: forgejo}
spec:
  default: true
  url: http://forgejo-http.forgejo.svc.cluster.local:3000
  credentialsSecretRef: {name: forgejo-admin, key: password}
```

```yaml
kind: Organization
metadata: {name: games, namespace: games}
spec:
  displayName: Games          # no forgejoRef — binds to the default
```

At most one `Forgejo` in the cluster may set `spec.default`. This cannot be
enforced by the API server for a namespaced resource without an admission
webhook, so the controller enforces it: with more than one default, every
default-marked `Forgejo` goes to a `Conflict` condition naming the others, and
none of them serves as the default. Failing closed matters here — silently
picking one would bind objects to an arbitrary instance.

### Resolution is durable, not lazy

Implemented, including both edges: no default and no ref is refused, and two
defaults are refused with both named — on the resources that cannot bind *and*
on the instances that disagree.

The binding is resolved **once**, when the object is first reconciled, and
recorded in `status.forgejoRef`. Every reconcile after that uses the recorded
value.

```go
// Resolve once. A default that changes later must not silently re-target
// objects that are already bound — that would create the org on a second
// instance and orphan the first.
if obj.Status.ForgejoRef == nil {
    ref, err := r.resolveBinding(ctx, &obj)   // spec.forgejoRef, else the default
    if err != nil {
        return r.setCondition(ctx, &obj, "Unbound", err.Error())
    }
    obj.Status.ForgejoRef = ref
}
```

This is the lesson from `StorageClass`: the `DefaultStorageClass` admission
plugin writes the resolved class into the PVC at creation, so flipping the
default later does not re-bind existing volumes. We get the same property
without an admission webhook by recording it in status instead of spec.

Three rules follow:

- `spec.forgejoRef`, when set, wins and is authoritative.
- A `spec.forgejoRef` that contradicts an already-recorded `status.forgejoRef`
  is a `Conflict` condition, not a migration. Rebinding an existing object to a
  different instance is a destructive operation and needs a human.
- No `spec.forgejoRef` and no default is an `Unbound` condition, not an error.
  GitOps applies manifests in arbitrary order; the object simply waits for the
  `Forgejo` to appear.

`status.forgejoRef` should be a printer column. Which instance an object is bound
to is the first thing anyone debugging will want to see.

## allowedFrom

`Forgejo` declares which namespaces may bind to it. **Absent means open** — any
namespace may bind. Implemented; the instance's own namespace is always allowed,
because someone who can edit the Forgejo can point it anywhere and locking out
the resources beside it protects nothing.

```yaml
spec:
  allowedFrom:
    namespaceSelector:
      matchLabels: {forge.<domain>/attach: "true"}
```

This deliberately inverts the Gateway API default, where `allowedRoutes` permits
only the Gateway's own namespace. The assumption being encoded is that the
cluster admin and the forge admin are the same person, which is true for a
self-hosted instance and false the moment it is not. Anyone tightening this is
changing that assumption, not just a default.

`status.attached` reports how many resources are bound, the way a `Gateway`
reports `attachedRoutes`, and is a printer column. It is nine cached lists per
Forgejo reconcile — no API calls, since the client reads from the informer cache.
A counter maintained by each controller would be cheaper and would drift the
first time a path that binds or unbinds forgot to move it.

## Claims

Two objects in different namespaces can describe the same Forgejo object — org
names are instance-global, and nothing stops `games/Organization/games` and
`sandbox/Organization/games` from both existing. Ownership is decided by a claim.

### Claim key

Implemented for all nine kinds, in two shapes.

Seven of them manage one Forgejo object each, and claim it outright.

`ActionSecret` and `ActionVariable` fan a set of entries across a set of scopes,
so they hold one claim per (scope, entry name) pair. Two of them may overlap in
part — the same secret name in one shared organisation while differing everywhere
else — and each writes the pairs it holds rather than standing aside entirely.
A resource that skipped anything reports `Error` and names each pair and its
owner, because `Ready` would claim it wrote what it did not.

Identity is the natural key from the [Kinds](#kinds) table, prefixed with the
bound instance. `Webhook` is the loose one: Forgejo permits several hooks with
the same URL on one repository, so the URL is not a true unique key. It is still
the right *claim* granularity — two objects that both manage "the hook to X"
should conflict.

### The winner is a pure function

Not a race for a claim field. Every reconcile computes the same answer from the
same set, so concurrent reconciles agree without coordination.

```go
// (creationTimestamp, namespace, name). The timestamp alone is not enough:
// its resolution is one second, and Flux applies a whole kustomization within
// one. Without the tiebreak the winner flickers.
sort.Slice(c, func(i, j int) bool {
    if !c[i].CreationTimestamp.Equal(&c[j].CreationTimestamp) {
        return c[i].CreationTimestamp.Before(&c[j].CreationTimestamp)
    }
    if c[i].Namespace != c[j].Namespace {
        return c[i].Namespace < c[j].Namespace
    }
    return c[i].Name < c[j].Name
})
```

A useful consequence: **a winner keeps winning until it is deleted.** The
candidate set only grows with newer timestamps, so ownership never transfers
away from a live object. Deletion is the only transfer, which makes it the only
case that needs a test.

Two mechanical pieces:

- Finding the candidates. This lists the kind and filters in Go rather than using
  a field index: controller-runtime reads from the informer cache, so the `List`
  costs no API call, and an index would save the filtering rather than a round
  trip. It is worth adding when the filtering starts to show.
- A **fan-out watch**: any change to an object enqueues every object sharing its
  claim key. Without it the runner-up never learns that the winner is gone.

### The finalizer rule

This is where the design becomes destructive if implemented carelessly.

**A loser must not carry a finalizer.** If it does, and someone tidies up the
duplicate manifest, its deletion path runs and deletes the real organization —
the one that belongs to the winner. "I removed a redundant manifest" becomes "I
deleted the production org".

```go
if !isWinner {
    // Finalizer off first, condition second. And never add one before the
    // claim is won.
    controllerutil.RemoveFinalizer(&obj, finalizer)
    setCondition(&obj, "Conflict", fmt.Sprintf("claimed by %s/%s", w.Namespace, w.Name))
    return ctrl.Result{}, r.Update(ctx, &obj)
}
```

A loser touches Forgejo not at all — no read, no ensure, nothing. Reconcile
order is therefore: resolve binding, evaluate claim, *then* add the finalizer,
*then* work.

## Secrets

Every Secret reference resolves in the referring object's own namespace. There is
no `namespace` field on any input reference, which is what removes the escalation
class entirely.

The one exception is an output, not an input: `OAuthApplication` writes its
generated credential into a namespace it names, because the consumer lives
elsewhere — the Envoy Gateway OIDC credential belongs next to the
`SecurityPolicy`, not next to the CR. A narrow, declared cross-namespace **write**
is far easier to justify than a general read, and it stays the only one.

## Ownership and cleanup

Objects the controller creates must carry `ownerReferences` back to the CR that
caused them, so that Kubernetes garbage collection removes them when the CR
goes.

The forked controller does this now; the one it was forked from did not. It labels generated Secrets with
`app.kubernetes.io/managed-by: platform-operator` and nothing else, which is
descriptive but has no effect — a label does not make anything collect. That is
why `automation-woodpecker-token` outlived the integration that created it by
three months: the code that deleted it was removed together with the adapter,
and no other mechanism was ever responsible.

The exception is the same one as under [Secrets](#secrets), for the same reason
inverted: cross-namespace owner references are disallowed by Kubernetes, so a
Secret that `OAuthApplication` writes into another namespace cannot be owned by
the CR. That one needs explicit deletion in the finalizer, and it is worth a
comment saying why it is the only place that does.

## Alternatives considered

Recorded so the question is not reopened from scratch.

**Everything stays cluster-scoped, multi-instance via `forgejoRef` alone.**
Cheapest change, and it maps Forgejo's reality exactly: an org name is
instance-global, so one CR per object with no possibility of conflict. Rejected
because it keeps every Secret in the controller's namespace, which means declaring
an Actions secret requires write access there — effectively cluster-admin — and
because a cluster-scoped instance CR needs a `{namespace, name}` reference to its
credentials, which is a read-any-Secret escalation.

Its real cost is smaller than it looks, though: the price is name collisions
(`games-prod`, `games-staging` where Forgejo has `games` twice). If delegation
never happens, this remains the better design.

**Namespace *is* the instance: `Forgejo` namespaced, everything binds to the
`Forgejo` in its own namespace, no reference field at all.** Structurally the
cleanest option. Name collisions disappear, claim conflicts become impossible —
Kubernetes already guarantees one `Organization/games` per namespace, and a
namespace maps to exactly one instance — and Secrets are local by construction.
Rejected because delegation then works per *instance* rather than per
*organization*: whoever holds the namespace holds the whole Forgejo instance.
The chosen model gives up structural conflict-freedom to buy per-org delegation,
and pays for it with the claim machinery.

**Defaulting the binding through an admission webhook**, the way
`DefaultStorageClass` does. Same durability property as recording it in status,
and closer to the precedent. Rejected for the operational weight: serving TLS,
managing the certificate, and choosing a `failurePolicy` that is wrong either way
— `Fail` makes the controller a hard dependency of creating any CR, `Ignore`
silently admits unbound objects. Status-recording gets the property for free.

**A claim field written on first come.** Rejected because it is a race that needs
coordination and can be lost to a stale cache. A pure function of the observed
set needs neither.

## What this does not buy

Stated plainly, so the trade is visible:

`Organization` and `Team` touch no Secret. For them, namespacing buys only RBAC
placement — "this namespace may declare orgs" — and pays for it with the full
claim machinery, because org names are instance-global. That is worth it if a
team is meant to keep its org, teams and repositories in one place. It is pure
cost if in practice one administrator declares everything.

The decision therefore rests on whether namespaces are actually going to be
handed out, not on the shape of the API.

## Known asymmetry: Actions scopes

`organizationRef` and `repositoryRef` on an Actions scope are Forgejo names, so
they reach anything on the instance regardless of which namespace declares them —
which is what lets an `ActionSecret` in one namespace target an organisation whose
resource lives in another.

`userRef` is not. It resolves against a `User` in the referring resource's own
namespace and falls back to the value as a literal Forgejo username when there is
none. While everything was cluster-scoped, "no such User" meant unmanaged;
namespaced it can also mean "in another namespace", and the fallback then guesses.

It fails loudly in the ordinary case — the scope does not exist and Forgejo says
so — and is silently wrong only when a Forgejo account happens to share the
resource's name. Making it a `{name, namespace}` reference would close it. Nothing
uses it today, which is why it is recorded rather than changed.

## Open questions

- ~~The domain the API group hangs off.~~ Settled: the group is
  `forge.metapatrol.com`. `metapatrol.local` stays wherever it names a host —
  see [Hard fork](./hard-fork.md#settled).
- **Per-organization restriction in `allowedFrom`.** Letting a `Forgejo` say
  which orgs a namespace may claim would turn claim conflicts from the routine
  mechanism into a backstop for overlapping selectors and same-namespace
  duplicates. Additive — can wait for the requirement.
- **`Repository.ownerRef` may name a `User`**, so the namespace-to-organization
  mapping is not total. Harmless under claims, but it means the namespace cannot
  be used as an implicit owner.
