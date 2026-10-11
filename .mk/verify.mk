ifndef MK_LOCAL_VERIFY_INCLUDED
MK_LOCAL_VERIFY_INCLUDED := 1

# Umbrella validation targets — one command per area for fast agent/CI feedback.

# go-vet sees only untagged files. The integration- and image-tagged packages are vetted on their
# own, so a Go change that breaks them fails here and not first on a machine with Docker. go-lint is
# make-common's: the golangci-lint pre-commit hook over the whole module, at the hook's pin.
.PHONY: verify-go
verify-go: go-build go-test go-vet go-vet-integration go-vet-image go-lint ## Verify backend: build + unit tests (race) + vet (untagged, integration, image) + lint

.PHONY: verify-web
verify-web: ## Verify frontend: typecheck + lint + unit tests
	npm --prefix "$(REPO_ROOT)/web" run typecheck
	npm --prefix "$(REPO_ROOT)/web" run lint
	npm --prefix "$(REPO_ROOT)/web" run test

.PHONY: verify
verify: verify-go verify-web ## Verify everything: backend + frontend

endif  # MK_LOCAL_VERIFY_INCLUDED
