# Sequence Diagrams — Forgejo Operator CRD Lifecycles

This directory contains Mermaid sequence diagrams documenting the reconciliation flows for all CRDs managed by the forge-operator.

## Overview

| File | CRD(s) | Issues |
|------|--------|--------|
| [platform.md](./platform.md) | `Forgejo` | [#61](https://forgejo.metapatrol.local/platform/forge-operator/issues/61) |
| [user.md](./user.md) | `User` | [#92](https://forgejo.metapatrol.local/platform/forge-operator/issues/92), [#94](https://forgejo.metapatrol.local/platform/forge-operator/issues/94) |
| [organization.md](./organization.md) | `Organization` | [#62](https://forgejo.metapatrol.local/platform/forge-operator/issues/62) |
| [team.md](./team.md) | `Team` | [#62](https://forgejo.metapatrol.local/platform/forge-operator/issues/62) |
| [repository.md](./repository.md) | `Repository` | [#63](https://forgejo.metapatrol.local/platform/forge-operator/issues/63) |
| [membership.md](./membership.md) | `Membership` | [#64](https://forgejo.metapatrol.local/platform/forge-operator/issues/64), [#92](https://forgejo.metapatrol.local/platform/forge-operator/issues/92) |
| [forgeactions.md](./forgeactions.md) | `ActionSecret`, `ActionVariable` | — |
| [oauthapplication.md](./oauthapplication.md) | `OAuthApplication` | — |
| [webhooks.md](./webhooks.md) | Forgejo & Membership admission webhooks | [#66](https://forgejo.metapatrol.local/platform/forge-operator/issues/66) |
| [error-handling.md](./error-handling.md) | Cross-cutting error & backoff patterns | [#67](https://forgejo.metapatrol.local/platform/forge-operator/issues/67) |

## Diagram Conventions

- **Actors/Participants** use names matching the codebase (e.g. `ForgejoReconciler`, `OrganizationReconciler`).
- **Solid arrows** (`->>`) represent requests/calls; **dashed arrows** (`-->>`) represent responses.
- **`alt`/`opt`/`loop`** blocks show conditional or repeated logic.
- Backoff durations follow the `requeueBackoff()` function: base=10s, factor=2×, max=10min.
