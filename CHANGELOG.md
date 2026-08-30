# [0.1.0](http://forgejo-http.forgejo.svc.cluster.local:3000/platform/forge-operator/compare/v0.0.0...v0.1.0) (2026-08-30)


* chore!: rename the binaries, charts and images onto the `forge` root ([d444846](http://forgejo-http.forgejo.svc.cluster.local:3000/platform/forge-operator/commit/d444846859c689f1335071c497bef3c8182d44bc))
* chore!: start the version history at 0 ([83dd6db](http://forgejo-http.forgejo.svc.cluster.local:3000/platform/forge-operator/commit/83dd6db19fa245fc28aa9fdeddfe34f76834d670))
* feat!: rename the kinds onto the forge vocabulary ([ad96d94](http://forgejo-http.forgejo.svc.cluster.local:3000/platform/forge-operator/commit/ad96d94d42eede298d0bd635a81e002f558b9126))


### Bug Fixes

* register the validating webhooks against the group that actually exists ([a48003a](http://forgejo-http.forgejo.svc.cluster.local:3000/platform/forge-operator/commit/a48003abb126ac4b3fc8f8ca5b11546089b0c5f8))


### BREAKING CHANGES

* the published chart version goes from 5.0.0 to 0.0.0. Nothing
consumes it yet, but a Helm repository that has seen both will not offer the
lower one as an upgrade.

Neither half of that is optional, and both were checked against
semantic-release 25.0.9 rather than assumed.

Without a tag:

    No git tag version found on branch main
    There is no previous release, the next release version is 1.0.0

— it starts at 1.0.0, and the release notes get no lower bound either, so the
first changelog would have been all 212 inherited commits under the new name.

With the tag seeded and the default rules, the four commits since it analysed as
`major release` and landed on 1.0.0. SemVer says a breaking change on 0.x bumps
the minor; semantic-release does not implement that and maps BREAKING CHANGE to
major at any version. So commit-analyzer now carries

    "releaseRules": [{"breaking": true, "release": "minor"}]

which yields 0.1.0, with 13 lines of notes instead of 212 commits. The custom
rule is evaluated ahead of the preset's and anything it does not match still
falls through, so feat and fix keep their meaning.

That override has an expiry date and docs/design/hard-fork.md says so: it has to
go on the way to 1.0.0, or breaking changes quietly stay minor forever.

CHANGELOG.md is reset to a stub that says where the earlier releases live. It
had been rewritten by the module-path substitution into forge-operator URLs for
commits released under the old name, which made every link in it a claim this
project never made.

Also here, because they were version claims too: the chart READMEs regenerate at
0.0.0, and the plugin install example pointed at a v4.9.0 asset under the new
binary name — a URL that has never existed.

node_modules/ and package-lock.json are gitignored. The release job runs
`npm install --no-save` in the workspace, which otherwise leaves 400-odd
packages in the tree for gitleaks to scan.
* every CRD, every manifest and every REST path changes. The
group stays metapatrol.local/v1alpha1 for now — it moves with the scope change,
which is design work rather than a rename.

Renamed with it: the OAuth scope defaults (`platform:private:read` becomes
`forge:private:read`), the admin claim value, and the annotation prefix
`platform.metapatrol.local/` — which was a third convention next to
`<kind>.metapatrol.local/finalizer` and `metapatrol.local/<kind>-cleanup`. Those
two remain inconsistent with each other; unifying them changes finalizer names
and belongs with the claim work, not here.

Five things the substitution got wrong and that are fixed rather than shipped:

  - `TeamMember -> Membership` hit the gitea SDK: `AddTeamMember` and
    `RemoveTeamMember` are its method names, not ours.

  - `Forgejo` pluralises to `forgejoes`. The resource path is spelled out.

  - The kind registry collapsed: `platformuser -> user` landed on an alias that
    was already there, leaving `{"user", "user", "users"}`. init() already
    registers the Kind, its lowercase form and the plural, so the alias lists now
    carry only the genuine short forms, and Forgejo's legacy `platform` alias is
    gone.

  - Naming the Forgejo CR local `forgejo` shadowed the adapter package of the
    same name, so `forgejo.Config` resolved to the variable. The CR local is
    `instance` throughout.

  - Two test fixtures referenced the Forgejo organisation `platform` inside
    longer strings and were rewritten while the assertions were not, so the
    arguments and expectations had drifted apart.

Sample names derived from that organisation — alice-platform, platform-developers,
platform-my-service — are left alone. The org really is called platform, and
renaming them would make the samples internally inconsistent.

Two stale claims are corrected while the surrounding lines were being touched:
the plugin still said fourteen kinds, which the Woodpecker removal took to ten,
and the snapshot comment still described the phase fallback that went with
CIGlobalSecret.
* the chart is named forged and published under a new name, the
images are zot.metapatrol.local/images/platform/{forged,forgectl}, and the
plugin is invoked as `kubectl forge`. A cluster running platformd needs the old
HelmRelease removed, not upgraded — the chart name is part of the release
identity.

Three things the mechanical substitution did not cover:

  - The metric names carried an underscore the earlier sed did not match, so
    platform_operator_{build_info,managed_objects,auth_errors_total} become
    forge_operator_*. The dashboard JSON is renamed with them.

  - kubectl-forge's invocation test asserted the bare string "platform" as the
    name kubectl strips the prefix down to. It now asserts "forge", and the
    standalone-invocation case uses forge-inspect.

  - docs/design/namespaced-resource-model.md described a fact about the *old*
    operator — that it labels generated Secrets `managed-by: platform-operator`
    and nothing collects them. The rename made that sentence false, so it is
    restored. The label is evidence for why the new operator needs
    ownerReferences; renaming it erases the evidence.

The API group is still metapatrol.local/v1alpha1 and the kinds are unchanged.
Both move together with the scope change, which is not a rename.

# Changelog

forge-operator starts its own version history at 0.0.0. The releases before it
belong to platform-operator, the project this was forked from — they are in that
repository's changelog and in this one's git history, not here.

While the version is 0.x the API is not stable, and a breaking change bumps the
minor rather than the major. See `docs/design/hard-fork.md`.
