#!/usr/bin/env bash
#
# This file is part of Runhold.
#
# Copyright (c) 2026 Roberto Leinardi
#
# Runhold is free software: you can redistribute it and/or modify
# it under the terms of the GNU General Public License as published by
# the Free Software Foundation, either version 3 of the License, or
# (at your option) any later version.
#
# Runhold is distributed in the hope that it will be useful,
# but WITHOUT ANY WARRANTY; without even the implied warranty of
# MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
# GNU General Public License for more details.
#
# You should have received a copy of the GNU General Public License
# along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
#
# shellcheck shell=bash
#
# Local registry for the stale-digest scenarios. Sourced by lab.sh after lib.sh.
#
# The registry binds to 127.0.0.1 only. Docker treats 127.0.0.0/8 as an insecure registry by
# default and go-containerregistry speaks plain HTTP to localhost, so no daemon config is needed.

REGISTRY_NAME="rhlab-registry"
REGISTRY_VOLUME="rhlab-registry-data"
APP_REPO="localhost:$LAB_REGISTRY_PORT/rhlab/app"
APP_REF="$APP_REPO:stable"
REGISTRY_URL="http://127.0.0.1:$LAB_REGISTRY_PORT"

registry_ready() { curl -fsS -o /dev/null "$REGISTRY_URL/v2/"; }

# True when the registry container this lab owns is running and publishes the configured port.
registry_running_here() {
	[ "$(ownership container "$REGISTRY_NAME")" = mine ] || return 1
	[ "$(docker inspect --format '{{.State.Running}}' "$REGISTRY_NAME" 2>/dev/null)" = true ] || return 1
	docker port "$REGISTRY_NAME" 5000/tcp 2>/dev/null | grep -qxF "127.0.0.1:$LAB_REGISTRY_PORT"
}

port_in_use() { (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }

preflight_registry() {
	command -v curl >/dev/null 2>&1 || die "curl is required to probe the lab registry"
	guard_names container "$REGISTRY_NAME"
	guard_names volume "$REGISTRY_VOLUME"
	if image_present "$APP_REF" &&
		[ "$(docker image inspect --format "{{index .Config.Labels \"$LAB_LABEL\"}}" "$APP_REF")" != "$LAB_ID" ]; then
		die "image $APP_REF already exists and was not built by this lab; refusing to adopt it"
	fi
	if ! registry_running_here && port_in_use "$LAB_REGISTRY_PORT"; then
		die "port $LAB_REGISTRY_PORT on 127.0.0.1 is taken; set LAB_REGISTRY_PORT to a free port"
	fi
}

# registry_has_tag: true when the registry already serves rhlab/app:stable.
registry_has_tag() {
	curl -fsS -o /dev/null -I \
		-H 'Accept: application/vnd.oci.image.index.v1+json' \
		-H 'Accept: application/vnd.oci.image.manifest.v1+json' \
		-H 'Accept: application/vnd.docker.distribution.manifest.list.v2+json' \
		-H 'Accept: application/vnd.docker.distribution.manifest.v2+json' \
		"$REGISTRY_URL/v2/rhlab/app/manifests/stable"
}

# app_build REV: builds rhlab/app:stable from a stdin Dockerfile. Building (rather than retagging
# alpine) is what gives the image the ownership label, so down can find it even once it is untagged.
app_build() {
	printf 'FROM %s\nLABEL %s=%s rhlab.rev=%s\n' "$IMG_ALPINE" "$LAB_LABEL" "$LAB_ID" "$1" |
		docker build --quiet -t "$APP_REF" - >/dev/null || die "could not build $APP_REF"
}

app_push() { docker push --quiet "$APP_REF" >/dev/null || die "could not push $APP_REF"; }

registry_up() {
	ensure_image "$IMG_REGISTRY"
	ensure_image "$IMG_ALPINE"
	if [ "$(ownership volume "$REGISTRY_VOLUME")" = absent ]; then
		docker volume create --label "$LAB_LABEL=$LAB_ID" --label "$MANAGED_LABEL" "$REGISTRY_VOLUME" >/dev/null
	fi
	if ! registry_running_here; then
		if [ "$(ownership container "$REGISTRY_NAME")" = mine ]; then
			docker rm -f "$REGISTRY_NAME" >/dev/null
		fi
		log "starting registry on 127.0.0.1:$LAB_REGISTRY_PORT"
		docker run -d --name "$REGISTRY_NAME" \
			--label "$LAB_LABEL=$LAB_ID" --label "$MANAGED_LABEL" "${LOG_ARGS[@]}" \
			-p "127.0.0.1:$LAB_REGISTRY_PORT:5000" -v "$REGISTRY_VOLUME:/var/lib/registry" \
			"$IMG_REGISTRY" >/dev/null
	fi
	wait_for 30 "the lab registry" registry_ready || die "the lab registry did not come up"

	# Seed only what is missing, so a repeated up keeps an earlier bump in place.
	if ! image_present "$APP_REF"; then
		log "seeding $APP_REF"
		app_build 0
		app_push
	elif ! registry_has_tag; then
		log "pushing $APP_REF to a fresh registry"
		app_push
	fi
}

# registry_bump: publishes a new digest under rhlab/app:stable while the local tag keeps pointing at
# the old image, the same move as push_over in testenv/tests/integration/compose_fixture.rs.
# Containers that run app:stable keep a named reference, and the registry now advertises a newer
# digest.
registry_bump() {
	registry_running_here || die "the lab registry is not running; run 'lab.sh up' first"
	image_present "$APP_REF" || die "$APP_REF is not present locally; run 'lab.sh up' first"
	local old_id new_id
	old_id=$(docker image inspect --format '{{.Id}}' "$APP_REF")
	app_build "$(date +%s)"
	new_id=$(docker image inspect --format '{{.Id}}' "$APP_REF")
	if ! docker push --quiet "$APP_REF" >/dev/null; then
		docker tag "$old_id" "$APP_REF"
		die "could not push $APP_REF; local tag restored to $old_id"
	fi
	docker tag "$old_id" "$APP_REF"
	log "bumped $APP_REF in the registry to $new_id; local tag restored to $old_id"
	log "the new image is now untagged locally; it carries the lab ID, so 'lab.sh down' removes it"
}
