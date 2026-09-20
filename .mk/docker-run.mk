# Local snippet (NOT part of make-common): run runhold controller or agent
# containers locally for development / smoke testing.
#
# Controller: exposes the API/UI port and mounts a local config file.
# Agent: mounts the Docker socket so it can talk to the local Docker Engine.
#
# Override DOCKER_RUN_ARGS to pass extra flags to the binary:
#   make docker-run-controller DOCKER_RUN_ARGS="--log-level debug"
#   make docker-run-agent      DOCKER_RUN_ARGS="--log-level debug"

DOCKER_SOCKET   ?= /var/run/docker.sock
CONTROLLER_PORT ?= 8080
DOCKER_RUN_ARGS ?=
# auth.mode has no default and the controller refuses to start without one. The local smoke run
# uses none (unauthenticated, development only); override for anything reachable by others.
DOCKER_RUN_AUTH_MODE ?= none

# No volume is mounted: the image declares /data as a VOLUME and sets RUNHOLD_DB__PATH inside it,
# so a local smoke run gets an anonymous volume that --rm takes away with the container. Mount a
# named volume at /data to keep the database between runs.
# TODO: adjust port, volume paths, and env vars as configuration stabilises.
.PHONY: docker-run-controller
docker-run-controller: ## Run the controller image locally
	docker run --rm \
		--name "runhold-controller" \
		-p "$(CONTROLLER_PORT):$(CONTROLLER_PORT)" \
		-e "RUNHOLD_AUTH__MODE=$(DOCKER_RUN_AUTH_MODE)" \
		"$(IMAGE_REPO)-controller:$(IMAGE_TAG)" \
		$(DOCKER_RUN_ARGS)

# Agent requires Docker socket access to talk to the local Docker Engine.
# It runs as root because socket ownership is typically root:docker.
.PHONY: docker-run-agent
docker-run-agent: ## Run the agent image locally (mounts Docker socket)
	docker run --rm \
		--name "runhold-agent" \
		-v "$(DOCKER_SOCKET):/var/run/docker.sock" \
		"$(IMAGE_REPO)-agent:$(IMAGE_TAG)" \
		$(DOCKER_RUN_ARGS)
