## [0.17.4](https://github.com/metapatrol/forgejo-controller/compare/v0.17.3...v0.17.4) (2026-12-11)


### Bug Fixes

* **deps:** update go dependencies ([80893ed](https://github.com/metapatrol/forgejo-controller/commit/80893ed743a7c350fb930c67b0e9fd07da198609))

## [0.17.3](https://github.com/metapatrol/forgejo-controller/compare/v0.17.2...v0.17.3) (2026-12-04)


### Bug Fixes

* **user:** do not repeat the word credentials in the lost-Secret error ([b79c0fc](https://github.com/metapatrol/forgejo-controller/commit/b79c0fc83d1d258753b146f612bdaa7c242d3dee))
* **user:** settle a lost credentials Secret instead of guessing a password ([c149463](https://github.com/metapatrol/forgejo-controller/commit/c14946345af4d90f8f180df5c25a7a0db68a1048)), closes [#66](https://github.com/metapatrol/forgejo-controller/issues/66) [#66](https://github.com/metapatrol/forgejo-controller/issues/66) [#66](https://github.com/metapatrol/forgejo-controller/issues/66)

## [0.17.2](https://github.com/metapatrol/forgejo-controller/compare/v0.17.1...v0.17.2) (2026-12-04)


### Bug Fixes

* **controller:** stop the Forgejo hot loop, and reissue a deleted token ([e9edc44](https://github.com/metapatrol/forgejo-controller/commit/e9edc4455d9dc4b3332c8ff89c03c24aee93bf51))
* **kubectl-forgejo:** namespaces, error messages and completion ([e90a9ac](https://github.com/metapatrol/forgejo-controller/commit/e90a9ac49f85c68e7d8ccfadb9e0f02cc00f47e0))

## [0.17.1](https://github.com/metapatrol/forgejo-controller/compare/v0.17.0...v0.17.1) (2026-12-03)


### Bug Fixes

* **kubectl-forgejo:** group resources by the Forgejo they are bound to ([30631df](https://github.com/metapatrol/forgejo-controller/commit/30631dfe27016fe72e99c4d6fcd988505615e7ee))
* **kubectl-forgejo:** match a User only on the instance it is bound to ([d6e3687](https://github.com/metapatrol/forgejo-controller/commit/d6e3687e53af4f71e977a2800c48aacc6a95a199))

# [0.17.0](https://github.com/metapatrol/forgejo-controller/compare/v0.16.1...v0.17.0) (2026-12-02)


* feat!: rename the API group to forgejo.metapatrol.com ([f30f613](https://github.com/metapatrol/forgejo-controller/commit/f30f6133de7ce1b890ae719b8edf3cca3d81f743))
* feat!: rename the project to forgejo-controller ([f65aff7](https://github.com/metapatrol/forgejo-controller/commit/f65aff7128b2f0d7cf501f085aa6acef78854c5e))


### BREAKING CHANGES

* the API group is forgejo.metapatrol.com instead of
forge.metapatrol.com, and the kubectl plugin is kubectl forgejo. Every
resource has to be created again under the new group. Before an old one is
deleted, its Secrets have to lose their owner references, or Kubernetes
collects them with it. See "Upgrading" in docs/installation.md.
* the image, charts and binary are named forgejo-controller.
The metrics are forgejo_controller_*. Secrets are recognised by
app.kubernetes.io/managed-by: forgejo-controller only, so those labelled
forge-operator have to be relabelled while no controller runs. The leader
election Lease is forgejo-controller.metapatrol.com, so the old operator has
to be stopped before the new one starts. See "Upgrading" in
docs/installation.md.

## [0.16.1](https://github.com/metapatrol/forge-operator/compare/v0.16.0...v0.16.1) (2026-12-02)


### Bug Fixes

* **chart:** take the image tag from appVersion, not the chart version's suffix ([a6de5dd](https://github.com/metapatrol/forge-operator/commit/a6de5ddaa5d95182b9a1d871eeab86b23fa26f29))

# [0.16.0](https://github.com/metapatrol/forge-operator/compare/v0.15.0...v0.16.0) (2026-11-30)


### Features

* instance-wide (system) webhooks, and "*" for every event ([7c4a8cd](https://github.com/metapatrol/forge-operator/commit/7c4a8cd78f07e374e86b4654898746c1b6e0f7a9)), closes [#58](https://github.com/metapatrol/forge-operator/issues/58)

# [0.15.0](https://github.com/metapatrol/forge-operator/compare/v0.14.0...v0.15.0) (2026-11-30)


### Bug Fixes

* **deps:** update go dependencies to v0.37.3 ([3afde2e](https://github.com/metapatrol/forge-operator/commit/3afde2eb4b2366f0be519fe48957dbd31a1ba062))


### Features

* an optional NetworkPolicy for the operator Pod ([fb6530e](https://github.com/metapatrol/forge-operator/commit/fb6530ed107aa2a7e05aaf8dac7ae0ba76d4c4dd)), closes [#54](https://github.com/metapatrol/forge-operator/issues/54)

# [0.14.0](https://github.com/metapatrol/forge-operator/compare/v0.13.0...v0.14.0) (2026-11-21)


### Bug Fixes

* address a user-owned repository by the user's Forgejo name ([59f59af](https://github.com/metapatrol/forge-operator/commit/59f59af712ee0416644155f60342ed188579389f)), closes [#49](https://github.com/metapatrol/forge-operator/issues/49)
* **deps:** update go dependencies ([7552480](https://github.com/metapatrol/forge-operator/commit/75524801ae5668fa88cc11dfdcaae161db787ddc))


### Features

* name a repository in Forgejo apart from its resource (spec.name) ([5d2eeef](https://github.com/metapatrol/forge-operator/commit/5d2eeef89b58150ee4d514ff7478b78b8010b5db)), closes [#47](https://github.com/metapatrol/forge-operator/issues/47)

# [0.13.0](https://github.com/metapatrol/forge-operator/compare/v0.12.0...v0.13.0) (2026-11-07)


### Bug Fixes

* apply a new repository's settings when it is created ([840801d](https://github.com/metapatrol/forge-operator/commit/840801d37c0a4638065f880c5415a62e359766db)), closes [#43](https://github.com/metapatrol/forge-operator/issues/43)
* **deps:** update module sigs.k8s.io/controller-runtime to v0.25.2 ([6e1a3b5](https://github.com/metapatrol/forge-operator/commit/6e1a3b5bf8352270d93a9419e7d224a842c6de1d))


### Features

* declare how a pull request's branch is updated ([08e11a8](https://github.com/metapatrol/forge-operator/commit/08e11a8579c5c1327a1f919eb0698157ffd42ce0)), closes [#42](https://github.com/metapatrol/forge-operator/issues/42)

# [0.12.0](https://github.com/metapatrol/forge-operator/compare/v0.11.2...v0.12.0) (2026-10-05)


### Bug Fixes

* **chart:** make the admission webhooks work when enabled ([f8ea8f9](https://github.com/metapatrol/forge-operator/commit/f8ea8f92a9930fd474076474c862b64d00500ebb))
* **deps:** update go dependencies ([aa992e2](https://github.com/metapatrol/forge-operator/commit/aa992e22c4faa409683572c515867efee10a9477))
* **deps:** update module sigs.k8s.io/controller-runtime to v0.25.0 ([e3c7775](https://github.com/metapatrol/forge-operator/commit/e3c77750afa0e8bd4a6e5040c31ff1be7899ee2d))
* match push mirrors by address without the user part ([731e32c](https://github.com/metapatrol/forge-operator/commit/731e32cbd718a792cbdf3d9c2df3cb1816026dc6))
* write an OAuthApplication's Secret only if it wrote it ([e6bccfa](https://github.com/metapatrol/forge-operator/commit/e6bccfa563303966d61abfbfa5c3480ff63bf24a))


### Features

* push mirrors over SSH, with a branch filter, adopted without being replaced ([4d8e5a1](https://github.com/metapatrol/forge-operator/commit/4d8e5a1c52c930319d4c43531e5f0041a6666ffb)), closes [#27](https://github.com/metapatrol/forge-operator/issues/27) [#32](https://github.com/metapatrol/forge-operator/issues/32) [#27](https://github.com/metapatrol/forge-operator/issues/27)
* write an ssh push mirror's public key to a Secret ([b7b6592](https://github.com/metapatrol/forge-operator/commit/b7b659213efdbaf1dbf6271eb13c1a26b4793b02))

## [0.11.2](https://github.com/metapatrol/forge-operator/compare/v0.11.1...v0.11.2) (2026-09-02)


### Bug Fixes

* **ci:** make the develop sync actually fetch the ref it checks ([7e6e118](https://github.com/metapatrol/forge-operator/commit/7e6e118bd128eb31cc7fb5565a07d6a9adf7dde6))

## [0.11.1](https://github.com/metapatrol/forge-operator/compare/v0.11.0...v0.11.1) (2026-09-02)


### Bug Fixes

* **dashboard:** keep a series identity across operator restarts ([a9c0429](https://github.com/metapatrol/forge-operator/commit/a9c042963f2abd67d9d30cf1aafe4b2d87eb700e))
* **deps:** update go dependencies ([1ccae98](https://github.com/metapatrol/forge-operator/commit/1ccae98c9c9644dc7ab7bc8d3198c5290faf037c))
* **deps:** update k8s.io/utils digest to cf1189d ([32e4738](https://github.com/metapatrol/forge-operator/commit/32e47384cc314a32d352fe659b5989298d61e40b))
* **deps:** update module golang.org/x/crypto to v0.56.0 ([e3f460b](https://github.com/metapatrol/forge-operator/commit/e3f460bd18818dbdfe20176bcfe9aac6b3a1a658))
* follow controller-runtime's webhook builder to its generic form ([6425d69](https://github.com/metapatrol/forge-operator/commit/6425d6928960a6fb26dbf1dbf6222e2579feb819)), closes [#10](https://github.com/metapatrol/forge-operator/issues/10)

# [0.11.0](https://github.com/metapatrol/forge-operator/compare/v0.10.1...v0.11.0) (2026-09-01)


### Bug Fixes

* derive the OIDC endpoints from the binding, not from the spec reference ([e57fbe9](https://github.com/metapatrol/forge-operator/commit/e57fbe9b87a1cc9dea49ba9ece22d43a9e535bd0))
* own an adopted PAT Secret that is never rotated ([ab373f3](https://github.com/metapatrol/forge-operator/commit/ab373f319f4de5688c688d6d7ec8e09d2b4103c1))


### Features

* let a Forgejo say where a browser reaches it ([f2146df](https://github.com/metapatrol/forge-operator/commit/f2146df432f085eb8f8fdd4d51b1ce2624269822))

## [0.10.1](https://github.com/metapatrol/forge-operator/compare/v0.10.0...v0.10.1) (2026-09-01)


### Bug Fixes

* take ownership of the Secrets the operator adopts, not only the ones it makes ([bfc8584](https://github.com/metapatrol/forge-operator/commit/bfc8584d033e181158c32cc63610104fba60454f))

# [0.10.0](https://github.com/metapatrol/forge-operator/compare/v0.9.1...v0.10.0) (2026-09-01)


### Features

* let credentialsSecretRef name the keys it reads ([d6eae27](https://github.com/metapatrol/forge-operator/commit/d6eae270a891a5041db7464061ad96687c96dca9))

## [0.9.1](https://github.com/metapatrol/forge-operator/compare/v0.9.0...v0.9.1) (2026-09-01)


### Bug Fixes

* **dashboard:** scope the job variable to this operator's own metric ([c8012f8](https://github.com/metapatrol/forge-operator/commit/c8012f8f45a54f2c60d1d2893fffa3071d4293f5))

# [0.9.0](https://github.com/metapatrol/forge-operator/compare/v0.8.1...v0.9.0) (2026-08-31)


### Features

* give the metrics an address and an optional ServiceMonitor ([e3fd44c](https://github.com/metapatrol/forge-operator/commit/e3fd44cb20861b1495a39eaaf3ae284e4b2d9367))
* measure the Forgejo API, and report which resources actually work ([e6cec87](https://github.com/metapatrol/forge-operator/commit/e6cec8766a3383853114a55383a20832d152e592))

## [0.8.1](https://github.com/metapatrol/forge-operator/compare/v0.8.0...v0.8.1) (2026-08-31)


### Bug Fixes

* revoke the token the operator issued, and state the deletion default ([32e0d6d](https://github.com/metapatrol/forge-operator/commit/32e0d6de9ca6180a0032f61f8d2f8a72807c5583))

# [0.8.0](https://github.com/metapatrol/forge-operator/compare/v0.7.1...v0.8.0) (2026-08-31)


### Features

* let a repository name the teams that reach it ([c056658](https://github.com/metapatrol/forge-operator/commit/c056658bade89649ec1cee7a3adac351ce31404c))

## [0.7.1](https://github.com/metapatrol/forge-operator/compare/v0.7.0...v0.7.1) (2026-08-30)


### Bug Fixes

* report a visibility Forgejo refused to apply instead of claiming Ready ([5ca7a46](https://github.com/metapatrol/forge-operator/commit/5ca7a462e0122b8780c477a4dc87f3b9a63b105e))

# [0.7.0](https://github.com/metapatrol/forge-operator/compare/v0.6.3...v0.7.0) (2026-08-30)


* fix!: drop Membership.spec.public, which Forgejo will not let the operator set ([f328e23](https://github.com/metapatrol/forge-operator/commit/f328e238a124546516f48532ed52f5de3c7999df))


### BREAKING CHANGES

* Membership.spec.public is removed. It never took effect.

## [0.6.3](https://github.com/metapatrol/forge-operator/compare/v0.6.2...v0.6.3) (2026-08-30)


### Bug Fixes

* let one failing sub-resource not take the whole repository down ([d7f1098](https://github.com/metapatrol/forge-operator/commit/d7f1098e0ccdedb5715042dc6508561bed2a0ff5))

## [0.6.2](https://github.com/metapatrol/forge-operator/compare/v0.6.1...v0.6.2) (2026-08-30)


### Bug Fixes

* publish the release commit's image tag too ([024393d](https://github.com/metapatrol/forge-operator/commit/024393d5716b43b52d9f327323da3b179155d8d3))

## [0.6.1](https://github.com/metapatrol/forge-operator/compare/v0.6.0...v0.6.1) (2026-08-30)


### Bug Fixes

* reach push mirrors and deploy keys without collaborators ([a7973c8](https://github.com/metapatrol/forge-operator/commit/a7973c82187d2ff0d662e8acfdd4a44d847b58a0))

# [0.6.0](https://github.com/metapatrol/forge-operator/compare/v0.5.2...v0.6.0) (2026-08-30)


* feat!: give Repository its units, merge settings, website and archived flag ([dd0c2e0](https://github.com/metapatrol/forge-operator/commit/dd0c2e02a80a1920d13f2862509e23213d4ede10))


### Bug Fixes

* say so when Forgejo refuses the default branch instead of reporting Ready ([e5838a0](https://github.com/metapatrol/forge-operator/commit/e5838a0d3221db4b0b7fa592f1f7e992e82c941d))
* stop gitleaks reading a key name as a credential ([67caec3](https://github.com/metapatrol/forge-operator/commit/67caec36c1b12855c1922ca14f9aeee020e42e7f))


### Features

* add BranchProtection, the rule about what may reach a branch ([d988e19](https://github.com/metapatrol/forge-operator/commit/d988e191d283fb8fc45bad7fff4aa2c0d7e9d282))
* declare a repository's deploy keys ([0969717](https://github.com/metapatrol/forge-operator/commit/0969717e1875bf5d8035a16ff89650ec2b6a0c22))
* declare a repository's push mirrors ([6e7843c](https://github.com/metapatrol/forge-operator/commit/6e7843cee37519067bc338cc7ab5acb481baf1f9))
* let organizations and teams declare the fields they were only keeping ([087aa84](https://github.com/metapatrol/forge-operator/commit/087aa8460323ff7499b0ab6699499ebb5a5165f9))
* webhook flavour and filtering, membership visibility, account policy ([eb23ab9](https://github.com/metapatrol/forge-operator/commit/eb23ab9f20fdc396a9e9315e87ef98c13dc2c598))


### BREAKING CHANGES

* `spec.actions.enabled` becomes `spec.units.actions`. It is a
move, not a rename of meaning — the rule that omitting it leaves the unit
untouched now applies to all seven.

That rule is what makes adoption safe, and it is the reason every one of these is
a pointer: a manifest that says nothing about the wiki must not switch it off.
There is a test for exactly that, because the tempting implementation — send the
whole struct every time — would quietly reset units on every repository the
operator adopts.

Merge settings are the ones a team standardises across repositories and
otherwise sets by hand in each: the four merge styles, fast-forward-only, the
default style, delete-branch-after-merge and whitespace conflicts.

`archived` lights up `ArchiveRepo`, which has been in the adapter and the client
interface all along without a single caller. It is the step between "in use" and
"gone" that deletionPolicy has no room for. It is applied on its own and last:
Forgejo refuses other edits on an archived repository, so a combined request
would fail for everything else too, and once archived the reconciler stops rather
than collecting a 403 from an edit nobody asked for.

## [0.5.2](https://github.com/metapatrol/forge-operator/compare/v0.5.1...v0.5.2) (2026-08-30)


### Bug Fixes

* stop clearing organization fields the operator does not manage ([f07c644](https://github.com/metapatrol/forge-operator/commit/f07c6447cce2d4493f11387c85c7b4034beb6b87))

## [0.5.1](https://github.com/metapatrol/forge-operator/compare/v0.5.0...v0.5.1) (2026-08-30)


### Bug Fixes

* keep status.attached true rather than true once ([e7e7598](https://github.com/metapatrol/forge-operator/commit/e7e75988f8e18d79bab8f37a7ff68c2607b161b0))

# [0.5.0](https://github.com/metapatrol/forge-operator/compare/v0.4.2...v0.5.0) (2026-08-30)


### Features

* report how many resources are bound to each Forgejo ([77939ec](https://github.com/metapatrol/forge-operator/commit/77939ec3f47b2649484c218bacf53d5137af7d16))

## [0.4.2](https://github.com/metapatrol/forge-operator/compare/v0.4.1...v0.4.2) (2026-08-30)


### Bug Fixes

* wake the resources bound to a Forgejo when it changes ([347b393](https://github.com/metapatrol/forge-operator/commit/347b3934c9ffadf878e4a99ebedac73a17e16c4f))

## [0.4.1](https://github.com/metapatrol/forge-operator/compare/v0.4.0...v0.4.1) (2026-08-30)


### Bug Fixes

* make spec.forgejoRef genuinely optional, and let instances hear each other ([85bbb67](https://github.com/metapatrol/forge-operator/commit/85bbb67eb2c33908b5632b95ee47706781723cd0))

# [0.4.0](https://github.com/metapatrol/forge-operator/compare/v0.3.1...v0.4.0) (2026-08-30)


### Bug Fixes

* own the Secrets the operator generates instead of only labelling them ([82323d9](https://github.com/metapatrol/forge-operator/commit/82323d932ddd00d9bbec940c977dd42c7c6939cb))


### Features

* bind to a default Forgejo when a resource names none ([7018712](https://github.com/metapatrol/forge-operator/commit/7018712fe037e128c7b7e62e1fdc1c585f9172c8))
* claim Actions secrets and variables per entry, not per resource ([9ec5e3f](https://github.com/metapatrol/forge-operator/commit/9ec5e3fc8a112267f935dc2090108f73f402d3d8))

## [0.3.1](https://github.com/metapatrol/forge-operator/compare/v0.3.0...v0.3.1) (2026-08-30)


### Bug Fixes

* make the chart and the running binary come from the same commit ([c215233](https://github.com/metapatrol/forge-operator/commit/c2152339e52d22a8d8585d035442a4af382f8678))

# [0.3.0](https://github.com/metapatrol/forge-operator/compare/v0.2.0...v0.3.0) (2026-08-30)


### Features

* decide who owns a Forgejo object when two resources claim it ([279a968](https://github.com/metapatrol/forge-operator/commit/279a9686117e665165ffcdebdc5fc51c9653eee3))
* let a Forgejo say which namespaces may bind to it ([ceaef59](https://github.com/metapatrol/forge-operator/commit/ceaef5986c49bfa8c9ff09395e1634b8ee00d352))

# [0.2.0](https://github.com/metapatrol/forge-operator/compare/v0.1.0...v0.2.0) (2026-08-30)


* chore!: name the binary and the chart forge-operator ([1fd4074](https://github.com/metapatrol/forge-operator/commit/1fd407457a07909fdee84a3bb7a71ee18d8affc2))
* feat!: drop the REST API, forgectl and the self-update server ([bfb0ce1](https://github.com/metapatrol/forge-operator/commit/bfb0ce1d4435b8b2837c8c2bc11897891f4fd380))
* feat!: make every kind namespaced and bind it to a named Forgejo ([de76b83](https://github.com/metapatrol/forge-operator/commit/de76b83bbc4e249d8f39765bc11d08996a420446))
* feat!: move the API group to forge.metapatrol.com ([ffad7f0](https://github.com/metapatrol/forge-operator/commit/ffad7f0b0cf54adc6932df41afef02d653815222))
* refactor!: flatten Forgejo.spec.forgejo into Forgejo.spec ([b78107f](https://github.com/metapatrol/forge-operator/commit/b78107f7873313ea8d944b7ca154a86b47850db0))


### BREAKING CHANGES

* every CRD changes scope, and `spec.forgejoRef` is required on
all of them. Scope is immutable on a CRD — the API server rejects a change and so
does the replace that Helm's CreateReplace performs, verified against the test
cluster — so the CRDs have to be deleted and recreated. There is no upgrade path.

    kind: Organization
    metadata:
      namespace: games
    spec:
      forgejoRef:
        name: default        # namespace defaults to the resource's own

The ref is required rather than defaulted to a single instance. A resource that
does not say which Forgejo it belongs to has no meaning once there is more than
one, and guessing is worse than asking. A default instance is additive and can
come later; its subtleties — resolving once so a changed default cannot silently
re-target bound resources, and failing closed on two defaults — deserve their own
commit and their own tests.

What falls out of it, and is the reason for doing it:

  - **Every Secret reference resolves in the referring resource's own namespace.**
    OPERATOR_NAMESPACE is gone, along with all sixteen call sites and the
    Downward API block in the chart. A cluster-scoped Forgejo needed a
    {namespace, name} reference to its credentials, which let anyone who could
    create one read any Secret in the cluster — the escalation ClusterIssuer has
    in cert-manager. A namespaced one takes a bare name.

  - **The client store is keyed by Forgejo.** It held one client and a `ready`
    flag while nothing enforced the singleton it assumed: two Forgejo CRs both
    reconciled, both reported Ready, and every other controller talked to
    whichever refreshed last, changing on every requeue. That was a live bug, not
    a missing feature.

  - **The Secret and ConfigMap watch handlers get simpler and more correct.**
    They filtered on the operator namespace and then listed every CR in the
    cluster; they now list the namespace the changed object is in, which is
    exactly the set that can refer to it.

  - `resolveOIDCEndpoints` looked up a Forgejo named "default" — a singleton
    assumption sharper than the store's, demanding not just one instance but one
    with a particular name. It now reads the instance the application is bound to.

The plugin follows kubectl instead of guessing: `-n` selects a namespace, `-A`
crosses all of them, and the default is the kubeconfig's. Its operator-Deployment
discovery is deleted — it existed to find where Secrets lived, and Secrets now
live beside the resource that names them.

The CRD scope test flips to Namespaced and says why it is worth having: a scope
regression is not fixed by the next release, it needs the CRDs deleted by hand on
every cluster that has them.
* the connection fields move up one level.

    spec:                        spec:
      forgejo:                     url: https://forgejo.example.com
        url: ...          ->       insecure: true
        insecure: true             credentialsSecretRef:
        credentialsSecretRef:        name: forgejo-admin
          name: forgejo-admin

The removed field was required, so a manifest that still nests is rejected by the
CRD rather than silently pruned — which is the good failure here.

ForgejoConfig goes with it; there is no second consumer of that shape now that
Woodpecker is gone.
* the chart is renamed, so it is a different release identity —
an existing install has to be removed rather than upgraded. The image path moves
with it.

This only became possible when the REST API and forgectl went. `forged` was
named to pair with a `-ctl` binary, in the convention where a `d` and a `ctl` are
two halves of one thing. With no second half the `d` distinguished the daemon
from nothing and cost a word — and it carried a reading nobody wanted, since
`forged` also means counterfeited, which is unfortunate for something that
manages identities and credentials.

`kubectl-forge` keeps a name of its own because kubectl dictates it: the binary
has to be `kubectl-forge` for `kubectl forge` to work.

The plugin's operator-discovery label follows the chart name, so
operatorNamespaceLabel moves with it — the two have to agree or `kubectl forge`
cannot find the namespace the operator runs in.

docs/design/hard-fork.md's naming section is rewritten rather than substituted:
it argued for `forged` as a daemon name, and that argument is now the reason the
name is gone.
* the REST API is removed and so is `forgectl`. There is no
migration; the equivalent is `kubectl`, and `kubectl forge` for the questions
that span kinds.

The reason is not that any of it was broken. It is that a second surface over
the same resources has to be kept in step by hand — the REST API exposed eight
of the ten kinds, and nothing but discipline made that number move when a kind
was added. A custom resource is already an API, with authentication, RBAC, watch
semantics, admission and a client everyone has installed.

What that removes beyond the code: five direct dependencies and their transitive
closure — chi, kin-openapi, oapi-codegen's runtime, lestrrat-go/jwx and
fsnotify. go.mod loses 21 lines and go.sum 47. cmd/forged/main.go goes from 271
lines to 140, because the auth chain and the HTTP server were most of it.

One thing was rescued rather than deleted: cmd/forgectl/formatter is the table
printer kubectl-forge's `status` uses, so it moves to cmd/kubectl-forge/formatter
rather than going with the CLI that happened to host it.

The chart loses its Service, the `auth` values block, the --api-bind-address and
--auth-config flags and port 8090; the container now publishes metrics and health
alone. NOTES.txt is rewritten — it announced that the operator "is now watching
for ForgejoProject CRDs", a kind that has never existed in this project.

CI loses the image-forgectl job in both workflows and the cross-compile-and-embed
step that fed it, and the release publishes four binaries instead of six.
* every CRD is a new resource under a new group. The old ones do
not convert and are not upgraded in place; they are deleted and replaced.

  forgejos.forge.metapatrol.com   organizations.forge.metapatrol.com
  users.forge.metapatrol.com      repositories.forge.metapatrol.com
  teams.forge.metapatrol.com      memberships.forge.metapatrol.com
  webhooks.forge.metapatrol.com   actionsecrets.forge.metapatrol.com
  oauthapplications.forge.metapatrol.com
  actionvariables.forge.metapatrol.com

The substitution had to tell a group from a hostname, because they share a
suffix. `metapatrol.local` stays wherever it names a host — forgejo., zot., id.,
grafana., and the Go module path `forgejo.metapatrol.local/platform/forge-operator`,
which is 133 occurrences on its own and is a package path, not a domain we own
the meaning of.

Two things that look like hosts and are not, so they moved:

  - `LeaderElectionID` was "forge-operator.metapatrol.local". It names a Lease,
    not a host, and follows the domain.

  - samples/webhook.yaml pointed at https://ci.metapatrol.local/hook — the
    Woodpecker host, which no longer resolves. A sample should not name a real
    dead host, so it is example.com now.

Everything derived from the group follows: the finalizers
(`actionsecret.forge.metapatrol.com/finalizer`), the labels and annotations
(`forge.metapatrol.com/user`), the RBAC rules, and the admission paths, which
controller-runtime spells with the dots as dashes —
`/validate-forge-metapatrol-com-v1alpha1-forgejo`.

With this the group and the kind names are final. Only the scope is left before
the CRDs stop being recreated on every change, which is the condition for
letting Flux install this rather than a hand-run helm upgrade.

# [0.1.0](https://github.com/metapatrol/forge-operator/compare/v0.0.0...v0.1.0) (2026-08-30)


* chore!: rename the binaries, charts and images onto the `forge` root ([d444846](https://github.com/metapatrol/forge-operator/commit/d444846859c689f1335071c497bef3c8182d44bc))
* chore!: start the version history at 0 ([83dd6db](https://github.com/metapatrol/forge-operator/commit/83dd6db19fa245fc28aa9fdeddfe34f76834d670))
* feat!: rename the kinds onto the forge vocabulary ([ad96d94](https://github.com/metapatrol/forge-operator/commit/ad96d94d42eede298d0bd635a81e002f558b9126))


### Bug Fixes

* register the validating webhooks against the group that actually exists ([a48003a](https://github.com/metapatrol/forge-operator/commit/a48003abb126ac4b3fc8f8ca5b11546089b0c5f8))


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
