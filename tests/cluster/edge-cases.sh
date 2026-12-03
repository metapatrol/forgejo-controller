#!/bin/bash
# Behaviour that only a real cluster can show: binding, ownership and the
# admission of one namespace by another's instance.
#
# The unit tests cover the same rules against a fake client, and they missed two
# things this found — that `omitempty` does nothing for a struct, so an optional
# field was not optional; and that a change to a Forgejo reached nothing bound to
# it. Both were invisible without an API server enforcing a schema and a manager
# running real watches.
#
# Needs: KUBECONFIG pointing at a cluster running forgejo-controller, with a Forgejo
# in each of the namespaces below, already Ready.
#
#   FORGEJO_A=forgejo-a FORGEJO_B=forgejo-b ./tests/cluster/edge-cases.sh
#
# It builds its own namespaces and resources and removes them on exit, including
# on failure. It does not touch anything it did not create, apart from the two
# Forgejo resources whose spec.default and spec.allowedFrom it sets and unsets.
A="${FORGEJO_A:-forgejo-a}"
B="${FORGEJO_B:-forgejo-b}"
K=kubectl
pass=0; fail=0
ok()  { printf "  \033[32m ok \033[0m %s\n" "$1"; pass=$((pass+1)); }
bad() { printf "  \033[31mFAIL\033[0m %s\n       want: %s\n       got:  %s\n" "$1" "$2" "$3"; fail=$((fail+1)); }
want(){ if echo "$3" | grep -q -- "$2"; then ok "$1"; else bad "$1" "$2" "$3"; fi; }
gone(){ if echo "$3" | grep -q -- "$2"; then bad "$1" "no $2" "$3"; else ok "$1"; fi; }
f()   { $K get "$1" "$2" -n "$3" -o jsonpath="$4" 2>&1; }
apply(){ $K apply -f - 2>&1 | grep -v "unchanged\|created\|configured" || true; }

# Waits until a jsonpath matches, or gives up.
until_match(){ # kind name ns jsonpath muster timeout
  local t=${6:-60}
  for _ in $(seq 1 $((t/3))); do
    echo "$(f "$1" "$2" "$3" "$4")" | grep -q -- "$5" && return 0
    sleep 3
  done
  return 1
}

cleanup(){
  # Delete the resources and wait: their finalizers have to run before the
  # namespaces go, or a following run starts against a namespace in Terminating.
  for ns in ec-owner ec-dup ec-free ec-repo ec-team; do
    $K delete repositories -n $ns --all --timeout=90s >/dev/null 2>&1
    $K delete teams -n $ns --all --timeout=90s >/dev/null 2>&1
    $K delete organizations,actionsecrets -n $ns --all --timeout=90s >/dev/null 2>&1
  done
  for ns in ec-owner ec-dup ec-free ec-repo ec-team; do
    $K delete ns $ns --wait=false >/dev/null 2>&1
  done
  $K patch forgejo default -n ${A} --type merge -p '{"spec":{"default":false}}' >/dev/null 2>&1
  $K patch forgejo default -n ${B} --type merge -p '{"spec":{"default":false}}' >/dev/null 2>&1
  $K patch forgejo default -n ${A} --type json -p '[{"op":"remove","path":"/spec/allowedFrom"}]' >/dev/null 2>&1
}
trap cleanup EXIT
# Preflight. Without this a cluster that is simply not set up reports seventeen
# failures instead of the one thing that is actually wrong.
preflight_failed=0
require(){ # description command...
  if "${@:2}" >/dev/null 2>&1; then return; fi
  printf "  \033[31mmissing\033[0m %s\n" "$1"; preflight_failed=1
}
require "a reachable cluster"                     $K version
require "the Forgejo CRD"                         $K get crd forgejos.forgejo.metapatrol.com
require "a Forgejo in $A"                         $K get forgejo default -n "$A"
require "a Forgejo in $B"                         $K get forgejo default -n "$B"
if [ "$preflight_failed" = 1 ]; then
  echo
  echo "Set FORGEJO_A / FORGEJO_B if the instances live elsewhere."
  echo "A cluster with the instances but no Forgejo objects — which is how a fresh"
  echo "one arrives — is one step away:  make cluster-fixtures"
  exit 2
fi
for ns in "$A" "$B"; do
  if ! until_match forgejo default "$ns" '{.status.phase}' Ready 60; then
    echo "  the Forgejo in $ns is not Ready; the controller has to be running first"
    exit 2
  fi
done

# A namespace from a previous run may still be Terminating. Creating resources in
# one that is fails, which is how two runs back to back produced a failure that
# had nothing to do with the controller.
for ns in ec-owner ec-dup ec-free; do
  for _ in $(seq 1 40); do
    phase=$($K get ns "$ns" -o jsonpath='{.status.phase}' 2>/dev/null)
    [ -z "$phase" ] && break            # gone
    [ "$phase" = Active ] && [ "$($K get organizations -n "$ns" --no-headers 2>/dev/null | wc -l)" = 0 ] && break
    sleep 3
  done
  $K create ns "$ns" >/dev/null 2>&1
  $K label ns "$ns" forgejo.metapatrol.com/attach- >/dev/null 2>&1
done

echo "== 1. the older resource owns the organisation"
cat <<YAML | apply
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Organization
metadata: {name: shared, namespace: ec-owner}
spec: {forgejoRef: {name: default, namespace: ${A}}, displayName: "owner"}
YAML
until_match organization shared ec-owner '{.status.phase}' Ready 60 || echo "  (the owner never became Ready)"
cat <<YAML | apply
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Organization
metadata: {name: shared, namespace: ec-dup}
spec: {forgejoRef: {name: default, namespace: ${A}}, displayName: "loser"}
YAML
until_match organization shared ec-dup '{.status.phase}' Error 60
want "the loser goes to Error"          "Error"          "$(f organization shared ec-dup '{.status.phase}')"
want "and names the owner"      "ec-owner/shared" "$(f organization shared ec-dup '{.status.lastError}')"
want "and carries no finalizer" "^$"             "$(f organization shared ec-dup '{.metadata.finalizers}')"
want "the owner stays Ready"             "Ready"          "$(f organization shared ec-owner '{.status.phase}')"

echo "== 2. ownership transfers when the owner is deleted"
$K delete organization shared -n ec-owner --timeout=60s >/dev/null 2>&1
until_match organization shared ec-dup '{.status.phase}' Ready 90
want "the runner-up takes over"       "Ready"          "$(f organization shared ec-dup '{.status.phase}')"
want "and now carries a finalizer"  "forge-cleanup"  "$(f organization shared ec-dup '{.metadata.finalizers}')"

echo "== 3. a resource with no forgejoRef binds to the default"
$K patch forgejo default -n ${A} --type merge -p '{"spec":{"default":true}}' >/dev/null
cat <<YAML | apply
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Organization
metadata: {name: bare, namespace: ec-free}
spec: {displayName: "no ref"}
YAML
until_match organization bare ec-free '{.status.phase}' Ready 60
want "binds to the default"             "Ready"          "$(f organization bare ec-free '{.status.phase}')"
want "and records the binding"     "${A}"      "$(f organization bare ec-free '{.status.forgejoRef.namespace}')"

echo "== 4. a second default is reported by both instances"
$K patch forgejo default -n ${B} --type merge -p '{"spec":{"default":true}}' >/dev/null
until_match forgejo default ${A} '{.status.phase}' Error 60
want "instance A reports the conflict"     "Error"             "$(f forgejo default ${A} '{.status.phase}')"
want "A names B"                         "${B}/default" "$(f forgejo default ${A} '{.status.lastError}')"
want "B names A"                         "${A}/default" "$(f forgejo default ${B} '{.status.lastError}')"
want "a bound resource does not move" "${A}"         "$(f organization bare ec-free '{.status.forgejoRef.namespace}')"

echo "== 5. no ref and no default is refused"
$K patch forgejo default -n ${A} --type merge -p '{"spec":{"default":false}}' >/dev/null
$K patch forgejo default -n ${B} --type merge -p '{"spec":{"default":false}}' >/dev/null
cat <<YAML | apply
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Organization
metadata: {name: orphan, namespace: ec-free}
spec: {displayName: "nowhere"}
YAML
until_match organization orphan ec-free '{.status.lastError}' "spec.default" 60
want "the reason is reported"        "no Forgejo marked spec.default" "$(f organization orphan ec-free '{.status.lastError}')"

echo "== 6. rebinding a bound resource is refused"
$K patch organization bare -n ec-free --type merge -p '{"spec":{"forgejoRef":{"name":"default","namespace":"${B}"}}}' >/dev/null
until_match organization bare ec-free '{.status.lastError}' "rebinding" 60
want "rebinding refused"               "rebinding is not automatic" "$(f organization bare ec-free '{.status.lastError}')"
want "and the binding stands"            "${A}"                  "$(f organization bare ec-free '{.status.forgejoRef.namespace}')"

echo "== 7. allowedFrom admits and refuses"
$K patch forgejo default -n ${A} --type merge \
  -p '{"spec":{"allowedFrom":{"namespaceSelector":{"matchLabels":{"forgejo.metapatrol.com/attach":"true"}}}}}' >/dev/null
# Nothing nudges the resource here. The watch on the Forgejo has to wake it by
# itself, and that it is left alone is the test.
until_match organization shared ec-dup '{.status.lastError}' "may not bind" 90
want "an instance change wakes the resource" "may not bind" "$(f organization shared ec-dup '{.status.lastError}')"
$K label ns ec-dup forgejo.metapatrol.com/attach=true --overwrite >/dev/null
until_match organization shared ec-dup '{.status.phase}' Ready 90
want "a labelled namespace is admitted"          "Ready"          "$(f organization shared ec-dup '{.status.phase}')"
$K patch forgejo default -n ${A} --type json -p '[{"op":"remove","path":"/spec/allowedFrom"}]' >/dev/null

echo "== 8. a failing sub-resource does not take the rest of the repository down"
# The credential points at a Secret that does not exist, so the mirror cannot be
# configured. The deploy key beside it is independent and has to be made anyway:
# a repository that silently ends up with no key because an unrelated remote was
# unreachable is the bug this guards.
$K create ns ec-repo >/dev/null 2>&1
cat <<EOF | apply
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Organization
metadata: {name: ec-sub, namespace: ec-repo}
spec: {forgejoRef: {name: default, namespace: ${A}}, deletionPolicy: Delete}
---
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Repository
metadata: {name: ec-subrepo, namespace: ec-repo}
spec:
  forgejoRef: {name: default, namespace: ${A}}
  ownerRef: {kind: Organization, name: ec-sub}
  deletionPolicy: Delete
  pushMirrors:
    - remoteAddress: http://example.invalid/x.git
      passwordSecretRef: {name: no-such-secret, key: token}
  deployKeys:
    - title: ec-key
      generate: {secretName: ec-generated-key}
EOF
until_match repository ec-subrepo ec-repo '{.status.phase}' Error 90
want "the mirror failure is reported"    "push mirrors"  "$(f repository ec-subrepo ec-repo '{.status.lastError}')"
want "the deploy key is made regardless" "ec-key"        "$(f repository ec-subrepo ec-repo '{.status.deployKeys[0].title}')"
want "and its material lands in a Secret" "id_ed25519"   "$($K get secret ec-generated-key -n ec-repo -o jsonpath='{.data}' 2>&1)"
want "owned by the repository"           "ec-subrepo"    "$($K get secret ec-generated-key -n ec-repo -o jsonpath='{.metadata.ownerReferences[0].name}' 2>&1)"

# With the mirror gone the repository has nothing left to fail on.
$K patch repository ec-subrepo -n ec-repo --type json -p '[{"op":"remove","path":"/spec/pushMirrors"}]' >/dev/null
until_match repository ec-subrepo ec-repo '{.status.phase}' Ready 90
want "and it recovers once the mirror is dropped" "Ready" "$(f repository ec-subrepo ec-repo '{.status.phase}')"

echo "== 9. an organization team reaches one repository"
# The grant that was missing: a team on this repository rather than on all of
# them. Everything goes in at once on purpose — the Repository is created before
# its teams exist in Forgejo, so reaching Ready at all is the Team watch doing
# its job. Without it the repository would sit at "not ready yet" until
# something else happened to touch it.
$K create ns ec-team >/dev/null 2>&1
cat <<EOF | apply
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Organization
metadata: {name: ec-teamorg, namespace: ec-team}
spec: {forgejoRef: {name: default, namespace: ${A}}, deletionPolicy: Delete}
---
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Team
metadata: {name: ec-one, namespace: ec-team}
spec:
  forgejoRef: {name: default, namespace: ${A}}
  organizationRef: ec-teamorg
  permission: write
  includesAllRepositories: false
  deletionPolicy: Delete
---
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Team
metadata: {name: ec-all, namespace: ec-team}
spec:
  forgejoRef: {name: default, namespace: ${A}}
  organizationRef: ec-teamorg
  permission: read
  includesAllRepositories: true
  deletionPolicy: Delete
---
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Repository
metadata: {name: ec-teamrepo, namespace: ec-team}
spec:
  forgejoRef: {name: default, namespace: ${A}}
  ownerRef: {kind: Organization, name: ec-teamorg}
  deletionPolicy: Delete
  teams:
    - teamRef: ec-one
    - teamRef: ec-all
EOF
until_match repository ec-teamrepo ec-team '{.status.phase}' Ready 150
want "a repository applied before its team settles anyway" "Ready"  "$(f repository ec-teamrepo ec-team '{.status.phase}')"
want "the team is granted this one repository"             "ec-one" "$(f repository ec-teamrepo ec-team '{.status.teams[*].name}')"
# This value exists nowhere in the manifest: it is read back from Forgejo, which
# is what makes it evidence that the grant is real and not just recorded.
want "and an org-wide team is seen for what it is"         "true"   "$(f repository ec-teamrepo ec-team '{.status.teams[?(@.name=="ec-all")].includesAllRepositories}')"

# Dropping the team from the manifest takes the access away — but only the grant
# this repository made. The org-wide one is the team's own, and Forgejo will not
# let a single repository opt out of it.
$K patch repository ec-teamrepo -n ec-team --type json -p '[{"op":"remove","path":"/spec/teams/0"}]' >/dev/null
until_match repository ec-teamrepo ec-team '{.status.teams[*].name}' ec-all 90
sleep 5
teams_now=$(f repository ec-teamrepo ec-team '{.status.teams[*].name}')
gone "the repository-level grant is revoked with the spec" "ec-one" "$teams_now"
want "and the org-wide one survives it"                    "ec-all" "$teams_now"

# A team from another organization cannot reach this repository. Forgejo answers
# that attempt with a 404 that reads like the repository is missing, so the
# controller refuses it by name instead of making the call.
cat <<EOF | apply
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Organization
metadata: {name: ec-otherorg, namespace: ec-team}
spec: {forgejoRef: {name: default, namespace: ${A}}, deletionPolicy: Delete}
---
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Team
metadata: {name: ec-outsider, namespace: ec-team}
spec:
  forgejoRef: {name: default, namespace: ${A}}
  organizationRef: ec-otherorg
  permission: read
  includesAllRepositories: false
  deletionPolicy: Delete
EOF
until_match team ec-outsider ec-team '{.status.phase}' Ready 90
$K patch repository ec-teamrepo -n ec-team --type json -p '[{"op":"add","path":"/spec/teams/-","value":{"teamRef":"ec-outsider"}}]' >/dev/null
until_match repository ec-teamrepo ec-team '{.status.phase}' Error 90
want "a team from another organization is refused" "belongs to organization" "$(f repository ec-teamrepo ec-team '{.status.lastError}')"

echo
echo "== $pass passed, $fail failed"
exit $((fail > 0))
