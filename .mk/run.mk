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

# Extra agent arguments. Empty by default; make lab-run sets -config to the lab's agent.yaml.
AGENT_ARGS ?=

.PHONY: run
run: frontend-build go-build ## Build frontend + controller + agent and start the dev stack (Ctrl+C stops both)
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
	  ./dist/agent $(AGENT_ARGS) & AGENT_PID=$$!; \
	trap "kill $$CTRL_PID $$AGENT_PID 2>/dev/null" INT TERM EXIT; \
	wait

endif  # MK_LOCAL_RUN_INCLUDED
