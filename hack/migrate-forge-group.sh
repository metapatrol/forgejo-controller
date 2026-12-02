#!/usr/bin/env bash
# Moves a cluster from forge-operator (API group forge.metapatrol.com, up to
# 0.16) to forgejo-controller (forgejo.metapatrol.com, from 0.17).
#
# Kubernetes cannot rename an API group. The resources are created again under
# the new group by whatever applies your manifests (Flux, kubectl), and this
# script moves what the new controller has to find and the manifests cannot
# carry: Secret ownership and labels, and each object's status. The order and
# the reasons are in docs/installation.md, "From forge-operator".
#
#   hack/migrate-forge-group.sh [--context CTX] [--dry-run] [--force] <step> [args]
#
# Steps, in the order they are run:
#
#   backup DIR   Writes every old-group resource, with its status, and every
#                Secret the old operator labelled to DIR (created with mode 0700).
#                It holds credentials: keep it off Git, delete it afterwards.
#   secrets      Strips owner references to the old group from every Secret,
#                and relabels the Secrets the old operator wrote: managed-by ->
#                forgejo-controller, forge.metapatrol.com/<x> ->
#                forgejo.metapatrol.com/<x>. A Secret it adopted rather than
#                wrote (owned, but not labelled) only loses the owner reference:
#                labelling it would make it the controller's to delete. Run it
#                before any old resource, CRD or Helm release is deleted:
#                Kubernetes collects the Secrets with their owner otherwise.
#   status       Copies .status from each old resource to the new resource of the
#                same kind, namespace and name. Run it after the new resources
#                exist and before the new controller starts.
#   finalizers   Removes the finalizers from every old resource, so that they can
#                be deleted. This does not touch Forgejo.
#   verify       Read-only: reports what is still to do.
#
# --dry-run prints what a step would change and changes nothing. Every step
# refuses to run while a forge-operator Pod is running (the old operator acts on
# deletions and fights relabelled Secrets); `status` also refuses while a
# forgejo-controller Pod is running. --force skips those two checks.
#
# Needs kubectl 1.24 or newer (for --subresource) and jq.
set -euo pipefail

OLD_GROUP=forge.metapatrol.com
NEW_GROUP=forgejo.metapatrol.com
VERSION=v1alpha1
OLD_MANAGER=forge-operator
NEW_MANAGER=forgejo-controller
MANAGED_BY=app.kubernetes.io/managed-by
KINDS=(forgejos organizations users teams memberships repositories webhooks
  actionsecrets actionvariables oauthapplications branchprotections)

DRY_RUN=false
FORCE=false
KUBECTL=(kubectl)

usage() {
  sed -n '2,/^set -euo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'
  exit "${1:-2}"
}

log() { printf '%s\n' "$*" >&2; }
die() {
  log "ERROR: $*"
  exit 1
}

# k runs kubectl against the chosen context.
k() { "${KUBECTL[@]}" "$@"; }

# change runs a mutating kubectl call, or prints it under --dry-run.
change() {
  if $DRY_RUN; then
    log "  would run: kubectl $*"
  else
    k "$@" >/dev/null
  fi
}

have_crd() { k get crd "$1" >/dev/null 2>&1; }

# running_pods prints the running Pods of an app.kubernetes.io/name.
running_pods() {
  k get pods -A -l "app.kubernetes.io/name=$1" --field-selector=status.phase=Running \
    -o jsonpath='{range .items[*]}{.metadata.namespace}/{.metadata.name}{"\n"}{end}'
}

require_stopped() {
  $FORCE && return 0
  local name pods
  for name in "$@"; do
    pods=$(running_pods "$name")
    [ -z "$pods" ] || die "$name is running ($(echo "$pods" | tr '\n' ' ')). Scale it to 0 first, or pass --force."
  done
}

# old_secrets prints, as one JSON list, every Secret the old operator wrote.
old_secrets() {
  k get secrets -A -l "$MANAGED_BY=$OLD_MANAGER" -o json | jq '.items'
}

# touched_secrets prints every Secret the old operator wrote or owns: the
# labelled ones, and the ones it adopted, which carry an owner reference only.
touched_secrets() {
  k get secrets -A -o json | jq --arg old "$OLD_GROUP/" --arg mb "$MANAGED_BY" --arg mgr "$OLD_MANAGER" '
    [.items[] | select(((.metadata.labels // {})[$mb] == $mgr)
      or ((.metadata.ownerReferences // []) | any(.apiVersion | startswith($old))))]'
}

step_backup() {
  local dir=${1:?backup needs a directory}
  require_stopped "$OLD_MANAGER"
  if $DRY_RUN; then
    local kind
    for kind in "${KINDS[@]}"; do
      have_crd "$kind.$OLD_GROUP" || continue
      log "  would save $(k get "$kind.$OLD_GROUP" -A -o name | wc -l) $kind"
    done
    log "  would save $(touched_secrets | jq length) Secrets"
    return
  fi
  [ ! -e "$dir" ] || die "$dir exists; pick a new directory, a backup is never overwritten"
  (umask 077 && mkdir -p "$dir")
  chmod 0700 "$dir"
  local kind
  for kind in "${KINDS[@]}"; do
    have_crd "$kind.$OLD_GROUP" || continue
    (umask 077 && k get "$kind.$OLD_GROUP" -A -o json >"$dir/$kind.json")
    log "saved $(jq '.items | length' "$dir/$kind.json") $kind"
  done
  (umask 077 && touched_secrets >"$dir/secrets.json")
  log "saved $(jq length "$dir/secrets.json") Secrets to $dir (mode 0700, contains credentials)"
}

step_secrets() {
  require_stopped "$OLD_MANAGER"
  local secrets n i
  secrets=$(touched_secrets)
  n=$(jq length <<<"$secrets")
  log "$n Secrets labelled $MANAGED_BY=$OLD_MANAGER or owned by a $OLD_GROUP resource"
  for ((i = 0; i < n; i++)); do
    local s ns name patch
    s=$(jq ".[$i]" <<<"$secrets")
    ns=$(jq -r .metadata.namespace <<<"$s")
    name=$(jq -r .metadata.name <<<"$s")
    # One merge patch: the owner references without the old group's, and the
    # labels moved to the new prefix and the new manager. A merge patch
    # replaces a list whole, which is what ownerReferences needs; null removes
    # a label. Only a Secret the old operator labelled is relabelled.
    patch=$(jq -c --arg old "$OLD_GROUP" --arg new "$NEW_GROUP" \
      --arg mb "$MANAGED_BY" --arg oldmgr "$OLD_MANAGER" --arg mgr "$NEW_MANAGER" '
      (.metadata.ownerReferences // []) as $refs
      | ($refs | map(select(.apiVersion | startswith($old + "/") | not))) as $keep
      | (.metadata.labels // {}) as $l
      | ($l | to_entries | map(select(.key | startswith($old + "/")))) as $moved
      | {metadata: {}}
      | if $l[$mb] == $oldmgr then .metadata.labels = (
            ($moved | map({key: .key, value: null}) | from_entries)
            + ($moved | map({key: ($new + "/" + (.key | ltrimstr($old + "/"))), value: .value}) | from_entries)
            + {($mb): $mgr})
        else . end
      | if ($refs | length) != ($keep | length)
        then .metadata.ownerReferences = (if ($keep | length) == 0 then null else $keep end)
        else . end' <<<"$s")
    if [ "$patch" = '{"metadata":{}}' ]; then
      log "$ns/$name: nothing to change"
      continue
    fi
    log "$ns/$name: $(jq -c '{ownerReferences: (if .metadata | has("ownerReferences") then (.metadata.ownerReferences // "removed") else "unchanged" end), labels: (.metadata.labels // "unchanged")}' <<<"$patch")"
    change -n "$ns" patch secret "$name" --type=merge -p "$patch"
  done
}

step_status() {
  require_stopped "$OLD_MANAGER" "$NEW_MANAGER"
  local kind copied=0 missing=0
  for kind in "${KINDS[@]}"; do
    have_crd "$kind.$OLD_GROUP" || continue
    have_crd "$kind.$NEW_GROUP" || die "CRD $kind.$NEW_GROUP is missing: install forgejo-controller first"
    local old n i
    old=$(k get "$kind.$OLD_GROUP" -A -o json | jq '.items')
    n=$(jq length <<<"$old")
    for ((i = 0; i < n; i++)); do
      local ns name status
      ns=$(jq -r ".[$i].metadata.namespace" <<<"$old")
      name=$(jq -r ".[$i].metadata.name" <<<"$old")
      if ! k -n "$ns" get "$kind.$NEW_GROUP" "$name" >/dev/null 2>&1; then
        log "  MISSING $kind.$NEW_GROUP $ns/$name: not created yet, status not copied"
        missing=$((missing + 1))
        continue
      fi
      if [ "$(jq ".[$i].status // {} | length" <<<"$old")" -eq 0 ]; then
        log "$kind $ns/$name: no status to copy"
        continue
      fi
      # observedGeneration belongs to the old object's generation; dropping it
      # makes the new controller reconcile once, which is what is wanted.
      status=$(jq -c ".[$i] | {status: (.status | del(.observedGeneration))}" <<<"$old")
      log "$kind $ns/$name: $(jq -c '.status | keys' <<<"$status")"
      change -n "$ns" patch "$kind.$NEW_GROUP" "$name" --subresource=status --type=merge -p "$status"
      copied=$((copied + 1))
    done
  done
  log "status copied: $copied, missing: $missing"
  [ "$missing" -eq 0 ] || die "$missing resources have no counterpart in $NEW_GROUP yet"
}

step_finalizers() {
  require_stopped "$OLD_MANAGER"
  local kind
  for kind in "${KINDS[@]}"; do
    have_crd "$kind.$OLD_GROUP" || continue
    local line
    while read -r line; do
      [ -n "$line" ] || continue
      local ns=${line%% *} name=${line#* }
      log "$kind $ns/$name: finalizers removed"
      change -n "$ns" patch "$kind.$OLD_GROUP" "$name" --type=merge -p '{"metadata":{"finalizers":null}}'
    done < <(k get "$kind.$OLD_GROUP" -A -o json |
      jq -r '.items[] | select((.metadata.finalizers // []) | length > 0) | "\(.metadata.namespace) \(.metadata.name)"')
  done
}

step_verify() {
  local kind problems=0
  printf '%-20s %5s %5s %s\n' KIND OLD NEW "NOT YET UNDER $NEW_GROUP" >&2
  for kind in "${KINDS[@]}"; do
    local old_names="" new_names="" missing
    have_crd "$kind.$OLD_GROUP" && old_names=$(k get "$kind.$OLD_GROUP" -A -o json | jq -r '.items[] | "\(.metadata.namespace)/\(.metadata.name)"' | sort)
    have_crd "$kind.$NEW_GROUP" && new_names=$(k get "$kind.$NEW_GROUP" -A -o json | jq -r '.items[] | "\(.metadata.namespace)/\(.metadata.name)"' | sort)
    missing=$(comm -23 <(echo "$old_names" | sed '/^$/d') <(echo "$new_names" | sed '/^$/d') | tr '\n' ' ')
    printf '%-20s %5s %5s %s\n' "$kind" "$(echo "$old_names" | sed '/^$/d' | wc -l)" "$(echo "$new_names" | sed '/^$/d' | wc -l)" "$missing" >&2
    [ -z "$missing" ] || problems=$((problems + 1))
  done
  local secrets owned
  secrets=$(old_secrets | jq length)
  owned=$(k get secrets -A -o json | jq --arg old "$OLD_GROUP/" \
    '[.items[] | select((.metadata.ownerReferences // []) | any(.apiVersion | startswith($old)))] | length')
  log "Secrets still labelled $MANAGED_BY=$OLD_MANAGER: $secrets"
  log "Secrets still owned by a $OLD_GROUP resource: $owned"
  [ "$secrets" -eq 0 ] || problems=$((problems + 1))
  [ "$owned" -eq 0 ] || problems=$((problems + 1))
  log "running $OLD_MANAGER: $(running_pods "$OLD_MANAGER" | tr '\n' ' ')"
  log "running $NEW_MANAGER: $(running_pods "$NEW_MANAGER" | tr '\n' ' ')"
  [ "$problems" -eq 0 ] && log "nothing left to migrate" || log "$problems open points"
}

main() {
  while [ $# -gt 0 ]; do
    case $1 in
    --context) KUBECTL+=(--context "${2:?--context needs a value}") && shift 2 ;;
    --dry-run) DRY_RUN=true && shift ;;
    --force) FORCE=true && shift ;;
    -h | --help) usage 0 ;;
    -*) die "unknown flag $1" ;;
    *) break ;;
    esac
  done
  command -v jq >/dev/null || die "jq is required"
  local step=${1:-}
  [ -n "$step" ] || usage
  shift
  $DRY_RUN && log "dry run: nothing is changed"
  case $step in
  backup) step_backup "$@" ;;
  secrets) step_secrets ;;
  status) step_status ;;
  finalizers) step_finalizers ;;
  verify) step_verify ;;
  *) die "unknown step $step" ;;
  esac
}

main "$@"
