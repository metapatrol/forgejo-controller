# Sequence Diagrams — Platform Operator CRD Lifecycles

This directory contains Mermaid sequence diagrams documenting the reconciliation flows for all CRDs managed by the platform-operator.

## Overview

| File | CRD(s) | Issues |
|------|--------|--------|
| [platform.md](./platform.md) | `Platform` | [#61](https://forgejo.metapatrol.local/platform/platform-operator/issues/61) |
| [platformuser.md](./platformuser.md) | `PlatformUser` | [#92](https://forgejo.metapatrol.local/platform/platform-operator/issues/92), [#94](https://forgejo.metapatrol.local/platform/platform-operator/issues/94) |
| [forgeorganization.md](./forgeorganization.md) | `ForgeOrganization` | [#62](https://forgejo.metapatrol.local/platform/platform-operator/issues/62) |
| [forgeteam.md](./forgeteam.md) | `ForgeTeam` | [#62](https://forgejo.metapatrol.local/platform/platform-operator/issues/62) |
| [forgerepository.md](./forgerepository.md) | `ForgeRepository` | [#63](https://forgejo.metapatrol.local/platform/platform-operator/issues/63) |
| [teammember.md](./teammember.md) | `TeamMember` | [#64](https://forgejo.metapatrol.local/platform/platform-operator/issues/64), [#92](https://forgejo.metapatrol.local/platform/platform-operator/issues/92) |
| [cisecrets.md](./cisecrets.md) | `CIOrganizationSecret`, `CIRepositorySecret` | [#65](https://forgejo.metapatrol.local/platform/platform-operator/issues/65) |
| [forgeactions.md](./forgeactions.md) | `ForgeActionSecret`, `ForgeActionVariable` | — |
| [forgeoauthapplication.md](./forgeoauthapplication.md) | `ForgeOAuthApplication` | — |
| [webhooks.md](./webhooks.md) | Platform & TeamMember admission webhooks | [#66](https://forgejo.metapatrol.local/platform/platform-operator/issues/66) |
| [error-handling.md](./error-handling.md) | Cross-cutting error & backoff patterns | [#67](https://forgejo.metapatrol.local/platform/platform-operator/issues/67) |

## Diagram Conventions

- **Actors/Participants** use names matching the codebase (e.g. `PlatformReconciler`, `ForgeOrganizationReconciler`).
- **Solid arrows** (`->>`) represent requests/calls; **dashed arrows** (`-->>`) represent responses.
- **`alt`/`opt`/`loop`** blocks show conditional or repeated logic.
- Backoff durations follow the `requeueBackoff()` function: base=10s, factor=2×, max=10min.
