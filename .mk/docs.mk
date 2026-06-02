ifndef MK_LOCAL_DOCS_INCLUDED
MK_LOCAL_DOCS_INCLUDED := 1

.PHONY: docs-screenshots
docs-screenshots: ## Render design-system UI kit HTML to PNGs (requires chromium or npx)
	@bash "$(REPO_ROOT)/scripts/screenshot-ui-kit.sh"

endif  # MK_LOCAL_DOCS_INCLUDED
