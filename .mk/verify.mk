ifndef MK_LOCAL_VERIFY_INCLUDED
MK_LOCAL_VERIFY_INCLUDED := 1

# Umbrella validation targets — one command per area for fast agent/CI feedback.

.PHONY: verify-go
verify-go: go-build go-test go-vet go-vet-integration go-vet-image ## Verify backend: build + unit tests (race) + vet, untagged, integration- and image-tagged

.PHONY: verify-web
verify-web: ## Verify frontend: typecheck + lint + unit tests
	npm --prefix "$(REPO_ROOT)/web" run typecheck
	npm --prefix "$(REPO_ROOT)/web" run lint
	npm --prefix "$(REPO_ROOT)/web" run test

.PHONY: verify
verify: verify-go verify-web ## Verify everything: backend + frontend

endif  # MK_LOCAL_VERIFY_INCLUDED
