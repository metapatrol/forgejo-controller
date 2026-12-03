# FAQ

**Contents**

- [Does it install Forgejo?](#does-it-install-forgejo)
- [Why a controller and not Terraform?](#why-an-controller-and-not-terraform)
- [Can it take over a Forgejo that already has content?](#can-it-take-over-a-forgejo-that-already-has-content)
- [What happens when I delete a resource?](#what-happens-when-i-delete-a-resource)
- [Can one controller manage several Forgejo instances?](#can-one-controller-manage-several-forgejo-instances)
- [Why is every kind namespaced?](#why-is-every-kind-namespaced)
- [Can I give a team its own namespace, safely?](#can-i-give-a-team-its-own-namespace-safely)
- [Why does a user token need the user's password?](#why-does-a-user-token-need-the-users-password)
- [Why does changing an OAuth application rotate its secret?](#why-does-changing-an-oauth-application-rotate-its-secret)
- [What if someone changes something in the web UI?](#what-if-someone-changes-something-in-the-web-ui)
- [How do I mirror a repository to GitHub?](#how-do-i-mirror-a-repository-to-github)
- [Why are the admission webhooks off by default?](#why-are-the-admission-webhooks-off-by-default)
- [Why is there no REST API or CLI?](#why-is-there-no-rest-api-or-cli)
- [Does it work with Gitea?](#does-it-work-with-gitea)
- [Is the API stable?](#is-the-api-stable)

## Does it install Forgejo?

No. It manages what is *in* a Forgejo — accounts, organizations,
repositories, CI secrets — not the server. Install Forgejo with its Helm chart
or however you like; the controller needs its URL and an administrator account.

## Why a controller and not Terraform?

Both declare the state; the difference is what happens afterwards. The
controller reconciles continuously, so drift is corrected without anybody
running a plan. The credentials it creates land in Kubernetes Secrets, where
the workloads that need them already look. It fits the GitOps tooling a
Kubernetes platform already has, and Kubernetes RBAC decides who may declare
what — per namespace, without handing out a state file that contains every
secret.

If Forgejo is not run next to Kubernetes, or the rest of your platform is
Terraform, the Terraform provider for Gitea is the more natural fit.

## Can it take over a Forgejo that already has content?

Yes. Objects are matched by name: an `Organization` named like an existing
organization adopts it rather than creating a second one, and so do users,
teams and repositories. Fields the resource does not declare are left as they
are, so adopting an organization does not wipe a description nobody wrote
into the manifest.

OAuth applications are the exception worth knowing: Forgejo never hands out
an existing client secret again, so adopting one rotates it once. See
[OAuthApplication](crd-reference.md#ownership-and-adoption).

## What happens when I delete a resource?

It depends on `spec.deletionPolicy`, and the default depends on the kind:

| Default | Kinds |
|---|---|
| `Retain` — left in Forgejo | User, Organization, Team, Repository, Membership, BranchProtection |
| `Delete` — removed from Forgejo | ActionSecret, ActionVariable, OAuthApplication |

A `Webhook` is always removed with its resource. Deleting a `Forgejo` only
removes the binding; the controller did not create the instance and does not
touch it. See [Deletion policy](crd-reference.md#deletion-policy).

## Can one controller manage several Forgejo instances?

Yes. Each is a `Forgejo` resource; a resource names its instance in
`spec.forgejoRef`, or binds to the one marked `spec.default`. The controller
keeps a client per instance.

## Why is every kind namespaced?

So that the people who own something can declare it without write access to
anyone else's namespace, and so that every Secret a resource reads is read
from its own namespace — there is no `namespace` field on an input reference
to point somewhere else. The reasons are recorded in
[the namespaced resource model](design/namespaced-resource-model.md).

## Can I give a team its own namespace, safely?

Partly. `spec.allowedFrom` on a `Forgejo` limits which namespaces may use an
instance, and RBAC limits who may create resources in a namespace. But
within one instance, resources refer to Forgejo objects by their Forgejo
names, so a team that may create resources can reach any organization on that
instance. Treat it as administrator access to that Forgejo. See
[Security](security.md#who-can-make-it-act).

## Why does a user token need the user's password?

Forgejo issues a user's personal access tokens only to that user,
authenticated with its password — there is no way for an administrator to do
it on the user's behalf. So `spec.forgejoToken` requires
`spec.credentials.secretRef`, where the controller keeps the password it set.

A user created without it cannot get a controller-managed token until it has
one: reset the password in Forgejo, store it in a Secret with the keys
`username` and `password`, and add `credentials.secretRef` and `forgejoToken`
to the `User`. The controller never resets passwords by itself.

## Why does changing an OAuth application rotate its secret?

Because Forgejo does: every update to an OAuth2 application regenerates its
client secret, and a read never returns it. The controller therefore writes to
Forgejo only when something actually changed — a steady-state reconcile never
rotates. The [client secret lifecycle](crd-reference.md#client-secret-lifecycle)
lists every case.

## What if someone changes something in the web UI?

A field a resource declares is set back the next time it is reconciled — on
any change to the resource, and periodically (see
[Drift](operations.md#drift)). A field it does not declare is left alone.

## How do I mirror a repository to GitHub?

With a push mirror on the `Repository`, over SSH:

```yaml
spec:
  pushMirrors:
    - remoteAddress: ssh://git@github.com/example-org/website.git
      ssh: true
      branchFilter: main, develop
      syncOnCommit: true
```

Forgejo generates the key pair; no credential is copied anywhere. The public
half lands in a Secret beside the `Repository` — add it to the GitHub
repository as a deploy key with write access. `branchFilter` matters for a
public mirror: without it every branch is pushed, internal ones included. A
mirror you set up by hand at the same address is adopted as it is, key
included. See [push mirrors](crd-reference.md#repository).

## Why are the admission webhooks off by default?

They need a serving certificate, and where it comes from is a choice the chart
cannot make for you: cert-manager, or a certificate you provide. Both are one
setting away — see [Installation](installation.md#admission-webhooks). Without
them a malformed resource is accepted by the API server and fails in its
controller instead, which reports the reason in `status.lastError` — after the
apply rather than instead of it.

## Why is there no REST API or CLI?

Because the Kubernetes API already is one. What the controller can be asked to
do is what a resource can express, `kubectl` is the client, and RBAC and audit
logging come with it. The [kubectl plugin](kubectl-plugin.md) adds the views
that span resources, reading the same API with the caller's own permissions.

## Does it work with Gitea?

It talks to Forgejo through the Gitea SDK, and much of the API is shared, but
it is developed and tested against Forgejo only. Some behaviour it relies on —
the token and OAuth endpoints, the `Sudo` header — may differ in Gitea. Reports
are welcome; support is not promised.

## Is the API stable?

Not yet. The API is `v1alpha1` and releases are 0.x: a minor version may
change the API, and the [changelog](../CHANGELOG.md) says when it does. The
production deployment it is developed against upgrades with every release.
