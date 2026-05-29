# driftlock — Go Conventions

Full rules in `.claude/skills/go-style-guide`. Critical items that bite most:

## Imports — 3 groups, alpha within each

```
stdlib / third-party / github.com/leinardi/driftlock/...
```

## Error handling

- NO inline `if err := f(); err != nil` → split to two lines
- Always wrap with `%w`; use `errors.Is`/`errors.As`, never `== err`
- Aggregate with `errors.Join`

## nolint — always name linter + reason

```go
//nolint:err113 // dynamic content includes the policy value
```

## Numbers — 0/1/2/3 allowed; others need named const (non-test code)

## Vars — params need ≥3-char names (varnamelen); receiver names exempt

## No pointer-boxing helpers — use local var + `&`

```go
val := true; cfg.Flag = &val   // NOT: boolPtr(true)
```

## `any` not `interface{}`

## Max function statements: 50 (funlen)

## Max cyclomatic complexity: 15 (gocyclo/cyclop), cognitive: 35 (gocognit)

## No FIXME comments (godox); TODO ok

## Test file exemptions

`_test.go` files exempt from: dupl, goconst, lll, mnd, paralleltest, testpackage, varnamelen
