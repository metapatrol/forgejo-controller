# Sequence Diagrams — forgejo-controller CRD Lifecycles

This directory contains Mermaid sequence diagrams documenting the reconciliation flows for all CRDs managed by the forgejo-controller.

## Overview

| File | CRD(s) |
|---|---|
| [forgejo.md](./forgejo.md) | `Forgejo` — the instance, its binding and admission |
| [user.md](./user.md) | `User` |
| [organization.md](./organization.md) | `Organization` |
| [team.md](./team.md) | `Team` |
| [repository.md](./repository.md) | `Repository` |
| [membership.md](./membership.md) | `Membership` |
| [actions.md](./actions.md) | `ActionSecret`, `ActionVariable` |
| [oauthapplication.md](./oauthapplication.md) | `OAuthApplication` |
| [webhooks.md](./webhooks.md) | The admission webhooks |
| [error-handling.md](./error-handling.md) | Cross-cutting error and backoff patterns |

`BranchProtection` has no diagram: it reconciles a single rule against a single
endpoint and adds no flow the others do not already show.

## Diagram Conventions

- **Actors/Participants** use names matching the codebase (e.g. `ForgejoReconciler`, `OrganizationReconciler`).
- **Solid arrows** (`->>`) represent requests/calls; **dashed arrows** (`-->>`) represent responses.
- **`alt`/`opt`/`loop`** blocks show conditional or repeated logic.
- Backoff durations follow the `requeueBackoff()` function: base=10s, factor=2×, max=10min.
