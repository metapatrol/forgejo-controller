#!/bin/bash
# The two Forgejo resources the cluster suite needs, for a cluster that has the
# instances but not the objects that bind them to the controller.
#
# A fresh CAPI test cluster arrives with Forgejo running in two namespaces and no
# Forgejo CR anywhere: the payload deploys the instances, and nothing declares
# them. That gap cost the last two runs a manual step that is easy to get subtly
# wrong — a URL pointing at an ingress instead of the Service, or credentials
# read from the wrong namespace.
#
# Separate from edge-cases.sh on purpose. That script creates and removes only
# what it owns, and an instance is not that: it outlives the run, and deleting it
# would take every resource bound to it. So this is a step you take once per
# cluster, deliberately.
#
#   FORGEJO_A=forgejo-a FORGEJO_B=forgejo-b ./tests/cluster/fixtures.sh
#
# Idempotent: a Forgejo that is already there is left exactly as it is.
set -u

A="${FORGEJO_A:-forgejo-a}"
B="${FORGEJO_B:-forgejo-b}"
K=kubectl

fail(){ printf "  \033[31m%s\033[0m\n" "$1"; exit 2; }

for ns in "$A" "$B"; do
  $K get ns "$ns" >/dev/null 2>&1 || fail "namespace $ns does not exist"
  $K get secret forgejo-admin -n "$ns" >/dev/null 2>&1 \
    || fail "no forgejo-admin Secret in $ns; the instance has to be up first"

  # The Service, not an ingress: this is the controller's own API traffic, and it
  # stays inside the cluster. Named rather than guessed, because a chart may
  # call it something else.
  svc=$($K get svc -n "$ns" -o name 2>/dev/null | grep -E '/.*-http$' | head -1 | cut -d/ -f2)
  [ -n "$svc" ] || fail "no *-http Service in $ns to point spec.url at"

  if $K get forgejo default -n "$ns" >/dev/null 2>&1; then
    echo "  forgejo/default in $ns is already there, leaving it alone"
    continue
  fi
  cat <<EOF | $K apply -f - >/dev/null
apiVersion: forgejo.metapatrol.com/v1alpha1
kind: Forgejo
metadata:
  name: default
  namespace: $ns
spec:
  url: http://$svc.$ns.svc.cluster.local:3000
  credentialsSecretRef:
    name: forgejo-admin
EOF
  echo "  forgejo/default created in $ns -> http://$svc.$ns.svc.cluster.local:3000"
done

for ns in "$A" "$B"; do
  for _ in $(seq 1 20); do
    [ "$($K get forgejo default -n "$ns" -o jsonpath='{.status.phase}' 2>/dev/null)" = "Ready" ] && break
    sleep 3
  done
  phase=$($K get forgejo default -n "$ns" -o jsonpath='{.status.phase}' 2>/dev/null)
  err=$($K get forgejo default -n "$ns" -o jsonpath='{.status.lastError}' 2>/dev/null)
  if [ "$phase" != "Ready" ]; then
    printf "  \033[31m%s\033[0m\n" "forgejo/default in $ns is $phase: $err"
    exit 2
  fi
  echo "  forgejo/default in $ns is Ready"
done
