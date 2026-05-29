# Local snippet (NOT part of make-common): run driftlock controller or agent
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

# TODO: adjust port, volume paths, and env vars as configuration stabilises.
.PHONY: docker-run-controller
docker-run-controller: ## Run the controller image locally
	docker run --rm \
		--name "driftlock-controller" \
		-p "$(CONTROLLER_PORT):$(CONTROLLER_PORT)" \
		"$(IMAGE_REPO)-controller:$(IMAGE_TAG)" \
		$(DOCKER_RUN_ARGS)

# Agent requires Docker socket access to talk to the local Docker Engine.
# It runs as root because socket ownership is typically root:docker.
.PHONY: docker-run-agent
docker-run-agent: ## Run the agent image locally (mounts Docker socket)
	docker run --rm \
		--name "driftlock-agent" \
		-v "$(DOCKER_SOCKET):/var/run/docker.sock" \
		"$(IMAGE_REPO)-agent:$(IMAGE_TAG)" \
		$(DOCKER_RUN_ARGS)
