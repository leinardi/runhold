# Go reference fixtures

What the Go code did, recorded from Go runs, for the Rust port to be tested against
([`docs/internal/history/rust-port.md`](../../docs/internal/history/rust-port.md#go-fixtures)). The
Go code is gone since the cutover (M7), so these files are **frozen goldens owned by the Rust
tests**: they were recorded from Go and are never regenerated. Nothing here is written by hand, with
two exceptions: the `expect` field of each row of `cron/next_fire.json`, and the protocol reset
(difference 9), which set `protocolVersion` in `wire/index.json` and `wire/message/hello.json` from
5 to 1 with `jq`, changing nothing else.

Each generator was a temporary package-local test, a `zz_portgen_test.go` behind
`//go:build portgen`, run against the Go package named in the Source column. It was deleted before
the commit that added its output, and that commit's body holds its source as a fenced block
(`git log --diff-filter=A -- testenv/fixtures/<file>`): the record of how each file was made, not
a way to make it again.

`testenv/tests/fixtures.rs` checks that every file parses, that this table and the tree agree,
that `wire/` matches its index and that the service specs are the frozen copies, pinned by
sha256.

| File | Source | Generator | What it pins |
| --- | --- | --- | --- |
| `wire/index.json` | `internal/transport/wire` | `TestPortGenWire` | The `MessageType`, `ActionType` and `ActionStatus` constants, collected with `go/parser` from `wire*.go`, each with its sample file; the protocol version, id and ts every sample carries |
| `wire/message/<type>.json` | `internal/transport/wire` | `TestPortGenWire` | One envelope per `MessageType`, as `json.Marshal` writes it, every payload field filled: a named string type with its first constant, other text with its field name, numbers 1, booleans true. Three exceptions follow what Go sends: `hello` carries `protocolVersion` (recorded as Go's 5, reset to 1 since the cutover), `inventory.delta` has a null `upsert` (the Go agent sends removals only), and a network's `ipam` has the shape `dockerclient` writes |
| `wire/action.request/<action>.json` | `internal/transport/wire` | `TestPortGenWire` | One `action.request` per `ActionType`; `composeRefresh` only on `compose.image_digest_refresh` |
| `wire/action.result/<status>.json` | `internal/transport/wire` | `TestPortGenWire` | One `action.result` per `ActionStatus`; no `error` on `success` |
| `wire-encoding.json` | `internal/transport/wire` | `TestPortGenWireEncoding` | How `json.Marshal` writes what the samples under `wire/` do not reach, one case per shape: each payload type zero and with its slices, maps and pointers set but empty, record lists, nested optional objects, escaped text and map keys, bytes, exit codes, times, a raw payload compacted, no payload and a null one; and the error texts of the two times `MarshalJSON` refuses (year 10000, offset +24:00) |
| `image/references.json` | `internal/image` | `TestPortGenImage` | `image.Parse` on each input (its error text, or every field), with `BaseRef`, `BaseRefOf`, `IsSemverPinned`, `IsImageID`, `DigestOf`, `reference.FamiliarString` and `reference.ParseNormalizedNamed`'s error text or string, with SHA-256, SHA-384 and SHA-512 linked |
| `registry/hosts.json` | `internal/registry/hostnorm` | `TestPortGenHostnorm` | `hostnorm.Normalize` on each input: its output, or its error text |
| `cron/next_fire.json` | `internal/scheduler` | `TestPortGenCron` | robfig/cron v3.0.1 `ParseStandard` on each input: its error text, or its next five fires from two starts across DST in four zones. The Go version and the tzdata source are in the file. The `expect` field is written by hand from difference 4: `same` for every input but `@every`, `CRON_TZ=` and `TZ=`, which are `refuse` with `difference: 4`; the nine inputs robfig fires differently from croner around `Australia/Lord_Howe`'s half-hour shift are `differs` with `difference: 28` and croner's fires for those starts (`fires`, the same shape as Go's), written from a run of the Rust scheduler (M5 phase 9) |
| `redact/credentials.json` | `internal/redact` | `TestPortGenRedact` | `redact.Credentials` over the inputs of `TestURLUserinfo`, `TestQueryTicket` and `TestCredentials_AppliesEveryScrubber`, and edge cases: several userinfo URLs on one line, quotes, and `ticket=` at the end and before `#` |
| `config/conversions.json` | `internal/config` | `TestPortGenConfig` | What `Load` and `LoadAgent` make of each form difference 14 names, and of the durations of findings 19, 23 and 32, the integers of finding 33, the forms of finding 34 and the booleans of finding 38, from a temporary YAML file and from the environment: the value read back, or Go's error text with the temporary path written as `<config.yaml>` |
| `db/schema.json` | `internal/db` | `TestPortGenDB` | The schema `db.Migrate` builds through goose's 044: every table's statement (comments stripped, whitespace collapsed), `pragma_table_xinfo` columns, `pragma_index_list` indexes by name with their `pragma_index_xinfo` columns, and `pragma_foreign_key_list`; every index, trigger and view statement. The same run writes `crates/runhold-controller/migrations/0001_baseline.sql`, the schema as one statement per object |
| `http/routing.json` | `internal/server` | `TestPortGenRouting` | What the Go router answers each method and path, auth mode `none`: the status, `Content-Type`, `Allow`, `Cache-Control`, `X-Content-Type-Options`, the error code and the body. It covers the public routes, `HEAD` on them, the `/api` 404 and 405 with their `Allow`, methods chi does not know, pattern priority with empty and trailing segments, and the SPA catch-all |
| `http/bodies.json` | `internal/server` | `TestPortGenBodies` | Decision 3's body cases (valid chunked, oversized chunked, oversized with `Content-Length`, empty, trailing data, an unknown field) on every route that reads no body or a capped one, with the status and error code Go answers; the oversized body is `{"pad":"<padBytes times a>"}` |
| `http/websocket.json` | `internal/server` | `TestPortGenWebSocketOptions` | coder/websocket v1.8.15's `Accept` on each upgrade route: a foreign `Origin`, a plain `GET`, a bad version, the extensions and subprotocol answered to an offer, and the read limit with the close a message over it gets. The port in `foreignOriginBody` is the run's |
| `http/json-bodies.json` | `internal/api/agents` | `TestPortGenJSONBodies` | What Go's `json.Decoder` over a 4,096-byte `http.MaxBytesReader` makes of each body, built from `case` (a prefix, a piece repeated `count` times and a suffix): whether it decodes (`decode`), the `enrollRequest` fields and the ticket request's (`fields`, `ticketFields`), the status and code enrollment answers (`status`, `code`, with the `invalid_field` message) and the ticket route's (`ticket`). `hex` is the body when it is not valid UTF-8 |
| `http/image-paths.json` | `internal/server` | `TestPortGenImagePaths` | What `GET /api/images/*` answers each raw path over `TestOpenAPIResponses`' fixture rows, auth mode `none`: the status, `Content-Type` and body. Raw slashes, a registry port and a tag, percent-encoded slashes and colons, the literal `refresh-history/failed` route and a trailing `/refresh-history` on a slash-bearing reference show which of the image, its refresh history or the failed list `GetOrHistory` served |
| `service-spec/service-container-kitchen-sink.json` | `internal/dockerclient/testdata` | copied | A container service spec the raw-JSON inspect-update round trip must keep unchanged |
| `service-spec/service-plugin-runtime.json` | `internal/dockerclient/testdata` | copied | A plugin-runtime service spec, the same |

A `wire/` row covers a directory; `wire/index.json` names each of its files. Finding 34's
non-UTF-8 secret file has no row: `Load` and `LoadAgent` read no secret file, so the generator
cannot reach it.
