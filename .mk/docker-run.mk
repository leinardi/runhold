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

ifndef MK_LOCAL_DOCKER_RUN_INCLUDED
MK_LOCAL_DOCKER_RUN_INCLUDED := 1

# Local snippet (NOT part of make-common): run runhold controller or agent
# containers locally for development / smoke testing.
#
# Controller: exposes the API/UI port and mounts a local config file.
# Agent: mounts the Docker socket so it can talk to the local Docker Engine.
#
# Override DOCKER_RUN_ARGS to pass extra flags to the binary:
#   make docker-run-controller DOCKER_RUN_ARGS="--log-level debug"
#   make docker-run-agent      DOCKER_RUN_ARGS="--log-level debug"
#
# make docker-run is the containerized counterpart of make run: it builds and loads the controller
# and agent images, then scripts/docker-run.sh starts both on a private network, the controller on
# loopback, and removes what it created when either stops. make docker-run-clean removes a stack a
# killed run left behind.

DOCKER_SOCKET   ?= /var/run/docker.sock
CONTROLLER_PORT ?= 8080
DOCKER_RUN_ARGS ?=
# auth.mode has no default and the controller refuses to start without one. The local smoke run
# uses none (unauthenticated, development only); override for anything reachable by others.
DOCKER_RUN_AUTH_MODE ?= none

# The host address the controller is published on. Loopback by default: auth.mode=none next to an
# agent holding the host's Docker socket is root on this machine for anyone who can reach the port.
# Set it to another address only on a network you trust.
DOCKER_RUN_BIND ?= 127.0.0.1

# Which controller image make docker-run starts: controller (the default), or its Rust build
# rust-controller. Checked against that exact list when the Makefile is read, as the agent image
# below is, because the value names a make target and must never reach a recipe as anything else.
# Both images take the same environment and need no command-line flag, so nothing else follows it.
DOCKER_RUN_CONTROLLER_IMAGE ?= controller
ifeq ($(and $(filter 1,$(words $(DOCKER_RUN_CONTROLLER_IMAGE))),$(filter controller rust-controller,$(DOCKER_RUN_CONTROLLER_IMAGE))),)
$(error DOCKER_RUN_CONTROLLER_IMAGE must be exactly one of controller or rust-controller)
endif

# Which agent image make docker-run starts: agent, or agent-compose (the default, so Compose
# refresh works), or their Rust builds rust-agent and rust-agent-compose. Checked against that
# exact list when the Makefile is read, because the value names a make target and must never reach
# a recipe as anything else.
DOCKER_RUN_AGENT_IMAGE ?= agent-compose
ifeq ($(and $(filter 1,$(words $(DOCKER_RUN_AGENT_IMAGE))),$(filter agent agent-compose rust-agent rust-agent-compose,$(DOCKER_RUN_AGENT_IMAGE))),)
$(error DOCKER_RUN_AGENT_IMAGE must be exactly one of agent, agent-compose, rust-agent or rust-agent-compose)
endif

# The image's implementation, which picks the config flag's spelling in the script. Derived, never
# set: an override naming the other implementation would hand the agent a flag it refuses.
override DOCKER_RUN_AGENT_IMPL := $(if $(filter rust-%,$(DOCKER_RUN_AGENT_IMAGE)),rust,go)

# Optional, one absolute path each, handed to the script through the environment: an agent config
# file, and a directory the agent must see at the same absolute path (make lab-docker-run sets both).
DOCKER_RUN_AGENT_CONFIG ?=
DOCKER_RUN_IDENTITY_DIR ?=

# No volume is mounted: the image declares /data as a VOLUME and sets RUNHOLD_DB__PATH inside it,
# so a local smoke run gets an anonymous volume that --rm takes away with the container. Mount a
# named volume at /data to keep the database between runs.
# TODO: adjust port, volume paths, and env vars as configuration stabilises.
.PHONY: docker-run-controller
docker-run-controller: ## Run the controller image locally
	docker run --rm \
		--name "runhold-controller" \
		-p "$(DOCKER_RUN_BIND):$(CONTROLLER_PORT):8080" \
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

# Every input reaches the script through export, never as recipe text, and the script validates
# each one before creating anything. Exported only when docker-run is being made, so no other
# recipe sees them. The tag is fixed once here and exported too, so the build sub-make tags exactly
# the reference the script then runs. The build loads the images into the local daemon through the
# Makefile's DOCKER_BUILD_CMD, so docker run finds them.
ifneq ($(filter docker-run,$(MAKECMDGOALS)),)
export IMAGE_TAG := $(IMAGE_TAG)
export DOCKER_RUN_CONTROLLER_REF := $(IMAGE_NAME_$(DOCKER_RUN_CONTROLLER_IMAGE)):$(IMAGE_TAG)
export DOCKER_RUN_AGENT_REF := $(IMAGE_NAME_$(DOCKER_RUN_AGENT_IMAGE)):$(IMAGE_TAG)
export DOCKER_RUN_AGENT_IMPL
export DOCKER_RUN_BIND
export CONTROLLER_PORT
export DOCKER_SOCKET
export DOCKER_RUN_TOKEN = $(DEV_BOOTSTRAP_TOKEN)
export DOCKER_RUN_AGENT_CONFIG
export DOCKER_RUN_IDENTITY_DIR
endif

.PHONY: docker-run
docker-run: ## Build the controller and agent images and run them as a dev stack on loopback (Ctrl+C stops both)
	@$(MAKE) --no-print-directory docker-build-$(DOCKER_RUN_CONTROLLER_IMAGE) \
		docker-build-$(DOCKER_RUN_AGENT_IMAGE)
	@"$(REPO_ROOT)/scripts/docker-run.sh"

# Removes the fixed names make docker-run uses, whoever created them; absence is not an error.
.PHONY: docker-run-clean
docker-run-clean: ## Remove the containers and network a killed make docker-run left behind
	-@docker rm -f -v runhold-dev-agent runhold-dev-controller >/dev/null 2>&1
	-@docker network rm runhold-dev >/dev/null 2>&1

endif  # MK_LOCAL_DOCKER_RUN_INCLUDED
