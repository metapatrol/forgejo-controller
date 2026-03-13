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
