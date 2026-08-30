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
# Needs: KUBECONFIG pointing at a cluster running forge-operator, with a Forgejo
# in each of the namespaces below, already Ready.
#
#   FORGEJO_A=forgejo-a FORGEJO_B=forgejo-b ./tests/cluster/edge-cases.sh
#
# It builds its own namespaces and resources and removes them on exit, including
# on failure. It does not touch anything it did not create, apart from the two
# Forgejo resources whose spec.default and spec.allowedFrom it sets and unsets.
# Edge-Cases gegen den echten Testcluster.
# Baut sich seinen Zustand selbst auf und raeumt am Ende ab.
A="${FORGEJO_A:-forgejo-a}"
B="${FORGEJO_B:-forgejo-b}"
K=kubectl
pass=0; fail=0
ok()  { printf "  \033[32m ok \033[0m %s\n" "$1"; pass=$((pass+1)); }
bad() { printf "  \033[31mFAIL\033[0m %s\n       erwartet: %s\n       bekommen: %s\n" "$1" "$2" "$3"; fail=$((fail+1)); }
want(){ if echo "$3" | grep -q -- "$2"; then ok "$1"; else bad "$1" "$2" "$3"; fi; }
f()   { $K get "$1" "$2" -n "$3" -o jsonpath="$4" 2>&1; }
apply(){ $K apply -f - 2>&1 | grep -v "unchanged\|created\|configured" || true; }

# Wartet, bis ein jsonpath ein Muster erfuellt, hoechstens $4 Sekunden.
until_match(){ # kind name ns jsonpath muster timeout
  local t=${6:-60}
  for _ in $(seq 1 $((t/3))); do
    echo "$(f "$1" "$2" "$3" "$4")" | grep -q -- "$5" && return 0
    sleep 3
  done
  return 1
}

cleanup(){
  for ns in ec-owner ec-dup ec-free; do
    $K delete organizations,actionsecrets -n $ns --all --timeout=60s >/dev/null 2>&1
    $K delete ns $ns --wait=false >/dev/null 2>&1
  done
  $K patch forgejo default -n ${A} --type merge -p '{"spec":{"default":false}}' >/dev/null 2>&1
  $K patch forgejo default -n ${B} --type merge -p '{"spec":{"default":false}}' >/dev/null 2>&1
  $K patch forgejo default -n ${A} --type json -p '[{"op":"remove","path":"/spec/allowedFrom"}]' >/dev/null 2>&1
}
trap cleanup EXIT
for ns in ec-owner ec-dup ec-free; do $K create ns $ns >/dev/null 2>&1; done

echo "=== 1. Claim: die aeltere Ressource besitzt die Organisation ==="
cat <<YAML | apply
apiVersion: forge.metapatrol.com/v1alpha1
kind: Organization
metadata: {name: shared, namespace: ec-owner}
spec: {forgejoRef: {name: default, namespace: ${A}}, displayName: "owner"}
YAML
until_match organization shared ec-owner '{.status.phase}' Ready 60 || echo "  (Besitzer wurde nicht Ready)"
cat <<YAML | apply
apiVersion: forge.metapatrol.com/v1alpha1
kind: Organization
metadata: {name: shared, namespace: ec-dup}
spec: {forgejoRef: {name: default, namespace: ${A}}, displayName: "loser"}
YAML
until_match organization shared ec-dup '{.status.phase}' Error 60
want "Verlierer geht auf Error"          "Error"          "$(f organization shared ec-dup '{.status.phase}')"
want "Verlierer nennt den Besitzer"      "ec-owner/shared" "$(f organization shared ec-dup '{.status.lastError}')"
want "Verlierer traegt keinen Finalizer" "^$"             "$(f organization shared ec-dup '{.metadata.finalizers}')"
want "Besitzer bleibt Ready"             "Ready"          "$(f organization shared ec-owner '{.status.phase}')"

echo "=== 2. Besitz wandert beim Loeschen des Besitzers ==="
$K delete organization shared -n ec-owner --timeout=60s >/dev/null 2>&1
until_match organization shared ec-dup '{.status.phase}' Ready 90
want "Zweitplatzierter uebernimmt"       "Ready"          "$(f organization shared ec-dup '{.status.phase}')"
want "und traegt jetzt einen Finalizer"  "forge-cleanup"  "$(f organization shared ec-dup '{.metadata.finalizers}')"

echo "=== 3. Default-Instanz, ohne forgejoRef ==="
$K patch forgejo default -n ${A} --type merge -p '{"spec":{"default":true}}' >/dev/null
cat <<YAML | apply
apiVersion: forge.metapatrol.com/v1alpha1
kind: Organization
metadata: {name: bare, namespace: ec-free}
spec: {displayName: "no ref"}
YAML
until_match organization bare ec-free '{.status.phase}' Ready 60
want "bindet an den Default"             "Ready"          "$(f organization bare ec-free '{.status.phase}')"
want "und schreibt die Bindung fest"     "${A}"      "$(f organization bare ec-free '{.status.forgejoRef.namespace}')"

echo "=== 4. Zweiter Default: beide Instanzen melden es ==="
$K patch forgejo default -n ${B} --type merge -p '{"spec":{"default":true}}' >/dev/null
until_match forgejo default ${A} '{.status.phase}' Error 60
want "Instanz A meldet den Konflikt"     "Error"             "$(f forgejo default ${A} '{.status.phase}')"
want "A nennt B"                         "${B}/default" "$(f forgejo default ${A} '{.status.lastError}')"
want "B nennt A"                         "${A}/default" "$(f forgejo default ${B} '{.status.lastError}')"
want "gebundene Ressource wandert nicht" "${A}"         "$(f organization bare ec-free '{.status.forgejoRef.namespace}')"

echo "=== 5. Kein Default, kein Ref ==="
$K patch forgejo default -n ${A} --type merge -p '{"spec":{"default":false}}' >/dev/null
$K patch forgejo default -n ${B} --type merge -p '{"spec":{"default":false}}' >/dev/null
cat <<YAML | apply
apiVersion: forge.metapatrol.com/v1alpha1
kind: Organization
metadata: {name: orphan, namespace: ec-free}
spec: {displayName: "nowhere"}
YAML
until_match organization orphan ec-free '{.status.lastError}' "spec.default" 60
want "unbindbar meldet den Grund"        "no Forgejo marked spec.default" "$(f organization orphan ec-free '{.status.lastError}')"

echo "=== 6. Umbinden wird verweigert ==="
$K patch organization bare -n ec-free --type merge -p '{"spec":{"forgejoRef":{"name":"default","namespace":"${B}"}}}' >/dev/null
until_match organization bare ec-free '{.status.lastError}' "rebinding" 60
want "Umbinden verweigert"               "rebinding is not automatic" "$(f organization bare ec-free '{.status.lastError}')"
want "und die Bindung bleibt"            "${A}"                  "$(f organization bare ec-free '{.status.forgejoRef.namespace}')"

echo "=== 7. allowedFrom ==="
$K patch forgejo default -n ${A} --type merge \
  -p '{"spec":{"allowedFrom":{"namespaceSelector":{"matchLabels":{"forge.metapatrol.com/attach":"true"}}}}}' >/dev/null
# Kein Anstupsen: der Watch auf die Forgejo muss die gebundene Ressource selbst
# wecken. Dass hier nichts nachhilft, ist der Test.
until_match organization shared ec-dup '{.status.lastError}' "may not bind" 90
want "Instanzaenderung weckt die Ressource" "may not bind" "$(f organization shared ec-dup '{.status.lastError}')"
$K label ns ec-dup forge.metapatrol.com/attach=true --overwrite >/dev/null
until_match organization shared ec-dup '{.status.phase}' Ready 90
want "gelabelt wird zugelassen"          "Ready"          "$(f organization shared ec-dup '{.status.phase}')"
$K patch forgejo default -n ${A} --type json -p '[{"op":"remove","path":"/spec/allowedFrom"}]' >/dev/null

echo
echo "=== $pass bestanden, $fail fehlgeschlagen ==="
exit $((fail > 0))
