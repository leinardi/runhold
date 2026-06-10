ifndef MK_LOCAL_RUN_INCLUDED
MK_LOCAL_RUN_INCLUDED := 1

# Bootstrap token used only for local dev. Override via DEV_BOOTSTRAP_TOKEN env var.
DEV_BOOTSTRAP_TOKEN ?= dev-bootstrap-token

.PHONY: run
run: frontend-build go-build ## Build frontend + controller + agent and start the dev stack (Ctrl+C stops both)
	@TOKEN=$(DEV_BOOTSTRAP_TOKEN); \
	DATA_DIR="$${TMPDIR:-/tmp}/driftlock-agent-dev"; \
	CTRL_DATA_DIR="$${TMPDIR:-/tmp}/driftlock-controller-dev"; \
	rm -rf "$$DATA_DIR" "$$CTRL_DATA_DIR"; \
	mkdir -p "$$DATA_DIR" "$$CTRL_DATA_DIR"; \
	echo "DriftLock dev stack — http://localhost:8080  (Ctrl+C to stop)"; \
	DRIFTLOCK_LOG__LEVEL=debug \
	DRIFTLOCK_AUTH__BOOTSTRAP_TOKEN=$$TOKEN \
	DRIFTLOCK_DB__PATH="$$CTRL_DATA_DIR/driftlock.db" \
	  ./dist/controller & CTRL_PID=$$!; \
	sleep 1; \
	DRIFTLOCK_LOG__LEVEL=debug \
	DRIFTLOCK_CONTROLLER__URL=ws://localhost:8080 \
	DRIFTLOCK_CONTROLLER__BOOTSTRAP_TOKEN=$$TOKEN \
	DRIFTLOCK_DATA_DIR="$$DATA_DIR" \
	  ./dist/agent & AGENT_PID=$$!; \
	trap "kill $$CTRL_PID $$AGENT_PID 2>/dev/null" INT TERM EXIT; \
	wait

endif  # MK_LOCAL_RUN_INCLUDED
