# Agents

How an agent works in this repository. The full developer guide is
[docs/development.md](docs/development.md); CI and its runner-specific traps
are in [.forgejo/README.md](.forgejo/README.md). Read the latter before
touching anything under `.forgejo/`.

## What this is

A Kubernetes controller that manages Forgejo objects (organisations, teams,
users, repositories, their secrets, webhooks, OAuth applications, branch
protection) from custom resources in the API group `forgejo.metapatrol.com`. It
runs in production and reconciles the platform's own Forgejo, so a bug here
changes real repositories and accounts.

## Commands

```bash
make test lint secret-scan        # before every push
make generate generate-crds       # after changing api/v1alpha1, commit the result
make helm-docs helm-lint          # after changing a chart
```

Generators and linters run at the versions pinned at the top of the
`Makefile`. A newer `controller-gen` on `PATH` rewrites the version annotation
in every CRD, and CI's `generated` job fails on that. Install the pinned one
with `make install-tools`, or put it first on `PATH`.

## Rules

- **Branches.** Work branches start from `develop`, and pull requests target
  `develop`. A release is a pull request from `develop` to `main` titled
  `release: …`; semantic-release then tags it, writes the changelog and
  publishes. Never set a version by hand.
- **Merging.** The repository rebase-merges. Do not bring a branch up to date
  by merging `develop` into it: the rebase merge would fast-forward that merge
  commit onto `develop`. Rebase the branch instead.
- **Commits.** Use [Conventional Commits](https://www.conventionalcommits.org/).
  `feat:` and `fix:` make a release, while `chore:`, `ci:`, `docs:`, `build:`
  and `test:` do not. A breaking change needs `!` *and* a `BREAKING CHANGE:`
  footer, because semantic-release reads the footer.
- **API changes.** Field comments become the CRD descriptions and what
  `kubectl explain` shows, so write them for users. A CEL rule
  (`+kubebuilder:validation:XValidation`) is checked only by a real API
  server. The fake client ignores it, so test such a rule against envtest's
  kube-apiserver before relying on it.
- **Names.** Anything addressed in Forgejo uses the Forgejo name
  (`Repository.ForgejoName()`, a User's `spec.username`, the resolved owner).
  Anything in Kubernetes, such as Secret names and label values, uses
  `metadata.name`. Mixing the two has caused bugs before (#49).
- **Adoption is the default.** A field left unset leaves Forgejo as it is.
  Keep it that way, so that adopting an existing object never changes it
  silently.
- **Comments explain why.** Keep the style of the surrounding code.

## Scope

Work in this repository only. Deploying the controller, and the resources it
manages in the platform, belong to the homelab repository and its own agent.
Hand such changes over rather than making them there.

The GitHub copy (`metapatrol/forgejo-controller`) is a push mirror and is private.
Do not change its visibility.
