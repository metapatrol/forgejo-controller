# Namespaced resource model

**Status:** design, not implemented. Targets a hard fork with a new name, a new
API group and new binaries — see [Open questions](#open-questions). Backwards
compatibility with the `metapatrol.local/v1alpha1` CRDs is explicitly not a goal.

## What changes, and why

Today every CRD is cluster-scoped and every Secret resolves in the operator's own
namespace, read from `OPERATOR_NAMESPACE`. That single rule is the source of most
of the friction:

- Anyone who wants to declare an Actions secret needs write access to the
  operator's namespace, which is effectively cluster-admin.
- The `Platform` CR sits nowhere near the Forgejo instance it describes.
- The shared `clients.Store` holds exactly one client with a `ready` flag. Nothing
  enforces the singleton it assumes — two `Platform` CRs both reconcile, both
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

forge-system/     the operator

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
| `Forgejo` | `Platform` | — (the instance itself) |
| `User` | `PlatformUser` | username |
| `Organization` | `ForgeOrganization` | org name |
| `Team` | `ForgeTeam` | org + team |
| `Membership` | `TeamMember` | org + team + user |
| `Repository` | `ForgeRepository` | owner + name |
| `Webhook` | `ForgeWebhook` | target + URL |
| `ActionSecret` | `ForgeActionSecret` | scope + name |
| `ActionVariable` | `ForgeActionVariable` | scope + name |
| `OAuthApplication` | `ForgeOAuthApplication` | app name |

The `Forge` prefix goes because the API group carries the domain now —
`organizations.forge.<domain>`, not `ForgeOrganization`. This follows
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
namespace may bind.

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

`status.attached` reports how many objects are bound, the way a `Gateway` reports
`attachedRoutes`.

## Claims

Two objects in different namespaces can describe the same Forgejo object — org
names are instance-global, and nothing stops `games/Organization/games` and
`sandbox/Organization/games` from both existing. Ownership is decided by a claim.

### Claim key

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

- A **field index** on the claim key, so finding candidates is not a cluster-wide
  `List` on every reconcile.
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

## What this does not buy

Stated plainly, so the trade is visible:

`Organization` and `Team` touch no Secret. For them, namespacing buys only RBAC
placement — "this namespace may declare orgs" — and pays for it with the full
claim machinery, because org names are instance-global. That is worth it if a
team is meant to keep its org, teams and repositories in one place. It is pure
cost if in practice one administrator declares everything.

The decision therefore rests on whether namespaces are actually going to be
handed out, not on the shape of the API.

## Open questions

- **Name, API group, binary names.** Candidates so far: `forge` / `forged` /
  `kubectl forge`, `forgekeeper`. Not settled. The group must be a real domain,
  not `metapatrol.local`.
- **Per-organization restriction in `allowedFrom`.** Letting a `Forgejo` say
  which orgs a namespace may claim would turn claim conflicts from the routine
  mechanism into a backstop for overlapping selectors and same-namespace
  duplicates. Additive — can wait for the requirement.
- **`Repository.ownerRef` may name a `User`**, so the namespace-to-organization
  mapping is not total. Harmless under claims, but it means the namespace cannot
  be used as an implicit owner.
