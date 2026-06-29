ifndef MK_LOCAL_CLEAN_INCLUDED
MK_LOCAL_CLEAN_INCLUDED := 1

.PHONY: local-clean
local-clean: ## Remove local dev runtime state used by make run
	@DATA_DIR="$${TMPDIR:-/tmp}/runhold-agent-dev"; \
	CTRL_DATA_DIR="$${TMPDIR:-/tmp}/runhold-controller-dev"; \
	rm -rf "$$DATA_DIR" "$$CTRL_DATA_DIR"; \
	echo "Removed $$DATA_DIR"; \
	echo "Removed $$CTRL_DATA_DIR"

endif  # MK_LOCAL_CLEAN_INCLUDED
