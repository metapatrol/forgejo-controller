# Hard fork

**Status:** planned, not started. Companion to
[the namespaced resource model](./namespaced-resource-model.md), which describes
the API the fork exists to ship.

The current API cannot get there incrementally. The group changes, every kind is
renamed, every kind changes scope, and the binding model is new. That is not a
`v1alpha2` — nothing survives conversion. Backwards compatibility is explicitly
not a goal, so the honest form is a new name, new binaries and a new chart.

## Naming

### The constraint that governs it

"Forgejo" is a registered trademark, held via Codeberg e.V. The usual shape of
such policies is that *nominative* use is fine — "for Forgejo",
"Forgejo-compatible" — while a product name of the form `Forgejo-Something` is
not, because it implies official standing. **Read their policy before
committing to a name**; what is recorded here is the direction, not the wording.

Practical consequence: `forgejo-operator` is out. What remains is the category.
A *forge* is a generic term — GitHub, GitLab, Gitea and Forgejo are all forges —
and no one holds a claim on it. The API vocabulary already committed to it.

### Candidates

**`forge` / `forged` / `kubectl forge`** — the plainest option, and the current
front-runner. `forged` is a genuine daemon name rather than a pun: past
participle and `d`-suffix at once, and "your Forgejo instance, forged from
manifests" is the function, not a slogan. It harmonises with the API group
carrying the domain (`organizations.forge.<domain>`), so the kinds lose their
redundant `Forge` prefix for free.

**`forgekeeper`** — a *keeper* maintains something continuously, which describes
the operating mode rather than only the domain. The daemon becomes
`forgekeeperd`, one syllable too many.

Rejected, with reasons, so they are not revisited:

- **`anvil`** — the best metaphor in the field, and unusable. Foundry's `anvil`
  is an everyday command for the same audience, plus anvil.works. Fighting for
  search results you cannot win.
- **`billet`** — the stock fed into a forge, so the metaphor even gets the
  direction of data flow right. Too obscure, and it has a second meaning.
- **`smithy`** — AWS's IDL. **`crucible`** — Atlassian's code review tool.
  **`flux`** — literally a smithing term, and already the GitOps controller
  deploying this.
- **`swage`** — a die that forces stock into the same profile repeatedly, which
  is exactly a reconcile loop. One letter from "sewage".
- **`forgewright`** — a coined compound with a free namespace, proposed while the
  goal was still assumed to be a distributed product. Withdrawn: it optimises for
  brand defence and category positioning, neither of which applies to something
  that is not being sold.

### Also to be decided

The API group must be a real domain, not `metapatrol.local`. The kind names are
settled — see the table in the resource-model document.

## What carries over

**The git history.** A hard fork does not have to mean an empty repository. The
commit messages in this one carry reasoning that exists nowhere else, and the
break is expressible as a single commit on top. The only argument for discarding
it would be wanting the Woodpecker era out of the log, and that era is
documentation rather than ballast — `7af2fe4` explains why an entire integration
was removed, which is the kind of thing a future reader will want.

**The adapter layer.** `internal/adapters/forgejo` is independent of how the CRDs
are shaped.

**The REST API and the kubectl plugin**, both of which need their kind registries
rewritten but not their structure. The plugin gets more important, not less: it
is what absorbs the ambiguity of generic kind names like `User` and `Team`.

## What does not

The CRDs, the controllers' binding and claim logic, `clients.Store` (one client
plus a `ready` flag becomes a per-instance map), and every use of
`OperatorNamespace()`.

## Migrating a live cluster

Old and new CRDs are different API groups, so they coexist without conflict. The
sequence that matters is about controllers, not resources:

1. **Scale the old operator to zero first.** Two controllers reconciling the same
   Forgejo instance is mostly harmless while the desired state agrees — but their
   `deletionPolicy` paths are not something to run concurrently, and a
   disagreement resolves as a write loop against the live instance.
2. Install the new operator and apply the translated manifests. Every object is
   adopted rather than created: the controllers find the Forgejo objects already
   present and reconcile them into place.
3. Verify, then delete the old CRs, then the old CRDs.

Step 3 is the one with a trap, and it is the same one the Woodpecker removal hit:
**a CR whose finalizer outlives its controller hangs in `Terminating` forever**,
and blocks its CRD from being deleted with it. Delete the old CRs while the old
operator can still be scaled back up, or be prepared to strip finalizers by hand.

Two classes of leftover survive this on their own and need deleting explicitly,
because nothing is responsible for them:

- **CRDs.** Helm never deletes them. The `crds/` directory is install-and-upgrade
  only, and Flux's `crds: CreateReplace` policy creates and replaces but has no
  delete. Removing a CRD from a chart is a no-op for a cluster that already has
  it.
- **Secrets the old operator generated.** They carry a `managed-by` label and no
  `ownerReferences`, so garbage collection never sees them. See
  [Ownership and cleanup](./namespaced-resource-model.md#ownership-and-cleanup) —
  the new operator should not repeat this.
