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
#   hack/migrate-forge-group.sh [--context CTX] [--dry-run] [--force] [--overwrite] <step> [args]
#
# Steps, in the order they are run:
#
#   backup DIR   Writes every old-group resource, with its status, and every
#                Secret the old controller labelled to DIR (created with mode 0700).
#                It holds credentials: keep it off Git, delete it afterwards.
#   secrets      Strips owner references to the old group from every Secret,
#                and relabels the Secrets the old controller wrote: managed-by ->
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
#                be deleted. This does not touch Forgejo. It refuses while any
#                Secret is still owned by an old resource or still labelled for
#                the old controller: deleting the old resources would collect it.
#   verify       Read-only: reports what is still to do.
#
# Two more steps, for when something went wrong:
#
#   restore DIR  Creates every Secret from the backup in DIR that no longer
#                exists, labelled for the new controller and without owner
#                references to the old group. An existing Secret is left alone and
#                reported when its data differs from the backup; --overwrite
#                replaces its data with the backup's. Run it before the new
#                controller next reconciles the owning User: a User whose
#                credentials Secret is missing gets a fresh password Forgejo does
#                not know, and one whose token Secret is missing has its token
#                revoked and replaced.
#   rollback DIR Puts the labels of every Secret in the backup back as they were
#                and removes owner references to the new group, so that the old
#                controller recognises its Secrets again. Run it with the new
#                controller at 0 replicas, before the old one starts. The old
#                controller puts its owner references back, so after a rollback the
#                `secrets` step has to run again, in full, before the next attempt.
#
# --dry-run prints what a step would change and changes nothing. Every step
# refuses to run while a forge-operator Pod is running (the old operator acts on
# deletions and fights relabelled Secrets); `status` and `rollback` also refuse
# while a forgejo-controller Pod is running. --force skips those checks and the
# Secret check of `finalizers`.
#
# Do not pipe a step into head or anything else that stops reading early: the
# pipe's SIGPIPE ends the step halfway, and nothing says so. Run `verify`
# afterwards either way.
#
# Needs kubectl 1.24 or newer (for --subresource) and jq.
set -euo pipefail

OLD_GROUP=forge.metapatrol.com
NEW_GROUP=forgejo.metapatrol.com
OLD_MANAGER=forge-operator
NEW_MANAGER=forgejo-controller
MANAGED_BY=app.kubernetes.io/managed-by
KINDS=(forgejos organizations users teams memberships repositories webhooks
  actionsecrets actionvariables oauthapplications branchprotections)

DRY_RUN=false
FORCE=false
OVERWRITE=false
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

# old_secrets prints, as one JSON list, every Secret the old controller wrote.
old_secrets() {
  k get secrets -A -l "$MANAGED_BY=$OLD_MANAGER" -o json | jq '.items'
}

# touched_secrets prints every Secret the old controller wrote or owns: the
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
    # a label. Only a Secret the old controller labelled is relabelled.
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

# pending_secrets prints how many Secrets still carry the old controller's label
# or an owner reference to the old group.
pending_secrets() {
  k get secrets -A -o json | jq --arg old "$OLD_GROUP/" --arg mb "$MANAGED_BY" --arg mgr "$OLD_MANAGER" '
    [.items[] | select(((.metadata.labels // {})[$mb] == $mgr)
      or ((.metadata.ownerReferences // []) | any(.apiVersion | startswith($old))))] | length'
}

step_finalizers() {
  require_stopped "$OLD_MANAGER"
  if ! $FORCE; then
    local pending
    pending=$(pending_secrets)
    [ "$pending" -eq 0 ] || die "$pending Secrets are still owned by a $OLD_GROUP resource or labelled $MANAGED_BY=$OLD_MANAGER: run the secrets step first, then verify"
  fi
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

# backup_secrets reads the Secrets of a backup directory.
backup_secrets() {
  local dir=${1:?the step needs the backup directory}
  [ -r "$dir/secrets.json" ] || die "$dir/secrets.json not found"
  jq '.' "$dir/secrets.json"
}

# migrated turns a backed-up Secret into the Secret the new controller expects:
# no server-set metadata, no owner references to the old group, and, if the old
# controller wrote it, its labels.
migrated() {
  jq -c --arg old "$OLD_GROUP" --arg new "$NEW_GROUP" --arg mb "$MANAGED_BY" \
    --arg oldmgr "$OLD_MANAGER" --arg mgr "$NEW_MANAGER" '
    (.metadata.labels // {}) as $l
    | .metadata |= (del(.uid, .resourceVersion, .creationTimestamp, .managedFields, .generation)
      | .ownerReferences = ((.ownerReferences // []) | map(select(.apiVersion | startswith($old + "/") | not)))
      | if (.ownerReferences | length) == 0 then del(.ownerReferences) else . end)
    | if $l[$mb] == $oldmgr then .metadata.labels = (
          ($l | with_entries(if .key | startswith($old + "/")
            then .key = ($new + "/" + (.key | ltrimstr($old + "/"))) else . end))
          + {($mb): $mgr})
      else . end'
}

step_restore() {
  local secrets n i created=0 differ=0
  secrets=$(backup_secrets "${1:-}")
  n=$(jq length <<<"$secrets")
  for ((i = 0; i < n; i++)); do
    local s ns name live want
    s=$(jq ".[$i]" <<<"$secrets")
    ns=$(jq -r .metadata.namespace <<<"$s")
    name=$(jq -r .metadata.name <<<"$s")
    want=$(migrated <<<"$s")
    if ! live=$(k -n "$ns" get secret "$name" -o json 2>/dev/null); then
      log "$ns/$name: missing, recreated from the backup"
      if $DRY_RUN; then
        log "  would create it with labels $(jq -c '.metadata.labels // {}' <<<"$want")"
      else
        k create -f - <<<"$want" >/dev/null
      fi
      created=$((created + 1))
      continue
    fi
    if [ "$(jq -c '.data // {}' <<<"$live")" = "$(jq -c '.data // {}' <<<"$s")" ]; then
      continue
    fi
    differ=$((differ + 1))
    if $OVERWRITE; then
      log "$ns/$name: data differs from the backup, replaced with the backup's"
      change -n "$ns" patch secret "$name" --type=merge -p "$(jq -c '{data: .data}' <<<"$s")"
    else
      log "$ns/$name: data differs from the backup, left alone (--overwrite replaces it)"
    fi
  done
  log "recreated: $created, differing: $differ"
}

step_rollback() {
  require_stopped "$OLD_MANAGER" "$NEW_MANAGER"
  local secrets n i
  secrets=$(backup_secrets "${1:-}")
  n=$(jq length <<<"$secrets")
  for ((i = 0; i < n; i++)); do
    local s ns name live patch
    s=$(jq ".[$i]" <<<"$secrets")
    ns=$(jq -r .metadata.namespace <<<"$s")
    name=$(jq -r .metadata.name <<<"$s")
    if ! live=$(k -n "$ns" get secret "$name" -o json 2>/dev/null); then
      log "$ns/$name: MISSING, run restore first"
      continue
    fi
    # The labels as the backup has them, minus whatever the migration added
    # under the new prefix; owner references without the new group's.
    patch=$(jq -c -n --argjson live "$live" --argjson old "$s" --arg new "$NEW_GROUP" --arg mb "$MANAGED_BY" '
      ($live.metadata.labels // {}) as $now
      | ($old.metadata.labels // {}) as $was
      | ($live.metadata.ownerReferences // []) as $refs
      | ($refs | map(select(.apiVersion | startswith($new + "/") | not))) as $keep
      | {metadata: {labels: (
            ($now | to_entries | map(.key as $k | select(($k | startswith($new + "/")) and ($was | has($k) | not)) | {key, value: null}) | from_entries)
            + (if ($was | has($mb)) then {} else (if ($now | has($mb)) then {($mb): null} else {} end) end)
            + $was)}}
      | if ($refs | length) != ($keep | length)
        then .metadata.ownerReferences = (if ($keep | length) == 0 then null else $keep end)
        else . end')
    log "$ns/$name: labels back to the backup's$(jq -r 'if .metadata | has("ownerReferences") then ", new-group owner references removed" else "" end' <<<"$patch")"
    change -n "$ns" patch secret "$name" --type=merge -p "$patch"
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
    --overwrite) OVERWRITE=true && shift ;;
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
  restore) step_restore "$@" ;;
  rollback) step_rollback "$@" ;;
  *) die "unknown step $step" ;;
  esac
}

main "$@"
