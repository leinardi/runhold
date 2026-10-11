# runhold — Task Completion

After each change, include a one-line commit message describing what was done in the final response:
a Conventional Commit with a scope, `type(scope): subject`, whose type matches whether the change
ships (`feat`/`fix` only for what users should receive; AGENTS.md, "Commit messages").

After any code change:

```bash
make go-tidy          # keep go.mod/go.sum clean
make verify-go        # build, race tests, vet (untagged, integration, image), golangci-lint
make check            # full pre-commit (all hooks, license headers and ratchets included)
```

For integration changes:

```bash
make go-build && make go-test-integration   # DinD tier (requires Docker)
```

CI: `.github/workflows/integration.yaml` runs on ubuntu-latest (15-min cap).
DinD tier must complete in <5 min total (bring-up ~30s + fixtures ~30s).
