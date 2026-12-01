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

ifndef MK_LOCAL_RUN_INCLUDED
MK_LOCAL_RUN_INCLUDED := 1

# Bootstrap token used only for local dev. Override via DEV_BOOTSTRAP_TOKEN env var.
DEV_BOOTSTRAP_TOKEN ?= dev-bootstrap-token

# Extra agent arguments. Empty by default; make lab-run passes the lab's agent.yaml with the
# config flag.
AGENT_ARGS ?=

# make build (web.mk) runs WEB_BUILD_NEXT once the SPA is built: rust-dist-bins, rust-dist once
# for each of RUST_DIST_BINS (the Makefile), so dist/controller and dist/agent are both rebuilt and
# stamped (RUST_VERSION_ENV) on every build, the controller embedding the SPA just built.
.PHONY: rust-dist-bins
rust-dist-bins: ## Build every binary of RUST_DIST_BINS with rust-dist, stamped, into DIST_DIR
	$(foreach bin,$(RUST_DIST_BINS),$(MAKE) --no-print-directory rust-dist BIN_NAME=$(bin) &&) true

# The profile and the directory of run's own binaries. dist-local (Cargo.toml) is optimized, without
# the release's fat LTO and single codegen unit, and incremental, so a rebuild takes seconds; a
# directory of their own keeps them from replacing make build's release binaries. A RUST_DIST_PROFILE
# given on the command line or in the environment is the profile for run too (rust.mk's own default,
# release, is not one: its origin is a file); RUN_DIST_PROFILE wins over it.
RUN_DIST_PROFILE ?= $(if $(filter command environment,$(origin RUST_DIST_PROFILE)),$(RUST_DIST_PROFILE),dist-local)
RUN_DIST_DIR     ?= $(abspath $(DIST_DIR))/run

RUN_CONTROLLER_BINARY := $(RUN_DIST_DIR)/controller
RUN_AGENT_BINARY      := $(RUN_DIST_DIR)/agent
AGENT_CONFIG_FLAG     := --config

# The binaries run's recipe starts get none of the stamps, whoever exported them (rust.mk's
# RUST_STAMP_PREFIX, the caller's environment): both refuse an unknown RUNHOLD_*
# variable (difference 13), and the stamps are read when a binary is built, never when it runs.
RUN_UNSTAMPED := env -u RUNHOLD_VERSION -u RUNHOLD_COMMIT -u RUNHOLD_DATE

# The profile and directory go to the one rust-dist-bins run here, never to another goal of the same
# make. web-build is a prerequisite rather than a make of its own, so make -j build run builds the
# SPA once.
.PHONY: run-build
run-build: web-build ## Build the SPA, then run's binaries in RUN_DIST_PROFILE (dist-local) into RUN_DIST_DIR
	$(MAKE) --no-print-directory rust-dist-bins RUST_DIST_PROFILE="$(RUN_DIST_PROFILE)" DIST_DIR="$(RUN_DIST_DIR)"

.PHONY: run
run: run-build ## Build the SPA, the controller and the agent, then start the dev stack (Ctrl+C stops both)
	@TOKEN=$(DEV_BOOTSTRAP_TOKEN); \
	DATA_DIR="$${TMPDIR:-/tmp}/runhold-agent-dev"; \
	CTRL_DATA_DIR="$${TMPDIR:-/tmp}/runhold-controller-dev"; \
	rm -rf "$$DATA_DIR" "$$CTRL_DATA_DIR"; \
	mkdir -p "$$DATA_DIR" "$$CTRL_DATA_DIR"; \
	echo "Runhold dev stack — http://localhost:8080  (Ctrl+C to stop)"; \
	$(RUN_UNSTAMPED) \
	RUNHOLD_LOG__LEVEL=debug \
	RUNHOLD_AUTH__MODE=none \
	RUNHOLD_AUTH__BOOTSTRAP_TOKEN=$$TOKEN \
	RUNHOLD_DB__PATH="$$CTRL_DATA_DIR/runhold.db" \
	  "$(RUN_CONTROLLER_BINARY)" & CTRL_PID=$$!; \
	sleep 1; \
	$(RUN_UNSTAMPED) \
	RUNHOLD_LOG__LEVEL=debug \
	RUNHOLD_CONTROLLER__URL=ws://localhost:8080 \
	RUNHOLD_CONTROLLER__BOOTSTRAP_TOKEN=$$TOKEN \
	RUNHOLD_DATA_DIR="$$DATA_DIR" \
	  "$(RUN_AGENT_BINARY)" $(AGENT_ARGS) & AGENT_PID=$$!; \
	trap "kill $$CTRL_PID $$AGENT_PID 2>/dev/null" INT TERM EXIT; \
	wait

endif  # MK_LOCAL_RUN_INCLUDED
