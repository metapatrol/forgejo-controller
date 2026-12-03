# Security

## Reporting a vulnerability

Please report security problems privately through GitHub's
[private vulnerability reporting](https://github.com/metapatrol/forgejo-controller/security/advisories/new)
(*Security → Report a vulnerability*), not in a public issue or pull request.

Include what you found, how to reproduce it, and what an attacker could do
with it. You will get an answer as soon as a maintainer has looked at it.

## Scope

The controller holds a Forgejo administrator's credentials and writes
credentials of its own into Kubernetes Secrets. Of particular interest is
anything that lets someone who may create resources in one namespace:

- act on a Forgejo instance whose `spec.allowedFrom` excludes that namespace,
- take over, change or delete a Forgejo object another resource owns,
- read a Secret outside their namespace, or make the controller write one there
  that they could not have written themselves,
- obtain the administrator credentials, or a token or key issued for another
  user,
- make a credential outlive the resource it was issued for.

The security model is described in [docs/security.md](docs/security.md).

## Supported versions

Fixes go into the next release. Versions are 0.x; only the latest release is
supported.
