# Technical Decisions

[Feature index](../README.md) / [Technical Stack](README.md) / Technical Decisions

## Stack Decisions to Avoid for Now

Avoid:

- Full Nuxt application unless plain Vue/Vite proves insufficient.
- Next.js or React migration unless Vue becomes a blocker.
- GraphQL.
- Heavy ORM.
- Generic scripting engine.
- Browser-to-agent direct access.
- UI-based deployment authoring.
- UI-based Compose editing.
- UI-based service scaling.
- Recording terminal contents by default.

## Open Technical Decisions

These should be decided during early implementation:

1. REST vs ConnectRPC for controller API.
2. Exact controller-agent protocol.
3. mTLS implementation details.
4. SQLite migration tool.
5. Exact Nuxt UI integration strategy with Vue/Vite.
6. Fallback UI library if Nuxt UI is awkward without Nuxt.
7. Registry library choice: `go-containerregistry`, `oras-go`, or both.
8. Terminal reconnect model.
9. Whether logs are streamed only or optionally persisted/indexed.
10. Whether Postgres support is needed later.

## Related

- [Recommended stack](stack.md)
- [Roadmap](../roadmap.md)
- [Open product questions](../open-questions.md)
