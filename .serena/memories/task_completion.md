# driftlock — Task Completion

After each change, include a one-line commit message describing what was done in the final response.

After any code change:

```bash
make go-tidy          # keep go.mod/go.sum clean
make go-vet           # vet errors
make go-test          # unit tests with race detector
make check            # full pre-commit (golangci-lint + all hooks)
```

For integration changes:

```bash
make go-build && make go-test-integration   # DinD tier (requires Docker)
```

CI: `.github/workflows/integration.yaml` runs on ubuntu-latest (15-min cap).
DinD tier must complete in <5 min total (bring-up ~30s + fixtures ~30s).
