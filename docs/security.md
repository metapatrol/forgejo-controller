# Security

What the controller holds, what it writes, and who can make it act. To report a
vulnerability, see [SECURITY.md](../SECURITY.md).

**Contents**

- [The trust boundary](#the-trust-boundary)
- [What the controller holds](#what-the-controller-holds)
- [Who can make it act](#who-can-make-it-act)
- [What it reads](#what-it-reads)
- [What it writes](#what-it-writes)
- [Ownership](#ownership)
- [Rules for administrators](#rules-for-administrators)

## The trust boundary

```mermaid
flowchart LR
  subgraph tenants["Namespaces allowed by the instance"]
    cr["forge resources"]
    insecret[("input Secrets")]
    outsecret[("generated Secrets")]
  end

  subgraph instns["Forgejo resource's namespace"]
    fjcr["Forgejo"]
    admin[("admin credentials")]
  end

  op["forgejo-controller<br/>ClusterRole: all Secrets"]
  fj["Forgejo<br/>as administrator"]

  cr --> op
  insecret --> op
  fjcr --> op
  admin --> op
  op --> outsecret
  op --> fj
```

The controller turns what a resource declares into administrator actions in
Forgejo. Whoever can create a forge resource that binds to an instance can
therefore do, in that Forgejo, whatever the resource kinds can express.

## What the controller holds

- **The administrator credentials of every instance** it manages, read from
  the Secret each `Forgejo` names. It keeps an API client per instance in
  memory, and writes the credentials nowhere else.
- **A ClusterRole** that reads and writes every Secret in the cluster, reads
  ConfigMaps and Namespaces, and manages its own custom resources. Secrets
  cluster-wide because resources and their Secrets may live in any namespace.

The controller's ServiceAccount is as powerful as a cluster-wide Secret reader
and writer, and its namespace should be treated that way: nobody who is not a
cluster administrator should be able to exec into its Pod, read its token or
change its Deployment.

## Who can make it act

Two layers decide it:

- **Kubernetes RBAC** on the `forgejo.metapatrol.com` kinds decides who may
  create resources in a namespace.
- **`spec.allowedFrom`** on a `Forgejo` decides from which namespaces
  resources may bind to that instance. Without it, every namespace may. A
  refused resource goes to `Error` and nothing reaches Forgejo.

Within one instance, namespaces separate *declarations*, not *authority*.
Kinds refer to Forgejo objects by their names in Forgejo: an `ActionSecret`
in one namespace can target an organization declared in another, a `User` can
set the administrator flag, a `Membership` can add an account to an
organization's `Owners`. Treat the right to create forge resources in a
namespace an instance admits as administrator access to that Forgejo, and use
`allowedFrom` and separate instances where that is too much.

## What it reads

Every Secret and ConfigMap a resource *reads* — admin credentials, a user's
password, the value of an Actions secret — is resolved in the resource's own
namespace. No input reference has a `namespace` field. A resource cannot make
the controller read another namespace's Secret on its behalf.

## What it writes

Credentials the controller generates — a user's password, token and SSH key,
deploy keys, an OAuth client's secret — go into Secrets, and so does the public
key of an SSH push mirror, for whatever installs it on the remote:

- in the resource's own namespace, labelled
  `app.kubernetes.io/managed-by: forgejo-controller` and owned by the resource, so
  they are garbage-collected with it;
- **with one exception**: an `OAuthApplication` may name another namespace in
  `spec.secretRef.namespace`, so that the credentials land beside their
  consumer (Envoy Gateway's `SecurityPolicy` reads them from its own
  namespace). The controller writes there with its own rights, so it writes
  only a Secret that does not exist yet or that it wrote for this very
  application — labelled with the application's name and namespace. Any
  other Secret under that name is refused, and so is deleting it. Whoever
  may create an `OAuthApplication` can still create new Secrets in other
  namespaces; grant it accordingly.

Forgejo hands out a token or an OAuth client secret exactly once, so the
generated Secret is the only copy; deleting it is how a credential is rotated.

## Ownership

Two resources naming the same Forgejo object are a conflict, not a race: the
older one owns it, and the younger goes to `Error` without a finalizer. So
deleting a duplicate manifest cannot delete the real object — only the owner's
deletion applies a `deletionPolicy`. A resource that has bound to an instance
stays bound; changing which `Forgejo` is the default cannot redirect it.

`deletionPolicy` defaults to `Retain` for what people use — users,
organizations, teams, repositories, memberships, branch protection — and to
`Delete` for credentials, so that a secret does not outlive its declaration.

## Rules for administrators

- Give the controller a **dedicated** administrator account, not a person's,
  so that what it did can be told apart from what people did, and its
  credentials can be rotated without locking anybody out.
- Point `spec.url` at the in-cluster Service where you can, and avoid
  `spec.insecure: true` outside of setting up; it turns off certificate
  verification for the administrator's credentials.
- Keep credentials Secrets out of Git in plain text.
- Set `spec.allowedFrom` on every instance in a cluster with more than one
  team, and grant the forge kinds through RBAC like Forgejo administrator
  rights.
- Watch `forgejo_controller_auth_errors_total`: a rise means credentials stopped
  working, or something is trying ones that never did.
