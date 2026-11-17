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

# Which agent make run starts: go (dist/agent, from build) or rust (target/release/agent, built by
# rust-test-agent-build). Checked when the Makefile is read, because the value picks a binary, a
# build and the config flag's spelling: -config for Go, --config for Rust, which refuses -config.
AGENT_IMPL ?= go
ifeq ($(and $(filter 1,$(words $(AGENT_IMPL))),$(filter go rust,$(AGENT_IMPL))),)
$(error AGENT_IMPL must be exactly one of go or rust)
endif

ifeq ($(AGENT_IMPL),rust)
RUN_AGENT_BINARY  := $(REPO_ROOT)/target/release/agent
RUN_AGENT_BUILD   := rust-test-agent-build
AGENT_CONFIG_FLAG := --config
else
RUN_AGENT_BINARY  := $(REPO_ROOT)/$(DIST_DIR)/agent
RUN_AGENT_BUILD   :=
AGENT_CONFIG_FLAG := -config
endif

.PHONY: run
run: build $(RUN_AGENT_BUILD) ## Build the SPA, the controller and the agent, then start the dev stack (AGENT_IMPL=rust for the Rust agent; Ctrl+C stops both)
	@TOKEN=$(DEV_BOOTSTRAP_TOKEN); \
	DATA_DIR="$${TMPDIR:-/tmp}/runhold-agent-dev"; \
	CTRL_DATA_DIR="$${TMPDIR:-/tmp}/runhold-controller-dev"; \
	rm -rf "$$DATA_DIR" "$$CTRL_DATA_DIR"; \
	mkdir -p "$$DATA_DIR" "$$CTRL_DATA_DIR"; \
	echo "Runhold dev stack — http://localhost:8080  (Ctrl+C to stop)"; \
	RUNHOLD_LOG__LEVEL=debug \
	RUNHOLD_AUTH__MODE=none \
	RUNHOLD_AUTH__BOOTSTRAP_TOKEN=$$TOKEN \
	RUNHOLD_DB__PATH="$$CTRL_DATA_DIR/runhold.db" \
	  ./dist/controller & CTRL_PID=$$!; \
	sleep 1; \
	RUNHOLD_LOG__LEVEL=debug \
	RUNHOLD_CONTROLLER__URL=ws://localhost:8080 \
	RUNHOLD_CONTROLLER__BOOTSTRAP_TOKEN=$$TOKEN \
	RUNHOLD_DATA_DIR="$$DATA_DIR" \
	  "$(RUN_AGENT_BINARY)" $(AGENT_ARGS) & AGENT_PID=$$!; \
	trap "kill $$CTRL_PID $$AGENT_PID 2>/dev/null" INT TERM EXIT; \
	wait

endif  # MK_LOCAL_RUN_INCLUDED
