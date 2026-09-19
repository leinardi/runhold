#!/usr/bin/env bash
# shellcheck source-path=SCRIPTDIR
#
# Runhold lab: deploys a broad, repeatable set of runtime scenarios on the local Docker engine and
# removes exactly what it deployed.
#
#   lab.sh up     [all|standalone|compose|swarm]   deploy (idempotent)
#   lab.sh down                                     remove everything carrying this lab's ID
#   lab.sh status                                   list the lab's objects
#   lab.sh bump                                     publish a new digest for rhlab/app:stable
#   lab.sh reset  [all|standalone|compose|swarm]   down, then up
#
# Environment: LAB_REGISTRY_PORT (default 5055), LAB_PURGE_IMAGES=1 (down also removes the images
# the lab pulled that were absent before).

set -euo pipefail

LAB_SH_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=lib.sh
. "$LAB_SH_DIR/lib.sh"
# shellcheck source=registry.sh
. "$LAB_SH_DIR/registry.sh"
# shellcheck source=standalone.sh
. "$LAB_SH_DIR/standalone.sh"

# Scopes implemented so far, in deployment order.
LAB_SCOPES="standalone"

usage() {
	sed -n '4,15p' "$LAB_SH_DIR/lab.sh" | sed 's/^# \{0,1\}//' >&2
	exit 2
}

# resolve_scopes SCOPE: prints the scopes a request covers.
resolve_scopes() {
	case "$1" in
	all) echo "$LAB_SCOPES" ;;
	standalone) echo "$1" ;;
	compose | swarm) die "the $1 scope is not available yet" ;;
	*) usage ;;
	esac
}

cmd_up() {
	local scopes scope
	scopes=$(resolve_scopes "${1:-all}")
	preflight_docker
	state_load
	state_new_id
	# Every check runs before the first object is created, so a refused up leaves nothing behind.
	guard_foreign_labs
	for scope in $scopes; do
		"preflight_$scope"
	done
	state_save
	log "lab ID $LAB_ID; deploying: $scopes"
	for scope in $scopes; do
		"up_$scope"
	done
	log "lab is up; run 'lab.sh status' to see it"
}

# purge_pulled_images: removes the images the lab pulled that were absent before (LAB_PURGE_IMAGES=1).
purge_pulled_images() {
	local ref err keep=""
	for ref in $LAB_PULLED_IMAGES; do
		image_present "$ref" || continue
		if err=$(docker rmi "$ref" 2>&1 >/dev/null); then
			log "purged $ref"
			continue
		fi
		case "$err" in
		*"No such"* | *"not found"*) ;;
		*conflict* | *"being used"* | *"is using"*)
			warn "kept $ref: it is used outside the lab now ($err)"
			;;
		*)
			warn "could not purge $ref: $err"
			LAB_FAILURES=$((LAB_FAILURES + 1))
			keep="${keep:+$keep }$ref"
			;;
		esac
	done
	LAB_PULLED_IMAGES=$keep
}

cmd_down() {
	if [ ! -f "$LAB_STATE_FILE" ]; then
		log "no lab state in this checkout; nothing to remove"
		return 0
	fi
	preflight_docker
	state_load
	LAB_FAILURES=0
	log "removing lab $LAB_ID"

	rm_labeled service
	rm_labeled container
	local kind
	for kind in volume network secret config; do
		rm_labeled "$kind"
	done
	rm_labeled image
	if [ "$LAB_PURGE_IMAGES" = 1 ]; then
		purge_pulled_images
	fi

	local residue
	residue=$(residue_report)
	if [ "$LAB_FAILURES" -gt 0 ] || [ -n "$residue" ]; then
		state_save
		[ -z "$residue" ] || printf 'left behind:\n%s\n' "$residue" >&2
		warn "teardown incomplete ($LAB_FAILURES failure(s)); state kept in $LAB_STATE_FILE, run down again to retry"
		return 1
	fi
	if [ -n "$LAB_SWARM_CREATED_ID" ]; then
		state_save
		log "lab objects removed; the swarm leave is still pending, state kept"
		return 0
	fi
	if [ -n "$LAB_PULLED_IMAGES" ]; then
		# Deleting the state would forget which cached images the lab pulled, and a later up would
		# find them present and never record them again.
		state_save
		log "lab objects removed; state kept to remember the images the lab pulled"
		log "run 'LAB_PURGE_IMAGES=1 lab.sh down' to remove them too"
		return 0
	fi
	rm -f "$LAB_STATE_FILE"
	rmdir "$LAB_STATE_DIR" 2>/dev/null || true
	log "lab removed"
}

cmd_status() {
	if [ ! -f "$LAB_STATE_FILE" ]; then
		log "no lab state in this checkout"
		return 0
	fi
	preflight_docker
	state_load
	local filter
	filter=$(lab_filter)
	echo "lab ID: $LAB_ID"
	echo
	echo "== containers"
	docker ps -a --filter "$filter" --format 'table {{.Names}}\t{{.Image}}\t{{.Status}}'
	if [ "$(ownership container rhlab-oom)" = mine ]; then
		docker inspect --format 'rhlab-oom: OOMKilled={{.State.OOMKilled}} ExitCode={{.State.ExitCode}}' rhlab-oom
	fi
	if [ "$(ownership container rhlab-start-failed)" = mine ]; then
		docker inspect --format 'rhlab-start-failed: {{.State.Status}} ExitCode={{.State.ExitCode}} Error={{printf "%q" .State.Error}}' rhlab-start-failed
	fi
	if swarm_is_manager; then
		echo
		echo "== services"
		docker service ls --filter "$filter"
	fi
	echo
	echo "== volumes"
	docker volume ls --filter "$filter"
	echo
	echo "== networks"
	docker network ls --filter "$filter"
	echo
	echo "== images"
	docker images -a --filter "$filter"
	if swarm_is_manager; then
		echo
		echo "== secrets"
		docker secret ls --filter "$filter"
		echo
		echo "== configs"
		docker config ls --filter "$filter"
	fi
}

cmd_bump() {
	[ -f "$LAB_STATE_FILE" ] || die "no lab state in this checkout; run 'lab.sh up' first"
	preflight_docker
	state_load
	registry_bump
}

main() {
	[ $# -ge 1 ] || usage
	local cmd=$1
	shift
	case "$cmd" in
	up)
		[ $# -le 1 ] || usage
		cmd_up "$@"
		;;
	down | status | bump)
		[ $# -eq 0 ] || usage
		"cmd_$cmd"
		;;
	reset)
		[ $# -le 1 ] || usage
		resolve_scopes "${1:-all}" >/dev/null
		cmd_down
		cmd_up "$@"
		;;
	-h | --help | help) usage ;;
	*) usage ;;
	esac
}

main "$@"
