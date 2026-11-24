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

ifndef MK_LOCAL_LAB_INCLUDED
MK_LOCAL_LAB_INCLUDED := 1

# Local snippet (NOT part of make-common): the Runhold lab, a repeatable set of Swarm, Compose and
# standalone runtime scenarios on the local Docker engine. See deployments/lab/README.md.
#
#   make lab-up                      deploy every scope (lab-up-standalone|compose|swarm for one)
#   make lab-churn                   add the fixtures that never settle; not part of lab-up
#   make lab-run                     make run, with an agent that may refresh the lab's Compose projects
#   make lab-run AGENT_IMPL=rust     ...with the Rust agent (target/release/agent)
#   make lab-run CONTROLLER_IMPL=rust ...with the Rust controller (target/release/controller)
#   make lab-docker-run              make docker-run, with the same agent config
#   make lab-down                    remove everything the lab created, churn included
#   make lab-down LAB_PURGE_IMAGES=1 ...and the images it pulled that were absent before
#
# LAB_REGISTRY_PORT (default 5055) moves the lab's local registry.

LAB_SH           := $(REPO_ROOT)/deployments/lab/lab.sh
LAB_AGENT_CONFIG := $(REPO_ROOT)/deployments/lab/.state/agent.yaml
LAB_ENV          := $(if $(LAB_REGISTRY_PORT),LAB_REGISTRY_PORT=$(LAB_REGISTRY_PORT)) \
                    $(if $(LAB_PURGE_IMAGES),LAB_PURGE_IMAGES=$(LAB_PURGE_IMAGES))

.PHONY: lab-up
lab-up: ## Deploy the lab's Swarm, Compose and standalone scenarios on the local engine
	@$(LAB_ENV) "$(LAB_SH)" up all

.PHONY: lab-up-standalone
lab-up-standalone: ## Deploy only the lab's standalone container scenarios
	@$(LAB_ENV) "$(LAB_SH)" up standalone

.PHONY: lab-up-compose
lab-up-compose: ## Deploy only the lab's Compose projects (rhlab-web, rhlab-jobs)
	@$(LAB_ENV) "$(LAB_SH)" up compose

.PHONY: lab-up-swarm
lab-up-swarm: ## Deploy only the lab's Swarm stack (runs swarm init on a bare engine)
	@$(LAB_ENV) "$(LAB_SH)" up swarm

.PHONY: lab-churn
lab-churn: ## Add the fixtures that never settle (constant restarts and task replacement)
	@$(LAB_ENV) "$(LAB_SH)" up churn

.PHONY: lab-down
lab-down: ## Remove everything the lab created (LAB_PURGE_IMAGES=1 also removes images it pulled)
	@$(LAB_ENV) "$(LAB_SH)" down

.PHONY: lab-status
lab-status: ## Show the lab's objects and their observed states
	@$(LAB_ENV) "$(LAB_SH)" status

.PHONY: lab-bump
lab-bump: ## Publish a new registry digest for the lab's app image so its stale fixtures show an update
	@$(LAB_ENV) "$(LAB_SH)" bump

.PHONY: lab-reset
lab-reset: ## Remove the lab, then deploy it again
	@$(LAB_ENV) "$(LAB_SH)" reset all

.PHONY: lab-run
lab-run: ## Like run, but the agent reads the lab's compose_projects so Compose refresh works
	@test -f "$(LAB_AGENT_CONFIG)" || { echo "no $(LAB_AGENT_CONFIG); run 'make lab-up' (or lab-up-compose) first" >&2; exit 1; }
	@$(MAKE) --no-print-directory run AGENT_ARGS="$(AGENT_CONFIG_FLAG) '$(LAB_AGENT_CONFIG)'"

# The lab directory and the agent config are bound into the agent container at the paths they have
# on this host: Compose refresh proves the agent reads the files the daemon reads by comparing paths.
# Exported only for this goal; the docker-run sub-make inherits them through the environment.
ifneq ($(filter lab-docker-run,$(MAKECMDGOALS)),)
export DOCKER_RUN_IDENTITY_DIR := $(REPO_ROOT)/deployments/lab
export DOCKER_RUN_AGENT_CONFIG := $(LAB_AGENT_CONFIG)
endif

.PHONY: lab-docker-run
lab-docker-run: ## Like docker-run, but the agent reads the lab's compose_projects so Compose refresh works
	@test -f "$(LAB_AGENT_CONFIG)" || { echo "no $(LAB_AGENT_CONFIG); run 'make lab-up' (or lab-up-compose) first" >&2; exit 1; }
	@$(MAKE) --no-print-directory docker-run

endif  # MK_LOCAL_LAB_INCLUDED
