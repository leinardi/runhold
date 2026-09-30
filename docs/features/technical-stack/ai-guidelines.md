# AI-Assisted Development Guidelines

[Feature index](../README.md) / [Technical Stack](README.md) / AI Guidelines

The project should include explicit guidelines for AI-assisted development.

Recommended files:

```text
AGENTS.md    — canonical AI context file (already present)
```

There is no `CLAUDE.md`: Claude Code reads `AGENTS.md` directly.

`CONTRIBUTING.md` documents contributor workflow; see the file in the repo root.

Guidelines should state:

- Go backend must remain explicit and small-package oriented.
- Vue components should be small and focused.
- Do not add deployment-authoring features.
- Do not add UI forms that modify Docker service specs.
- Do not introduce full Nuxt.
- Do not add SSR.
- Do not add GraphQL unless explicitly decided later.
- Use shadcn-vue primitives for production Vue UI chrome.
- Prefer typed API clients.
- Prefer testable business logic outside UI components.
- Do not log secrets.
- Mutating operations require audit events.
- Terminal access requires explicit permission checks.

Suggested frontend convention for AI:

```text
Page components orchestrate data and layout.
Reusable components render UI.
Composables contain stateful frontend logic.
API modules contain backend calls.
Types are centralized and generated where possible.
```

Suggested backend convention for AI:

```text
Handlers should be thin.
Business logic belongs in services.
Docker calls belong in Docker-specific packages.
Registry calls belong in registry-specific packages.
Persistence belongs behind explicit interfaces (sqlc or equivalent — not inline SQL strings).
golangci-lint v2 (all linters enabled) must pass; pre-commit hooks enforce this.
Do not skip or suppress linter warnings without an explicit // nolint: comment and justification.
```

## Related

- [Guiding principles](../principles.md)
- [Security model](../security.md)
