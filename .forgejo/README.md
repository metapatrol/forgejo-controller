# CI

Three workflows, split by what triggers them. The Woodpecker pipeline this
replaces was one file with a `when:` clause on every step; Forgejo Actions
triggers per workflow, so the split follows the triggers.

| workflow | runs on | does |
|---|---|---|
| `ci.yml` | pushes to any branch but main, and pull requests | secret scan, lint, unit tests, generated-file drift, chart lint, render and docs |
| `main.yml` | pushes to main | the checks again, then images from the commit, then semantic-release |
| `release.yml` | a `v*` tag, and `workflow_dispatch` | validate the tag, test, tagged images, the Forgejo release, binaries, both charts, docs rebuild |

## Ordering

Jobs are staged rather than all started at once. The rule is that a cheap check
gates an expensive one, so a commit that fails the cheap check never pays for
the expensive one.

    ci.yml       secret-scan ─┐
                 lint ────────┴─> test, generated, helm

    main.yml     config, secret-scan, lint ─> verify ─> image-platformd
                                                        image-platformctl
                                                        semantic-release

    release.yml  validate ─> test ─> image-platformd  ─┬─> notes ─┬─> binaries ─┬─> docs
                                     image-platformctl ┘          └─> chart ────┘

`test`, `generated` and `helm` each `go install` a toolchain before they do
anything — controller-gen, helm and helm-docs — which is most of the minutes in
`ci.yml`. `secret-scan` and `lint` do not, so they go first.

In `release.yml` nothing is published until both images are pushed. `notes`
creates the Forgejo release, and a release that exists for a version whose
image does not is worse than no release: the tag is public and the fix has to
be a new version. `binaries` and `chart` follow `notes` because both attach
assets, so the release has to exist first.

The cost of staging is a round trip — a branch with a lint error *and* a test
failure surfaces the lint error first, and the test failure only once that is
fixed. That is the trade taken deliberately.

## How a release actually happens

Not through the tag. Forgejo raises **no push event for a tag created with an
access token**, so `on: push: tags` never fires for the tag semantic-release
makes. `release.yml` is therefore asked for directly: `.releaserc.json` runs
`.forgejo/trigger-release.sh` from semantic-release's `successCmd`, which posts to
`/actions/workflows/release.yml/dispatches`. `successCmd` runs only when a
version was actually released, so a push that warrants no release triggers
nothing.

`on: push: tags` is kept for tags pushed by hand, which do raise the event.

The release commit no longer carries `[skip ci]`. The jobs in `main.yml` opt
out individually instead — `if: !startsWith(github.event.head_commit.message,
'chore: release v')` — so the push still arrives and can be seen in the run
list rather than vanishing.

## Before the first run

**The runner label.** Every job says `runs-on: docker`. That is a *label*, not
an image — if this instance's runners are registered under a different label,
nothing picks these up and the workflows sit queued, which looks like a broken
queue rather than a typo.

**The runner's default image.** No job overrides `container:`, so every job
runs in whatever image that label defaults to and installs its own tools. The
alternative — pinning `golang:1.25-alpine` the way the Woodpecker steps did —
is faster, because the toolchain is already there, but breaks every JavaScript
action: those images ship no node, and `actions/checkout` needs one.

The jobs assume the default image has `apt-get`. Podman, `jq`, `curl` and `tar`
are installed that way when they are missing.

**Fully qualified base images.** `FROM golang:1.25-alpine` does not build here.
podman refuses to resolve a short name unless `/etc/containers/registries.conf`
declares `unqualified-search-registries`, and this runner does not:

    Error: creating build container: short-name "golang:1.25-alpine" did not
    resolve to an alias and no unqualified-search registries are defined

Docker guesses Docker Hub; podman will not guess, and under Woodpecker the
question never arose because the step named an image and the engine resolved
it. So every `FROM` names its registry, and the toolchain image names zot:
`zot.metapatrol.local/library/golang:1.25-alpine`. That keeps the pull off
Docker Hub and its rate limit, and zot serves the manifest without a login, so
nothing has to authenticate before the build starts.

The image jobs build with `--tls-verify=false`, as they already push and log in
with it: pulling the base image from zot is a request to this instance, whose
private CA the runner does not carry. Without it the build fails at the `FROM`
with `x509: certificate signed by unknown authority`.

`gcr.io/distroless/static:nonroot` stays as it is — zot holds no distroless,
and gcr.io imposes no comparable limit.

Note that `ci/zot-pullthrough-migration` rewrites these to
`zot.metapatrol.local/docker.io/library/...`. That prefix returns a plain 404
on this instance: zot's layout here is `library/...`, not `docker.io/library/...`.
Merging that branch as it stands would reintroduce the failure with a
different message.

This one hides easily from a test: pull the image by its full name first, and
the short name in the `FROM` then resolves against local storage. A smoke test
that did exactly that reported the build working while the real job failed on
it, for six rounds.

**Secrets and variables.** Four values, at repository or organisation level.
Two are not sensitive and belong in variables rather than secrets — a registry
hostname and a username are not credentials, and keeping them readable makes a
misconfiguration visible instead of invisible.

| name | kind | value | needed by |
|---|---|---|---|
| `ZOT_URL` | variable | the registry, e.g. `https://zot.metapatrol.local` | the image jobs, `release.chart` |
| `ZOT_USERNAME` | variable | registry login | the same |
| `ZOT_TOKEN` | secret | registry password or token | the same |
| `AUTOMATION_TOKEN` | secret | Forgejo access token | `main.semantic-release`, `release.notes`, `release.binaries`, `release.chart`, `release.docs` |

Setting them on the `platform` organisation covers this repository and every
other one migrated the same way.

`AUTOMATION_TOKEN` is used for several things, so it needs the scopes for all
of them: creating releases and uploading assets (`write:repository`), the
generic package registry (`write:package`), pushing the changelog commit and
version tag semantic-release makes (repository write over HTTPS — which also
means branch protection on `main`, if any, has to permit it), and dispatching
workflows.

The package-registry upload in `release.binaries` is reported and skipped
rather than failing the release: the binaries are attached as release assets,
which need only repository write, so the release is complete either way. The
Woodpecker step this replaces failed the whole release there.

If that upload answers `HTTP 401`, check the token's scopes second and its
*name* first. **Nothing in these workflows may be called `FORGEJO_TOKEN`.** The
runner injects a variable of that name holding its own ephemeral token, whose
user is `forgejo-actions` and whose reach is the repository running the
workflow, and it wins over a job env of the same name. Requests then go out as
the bot: writing to this repository still succeeds, so a release looks
complete, while the package upload and the cross-repository docs dispatch do
not — and both fail in ways that read as a scope problem.

That is what the 401 was. `platform/documentation` hit the same collision from
the other side: its sync authenticated fine as `forgejo-actions` and saw three
public repositories instead of the five it needed, so the site failed to build
on dead links for a week.

## What differs from the Woodpecker pipeline

**Path filters are gone.** Woodpecker filtered per step — `lint` and `test`
only on `**/*.go`, `crd-check` only on `api/v1alpha1/**`. Actions filters paths
per *workflow*, so filtering per job is not expressible. Every check now runs
on every push. They are cheap, and a check that silently does not run is worse
than one that runs needlessly.

**The cross-compile and the platformd image are one job.** `cmd/platformd/update.go`
carries `//go:embed all:embedded`, and the Dockerfile's `COPY . .` picks up
whatever `cmd/platformd/embedded/` holds at build time. In Woodpecker the
cross-compile was a separate step that left its output in a shared workspace.
Actions jobs do not share one, so `image-platformd` runs the Makefile's
`build-platformctl-all generate-manifest embed-binaries verify-manifest` chain
itself. Splitting it would mean passing the binaries as artefacts — more moving
parts for a build that takes a minute.

**The secret scan is gitleaks now.** The Woodpecker one was three hand-written
patterns and could not have gone green: `BEGIN.*PRIVATE` matched the line it
was written on, because the pattern list sat in `.woodpecker.yml` and the scan
included it; and `password\s*=` matched
`forgejoCfg.Password = creds.password` in `internal/clients/clients.go`, which
reads a Kubernetes Secret at runtime and is the correct handling rather than a
leak.

gitleaks flags neither, and knows the actual shapes of provider tokens rather
than guessing from the word before the `=`. The version is pinned in the
Makefile next to the other tools, and `make secret-scan` runs exactly what
`ci.yml` runs.

It scans the **working tree**, not the history. A leak in an old commit would
otherwise turn every run red until the history is rewritten — a decision to
take once, not a gate on unrelated work. `make secret-scan-history` runs the
full-history scan when you want that audit; on this repository it currently
comes back clean.

**`make integration-test` still is not run.** It wants `INTEGRATION=true` plus
live Forgejo and Woodpecker credentials, so on a runner it would either skip
quietly or fail for want of configuration. Woodpecker did not run it either.

**The docs rebuild dispatches Forgejo, not Woodpecker.** The old step looked the
repository up in Woodpecker's API and posted a pipeline. `release.docs` posts to
`platform/documentation`'s `docs.yml` dispatch endpoint instead — a workflow
that exists for exactly this, so renaming it there breaks the call here. A
failure is reported and does not fail the release, as `failure: ignore` did:
docs one rebuild behind are not worth failing a release over.

## Woodpecker

`.woodpecker.yml` is gone. Deactivating this repository in Woodpecker is a
separate step and has to be done there — without it, Woodpecker keeps taking
pushes and reports a repository whose configuration has vanished, which reads
like a broken pipeline rather than a retired one.

The old pipeline is in the history if it is ever needed:

    git show <commit>^:.woodpecker.yml

## Layout

    .forgejo/
      README.md             this file
      trigger-release.sh    starts release.yml for the tag semantic-release made
      workflows/            ci.yml, main.yml, release.yml

Forgejo reads `workflows/` and, were there any, `actions/`. Anything else under
`.forgejo/` is inert as far as the forge is concerned, which is why the script
sits here: it is CI and nothing else, so it belongs with the CI.

It is a file rather than an inline command because `.releaserc.json` calls it
from semantic-release's `successCmd` — not a workflow step, so it has no
`${{ }}` and no `run:` block to live in.

There is no `hack/` any more. It held three things and now holds none: a
hand-written `secret-scan.sh`, replaced by gitleaks; a `check-workflows.sh`
that asserted every job has a `runs-on`, dropped because no workflow ran it and
it guarded against a mistake made once; and an empty `boilerplate.go.txt`
passed to `controller-gen` as `object:headerFile=`. With the file empty,
generating with and without that flag produces byte-identical output — verified
against the pinned v0.20.1 — so the flag went with it.

    make secret-scan           # the working tree, what ci.yml runs
    make secret-scan-history   # the full history, for an audit

## Reading what a job did

This instance's API has no endpoint for job logs, so a job's own output is only
reachable in the browser. The API answers other questions:

    GET /api/v1/repos/platform/platform-operator/actions/runs      # runs and status
    GET /api/v1/repos/platform/platform-operator/actions/tasks     # tasks per run
