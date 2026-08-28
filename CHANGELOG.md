# [5.0.0](http://forgejo-http.forgejo.svc.cluster.local:3000/platform/platform-operator/compare/v4.9.0...v5.0.0) (2026-08-28)


* feat!: remove the Woodpecker CI integration ([7af2fe4](http://forgejo-http.forgejo.svc.cluster.local:3000/platform/platform-operator/commit/7af2fe444e6eca4b44ab8c25b85638ae78485795))


### BREAKING CHANGES

* four CRDs are removed, along with two fields and a Secret the
operator used to provision. The CRD count drops from 14 to 10.

Removed CRDs:

  CIGlobalSecret, CIOrganizationSecret, CIRepositorySecret, CICronJob

Removed fields:

  Platform.spec.woodpecker          — was required; the Platform now configures
                                      Forgejo alone
  ForgeRepository.spec.ci           — Woodpecker repository activation
  PlatformUser.status.woodpeckerTokenSecretName

Also gone with it: the shared-admin-token workaround. Every service account used
to receive a copy of the Woodpecker admin token in <username>-woodpecker-token,
because Woodpecker exposes no per-user token API. That Secret is no longer
created, and the "Known Limitations" section documenting the hazard is no longer
needed.

The REST API loses /api/v1/ciorganizationsecrets and /api/v1/cirepositorysecrets
and their schemas; platformctl loses ciorgsecrets/cireposecrets from get and
describe; kubectl-platform loses the four kinds from its registry, tree and
status. Regenerating the OpenAPI types also renames the TeamMemberStatusPhase
constants from bare Ready/Error to the prefixed form the other four enums
already used — oapi-codegen only left them unprefixed while a colliding enum
existed.

kubectl-platform's phase fallback goes too: deriving a phase from the Synced
condition existed solely for CIGlobalSecret, the one kind without status.phase.
Every remaining kind has one, so the branch had no caller left.

go.mod drops go.woodpecker-ci.org/woodpecker/v3.

Migration, for a cluster that already runs this operator:

  1. Remove spec.woodpecker from the Platform CR and spec.ci from any
     ForgeRepository. Both are pruned on write, so a stale manifest is silently
     ignored rather than rejected — but it will confuse the next reader.
  2. Delete any CIGlobalSecret, CIOrganizationSecret, CIRepositorySecret and
     CICronJob resources, then the four CRDs. Helm never deletes CRDs, so
     upgrading the chart leaves both the definitions and the objects in place,
     unreconciled.
  3. Delete the orphaned <username>-woodpecker-token Secrets. The operator no
     longer creates them and no longer removes them when a PlatformUser goes.

# [4.9.0](http://forgejo-http.forgejo.svc.cluster.local:3000/platform/platform-operator/compare/v4.8.3...v4.9.0) (2026-08-28)


### Features

* add a kubectl-platform plugin for inspecting the operator's resources ([06efeb2](http://forgejo-http.forgejo.svc.cluster.local:3000/platform/platform-operator/commit/06efeb2c6d643f9b740c3e5a9849c8a76217e78b))

## [4.8.3](http://forgejo-http.forgejo.svc.cluster.local:3000/platform/platform-operator/compare/v4.8.2...v4.8.3) (2026-08-27)


### Bug Fixes

* pull the toolchain image through zot ([03f42fd](http://forgejo-http.forgejo.svc.cluster.local:3000/platform/platform-operator/commit/03f42fdd5b2545cf47434282a81ed6c68fced3b0)), closes [ci/zot-pullthrou#migration](http://forgejo-http.forgejo.svc.cluster.local:3000/ci/zot-pullthrou/issues/migration)

## [4.8.2](http://forgejo-http.forgejo.svc.cluster.local:3000/platform/platform-operator/compare/v4.8.1...v4.8.2) (2026-08-27)


### Bug Fixes

* stop calling our secret FORGEJO_TOKEN ([ee1b16f](http://forgejo-http.forgejo.svc.cluster.local:3000/platform/platform-operator/commit/ee1b16f2bdafa7c37a349583879532679cb04b35))

## [4.8.1](http://forgejo-http.forgejo.svc.cluster.local:3000/platform/platform-operator/compare/v4.8.0...v4.8.1) (2026-08-26)


### Bug Fixes

* pin golangci-lint to a release tag that exists ([2a9f617](http://forgejo-http.forgejo.svc.cluster.local:3000/platform/platform-operator/commit/2a9f617e50296ffd6e46c301c9788fc502d0e3b0))

# [4.8.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v4.7.0...v4.8.0) (2026-08-26)


### Bug Fixes

* rotate the Forgejo PAT when spec.forgejoToken.scopes changes ([08f5924](https://forgejo.metapatrol.local/platform/platform-operator/commit/08f5924fb2113c99c150cbada9ead56b36c057d4))


### Features

* own ForgeOAuthApplication through a PlatformUser via spec.ownerRef ([973b066](https://forgejo.metapatrol.local/platform/platform-operator/commit/973b066b582a6f6389a2b1cf7c893a68d44f109c)), closes [gitea#22779](https://forgejo.metapatrol.local/gitea/issues/22779) [gitea#38093](https://forgejo.metapatrol.local/gitea/issues/38093)

# [4.7.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v4.6.0...v4.7.0) (2026-08-25)


### Features

* remap and retarget the ForgeOAuthApplication credentials Secret ([eff387b](https://forgejo.metapatrol.local/platform/platform-operator/commit/eff387be5b85e48491acbf513fbf7d6aeabc9dab))

# [4.6.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v4.5.0...v4.6.0) (2026-08-25)


### Features

* manage Forgejo OAuth2 applications as ForgeOAuthApplication ([0d20652](https://forgejo.metapatrol.local/platform/platform-operator/commit/0d20652c4d94af943f2b95010344914789272b14))

# [4.5.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v4.4.0...v4.5.0) (2026-08-18)


### Features

* manage the Forgejo administrator flag from PlatformUser ([83cc8ad](https://forgejo.metapatrol.local/platform/platform-operator/commit/83cc8ad2d956f305760d796baa7a7031188d372f))

# [4.4.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v4.3.0...v4.4.0) (2026-08-17)


### Features

* manage the Forgejo Actions unit from ForgeRepository ([863319c](https://forgejo.metapatrol.local/platform/platform-operator/commit/863319c24c0ba90e01d262b6949168d434843ac0))

# [4.3.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v4.2.1...v4.3.0) (2026-08-17)


### Features

* manage Forgejo Actions secrets and variables ([c4a5682](https://forgejo.metapatrol.local/platform/platform-operator/commit/c4a5682ff77c9b7f04d197df86ff5aeece45ca63))

## [4.2.1](https://forgejo.metapatrol.local/platform/platform-operator/compare/v4.2.0...v4.2.1) (2026-05-18)


### Bug Fixes

* bound adapter HTTP requests, auto-refresh JWKS, drop stale README tag ([647a710](https://forgejo.metapatrol.local/platform/platform-operator/commit/647a710fed9f98630e26ed8853c1835d6a1d9842))
* **lint:** use type conversion for UserPAT list mapping ([4a02d99](https://forgejo.metapatrol.local/platform/platform-operator/commit/4a02d993d3a0360c065d6341a9987dc61649a6d7))

# [4.2.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v4.1.3...v4.2.0) (2026-05-17)


### Features

* provision Forgejo PAT per PlatformUser via spec.forgejoToken ([a9cb0d6](https://forgejo.metapatrol.local/platform/platform-operator/commit/a9cb0d616a18fdaab2b4e67750b3285d12d1054a))

## [4.1.3](https://forgejo.metapatrol.local/platform/platform-operator/compare/v4.1.2...v4.1.3) (2026-05-17)


### Bug Fixes

* clean error when EnsureTeam hits a missing Forgejo org ([2eab589](https://forgejo.metapatrol.local/platform/platform-operator/commit/2eab58988f48f875323709ed90e5bdc627209004))

## [4.1.2](https://forgejo.metapatrol.local/platform/platform-operator/compare/v4.1.1...v4.1.2) (2026-05-17)


### Bug Fixes

* conflict-free status updates + ForgeTeam watches ForgeOrganization ([b5399ce](https://forgejo.metapatrol.local/platform/platform-operator/commit/b5399ce055239a608dcf70db1959c692de8b8362))

## [4.1.1](https://forgejo.metapatrol.local/platform/platform-operator/compare/v4.1.0...v4.1.1) (2026-05-17)


### Bug Fixes

* faster TeamMember reconvergence + clearer Forgejo errors ([0ffcabf](https://forgejo.metapatrol.local/platform/platform-operator/commit/0ffcabfa14129f5b5cc1a23a5cc6bc438ea26ea3))

# [4.1.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v4.0.0...v4.1.0) (2026-05-17)


### Features

* support per-entry events on CIGlobalSecret ([77d6f7e](https://forgejo.metapatrol.local/platform/platform-operator/commit/77d6f7ed291da87b204b6af6c9993c9d869f0dae))

# [4.0.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v3.0.0...v4.0.0) (2026-05-17)


* fix!: TeamMember is the authoritative source for team membership ([5343f8c](https://forgejo.metapatrol.local/platform/platform-operator/commit/5343f8cf63feb8b0f3530fd64a5df89bac874943))


### BREAKING CHANGES

* ForgeTeam.spec.members and TeamMember.spec.role are removed.
TeamMember.spec.team is now required. Existing TeamMember CRs that omitted
spec.team must be updated before upgrading.

Co-Authored-By: Claude Opus 4.7 (1M context) <noreply@anthropic.com>

# [3.0.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v2.5.0...v3.0.0) (2026-05-17)


* refactor!: remove Zot registry integration ([20e2900](https://forgejo.metapatrol.local/platform/platform-operator/commit/20e290062ad24bfeb3ed9af91dadbb1a76882450))


### BREAKING CHANGES

* removes Platform.spec.registry, PlatformUser.status.registryKeyID
and PlatformUser.status.registrySecretName, the zot adapter package, and the
CIGlobalSecret PlatformUserField enum values "registryToken" and
"registrySecretName". Only "username" remains for spec.secrets[].valueFrom.platformUserRef.field.

Co-Authored-By: Claude Opus 4.7 (1M context) <noreply@anthropic.com>

# [2.5.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v2.4.0...v2.5.0) (2026-03-27)


### Bug Fixes

* resolve errcheck warnings in oauth.go (defer Body.Close) ([fdf931d](https://forgejo.metapatrol.local/platform/platform-operator/commit/fdf931dfe8935e880ba05b7233dcce57020b9522))


### Features

* provision Woodpecker token for service accounts via OAuth flow ([4ad9785](https://forgejo.metapatrol.local/platform/platform-operator/commit/4ad9785b280b3aef1660e7e95aa493274598b6e5)), closes [#166](https://forgejo.metapatrol.local/platform/platform-operator/issues/166)

# [2.4.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v2.3.0...v2.4.0) (2026-03-27)


### Features

* provision Woodpecker user for PlatformUser with serviceAccount=true ([e5d6af3](https://forgejo.metapatrol.local/platform/platform-operator/commit/e5d6af310268844d96c924aeb19c6ccd34dcd426)), closes [#164](https://forgejo.metapatrol.local/platform/platform-operator/issues/164)

# [2.3.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v2.2.4...v2.3.0) (2026-03-27)


### Features

* add spec.name to ForgeTeam for case-sensitive Forgejo team names ([d8a282e](https://forgejo.metapatrol.local/platform/platform-operator/commit/d8a282e5c49ee61a2ca31c0508aab37834c17aba)), closes [#162](https://forgejo.metapatrol.local/platform/platform-operator/issues/162)

## [2.2.4](https://forgejo.metapatrol.local/platform/platform-operator/compare/v2.2.3...v2.2.4) (2026-03-27)


### Bug Fixes

* handle EnsureTeam 'already exists' fallthrough without panicking ([65ccf55](https://forgejo.metapatrol.local/platform/platform-operator/commit/65ccf55f9669cfabf0348e3a5c39798164ef0830))

## [2.2.3](https://forgejo.metapatrol.local/platform/platform-operator/compare/v2.2.2...v2.2.3) (2026-03-27)


### Bug Fixes

* handle 'team already exists' as idempotent in EnsureTeam ([faf752a](https://forgejo.metapatrol.local/platform/platform-operator/commit/faf752a2c6748514d8933953e17eda4f6b0990b8))

## [2.2.2](https://forgejo.metapatrol.local/platform/platform-operator/compare/v2.2.1...v2.2.2) (2026-03-27)


### Bug Fixes

* support personal repos with ownerRef kind PlatformUser ([c7b93ca](https://forgejo.metapatrol.local/platform/platform-operator/commit/c7b93ca1d17eef79d4e967bff9baea36148a1f04))

## [2.2.1](https://forgejo.metapatrol.local/platform/platform-operator/compare/v2.2.0...v2.2.1) (2026-03-27)


### Bug Fixes

* add RBAC permissions for CICronJob + ForgeWebhook CRDs ([9325b52](https://forgejo.metapatrol.local/platform/platform-operator/commit/9325b52aaf29b508efa4adb923bd1e22d3dc347c)), closes [#119](https://forgejo.metapatrol.local/platform/platform-operator/issues/119)

# [2.2.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v2.1.0...v2.2.0) (2026-03-26)


### Bug Fixes

* use Waiting phase instead of silent requeue for missing dependencies ([#143](https://forgejo.metapatrol.local/platform/platform-operator/issues/143)) ([a4214a5](https://forgejo.metapatrol.local/platform/platform-operator/commit/a4214a5ac46732ac3d3c74f26cfd3629386fc5d4))


### Features

* add defaultBranch, autoInit, and topics to ForgeRepository ([#139](https://forgejo.metapatrol.local/platform/platform-operator/issues/139)) ([7ec3d6f](https://forgejo.metapatrol.local/platform/platform-operator/commit/7ec3d6f6dcab505bbfb51f2102465e8386cd6095))
* CICronJob CRD for Woodpecker cron pipelines ([#144](https://forgejo.metapatrol.local/platform/platform-operator/issues/144)) ([10967e1](https://forgejo.metapatrol.local/platform/platform-operator/commit/10967e129d38f7335db6c8e452692fdac623a751))
* configurable units and includesAllRepositories on ForgeTeam ([#142](https://forgejo.metapatrol.local/platform/platform-operator/issues/142)) ([20da3c4](https://forgejo.metapatrol.local/platform/platform-operator/commit/20da3c469311190d6587a3b6a9d7c5c9f30b639c))
* ForgeWebhook CRD for repository/org webhooks ([#145](https://forgejo.metapatrol.local/platform/platform-operator/issues/145)) ([c6be4cb](https://forgejo.metapatrol.local/platform/platform-operator/commit/c6be4cb4be5d545f7be320f03c6cf0207f425ecc))
* implement PlatformUser deletion in Forgejo ([#140](https://forgejo.metapatrol.local/platform/platform-operator/issues/140)) ([7c3488d](https://forgejo.metapatrol.local/platform/platform-operator/commit/7c3488db7d3a824fc8cbd00d9a831373922c7a53))
* store generated PlatformUser password in K8s Secret ([#141](https://forgejo.metapatrol.local/platform/platform-operator/issues/141)) ([73a31ae](https://forgejo.metapatrol.local/platform/platform-operator/commit/73a31aec720fe9264178a4d6a66596681faa3dac))
* support personal repos via ownerRef (User or Org) ([#138](https://forgejo.metapatrol.local/platform/platform-operator/issues/138)) ([43d5234](https://forgejo.metapatrol.local/platform/platform-operator/commit/43d5234036dc18c049be24186a4c69acc23027fc))

# [2.1.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v2.0.3...v2.1.0) (2026-03-26)


### Features

* auto-generate SSH keypair for service account PlatformUsers ([#136](https://forgejo.metapatrol.local/platform/platform-operator/issues/136)) ([4cd5726](https://forgejo.metapatrol.local/platform/platform-operator/commit/4cd5726847fabb92207bd9d3583f4002ae44fbbb))

## [2.0.3](https://forgejo.metapatrol.local/platform/platform-operator/compare/v2.0.2...v2.0.3) (2026-03-26)


### Bug Fixes

* graceful handling of Zot 405 and Woodpecker delete 404 ([743f53c](https://forgejo.metapatrol.local/platform/platform-operator/commit/743f53caf22f9494cbb97bb464bd9fdcc2e6c4e7))

## [2.0.2](https://forgejo.metapatrol.local/platform/platform-operator/compare/v2.0.1...v2.0.2) (2026-03-26)


### Bug Fixes

* CIGlobalSecret events + ForgeTeam missing units ([93f40d4](https://forgejo.metapatrol.local/platform/platform-operator/commit/93f40d4ed8beef367f7ff226104056f7cec670a0))
* use RepoLookup in RepoIDByName instead of RepoList ([ce84bf3](https://forgejo.metapatrol.local/platform/platform-operator/commit/ce84bf3504cbe24aaa58ada882b8f81ac805b22c))

## [2.0.1](https://forgejo.metapatrol.local/platform/platform-operator/compare/v2.0.0...v2.0.1) (2026-03-26)


### Bug Fixes

* use correct Woodpecker event name 'deployment' not 'deploy' ([85b533f](https://forgejo.metapatrol.local/platform/platform-operator/commit/85b533f371215072da6ffd55630a08d5683c6063))

# [2.0.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v1.2.3...v2.0.0) (2026-03-26)


### Bug Fixes

* pass events to Woodpecker secret API (422 no event specified) ([97bad9c](https://forgejo.metapatrol.local/platform/platform-operator/commit/97bad9cb3d5c44359404abfcf4e9f2abc6e8394f))


### Code Refactoring

* rename CRD fields to typed *Ref convention ([#125](https://forgejo.metapatrol.local/platform/platform-operator/issues/125)) ([40191e6](https://forgejo.metapatrol.local/platform/platform-operator/commit/40191e6fd0693cc6ead99195978a2660ea22b4a0))


### Features

* repo-level collaborators on ForgeRepository ([#124](https://forgejo.metapatrol.local/platform/platform-operator/issues/124)) ([e8d9b1b](https://forgejo.metapatrol.local/platform/platform-operator/commit/e8d9b1bf3cc1e16e11b1c001f82826ee2f218560))


### BREAKING CHANGES

* — all CRD specs, controllers, tests, samples,
docs, webhooks, and REST API handlers updated.
CRDs regenerated.

## [1.2.3](https://forgejo.metapatrol.local/platform/platform-operator/compare/v1.2.2...v1.2.3) (2026-03-26)


### Bug Fixes

* requeue after finalizer addition to ensure reconcile completes ([6bb4474](https://forgejo.metapatrol.local/platform/platform-operator/commit/6bb4474019425e5a38174f12877c9fe6a63fa387)), closes [#122](https://forgejo.metapatrol.local/platform/platform-operator/issues/122)

## [1.2.2](https://forgejo.metapatrol.local/platform/platform-operator/compare/v1.2.1...v1.2.2) (2026-03-26)


### Bug Fixes

* use RepoLookup before RepoPost to avoid race condition ([4865294](https://forgejo.metapatrol.local/platform/platform-operator/commit/48652946ed74b676d871cc1a871aa830fa1d3477))

## [1.2.1](https://forgejo.metapatrol.local/platform/platform-operator/compare/v1.2.0...v1.2.1) (2026-03-26)


### Bug Fixes

* prevent reconcile conflict loops with GenerationChangedPredicate ([98252ce](https://forgejo.metapatrol.local/platform/platform-operator/commit/98252ce0a2fc64c1720340d2b66e02ee839b34ca))

# [1.2.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v1.1.4...v1.2.0) (2026-03-26)


### Features

* add basic auth support for Forgejo connection ([edf7f5e](https://forgejo.metapatrol.local/platform/platform-operator/commit/edf7f5e67d4cb502a8dd6b0159d74dfe8fa8307b))

## [1.1.4](https://forgejo.metapatrol.local/platform/platform-operator/compare/v1.1.3...v1.1.4) (2026-03-26)


### Bug Fixes

* add platformusers and ciglobalsecrets to RBAC ClusterRole ([d0316d5](https://forgejo.metapatrol.local/platform/platform-operator/commit/d0316d53b5161b086be655a0fbcc9eed149df0db))

## [1.1.3](https://forgejo.metapatrol.local/platform/platform-operator/compare/v1.1.2...v1.1.3) (2026-03-26)


### Bug Fixes

* pass --disable-webhooks flag when webhook.enabled is false ([9b59fd7](https://forgejo.metapatrol.local/platform/platform-operator/commit/9b59fd7473b5242afe86afd3252dfe321acbf4cd))

## [1.1.2](https://forgejo.metapatrol.local/platform/platform-operator/compare/v1.1.1...v1.1.2) (2026-03-26)


### Bug Fixes

* strip v prefix from container image tags ([82f0aef](https://forgejo.metapatrol.local/platform/platform-operator/commit/82f0aefbd13bcecef635625f8bed1f3f0cf23b40))
* update CRD scope test path after chart rename to platformd ([4ee38b2](https://forgejo.metapatrol.local/platform/platform-operator/commit/4ee38b2a1f2d552d7430a19a0ed847bb9c56a0c4))

## [1.1.1](https://forgejo.metapatrol.local/platform/platform-operator/compare/v1.1.0...v1.1.1) (2026-03-26)


### Bug Fixes

* update CRD scope test path after chart rename to platformd ([d3769df](https://forgejo.metapatrol.local/platform/platform-operator/commit/d3769df8c48fad5a31c69710a69f8080a9e9be82))

# [1.1.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v1.0.0...v1.1.0) (2026-03-26)


### Bug Fixes

* add CIGlobalSecret CRD manifest to Helm chart ([#96](https://forgejo.metapatrol.local/platform/platform-operator/issues/96)) ([e4d548e](https://forgejo.metapatrol.local/platform/platform-operator/commit/e4d548e8e9b0afc23f1eecd628d0864701e4fd24))
* address errcheck lint findings in platformctl client + formatter ([92ac39b](https://forgejo.metapatrol.local/platform/platform-operator/commit/92ac39bfc483e88768298c87cdff3e42bfa1fb8b))
* align OCI paths with platform naming convention ([db6933b](https://forgejo.metapatrol.local/platform/platform-operator/commit/db6933bf5326546ae18f6cd84081020bf6d45d74))
* CIGlobalSecret scope in crd-reference.md Namespaced → Cluster ([b4fa1f0](https://forgejo.metapatrol.local/platform/platform-operator/commit/b4fa1f0dffef6f2999846e110dfb8cb0fece1608))
* CIGlobalSecret scope Namespaced → Cluster ([#96](https://forgejo.metapatrol.local/platform/platform-operator/issues/96)) ([5ec21a9](https://forgejo.metapatrol.local/platform/platform-operator/commit/5ec21a942f59f909a06d12613e924b0ee4ceb8a6))
* move VISION.md to docs/ ([#93](https://forgejo.metapatrol.local/platform/platform-operator/issues/93)) ([552800e](https://forgejo.metapatrol.local/platform/platform-operator/commit/552800ec0806022de5f9a53ddb95150238e6a836))
* resolve chi middleware ordering panic and add --disable-webhooks flag ([#108](https://forgejo.metapatrol.local/platform/platform-operator/issues/108)) ([9a7dfb9](https://forgejo.metapatrol.local/platform/platform-operator/commit/9a7dfb9d7c3bdac7122d06128b51fdb3cbfed8f9))


### Features

* auth middleware for platformd HTTP API ([#79](https://forgejo.metapatrol.local/platform/platform-operator/issues/79)) ([51741b1](https://forgejo.metapatrol.local/platform/platform-operator/commit/51741b1256c4ee9b1e7369940a70729ce4ccebb2))
* CIGlobalSecret CRD for Woodpecker global secrets ([#96](https://forgejo.metapatrol.local/platform/platform-operator/issues/96)) ([2f71eb4](https://forgejo.metapatrol.local/platform/platform-operator/commit/2f71eb473cff6d1307bbad9ddbb5f935d143b708))
* configurable log format flag --log-format (text/json) ([#70](https://forgejo.metapatrol.local/platform/platform-operator/issues/70)) ([aa8f467](https://forgejo.metapatrol.local/platform/platform-operator/commit/aa8f467f8fb97d376aab58dcf36e73bae433d40d))
* exponential backoff + lastError/retryCount status fields ([#43](https://forgejo.metapatrol.local/platform/platform-operator/issues/43)) ([1a756a2](https://forgejo.metapatrol.local/platform/platform-operator/commit/1a756a2a62376745b2a1ca54de2c9729db063152))
* finalizers + deletionPolicy for Forge resource cleanup ([#41](https://forgejo.metapatrol.local/platform/platform-operator/issues/41)) ([eed73ec](https://forgejo.metapatrol.local/platform/platform-operator/commit/eed73ec48e0bd431851da5e11ec59a4974e59f41))
* finalizers + deletionPolicy for TeamMember cleanup ([#42](https://forgejo.metapatrol.local/platform/platform-operator/issues/42)) ([84c05c5](https://forgejo.metapatrol.local/platform/platform-operator/commit/84c05c5adb6f11ea1dcc3866d843051a9f6769de))
* Grafana dashboard with controller-runtime metrics panels ([#44](https://forgejo.metapatrol.local/platform/platform-operator/issues/44)) ([c01a36a](https://forgejo.metapatrol.local/platform/platform-operator/commit/c01a36a6e82a5eea5113d6ffe5b6b6516482766c))
* HTTP API logging + Prometheus metrics middleware ([#45](https://forgejo.metapatrol.local/platform/platform-operator/issues/45)) ([b71a300](https://forgejo.metapatrol.local/platform/platform-operator/commit/b71a3004901f30c86083634c9431958ddf542244))
* internal/auth package with apikey + JWT + chain + hot-reload ([#78](https://forgejo.metapatrol.local/platform/platform-operator/issues/78)) ([9a5a3ba](https://forgejo.metapatrol.local/platform/platform-operator/commit/9a5a3ba510f7a7bbaeafc0fa27f9e0b49942fe90))
* platformctl auth — apikey + OAuth client credentials ([#80](https://forgejo.metapatrol.local/platform/platform-operator/issues/80)) ([3f9a753](https://forgejo.metapatrol.local/platform/platform-operator/commit/3f9a753ca8a8af545645a018e04cd53ceb70933d))
* platformctl describe subcommand ([#38](https://forgejo.metapatrol.local/platform/platform-operator/issues/38)) ([191e5e6](https://forgejo.metapatrol.local/platform/platform-operator/commit/191e5e6911601cf58a91207ad62832b4c69d8f2e))
* platformctl get subcommands + HTTP client ([#36](https://forgejo.metapatrol.local/platform/platform-operator/issues/36)) ([141ed67](https://forgejo.metapatrol.local/platform/platform-operator/commit/141ed677dd784ceae6a944a15f8a7eb2c5fa6344))
* platformctl status command ([#37](https://forgejo.metapatrol.local/platform/platform-operator/issues/37)) ([65681be](https://forgejo.metapatrol.local/platform/platform-operator/commit/65681beba292f6d0bf96d9f66f6621c1ccf26814))
* platformctl update — self-update from platformd server ([#82](https://forgejo.metapatrol.local/platform/platform-operator/issues/82)) ([9e83d8b](https://forgejo.metapatrol.local/platform/platform-operator/commit/9e83d8b7a57f26e408ac5b9a7e4dcc2f62ced787))
* Prometheus metrics — build info, managed objects, auth errors ([#87](https://forgejo.metapatrol.local/platform/platform-operator/issues/87)) ([614cf03](https://forgejo.metapatrol.local/platform/platform-operator/commit/614cf03be43b9be6619febb9b43882294ff087ea))
* self-update server — /update/manifest + /update/{platform} endpoints ([#81](https://forgejo.metapatrol.local/platform/platform-operator/issues/81)) ([d8618fe](https://forgejo.metapatrol.local/platform/platform-operator/commit/d8618fe1e654395f54bed7a950fa79602e6355cf))
* validating admission webhooks for Platform, ForgeRepository, TeamMember ([#47](https://forgejo.metapatrol.local/platform/platform-operator/issues/47)) ([9cf38be](https://forgejo.metapatrol.local/platform/platform-operator/commit/9cf38bebeb8c6e34fa8f91f761205f7a828ded5c))
* watch referenced Secrets in PlatformReconciler ([#59](https://forgejo.metapatrol.local/platform/platform-operator/issues/59)) ([28bd35f](https://forgejo.metapatrol.local/platform/platform-operator/commit/28bd35f7bc2b6f2cce0ff2ade7233e41df8de49d))
* Zot registry adapter + PlatformUser registry provisioning ([#94](https://forgejo.metapatrol.local/platform/platform-operator/issues/94)) ([4ba8eac](https://forgejo.metapatrol.local/platform/platform-operator/commit/4ba8eac55b94ca0de32c3bee50b9e411f1168170))

# [1.1.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v1.0.0...v1.1.0) (2026-03-26)


### Bug Fixes

* add CIGlobalSecret CRD manifest to Helm chart ([#96](https://forgejo.metapatrol.local/platform/platform-operator/issues/96)) ([e4d548e](https://forgejo.metapatrol.local/platform/platform-operator/commit/e4d548e8e9b0afc23f1eecd628d0864701e4fd24))
* address errcheck lint findings in platformctl client + formatter ([92ac39b](https://forgejo.metapatrol.local/platform/platform-operator/commit/92ac39bfc483e88768298c87cdff3e42bfa1fb8b))
* CIGlobalSecret scope in crd-reference.md Namespaced → Cluster ([b4fa1f0](https://forgejo.metapatrol.local/platform/platform-operator/commit/b4fa1f0dffef6f2999846e110dfb8cb0fece1608))
* CIGlobalSecret scope Namespaced → Cluster ([#96](https://forgejo.metapatrol.local/platform/platform-operator/issues/96)) ([5ec21a9](https://forgejo.metapatrol.local/platform/platform-operator/commit/5ec21a942f59f909a06d12613e924b0ee4ceb8a6))
* move VISION.md to docs/ ([#93](https://forgejo.metapatrol.local/platform/platform-operator/issues/93)) ([552800e](https://forgejo.metapatrol.local/platform/platform-operator/commit/552800ec0806022de5f9a53ddb95150238e6a836))
* resolve chi middleware ordering panic and add --disable-webhooks flag ([#108](https://forgejo.metapatrol.local/platform/platform-operator/issues/108)) ([9a7dfb9](https://forgejo.metapatrol.local/platform/platform-operator/commit/9a7dfb9d7c3bdac7122d06128b51fdb3cbfed8f9))


### Features

* auth middleware for platformd HTTP API ([#79](https://forgejo.metapatrol.local/platform/platform-operator/issues/79)) ([51741b1](https://forgejo.metapatrol.local/platform/platform-operator/commit/51741b1256c4ee9b1e7369940a70729ce4ccebb2))
* CIGlobalSecret CRD for Woodpecker global secrets ([#96](https://forgejo.metapatrol.local/platform/platform-operator/issues/96)) ([2f71eb4](https://forgejo.metapatrol.local/platform/platform-operator/commit/2f71eb473cff6d1307bbad9ddbb5f935d143b708))
* configurable log format flag --log-format (text/json) ([#70](https://forgejo.metapatrol.local/platform/platform-operator/issues/70)) ([aa8f467](https://forgejo.metapatrol.local/platform/platform-operator/commit/aa8f467f8fb97d376aab58dcf36e73bae433d40d))
* exponential backoff + lastError/retryCount status fields ([#43](https://forgejo.metapatrol.local/platform/platform-operator/issues/43)) ([1a756a2](https://forgejo.metapatrol.local/platform/platform-operator/commit/1a756a2a62376745b2a1ca54de2c9729db063152))
* finalizers + deletionPolicy for Forge resource cleanup ([#41](https://forgejo.metapatrol.local/platform/platform-operator/issues/41)) ([eed73ec](https://forgejo.metapatrol.local/platform/platform-operator/commit/eed73ec48e0bd431851da5e11ec59a4974e59f41))
* finalizers + deletionPolicy for TeamMember cleanup ([#42](https://forgejo.metapatrol.local/platform/platform-operator/issues/42)) ([84c05c5](https://forgejo.metapatrol.local/platform/platform-operator/commit/84c05c5adb6f11ea1dcc3866d843051a9f6769de))
* Grafana dashboard with controller-runtime metrics panels ([#44](https://forgejo.metapatrol.local/platform/platform-operator/issues/44)) ([c01a36a](https://forgejo.metapatrol.local/platform/platform-operator/commit/c01a36a6e82a5eea5113d6ffe5b6b6516482766c))
* HTTP API logging + Prometheus metrics middleware ([#45](https://forgejo.metapatrol.local/platform/platform-operator/issues/45)) ([b71a300](https://forgejo.metapatrol.local/platform/platform-operator/commit/b71a3004901f30c86083634c9431958ddf542244))
* internal/auth package with apikey + JWT + chain + hot-reload ([#78](https://forgejo.metapatrol.local/platform/platform-operator/issues/78)) ([9a5a3ba](https://forgejo.metapatrol.local/platform/platform-operator/commit/9a5a3ba510f7a7bbaeafc0fa27f9e0b49942fe90))
* platformctl auth — apikey + OAuth client credentials ([#80](https://forgejo.metapatrol.local/platform/platform-operator/issues/80)) ([3f9a753](https://forgejo.metapatrol.local/platform/platform-operator/commit/3f9a753ca8a8af545645a018e04cd53ceb70933d))
* platformctl describe subcommand ([#38](https://forgejo.metapatrol.local/platform/platform-operator/issues/38)) ([191e5e6](https://forgejo.metapatrol.local/platform/platform-operator/commit/191e5e6911601cf58a91207ad62832b4c69d8f2e))
* platformctl get subcommands + HTTP client ([#36](https://forgejo.metapatrol.local/platform/platform-operator/issues/36)) ([141ed67](https://forgejo.metapatrol.local/platform/platform-operator/commit/141ed677dd784ceae6a944a15f8a7eb2c5fa6344))
* platformctl status command ([#37](https://forgejo.metapatrol.local/platform/platform-operator/issues/37)) ([65681be](https://forgejo.metapatrol.local/platform/platform-operator/commit/65681beba292f6d0bf96d9f66f6621c1ccf26814))
* platformctl update — self-update from platformd server ([#82](https://forgejo.metapatrol.local/platform/platform-operator/issues/82)) ([9e83d8b](https://forgejo.metapatrol.local/platform/platform-operator/commit/9e83d8b7a57f26e408ac5b9a7e4dcc2f62ced787))
* Prometheus metrics — build info, managed objects, auth errors ([#87](https://forgejo.metapatrol.local/platform/platform-operator/issues/87)) ([614cf03](https://forgejo.metapatrol.local/platform/platform-operator/commit/614cf03be43b9be6619febb9b43882294ff087ea))
* self-update server — /update/manifest + /update/{platform} endpoints ([#81](https://forgejo.metapatrol.local/platform/platform-operator/issues/81)) ([d8618fe](https://forgejo.metapatrol.local/platform/platform-operator/commit/d8618fe1e654395f54bed7a950fa79602e6355cf))
* validating admission webhooks for Platform, ForgeRepository, TeamMember ([#47](https://forgejo.metapatrol.local/platform/platform-operator/issues/47)) ([9cf38be](https://forgejo.metapatrol.local/platform/platform-operator/commit/9cf38bebeb8c6e34fa8f91f761205f7a828ded5c))
* watch referenced Secrets in PlatformReconciler ([#59](https://forgejo.metapatrol.local/platform/platform-operator/issues/59)) ([28bd35f](https://forgejo.metapatrol.local/platform/platform-operator/commit/28bd35f7bc2b6f2cce0ff2ade7233e41df8de49d))
* Zot registry adapter + PlatformUser registry provisioning ([#94](https://forgejo.metapatrol.local/platform/platform-operator/issues/94)) ([4ba8eac](https://forgejo.metapatrol.local/platform/platform-operator/commit/4ba8eac55b94ca0de32c3bee50b9e411f1168170))

# [1.1.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v1.0.0...v1.1.0) (2026-03-19)


### Bug Fixes

* add CIGlobalSecret CRD manifest to Helm chart ([#96](https://forgejo.metapatrol.local/platform/platform-operator/issues/96)) ([e4d548e](https://forgejo.metapatrol.local/platform/platform-operator/commit/e4d548e8e9b0afc23f1eecd628d0864701e4fd24))
* address errcheck lint findings in platformctl client + formatter ([92ac39b](https://forgejo.metapatrol.local/platform/platform-operator/commit/92ac39bfc483e88768298c87cdff3e42bfa1fb8b))
* CIGlobalSecret scope in crd-reference.md Namespaced → Cluster ([b4fa1f0](https://forgejo.metapatrol.local/platform/platform-operator/commit/b4fa1f0dffef6f2999846e110dfb8cb0fece1608))
* CIGlobalSecret scope Namespaced → Cluster ([#96](https://forgejo.metapatrol.local/platform/platform-operator/issues/96)) ([5ec21a9](https://forgejo.metapatrol.local/platform/platform-operator/commit/5ec21a942f59f909a06d12613e924b0ee4ceb8a6))
* move VISION.md to docs/ ([#93](https://forgejo.metapatrol.local/platform/platform-operator/issues/93)) ([552800e](https://forgejo.metapatrol.local/platform/platform-operator/commit/552800ec0806022de5f9a53ddb95150238e6a836))


### Features

* auth middleware for platformd HTTP API ([#79](https://forgejo.metapatrol.local/platform/platform-operator/issues/79)) ([51741b1](https://forgejo.metapatrol.local/platform/platform-operator/commit/51741b1256c4ee9b1e7369940a70729ce4ccebb2))
* CIGlobalSecret CRD for Woodpecker global secrets ([#96](https://forgejo.metapatrol.local/platform/platform-operator/issues/96)) ([2f71eb4](https://forgejo.metapatrol.local/platform/platform-operator/commit/2f71eb473cff6d1307bbad9ddbb5f935d143b708))
* configurable log format flag --log-format (text/json) ([#70](https://forgejo.metapatrol.local/platform/platform-operator/issues/70)) ([aa8f467](https://forgejo.metapatrol.local/platform/platform-operator/commit/aa8f467f8fb97d376aab58dcf36e73bae433d40d))
* exponential backoff + lastError/retryCount status fields ([#43](https://forgejo.metapatrol.local/platform/platform-operator/issues/43)) ([1a756a2](https://forgejo.metapatrol.local/platform/platform-operator/commit/1a756a2a62376745b2a1ca54de2c9729db063152))
* finalizers + deletionPolicy for Forge resource cleanup ([#41](https://forgejo.metapatrol.local/platform/platform-operator/issues/41)) ([eed73ec](https://forgejo.metapatrol.local/platform/platform-operator/commit/eed73ec48e0bd431851da5e11ec59a4974e59f41))
* finalizers + deletionPolicy for TeamMember cleanup ([#42](https://forgejo.metapatrol.local/platform/platform-operator/issues/42)) ([84c05c5](https://forgejo.metapatrol.local/platform/platform-operator/commit/84c05c5adb6f11ea1dcc3866d843051a9f6769de))
* Grafana dashboard with controller-runtime metrics panels ([#44](https://forgejo.metapatrol.local/platform/platform-operator/issues/44)) ([c01a36a](https://forgejo.metapatrol.local/platform/platform-operator/commit/c01a36a6e82a5eea5113d6ffe5b6b6516482766c))
* HTTP API logging + Prometheus metrics middleware ([#45](https://forgejo.metapatrol.local/platform/platform-operator/issues/45)) ([b71a300](https://forgejo.metapatrol.local/platform/platform-operator/commit/b71a3004901f30c86083634c9431958ddf542244))
* internal/auth package with apikey + JWT + chain + hot-reload ([#78](https://forgejo.metapatrol.local/platform/platform-operator/issues/78)) ([9a5a3ba](https://forgejo.metapatrol.local/platform/platform-operator/commit/9a5a3ba510f7a7bbaeafc0fa27f9e0b49942fe90))
* platformctl auth — apikey + OAuth client credentials ([#80](https://forgejo.metapatrol.local/platform/platform-operator/issues/80)) ([3f9a753](https://forgejo.metapatrol.local/platform/platform-operator/commit/3f9a753ca8a8af545645a018e04cd53ceb70933d))
* platformctl describe subcommand ([#38](https://forgejo.metapatrol.local/platform/platform-operator/issues/38)) ([191e5e6](https://forgejo.metapatrol.local/platform/platform-operator/commit/191e5e6911601cf58a91207ad62832b4c69d8f2e))
* platformctl get subcommands + HTTP client ([#36](https://forgejo.metapatrol.local/platform/platform-operator/issues/36)) ([141ed67](https://forgejo.metapatrol.local/platform/platform-operator/commit/141ed677dd784ceae6a944a15f8a7eb2c5fa6344))
* platformctl status command ([#37](https://forgejo.metapatrol.local/platform/platform-operator/issues/37)) ([65681be](https://forgejo.metapatrol.local/platform/platform-operator/commit/65681beba292f6d0bf96d9f66f6621c1ccf26814))
* platformctl update — self-update from platformd server ([#82](https://forgejo.metapatrol.local/platform/platform-operator/issues/82)) ([9e83d8b](https://forgejo.metapatrol.local/platform/platform-operator/commit/9e83d8b7a57f26e408ac5b9a7e4dcc2f62ced787))
* Prometheus metrics — build info, managed objects, auth errors ([#87](https://forgejo.metapatrol.local/platform/platform-operator/issues/87)) ([614cf03](https://forgejo.metapatrol.local/platform/platform-operator/commit/614cf03be43b9be6619febb9b43882294ff087ea))
* self-update server — /update/manifest + /update/{platform} endpoints ([#81](https://forgejo.metapatrol.local/platform/platform-operator/issues/81)) ([d8618fe](https://forgejo.metapatrol.local/platform/platform-operator/commit/d8618fe1e654395f54bed7a950fa79602e6355cf))
* validating admission webhooks for Platform, ForgeRepository, TeamMember ([#47](https://forgejo.metapatrol.local/platform/platform-operator/issues/47)) ([9cf38be](https://forgejo.metapatrol.local/platform/platform-operator/commit/9cf38bebeb8c6e34fa8f91f761205f7a828ded5c))
* watch referenced Secrets in PlatformReconciler ([#59](https://forgejo.metapatrol.local/platform/platform-operator/issues/59)) ([28bd35f](https://forgejo.metapatrol.local/platform/platform-operator/commit/28bd35f7bc2b6f2cce0ff2ade7233e41df8de49d))
* Zot registry adapter + PlatformUser registry provisioning ([#94](https://forgejo.metapatrol.local/platform/platform-operator/issues/94)) ([4ba8eac](https://forgejo.metapatrol.local/platform/platform-operator/commit/4ba8eac55b94ca0de32c3bee50b9e411f1168170))

# [1.1.0](https://forgejo.metapatrol.local/platform/platform-operator/compare/v1.0.0...v1.1.0) (2026-03-15)


### Bug Fixes

* add CIGlobalSecret CRD manifest to Helm chart ([#96](https://forgejo.metapatrol.local/platform/platform-operator/issues/96)) ([e4d548e](https://forgejo.metapatrol.local/platform/platform-operator/commit/e4d548e8e9b0afc23f1eecd628d0864701e4fd24))
* address errcheck lint findings in platformctl client + formatter ([92ac39b](https://forgejo.metapatrol.local/platform/platform-operator/commit/92ac39bfc483e88768298c87cdff3e42bfa1fb8b))
* CIGlobalSecret scope in crd-reference.md Namespaced → Cluster ([b4fa1f0](https://forgejo.metapatrol.local/platform/platform-operator/commit/b4fa1f0dffef6f2999846e110dfb8cb0fece1608))
* CIGlobalSecret scope Namespaced → Cluster ([#96](https://forgejo.metapatrol.local/platform/platform-operator/issues/96)) ([5ec21a9](https://forgejo.metapatrol.local/platform/platform-operator/commit/5ec21a942f59f909a06d12613e924b0ee4ceb8a6))
* move VISION.md to docs/ ([#93](https://forgejo.metapatrol.local/platform/platform-operator/issues/93)) ([552800e](https://forgejo.metapatrol.local/platform/platform-operator/commit/552800ec0806022de5f9a53ddb95150238e6a836))


### Features

* auth middleware for platformd HTTP API ([#79](https://forgejo.metapatrol.local/platform/platform-operator/issues/79)) ([51741b1](https://forgejo.metapatrol.local/platform/platform-operator/commit/51741b1256c4ee9b1e7369940a70729ce4ccebb2))
* CIGlobalSecret CRD for Woodpecker global secrets ([#96](https://forgejo.metapatrol.local/platform/platform-operator/issues/96)) ([2f71eb4](https://forgejo.metapatrol.local/platform/platform-operator/commit/2f71eb473cff6d1307bbad9ddbb5f935d143b708))
* configurable log format flag --log-format (text/json) ([#70](https://forgejo.metapatrol.local/platform/platform-operator/issues/70)) ([aa8f467](https://forgejo.metapatrol.local/platform/platform-operator/commit/aa8f467f8fb97d376aab58dcf36e73bae433d40d))
* exponential backoff + lastError/retryCount status fields ([#43](https://forgejo.metapatrol.local/platform/platform-operator/issues/43)) ([1a756a2](https://forgejo.metapatrol.local/platform/platform-operator/commit/1a756a2a62376745b2a1ca54de2c9729db063152))
* finalizers + deletionPolicy for Forge resource cleanup ([#41](https://forgejo.metapatrol.local/platform/platform-operator/issues/41)) ([eed73ec](https://forgejo.metapatrol.local/platform/platform-operator/commit/eed73ec48e0bd431851da5e11ec59a4974e59f41))
* finalizers + deletionPolicy for TeamMember cleanup ([#42](https://forgejo.metapatrol.local/platform/platform-operator/issues/42)) ([84c05c5](https://forgejo.metapatrol.local/platform/platform-operator/commit/84c05c5adb6f11ea1dcc3866d843051a9f6769de))
* Grafana dashboard with controller-runtime metrics panels ([#44](https://forgejo.metapatrol.local/platform/platform-operator/issues/44)) ([c01a36a](https://forgejo.metapatrol.local/platform/platform-operator/commit/c01a36a6e82a5eea5113d6ffe5b6b6516482766c))
* HTTP API logging + Prometheus metrics middleware ([#45](https://forgejo.metapatrol.local/platform/platform-operator/issues/45)) ([b71a300](https://forgejo.metapatrol.local/platform/platform-operator/commit/b71a3004901f30c86083634c9431958ddf542244))
* internal/auth package with apikey + JWT + chain + hot-reload ([#78](https://forgejo.metapatrol.local/platform/platform-operator/issues/78)) ([9a5a3ba](https://forgejo.metapatrol.local/platform/platform-operator/commit/9a5a3ba510f7a7bbaeafc0fa27f9e0b49942fe90))
* platformctl auth — apikey + OAuth client credentials ([#80](https://forgejo.metapatrol.local/platform/platform-operator/issues/80)) ([3f9a753](https://forgejo.metapatrol.local/platform/platform-operator/commit/3f9a753ca8a8af545645a018e04cd53ceb70933d))
* platformctl describe subcommand ([#38](https://forgejo.metapatrol.local/platform/platform-operator/issues/38)) ([191e5e6](https://forgejo.metapatrol.local/platform/platform-operator/commit/191e5e6911601cf58a91207ad62832b4c69d8f2e))
* platformctl get subcommands + HTTP client ([#36](https://forgejo.metapatrol.local/platform/platform-operator/issues/36)) ([141ed67](https://forgejo.metapatrol.local/platform/platform-operator/commit/141ed677dd784ceae6a944a15f8a7eb2c5fa6344))
* platformctl status command ([#37](https://forgejo.metapatrol.local/platform/platform-operator/issues/37)) ([65681be](https://forgejo.metapatrol.local/platform/platform-operator/commit/65681beba292f6d0bf96d9f66f6621c1ccf26814))
* platformctl update — self-update from platformd server ([#82](https://forgejo.metapatrol.local/platform/platform-operator/issues/82)) ([9e83d8b](https://forgejo.metapatrol.local/platform/platform-operator/commit/9e83d8b7a57f26e408ac5b9a7e4dcc2f62ced787))
* Prometheus metrics — build info, managed objects, auth errors ([#87](https://forgejo.metapatrol.local/platform/platform-operator/issues/87)) ([614cf03](https://forgejo.metapatrol.local/platform/platform-operator/commit/614cf03be43b9be6619febb9b43882294ff087ea))
* self-update server — /update/manifest + /update/{platform} endpoints ([#81](https://forgejo.metapatrol.local/platform/platform-operator/issues/81)) ([d8618fe](https://forgejo.metapatrol.local/platform/platform-operator/commit/d8618fe1e654395f54bed7a950fa79602e6355cf))
* validating admission webhooks for Platform, ForgeRepository, TeamMember ([#47](https://forgejo.metapatrol.local/platform/platform-operator/issues/47)) ([9cf38be](https://forgejo.metapatrol.local/platform/platform-operator/commit/9cf38bebeb8c6e34fa8f91f761205f7a828ded5c))
* watch referenced Secrets in PlatformReconciler ([#59](https://forgejo.metapatrol.local/platform/platform-operator/issues/59)) ([28bd35f](https://forgejo.metapatrol.local/platform/platform-operator/commit/28bd35f7bc2b6f2cce0ff2ade7233e41df8de49d))
* Zot registry adapter + PlatformUser registry provisioning ([#94](https://forgejo.metapatrol.local/platform/platform-operator/issues/94)) ([4ba8eac](https://forgejo.metapatrol.local/platform/platform-operator/commit/4ba8eac55b94ca0de32c3bee50b9e411f1168170))

# 1.0.0 (2026-03-13)


### Bug Fixes

* add privileged flag for buildah containers ([4d6348e](https://forgejo.metapatrol.local/platform/platform-operator/commit/4d6348edf3efca9db8cf78c82632b6526ad0bd20))
* handle error returns in completion command ([ee4c81c](https://forgejo.metapatrol.local/platform/platform-operator/commit/ee4c81ce9147a95d5ca97a6ba1a1ea054d6f380f))
* set API group to metapatrol.local/v1alpha1 ([#1](https://forgejo.metapatrol.local/platform/platform-operator/issues/1)) ([a269fac](https://forgejo.metapatrol.local/platform/platform-operator/commit/a269fac0dc029e37579274d1efb389a009fbe2ac))
* update MetricsBindAddress to Metrics.BindAddress for controller-runtime v0.19 ([a50f250](https://forgejo.metapatrol.local/platform/platform-operator/commit/a50f250e1e8100350fd67b1000bd418321d414f5))
* upgrade golangci-lint to v2 for Go 1.25 compatibility ([9bc9615](https://forgejo.metapatrol.local/platform/platform-operator/commit/9bc96153e88203440af4ae5afccd31f57afdfde0))
* use valid golangci-lint v2.11 image tag ([244a1cb](https://forgejo.metapatrol.local/platform/platform-operator/commit/244a1cbb72def266c38432ade19a529ca225c635))
* use valid golangci-lint v2.11 image tag ([680ae34](https://forgejo.metapatrol.local/platform/platform-operator/commit/680ae3421275fa618d1fa1571fe8d06523429917))


### Features

* add Cobra CLI to platformctl with version, status, completion commands ([#3](https://forgejo.metapatrol.local/platform/platform-operator/issues/3)) ([903a4e9](https://forgejo.metapatrol.local/platform/platform-operator/commit/903a4e9d34a16a96676ed9486f8d8bf1260d0868))
* add controller stubs for all 7 CRD types ([f99bf75](https://forgejo.metapatrol.local/platform/platform-operator/commit/f99bf75fabe9feadcf5b57d08468b63ecce1375b))
* add CRD types and OpenAPI spec for all platform resources ([d33171a](https://forgejo.metapatrol.local/platform/platform-operator/commit/d33171ae4b107d95a8cd3869c03c93a9f7cb43dd))
* implement CIOrganizationSecret and CIRepositorySecret controllers ([c4bf1ff](https://forgejo.metapatrol.local/platform/platform-operator/commit/c4bf1ffd45447441a96659bf6801ad3227d58cca)), closes [#23](https://forgejo.metapatrol.local/platform/platform-operator/issues/23)
* implement ForgeOrganization and ForgeTeam controllers ([8d57eeb](https://forgejo.metapatrol.local/platform/platform-operator/commit/8d57eeb0de77d04b77679bc96fc9d58b660d1096)), closes [#20](https://forgejo.metapatrol.local/platform/platform-operator/issues/20)
* implement ForgeRepository controller ([d104e32](https://forgejo.metapatrol.local/platform/platform-operator/commit/d104e329b7ad9a7d0a53d33ddabfd4389e424d94)), closes [#21](https://forgejo.metapatrol.local/platform/platform-operator/issues/21)
* implement ForgeRepository controller ([9df725c](https://forgejo.metapatrol.local/platform/platform-operator/commit/9df725c25b84863aa3e39b29fe24e57ae38ae43c)), closes [#21](https://forgejo.metapatrol.local/platform/platform-operator/issues/21)
* implement list/get API handlers for all resources ([e2b725f](https://forgejo.metapatrol.local/platform/platform-operator/commit/e2b725f7db3eb025b24f614fc99c254f76cc69d0)), closes [#18](https://forgejo.metapatrol.local/platform/platform-operator/issues/18)
* implement Platform controller with shared client store ([d5d0b60](https://forgejo.metapatrol.local/platform/platform-operator/commit/d5d0b60cad5a7ff5f953eb25026cbd895736ec63)), closes [#19](https://forgejo.metapatrol.local/platform/platform-operator/issues/19)
* implement TeamMember controller with tests ([fb5c9d5](https://forgejo.metapatrol.local/platform/platform-operator/commit/fb5c9d5539feba4350798dbab54b7382e86afd47)), closes [#22](https://forgejo.metapatrol.local/platform/platform-operator/issues/22)
* initial platform-operator scaffold ([f84315f](https://forgejo.metapatrol.local/platform/platform-operator/commit/f84315f70e99251b11ce8cef48f784f5a8de8978))
* migrate from Kaniko to Buildah for OCI image builds ([0626a6d](https://forgejo.metapatrol.local/platform/platform-operator/commit/0626a6daaa09004bddacca988bfe0644a75d9d32))
* recycle adapters from forge-operator and team-operator ([0842cfc](https://forgejo.metapatrol.local/platform/platform-operator/commit/0842cfce3cbe4aed4d963fda6595bf07d11e8745))
* recycle adapters from forge-operator and team-operator ([d6df84c](https://forgejo.metapatrol.local/platform/platform-operator/commit/d6df84cfa49ce6ff03da87be1a8598d0c2559cc9))
* start HTTP API server with chi router and handler stubs ([421d674](https://forgejo.metapatrol.local/platform/platform-operator/commit/421d674f36d98de0cc0677b82faac7a4ab87fd71)), closes [#17](https://forgejo.metapatrol.local/platform/platform-operator/issues/17)
