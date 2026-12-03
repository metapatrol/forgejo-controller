# Hard fork

**Status:** done — forge-operator is the result, renamed to forgejo-controller,
API group `forgejo.metapatrol.com`, in 0.17.0. The names below are the ones decided then. Kept as the record of the
naming, versioning and migration decisions. Companion to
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

### The name

**`forge-operator`**, everywhere:

| | |
| --- | --- |
| repository, project | `forge-operator` |
| daemon | `forge-operator` |
| kubectl plugin | `kubectl forge` |
| chart | `forge-operator` |
| image | `images/platform/forge-operator` |
| API group | `forge.metapatrol.com` |

*Operator* rather than *controller*: in Kubernetes vocabulary a controller is the
generic mechanism — the built-in ones are controllers too — while an operator is
specifically what this is, CRDs plus domain knowledge in a control loop.
This choice was reversed in 0.17.0: the project is now called forgejo-controller,
and its documentation calls it a controller.

One name at every position, which was the point of the exercise. It only became
possible once the REST API and `forgectl` went: the daemon was called `forged`
to pair with a `-ctl` binary, in the convention where a `d` and a `ctl` are two
halves of one thing. With no second half, the `d` distinguished the daemon from
nothing and cost a word. `forgekeeper` fails the same test from the other side —
its daemon would have been `forgekeeperd`.

Dropping `forged` also drops a reading nobody wanted: it means *counterfeited*,
which is unfortunate for something that manages identities and credentials.

The plugin keeps a name of its own because kubectl dictates it: the binary must
be `kubectl-forge` for `kubectl forge` to work.

The one real objection is that `forge` is generic — Laravel Forge, Autodesk
Forge, Minecraft Forge. That would be disqualifying for something being sold. It
is not here, because the two places the name actually carries weight qualify it
anyway: the API group carries the domain, and the repository carries both its
owner and the `-operator` suffix.

### Rejected

Listed with reasons so they are not revisited.

- **`forgekeeper`** — a *keeper* maintains something continuously, which
  describes the operating mode and not just the domain. Lost on the suffix
  problem above; the runner-up if `forge` ever proves too generic in practice.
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

### Settled

The API group is `forge.metapatrol.com`, and the kind names are in the
resource-model document's table.

`metapatrol.local` stays everywhere it names a host — Forgejo, zot, Grafana, and
the Go module path `forgejo.metapatrol.local/platform/forge-operator`. A group
and a hostname are not the same thing even when they share a suffix, and any
substitution across this tree has to tell them apart.

## Versioning

forge-operator starts at 0.0.0. The 42 tags the clone brought along belong to
platform-operator and are deleted; `v0.0.0` is seeded on the last commit before
the fork's own work so that semantic-release has a floor to count from.

That seed is not optional. Verified against semantic-release 25.0.9:

    No git tag version found on branch main
    There is no previous release, the next release version is 1.0.0

With no tag it starts at 1.0.0, and — worse — the release notes have no lower
bound, so the first changelog would be all 212 inherited commits under the new
name.

Seeding the tag is not enough on its own either. SemVer says a breaking change
on 0.x bumps the minor; semantic-release does not implement that rule and maps
`BREAKING CHANGE` to major whatever the current version is. With the tag seeded
and the default rules, the fork's first four commits analysed as `major release`
and landed on 1.0.0 — 0.x skipped entirely, on the very first release.

So `.releaserc.json` overrides it:

    ["@semantic-release/commit-analyzer", {
      "releaseRules": [{"breaking": true, "release": "minor"}]
    }]

which produces 0.1.0. The custom rule is evaluated before the preset's, and
everything it does not match still falls through to the defaults, so `feat` and
`fix` keep their usual meaning.

**Remove that override on the way to 1.0.0.** Once the API is declared stable a
breaking change has to bump the major again, and a rule that silently keeps
turning them into minors is worse than never having had one. It is the single
thing in the release configuration with an expiry date.

## What carries over

**The git history.** A hard fork does not have to mean an empty repository. The
commit messages in this one carry reasoning that exists nowhere else, and the
break is expressible as a single commit on top. The only argument for discarding
it would be wanting the Woodpecker era out of the log, and that era is
documentation rather than ballast — `7af2fe4` explains why an entire integration
was removed, which is the kind of thing a future reader will want.

**The adapter layer.** `internal/adapters/forgejo` is independent of how the CRDs
are shaped.

**The kubectl plugin**, which needs its kind registry rewritten but not its
structure. It gets more important, not less: it is what absorbs the ambiguity of
generic kind names like `User` and `Team`, and it is now the only client.

**Not** the REST API, the `forgectl` CLI or the self-update server. The
Kubernetes API is the operator's only surface — see
[Only one API](#only-one-api).

## Only one API

The operator is reached through the Kubernetes API and nothing else. The REST
API, its OpenAPI spec and generated types, the authentication that guarded it
(JWT, API keys, the config reloader), the `forgectl` CLI and the self-update
server it talked to are all gone.

The reason is not that they were broken. It is that a second surface over the
same resources has to be kept in step by hand: the REST API exposed eight of the
ten kinds, and nothing but discipline made that number move when a kind was
added. A custom resource is already an API — one with authentication, RBAC,
watch semantics, admission and a client everyone has installed.

The concrete cost was five direct dependencies and their transitive closure —
chi, kin-openapi, oapi-codegen's runtime, lestrrat-go/jwx and fsnotify.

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

## Keeping the chart and the binary together

A HelmRelease that reads the chart from a GitRepository with
`reconcileStrategy: Revision` upgrades on every commit, so the image has to move
with it. The chart derives the tag from the chart version — `0.6.0` from a
released chart, the twelve-character commit from a Git source — and two jobs
publish under that name:

- `main.yml` tags every ordinary commit's image with its short SHA.
- `release.yml` does the same for the release commit, which `main.yml` skips by
  design. Without that the cluster asks for an image nobody will ever build and
  quietly stays on the previous one.

Both halves have to move together. If either stops publishing the short tag, the
symptom is not an error — it is a Deployment in ImagePullBackOff behind a pod
that is still serving, which reads as healthy from every angle except the version
in the logs.
