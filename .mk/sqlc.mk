ifndef MK_LOCAL_SQLC_INCLUDED
MK_LOCAL_SQLC_INCLUDED := 1

# ID of the local pre-commit hook that runs sqlc generate.
SQLC_HOOK_ID ?= sqlc-generate

.PHONY: sqlc-generate
sqlc-generate: check-installed-pre-commit ## Regenerate sqlc code via pre-commit hook
	@pre-commit run $(SQLC_HOOK_ID) --all-files

endif  # MK_LOCAL_SQLC_INCLUDED
