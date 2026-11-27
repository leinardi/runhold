---
name: rust-port-go
description: >
  Go-specific companion to the rust-port skill: traps where Rust or a Rust crate silently differs
  from Go and its libraries (time, strings, floats, JSON and YAML, slog, flag, net/http, the moby
  client, Prometheus), Go library to Rust crate choices, goroutine and context differences on
  tokio, and lint, test and static-packaging traps. Use together with rust-port when planning,
  implementing or reviewing a port of a Go project or package to Rust, above all one that must
  replace a shipped Go binary without changing its output.
---

# Porting Go to Rust: the Go-specific extras

Use with the `rust-port` skill, which owns the process: the behaviour list, tests first, the API
design, a proportionate port, verification and `PORTING.md`. This skill adds only what is
specific to Go, and only knowledge that took a spike, a test, a source read or a failed build to
find. Each entry is **trap → fix → (evidence)**, versioned where the version matters, so it can be
re-checked. Seen in: awtrix-controller (an MQTT controller), swarm-scheduler-exporter (a
Prometheus exporter), swarm-device-access (a device-access daemon).

## How the entries apply

Every trap is a place where the Rust code, left to Rust's standard library or a crate, behaves
differently from Go. Which way to resolve it depends on the kind of port, and the user decides;
ask when it is not clear.

- **Idiomatic port** (the `rust-port` default): use the standard library or the crate, and record
  the trap under "Deliberate differences" in `PORTING.md`. Apply a fix only where its inputs
  occur, as `rust-port` §4 says.
- **Drop-in replacement**: the Rust binary replaces a shipped Go binary whose output has consumers
  (log parsers, metric scrapers, a wire peer, scripts reading a CLI), and the user wants that
  output unchanged. The inputs behind every trap then occur by definition, the case where
  `rust-port` §4 allows a compatibility port: apply the fixes. In such a port:
  - Ported Go library code (a scanner, a float formatter, an HTTP client, a log handler, a
    metrics encoder) is part of the behaviour, not overbuilding: count it apart from `rust-port`'s
    size check and list each piece in `PORTING.md` with the output it keeps stable.
  - Error enums keep one variant per failure, but their `Display` writes Go's text wherever that
    text reaches the output; take it from a Go run, not from the format string.
  - A divergence on exotic input is a defect, not a note, so differential tests need enough
    generated input to reach it; the evidence counts below show the scale that took.

A Go behaviour that is a judgement call (a quirk that may be a bug, an output nobody may read)
goes into an **Open questions** list in `PORTING.md` for the user, as `rust-port` §1 says for
bugs, never into a guess.

## 1. Go-side workflow

- Keep the Go code shipping until one breaking cutover commit; until then the Rust code lands
  beside it, under non-release commit types, and the shipped artifact does not change.
- Port leaf packages first. Each Rust test names the Go test it replaces in a doc comment
  (`/// Go: TestX`), which `PORTING.md`'s test mapping can be checked against.
- Capture Go reference values with a throwaway Go program outside the module, never by reasoning
  about what Go "probably" returns. Put operands in variables: Go folds constant expressions
  exactly (`0.1+0.2` is `0.3`), so a constant tests nothing.
- For a drop-in replacement, diff the whole output surface (an exporter's `/metrics`, a CLI's
  help, the logs) against the Go binary before the cutover, masking only what varies, each mask
  with its own assertion. Any difference not under "Deliberate differences" is a defect.
- A Go integration suite that a black-box suite replaces often reaches internals: it runs a
  component in-process on credentials the test minted, or reads state through the package's own
  client (`dockerclient.ListContainers`) right after acting. Neither exists across a process
  boundary → drive the same state through config and the public API (let the binary enroll
  itself, read back through the list endpoint), poll where Go read once, and record each such
  test; order the setup so the binary cannot have observed the state before the change (start
  the agent after the retag). (runhold M2: 3 of 7 Go tests)
- At the cutover, a compatibility gate that is removed (a protocol or report version below which a
  peer had "nothing to declare") changes what the Go-recorded goldens read: rows captured from an
  old-protocol peer now take the check the gate used to skip → substitute exactly the changed
  text in the golden test, with the reason beside it, rather than re-recording from a Go that no
  longer exists. (runhold findings 243 and 244)
- A cutover sweep for Go paths (`\.go\b|go\.mod|golang|internal/`) misses Go named in prose:
  an OpenAPI description ("the text exposition format from the Go controller"), a workspace
  comment, a script's hint, an ignore-file entry's comment → also read every non-doc hit of the
  bare word `Go` once, and leave files the user owns (scanner ignore lists) to them. A workflow
  file deleted in the cutover stays listed, and active, on GitHub until the push, and a run may
  not change a workflow's state → list it for the user. (runhold findings 247 and 251)

## 2. Semantic traps

### Time

- `time.Date` normalises out-of-range fields (Feb 31 → Mar 3) and its DST gap/fold resolution
  differs by zone (gap: Berlin 02:30 → 03:30, New York → 01:30; fold: Berlin later, New York
  earlier); `AddDate` keeps the shifted wall clock, so a New York daily 02:30 drifts to 01:30
  for good → decide clamping and gap/fold explicitly, route every local→instant conversion
  through one helper, golden-test both DST days in two zones. (go1.25 program)
- A time of day stored as "duration since local midnight" is an hour off on DST days, and a daily
  window resolved to instants can be **empty** on one → store civil times, resolve per date,
  derive state from instants, and let the next-transition search walk past empty days. (spike)
- jiff's `SignedDuration::from_hours`/`from_mins` **panic** where Go's multiply wraps → build
  config durations with `from_secs(n.saturating_mul(3600))`. (jiff 0.2 docs)
- `Zoned::now()`/`Timestamp::now()` ignore tokio's paused clock → a `Clock` trait whose test
  implementation is a base timestamp plus tokio's elapsed time, and a `disallowed-methods` ban on
  every wall-clock read outside it (§5). (spike)
- `time.Parse("15:04", "7:00")` succeeds; `time.Parse("01-02", …)` parses into year 0, a leap
  year (`02-29` valid). A strict parser rejects configs Go took. (go program)
- Zones: jiff's global database prefers the host's zoneinfo (a trimmed copy lacks the `backward`
  aliases) and matches names case-insensitively → look names up in `TimeZoneDatabase::bundled()`
  and require `iana_name() == Some(name)`; special-case `""`, `UTC`, `Local`. `TimeZone::system()`
  accepts POSIX `TZ` strings where Go's `time.Local` falls back to UTC → resolve `TZ` as
  `initLocal` does and read the TZif file into `TimeZone::tzif`. jiff's RFC 3339 writes UTC as
  `+00:00` (Go `Z`) and rounds an LMT offset (Go truncates) → format with an in-tree layout port.
  (slim-host probe; 70 of 70 layouts against Go)
- A Go `time.Now()` carries a monotonic reading, so `due.Sub(time.Now())` and an age check
  between two `time.Now()`s ignore wall-clock steps; a `Timestamp` from the injected `Clock` is
  wall time only, and a backward NTP step delays every retry by its size → keep deadlines and
  ages as `tokio::time::Instant`, and a `Timestamp` only where Go compares with a wall time from
  outside (a Docker event time). (coordinator review)
- `t.UTC()`, `t.In(loc)` and `t.Local()` strip the monotonic reading, so `time.Since(x)` of an
  `x` stored as `time.Now().UTC()` (a sample's `CollectedAt`) is a wall-clock age, while one of a
  bare `time.Now()` is monotonic → read each stored time's origin: an `Instant` for the bare one,
  the injected `Clock` against the stamp for the `UTC()` one. (Go `time` docs; runhold's disk
  sampler holds one of each)
- go-solar computes sunrise/sunset for the **UTC** date of the instant; the `sunrise` crate 3
  matches it within ±1 s. (golden test against go-solar v1.0.1)
- robfig/cron v3.0.1 skips days that exist around a half-hour DST shift (`Australia/Lord_Howe`):
  `@daily` fires Apr 5 then Apr 7, `@weekly` jumps two weeks, and `0 3 * * *` from Apr 4 first
  fires Apr 6. A Rust cron crate that does not skip them differs → generate the next-fire table
  from Go across DST in a half-hour zone as well as Berlin and New York, and let the user decide
  whether the skip is a difference or a rule to wrap; never "fix" it silently. (portgen table,
  robfig v3.0.1)

- jiff's `subsec_nanosecond` is negative before 1970, so a formatter that writes the second and
  then the fraction rounds `1969-12-31T23:59:59.5Z` toward zero, to `1970-01-01T00:00:00Z`; Go's
  `Format` writes the second the instant falls in → floor the second. Go's `UTC().Format(RFC3339)`
  writes year 10000 with five digits where jiff cannot hold it in UTC → keep such a time in its own
  offset, or refuse it, and list the choice. (runhold findings 127 and 128, Go run)

### Strings and numbers

- A Go `string` holds arbitrary bytes and `utf8.DecodeRune` reads each byte of an invalid sequence
  as its own rune; `from_utf8_lossy` replaces a truncated sequence with **one** U+FFFD → port
  per-rune byte logic over `&[u8]` (`a\xe2\x82b`: 4 runes in Go, 3 chars lossy). (go1.26)
- Go's Unicode is 15.0, Rust 1.98's 17: `strings.EqualFold` compares simple-fold orbits (`K`,
  U+212A), `ToLower` maps per code point (no final sigma; `İ` → plain `i`), `strconv.Quote` and
  slog's quoting escape code points Rust prints raw → generate Go's `SimpleFold`, `ToLower`,
  `IsPrint`, `IsSpace` tables with a Go program and port the loops. A Go `key[:n]` may cut a
  rune where `&key[..n]` panics → check `is_char_boundary`. (2,500 `EqualFold` pairs identical)
- Rust's shortest float formatting breaks an exact tie **upward**; Go's `strconv` rounds to even
  (577 of 100,000 random values differ) → take the digit count from `{:e}`, recompute with
  `{:.N$e}`, lay out as `'g'` (exponent below -4 or from 6). (250,034 Go values)
- `strconv.ParseFloat` reads hex floats and `_` separators, refuses `+nan`, and on overflow
  returns ±Inf **with** an error callers discard → port `readFloat` and its hex path. (go1.26)
- `Iterator::sum` over no `f64` is `-0.0`; Go's `total := 0.0` loop gives `+0` → fold from `0.0`.
  (a failed integration test)
- `sort.Sort` with a comparison that is not a strict weak order (goautoneg's `Accept` sort) has
  one defined result, pdqsort's; Rust's `sort_by` differs and since 1.81 may panic → port
  `sort.Sort` (insertion up to 12, then pdqsort with its seeded `breakPatterns`). (237 inputs)
- No crate parses Go durations (`1h2m3.5s`, `.5s`, `1µs`, Go's error texts) → port
  `time.ParseDuration` with the `time` package's own `quote`. (49 inputs identical)
- `filepath.Match` negates a class with `^` only (`[!a]` is a class of `!` and `a`), works on
  bytes (a `*` skip can land inside a character, which `?` then reads as U+FFFD), reports a bad
  pattern even after the name has failed to match, and refuses `[]a]`-style leading `]`; glob
  crates (`glob`, `globset`) differ on all of these → port `match.go` and `Clean` line for line.
  (go program)

- `bufio.Scanner` (default buffer) fails a line of 64 KiB or more with `token too long`, after
  yielding the lines before it, and drops one trailing `\r`; `str::lines` has no limit and drops
  `\r` only before `\n` → port the scanner once and read every Go-scanned file through it.
  `strings.Split(s, " ")` keeps empty fields where `split_whitespace` drops them, and mountinfo
  indexes fields from the end. `strings.TrimPrefix` strips a string, not a path element
  (`/docker/abc` off `/docker/abc123def` leaves `def`). (go1.26 scratch program)
- yaml.v3 (libyaml) reads a tab between `:` and a plain value as separation (`key:<TAB>value`);
  saphyr-parser 0.3 refuses it (`':' must be followed by a valid YAML whitespace`), though it
  takes the tab before a quoted value → an open question, or a pre-scan that is safe inside quoted
  scalars; a fixture with the tab in the parity probes. (v1.0.3 against saphyr-parser 0.3.2)
- cilium's `rlimit.RemoveMemlock` is not a plain `setrlimit`: at process start it lowers the
  soft limit to 0, creates a one-entry array map and restores it; a map created means memcg
  accounting and the limit is left alone, `EPERM` means raise it to infinity. Unprivileged, Go
  logs `failed to set memlock rlimit: operation not permitted` → port the probe (one
  `BPF_MAP_CREATE`), or the warning and the limit differ from 1.x. (cilium v0.22.0 source; the
  parity run as a user)
- `strconv.ParseInt` returns a range error at the digit that overflows, before a later invalid
  byte (`99999999999999999999x` is out of range); `i64::from_str` says invalid. `%+v` of a struct
  with pointer fields prints addresses → an open question, not a guess. (go1.26 scratch program)
- Go 1.26's `url.Parse` is not WHATWG: it keeps `*` as a path, lowercases only the scheme,
  refuses a second colon in an http or https host (`urlstrictcolons`), an IPv4 literal in
  brackets, an ASCII `%XX` in a host and any malformed escape in the path or fragment, and the
  `url` crate disagrees on all of them. When "does not parse" and "parses but breaks a rule" are
  reported differently → port `parse`, `parseHost` and `unescape` from GOROOT and test the
  refusals. (go1.26.10 `net/url/url.go`)

- Go's `unicode.ToUpper` is a simple mapping on Unicode 15, one code point for one (`ß` and `ﬁ`
  stay, `ǆ` becomes `Ǆ`); Rust's `to_uppercase` is the full mapping (`ß` → `SS`, `ᾳ` → two
  characters) → generate Go's upper-case table (every code point `ToUpper` changes) from a Go
  run and map through it, as for `ToLower`. (runhold finding 157: 1,450 code points)
- `slices.SortFunc` and `sort.Slice` are not stable; Rust's `sort_by` is, so elements with
  equal keys can come out in another order than Go's, which Go itself does not define → prove the
  keys unique (an ID in the key) or record the order as a note, rather than porting pdqsort for
  it. (runhold findings 155 and 177)

### JSON and YAML

- `encoding/json` escapes `<>&` as `\u003c` and so on; serde_json does not. It matches keys
  case-insensitively (last wins), reads `null` as "leave it", and `Decode` ignores trailing data
  → for device input collect entries with a `MapAccess` visitor, lowercase keys, decode with
  defaults; `Deserializer::from_reader(r).into_iter::<T>().next()`. (go program)
- `encoding/json` also writes `\b` and `\f` as `\u0008` and `\u000c`, escapes map keys like
  values, and lays floats out with `'f'` between `1e-6` and `1e21` (`0`, `20`, `5.13`) and
  `'e'` outside it (`1e+21`, `1e-7`), where serde_json writes `0.0` and `1e21` → a
  `serde_json::ser::Formatter` overriding `write_string_fragment`, `write_char_escape` and
  `write_f64`; Rust's `{}` for `f64` is Go's `'f'` with the shortest digits. (bitgauge
  handlers, go1.26 `json.Marshal`)
- A Go named string type with constants is **open**: any string converts to it, so
  `rust-port`'s closed-set enum does not fit → an `Other(String)` variant with hand-written
  serde. `omitempty` → `skip_serializing_if`, but never on a field Go always emits. "Zero means
  unset" → `Option<T>` with defaults in one place. (port review)
- serde_yaml is archived; serde_yaml_ng 0.10 parses with `unsafe-libyaml` (RUSTSEC-2024-0449,
  ignore by ID with a reason). yaml.v3 also accepts `yes`/`on`/`y` bools, floats into ints, `010`
  octal, `1_000` and `null` anywhere → `deserialize_with` visitors mirroring yaml.v3. (probe)

- yaml.v3 is YAML 1.1 on libyaml: it refuses any `%YAML` but 1.1 and a `...` before the first
  document, which YAML 1.2 parsers (saphyr) accept; its parser errors report a 0-based line
  (none on the first), scanner errors a 1-based one; a block scalar's line is its indicator's,
  where saphyr's span starts at the content. An alias used as a key is looked up by its anchor
  name in a shape check but decodes as the key it names, so a strict pre-pass can be bypassed
  → port the node tree and both passes, and grow the Go corpus with every such case. (golden
  diff)
- koanf with yaml.v3 decodes into `map[string]any`, so only `true`, `True` and `TRUE` are
  booleans and `yes`/`on` stay text, but serde-saphyr's `strict_booleans` matches `true` and
  `false` in any case (`tRuE`); serde-saphyr 2.0 refuses a second document where yaml.v3 reads
  the first, and refuses a non-text mapping key in an untyped tree. It does take `key:<TAB>value`
  (granit-parser, unlike saphyr-parser 0.3) → set `strict_booleans`, `legacy_octal_numbers`,
  `DuplicateKeyPolicy::Error` and `NonFiniteFloatPolicy::PassThrough`, read into an untyped tree,
  and list the rest as differences. (serde-saphyr 2.0.0 probes; 165-case differential run
  against the Go loader)
- serde-saphyr 2.1.1 with granit-parser 2.1.0 reads booleans differently from 2.0.0 (`!!bool tRuE`
  and the mixed-case forms config-layer's `GoYamlV3` rules rely on), and a fresh lock resolves
  them → rust-common's config-layer pins both at `=2.0.0`, so every consumer's lock resolves
  them there; run config-layer's own tests against the lock the binary ships. (5 config-layer
  tests, runhold M3 phase 4)

- `json.Decoder` over `http.MaxBytesReader` decides on the bytes before the cap and on how the
  read ended: a valid value followed by white space past the cap passes, because `More()` does not
  report the cap's error, and the key folding, `null` and duplicate rules above apply to request
  bodies too; reading the whole capped body and then calling serde answers different requests →
  scan as the body arrives with Go's rules, and replay a Go-recorded corpus whole and in 1-byte
  and 7-byte pieces. (runhold finding 119: 129 rows from a Go run)

- `json.Unmarshal` reads `null` into a slice as a nil slice and a `null` element as the zero
  value; serde fails both into `Vec<T>` → decode `Option<Vec<Option<T>>>` where a Go peer can
  send them (a nil slice marshals as `null`), and test both with Go-written bodies. (runhold
  finding 159)

### Logging

- `slog` prints before anything is configured; `tracing` drops every event until a subscriber
  exists → install it first, peeking the config's log format if needed. `slog.Level` parses any
  case plus `+N` offsets on -4/0/4/8 → port the parser and map thresholds. (seen in
  awtrix-controller: lost config warnings)
- tracing's `Visit` has no duration, time, list or group type, `None` fields vanish and `INFO+1`
  has no `Level` → for byte parity with slog's handlers, an in-tree logger with typed values that
  ports `commonHandler`. slog's JSON has **two** escapers (its own for strings and keys, encoding/
  json for `[]string`), three float layouts, and `ReplaceAttr` runs on every attribute at any
  depth, so a time stripper also drops user `time` keys. (306 of 306 records, go1.26)
- A per-test tracing `set_default` is thread-local and races the global callsite-interest cache
  → `current_thread` runtime, a global catch-all subscriber installed once, then
  `rebuild_interest_cache()`. Or inject the logger's sink and skip tracing. (3 of 40 runs lost)
  The cause: while at most one dispatcher is registered, tracing-core 0.1.36 computes a new
  callsite's interest from the *calling thread's* default, so a parallel test reaching the
  callsite first with no subscriber caches it as never enabled. Keeping a second
  `Dispatch::new(NoSubscriber::default())` alive for the test makes it ask every registered
  dispatcher instead. (bitgauge ws logs: lost in every parallel run, none after)
- A nil `[]string` and an empty one log alike in text (`[]`) but not in JSON (`null` against
  `[]`), and a `Vec` cannot tell them apart → a separate nil value kind. A `fmt.Stringer` goes
  through `json.Marshal` (its underlying type decides the shape), not slog's string escaper. (go
  program)
- Two Go projects' handlers with the same name and the same author can differ: one plain handler
  escapes and quotes every value, the other writes messages, keys, errors and lists raw (a newline
  splits the record) → reuse the sibling port, but diff it against this repo's Go goldens before
  trusting it, and compare golden files whole, not line by line. (golden diff)

- Go's `database/sql`, `net/http` and most Go libraries log nothing; their Rust counterparts log
  through `tracing` (sqlx's `db.statement` for every query, hyper-util's pool, reqwest, rustls,
  h2, tower), so an operator's `debug` floods the log (12,559 sqlx lines of 14,260, against Go's
  52 in all) → turn off sqlx's statement logging on its connect options and drop the dependency
  crates' records under info in the writer, leaving the operator's level the only filter for
  the binary's own records. (runhold finding 216)

### CLI

- `flag` accepts `-long`; clap 4 reads `-config` as `-c onfig`, `-unknown` as `-u` and exits 0
  for `-hx` → before parsing, refuse every single-dash argument longer than one character (up to
  `--`, skipping a value flag's value), naming the `--` spelling; a breaking change. (clap 4.6.7)
- Other `flag` semantics: last value wins (`args_override_self`), values may start with `-`,
  bools take `=false` and every `ParseBool` spelling but no separate value (`-b false` is
  **true** plus an ignored positional in Go: refuse it), ints are base-0 literals, positionals are
  ignored. clap derive drops a trailing period from help and uses the struct doc as `about` →
  `help = "…"`, `about = None`. (flag source, help snapshot)
- clap's missing-value error (`--config` last) has no usage line, unlike its other errors → do
  not assert one on every refusal. A help request is an `Err` whose `use_stderr()` is false →
  print it on stdout with exit 0. (clap 4.6.7)
- clap 4 generates `-V`/`--version` once the command has a `version` and
  `disable_version_flag` is unset, and an explicit `--version` argument beside it is a duplicate
  long that its debug assertions refuse → keep `disable_version_flag = true` and declare the one
  flag yourself (`long = "version"`, `ArgAction::Version`, with `version` set on the command),
  so `-V` stays an unknown argument; a test pins `-V` and `-version` as refused. (clap 4.6.7,
  runhold finding 221)

- Go's `main` usually ends `os.Exit(1)` on any error `run` returns, configuration errors
  included; only `flag` exits 2, on a bad command line. A Rust port that gives config errors a
  code of their own (2, as clap's usage errors) changes the exit status → 1 for every error but
  the command line's. (runhold finding 219)

### BPF instructions and fmt verbs

- cilium/ebpf's `asm` does not round-trip bytes: decoding turns a `Div`/`Mod` with offset 1 and a
  `Mov` with offset 8, 16 or 32 into wider opcodes (offset 0), encoding writes every other ALU op
  with offset 0, a decoded atomic carries `imm << 8` in its opcode yet encodes its original
  immediate, a helper call's ID is checked for a platform tag in bits 28-30 on both sides, and a
  `ld_imm64` takes two slots → model its 32-bit `OpCode` and capture every opcode byte with
  register, offset and immediate variants (decode, `%v`, re-encode, gate) from a Go test before
  writing any of it. Its symbol resolution is only "the next block's first instruction" for a
  device filter → resolve offsets while laying out, no labels. (2,333 rows, cilium v0.22.0)
- `%x` on a `fmt.Stringer` hex-encodes its `String()`; `%s` on a type whose `Format` answers only
  `v` prints `{UNRECOGNIZED: s}`; `%v` of a rune prints its number → take error texts from a Go
  run, not from the format string. `fmt.Sscanf("%d.%d")` skips spaces (Unicode ones too, but not a
  newline) before each number, takes a sign, needs no input after the last verb. (go program)
- A Go fake behind an interface returns any `error` (`errors.New("injected failure")`) and the
  test asks `errors.Is`; a Rust trait with a concrete error enum cannot → inject an errno, let the
  fake return the error the real operation would, and print the composite text from the Go code
  over its own fake with injected errors of that wording. `errors.Is` on a sentinel becomes a
  classifier method that walks every wrap and every join, or a sentinel inside a join is missed.
  (cgroup v2 swap tests)

## 3. Ecosystem map

- **HTTP client, simple:** reqwest's rustls backend builds `aws-lc-sys` (C) → ureq 3 with
  rustls + ring (28 vs 86 crates), `http_status_as_error(false)` for Go's status checks, in
  `spawn_blocking`. But ureq reads `*_PROXY` and follows 10 redirects → for a Go client built
  without a proxy, hyper-util's legacy client; rebuild `resp.Status` from `ReasonPhrase` or
  `canonical_reason()` and walk `source()` for the error text. (ureq 3.5, hyper 1.12 source)
- **Docker (moby client):** bollard 0.21 drops the `/v1.xx` prefix (`Url::join`), negotiates via
  `GET /version` (403 behind a read-only socket proxy), sends no User-Agent, times out only the
  headers and fails a list on one unknown enum; its models rename `Healthcheck` to `HealthCheck`, so
  inspect → update drops a service's healthcheck → for an exporter, an in-tree client on hyper
  `client::conn::http1`: moby's `HEAD /_ping` then `GET /_ping`, the discarded negotiation error,
  go-connections' transport (10s dial, 15s keep-alive, two idle for 30s, retry on a reused
  connection, gzip on TCP only). go-connections also sends TCP hosts through `ProxyFromEnvironment`:
  a client without it is a breaking change to list. Keep bollard for a test harness, re-setting the
  healthcheck before every update. (8 of 8 ping cases, moby v0.6.0) A scoped IPv6
  `tcp://[::1%25lo]:2375` works in Go: `url.Parse` decodes `%25` to the zone (`::1%lo`), the
  dialer resolves it to an interface index and net/http's `Host` drops it (`removeZone`);
  `lookup_host` refuses `%` → port `parseHost`'s checks, build the `SocketAddrV6` with its scope
  (sysfs `ifindex`, else the zone as a number, else 0), and strip the zone from `Host`. (Go 1.26
  probe against a fake Engine on `[::1]`)
- **bollard in a harness:** `wait_container` yields `Err(DockerContainerWaitError { code })` for
  any non-zero exit, so `docker run`'s "exit 2" reads as a failed wait → treat that variant as the
  exit and take the code from it (or inspect `State.ExitCode`). Its request futures are large
  enough (about 18 KB for a create) that clippy's `large_futures` fires in every async caller →
  box the call once, in the harness's one call helper, not at each site. (bollard 0.21.1, clippy
  1.98; swarm-device-access testenv)
- **A fake peer's heartbeat test:** a Go server that closes a session after N unanswered pings
  (runhold's hub: `maxMissedPongs = 2`) still lists a fake that never answers as online through
  N pings, so a test that waits for N passes against a broken pong → wait for N+1 pings within
  a bound and check the peer is still online after them, and prove it by disabling the reply
  (the test must fail at "N pings so far"). (runhold M2 phase 6 mutation run)
- **Telling a Go build from a Rust one:** a test suite that runs "the image under test" can be
  handed the Go image by a shared variable and pass, since the Rust daemon reproduces Go's logs →
  give the Rust suite its own variable and prove identity first with an answer the two builds
  must differ on (`-help`: Go exits 0 with its usage, Rust 2 with the refusal from §2 CLI),
  failing, never skipping, on a mismatch; keep a negative control that builds the Go image and
  requires the refusal. (swarm-device-access testenv, Go v1.0.3+ captured `-help`)
- **D-Bus (godbus):** zbus 6 with `default-features = false, features = ["tokio"]` pulls no
  async-io, smol or blocking crate, and its system bus address order is godbus's
  (`DBUS_SYSTEM_BUS_ADDRESS`, else `/var/run/dbus/system_bus_socket`).
  `MessageStream::for_match_rule` sends the `AddMatch` and registers the stream together, so the
  stream exists before a later `GetNameOwner`, as godbus's channel did; it writes `path` after
  `member` in the rule text, which the bus ignores. A dead bus makes the stream yield an I/O error
  rather than end → treat an error as the end, where godbus closed its channel. A failed dial reads
  `dial unix <path>: connect: <errno>` in Go → dial the socket yourself and hand zbus the stream
  (`Builder::unix_stream`). zbus keeps the bus's own error replies as `Error::FDO`, whose text
  prefixes the error name, where godbus printed the message alone → map `MethodError`, `FDO` and
  `DBus` to the description. Compare the two clients on a private `dbus-daemon` with `dbus-monitor`
  rather than by reading code. (zbus 6.1.0, godbus v5)
- **Syscalls (golang.org/x/sys/unix):** rustix's `Signal` wraps a non-zero value, so Go's
  `PidfdSendSignal(fd, 0, nil, 0)` liveness check cannot be written → poll the pidfd for
  `POLLIN` (the process exited), and record that a zombie now counts as gone. `Pid::from_raw`
  asserts a non-negative value (a panic in a debug build) where Go hands `-1` to the kernel and
  gets `EINVAL` → filter `> 0` first and return the errno Go's call got. `filepath.WalkDir`
  sorts each directory and visits an unreadable one a second time with the error, after the
  entries read before it; the walkdir crate does neither by default → port it, and let the fake
  walk a real temporary directory through the port, as Go's fake did. (rustix 1.1.6, scratch Go
  tests)
- **Docker over a unix socket:** moby's defaults there are not its TCP ones: no gzip, no
  response-header timeout, `Host: api.moby.localhost`, the socket path as the escaped host in
  error URLs, and the `User-Agent` `moby-client/<version> <GOOS>/<GOARCH>` (Go's arch names);
  `ContainerList` with no options sends no query at all (running containers only). moby's
  `ensureReaderClosed` drains up to 512 bytes of every response it does not decode, the ping's
  `GET` fallback included → drain it too, or hyper drops the connection and the replayed wire
  shows a connection the Go client never opened. Record the Go client's wire through a proxy and
  replay it to the Rust client, connection numbers included: per-request unit tests do not see
  connection reuse. (moby v0.6.0; `tests/testdata/engine_wire`)
- **Docker writes (moby client):** net/http sends `Content-Length: 0` with an empty `POST`
  (start, stop, wait, attach) and none with an empty `DELETE`; hyper sends none for an empty body
  → set it by hand on the `POST`s, or the wire differs. moby's attach dials a connection of its
  own and hijacks it after the `101`: hyper needs `connection.with_upgrades()` on that
  connection, `hyper::upgrade::on`, and `TokioIo` around the `Upgraded`; moby's errors there are
  `cannot connect to the Docker daemon. Is 'docker daemon' running on this host?: <dial>` and
  `unable to upgrade to tcp, received <code>`, and a read error on the hijacked unix socket is
  `read unix @-><socket>: read: <errno>` (Go writes an unbound socket's address as `@`).
  `ContainerWait` resolves once the headers are in and decodes the body later; a JSON syntax
  error there is reported as the answer's text, not the decoder's. `json.Marshal` of a
  `CreateRequest` writes every non-`omitempty` field, `null` for a nil slice and `[]` for an
  empty one → write the body by hand and pin it against a Go-printed body and the captured
  create. (moby v0.6.0 source; `launcher.jsonl`, compared byte for byte)
- **Attached streams and logs (bollard):** bollard 0.21.1's decoder for attach, exec start and logs
  (`src/read.rs`) guesses the framing per chunk: a chunk whose first byte is 0, 1 or 2 is read as an
  8-byte stdcopy header, so a TTY session or a log line starting with `\x01` or `\x02` stalls or is
  cut, and in `logs` any other chunk is held until a newline or the end. moby's Go client never
  guesses: the caller knows (the exec's TTY flag, `Multiplexed = !spec.TTY` for service logs) → send
  both on your own hyper connection with a framing the caller passes (exec start asks for the
  upgrade, `Connection: Upgrade`, `Upgrade: tcp`, `with_upgrades()`, and requires a `101`), and port
  `stdcopy.StdCopy`'s edges (a partial frame at the end dropped, stream byte 3 the daemon's error
  once its payload is in, an unknown byte refused at its header, stdin as stdout). rust-common
  docker-client v2.0.0 does all of this: `exec`, `logs`, and `attach::attach(config, id, framing,
  …)`, which takes `Framing::Multiplexed` or `Framing::Raw` from the container's `Tty` → call it
  rather than bollard's `attach_container`. (bollard 0.21.1 source; rust-common docker-client
  `exec`, `logs` and `attach`; a TTY prompt `\x01PROMPT>` raw on Docker 29.9.3)
- **moby client-side rewrites:** moby's client changes requests before sending them, where bollard
  sends what it is given: no `tail` for `""` or `all`; `since` (and a container's `until`) turned
  into `<seconds>.<nanoseconds>` against the wall clock and the local timezone; a service update's
  image normalised to its familiar form (`TagNameOnly`, `FamiliarString`: `:latest` added,
  `docker.io/library/` dropped) after `validateServiceSpec`; IDs trimmed and path-escaped. And a
  stale service `version` is answered 500 `update out of sequence`, not 409 → drop `tail=all`,
  convert the times through the injected clock, port the spec check and the normalisation before a
  raw update, trim and escape IDs, and treat the 500 as a plain failure, as Go does. (moby client
  v0.6.2 source; the 500 on Docker 29.8.1 in DinD)
- **moby's dial-failure texts:** moby's `doRequest` rewords a connection it could not make:
  `Cannot connect to the Docker daemon at <host>. Is the docker daemon running?` for a refused or
  timed-out dial, `permission denied while trying to connect to the docker API at <host>`, and
  `failed to connect to the docker API at <host>; check if the path is correct and if the daemon
  is running: dial unix <path>: connect: no such file or directory` for a missing socket; hyper
  passes `Connection refused (os error 111)` through, and bollard's `IOError { err }` has no
  `source()`, so a chain walk alone never finds the `io::Error` → map the dial's `io::ErrorKind`
  with the client's `DOCKER_HOST` (check bollard's variant first, then the source chain), keep the
  raw text for a stream that breaks after its answer, and pin each case against a Go run. moby's
  DNS and `error during connect: <url.Error>` texts have no Rust form. rust-common docker-client
  v2.0.0 does this: its own calls' dial errors carry moby's text, `Error::at_host(daemon_host)`
  rewords one from a bollard call, and `connect` returns `ConnectError::Dial` for a socket it
  cannot reach → use those, with `Config::daemon_host()`, instead of a local copy. (moby client
  v0.6.2; Runhold finding 86)
- **Wrapped `os.Open` errors and `bufio.Scanner`:** `fmt.Errorf("open %s: %w", path, err)` of an
  `os.Open` error names the path twice (`open <p>: open <p>: <errno>`), since the `PathError`
  already has it; a default `Scanner` fails a line of 64 KiB or more, its newline counted, with
  `bufio.Scanner: token too long`, and drops a trailing `\r` → port both, not a
  `read_to_string` and `lines()`. (Go source; launcher self identification)
- **Event streams:** every real close of Docker's chunked stream is a cut without the
  terminating chunk (HAProxy timeout, stopped daemon), surfaced by hyper as a body `Err` with
  `is_incomplete_message() == false` → classify "the body returned Err" vs "ended", decode with
  serde_json's `StreamDeserializer` over a growing buffer, and port moby's RS filter for
  `json-seq`. (fake Engine endings; HAProxy `timeout server`)
- **TLS:** rustls PEM via `rustls_pki_types::pem::PemObject`, which skips unknown sections (an
  encrypted key is invisible) → mirror go-connections' checks on the text; Go trusts the system
  pool **plus** `ca.pem` → `rustls-native-certs` plus the file. (rustls-pki-types 1.15)
- **TLS, a pinned self-signed leaf:** Go's `crypto/x509` accepts a server certificate that is
  itself in `RootCAs`, `CA:TRUE` included; webpki 0.103 refuses it with `CaUsedAsEndEntity`, and
  `tls.Config.RootCAs = pool` replaces the system roots where the go-connections case adds to
  them → a verifier that runs webpki first and, on that one refusal, accepts a leaf byte-equal to
  a configured certificate after checking its name with `EndEntityCert::
  verify_is_valid_for_subject_name` (webpki already checked validity). (rcgen `IsCa::Ca`
  certificates against Go's `TestEnroll_SucceedsWithConfiguredCA`)
- **HTTP client redirects:** Go's `http.Client` follows up to ten redirects, re-sending a `POST`
  body on 307 and 308 and turning 301, 302 and 303 into a `GET`; hyper's connection follows
  none → decide per call whether a 3xx is an answer or a hop, and list it. (runhold
  difference 17)
- **WebSocket (coder/websocket):** `wsjson.Write` encodes with `json.NewEncoder`, so every text
  message ends in `\n`; `wsjson.Read` ends the reader on a binary message or JSON it cannot
  decode, and `CloseStatus(err) != -1` is the clean end; `SetReadLimit` caps a whole message →
  tungstenite with `max_message_size` and `max_frame_size`, the newline appended, and a
  malformed envelope ending the session. The handshake alone needs only `handshake`: dial TCP and
  rustls yourself and call `client_async_with_config`. (coder/websocket v1.8 `wsjson`; runhold's
  link tests)
- **HTTP server (net/http):** hyper 1.12 + hyper-util reproduce Go's wire, axum 0.8 does not. Go's
  `ServeMux` answers unclean paths with **307** re-escaping the escaped path, writes sorted headers
  then `Date`, `Content-Length`, `Connection` → `title_case_headers(true)`,
  `auto_date_header(false)`, all three by hand, `is_end_stream() == false`. Go frames bodies up to
  2048 bytes with `Content-Length`, larger ones chunked. hyper's `header_read_timeout` also closes
  idle keep-alives (and panics without a timer) → enforce Go's four deadlines in an I/O wrapper that
  keeps and wakes `cx.waker()`. hyper reads ahead, so a pipelined request's first bytes sit in its
  buffer and the wrapper would arm the 60s idle deadline where Go (`bufr.Peek`) arms the 5s header
  one → track the request framing (head, `Content-Length`, chunked) in the wrapper and count started
  against answered requests, with hyper's own rules (leading empty lines skipped, `Content-Length`
  items trimmed and equal, `Transfer-Encoding` winning, chunk sizes in hex) and byte by byte: a line
  cap that truncates a padded `Content-Length` loses the body and lets the next request slip past
  the header deadline. `TcpListener::bind(":8888")` is a DNS error and its backlog 128 → socket2,
  `[::]` dual stack, `listen(65535)`, `SO_REUSEADDR`. Go makes any wildcard dual-stack, not only the
  empty host: `0.0.0.0`, `[::]` and `[::ffff:0.0.0.0]` all listen on `[::]` (errors show
  `0.0.0.0:<port>`), a mapped address listens as IPv4, a zone is an interface name or `dtoi` of it,
  and its own resolver never reads inet_aton's `0` or `127.1` as addresses where getaddrinfo does. A
  boxed-error body in a spawned `serve_connection` fails "not general enough" → a concrete error
  type. A handler that sets no `Content-Type` gets a sniffed one written after `Content-Length`, not
  in the sorted block (`/healthz` writing `ok`) → add it last by hand. A port name in the address
  (`:http`) goes through `LookupPort`, and a static image has no `/etc/services`: Go then falls back
  to its own TCP table (14 names, case-insensitive; `domain` is UDP-only) → port that table, not
  getservbyname. Reused captures belong to the server they came from (its routes, its deadlines) →
  recapture against the Go server being replaced. (37 Go captures, then 41 of this daemon's;
  paused-clock tests; a pipelining probe against Go 1.26; a static Go binary in busybox)
- **chi's route matching:** chi tries its patterns in priority order (static, then `{param}`, then
  a trailing `*`) and takes the first that has the method; an empty `{param}` matches only when
  more path follows; `HEAD` goes to `GET` unless a route matches `HEAD` itself (a SPA catch-all
  does, so `HEAD /healthz` reaches the SPA); an unknown method gets a bare 405. axum's matchit
  picks one pattern per path and lists only its methods → when the route table is large, match it
  in chi's order yourself and use axum only as the service, with one fallback handler; record the
  routing rows from a Go run and replay them. (runhold finding 111: 52 rows)
- **tungstenite and invalid UTF-8:** tungstenite refuses a text frame that is not UTF-8 and ends
  the connection; coder/websocket does not check, and `wsjson.Read` reads each bad byte as U+FFFD.
  Its message API has no way around it → list the difference; only a hand-made client sends one.
  (runhold finding 124)
- **tungstenite and a peer's Close:** tungstenite answers a peer's Close frame by queueing the
  echo, which leaves only on the next write or flush; a serve loop that stops writing once the
  peer closed drops the socket with the echo unsent, and the browser sees 1006 where Go's
  coder/websocket answered 1000 → note the peer's Close in the read loop and flush the sink, within
  a bounded wait, before dropping the socket. (runhold finding 215) Every serve loop has the same
  arm, so sweep them all when one shows it: the agent hub's loop still returned on `Close` without
  the flush after the terminal's fix, and an agent closing with 1000 read 1006. (runhold finding
  249)
- **HTTP client roots:** reqwest's `rustls-tls` feature trusts webpki's bundled roots and ignores
  the host's store, where Go's `net/http` reads the system's → `rustls-tls-native-roots`. (runhold
  finding 134, reqwest 0.12.28)
- **OCI registries (go-containerregistry):** oci-client 0.18.0 hands back no response headers from
  a manifest, tag-list or token call (no `Retry-After`, no `Link` for paging), reports a failed
  token exchange without its status (401 and 403 cannot be told apart), reads every body whole
  (no cap) and builds reqwest 0.13 on aws-lc-sys → a client on reqwest that ports
  go-containerregistry's `remote/transport` (the Accept list, the `WWW-Authenticate` challenge,
  the token exchange, `Link` paging, `transport.Error`'s texts) and `net/http`'s redirect
  rules, with streaming caps, tested against an in-crate stub and `registry:2` with htpasswd.
  Its JSON keys match case-insensitively as `encoding/json`'s do. (runhold finding 164)
- **Classifying a TLS failure under hyper-util:** hyper-util wraps rustls's `io::Error` in a
  second `io::Error`, and `source()` skips an `io::Error`'s own payload, so a lookup of
  `rustls::Error` one `get_ref` deep never finds it and every untrusted certificate reads as a
  transport failure → walk nested `io::Error`s through `get_ref` as well as `source()`, and
  test the class against a server with a throwaway self-signed certificate. (runhold finding 166)
- **SQLite on sqlx:** `libsqlite3-sys` compiles the bundled SQLite, the binary's first C, so a plain
  musl cross-build fails on a missing `x86_64-linux-musl-gcc` → cargo-zigbuild. A sqlc
  `sqlc.slice` parameter becomes a JSON array read with `json_each`, and `sql.ErrNoRows` an
  `Option`. (runhold findings 108 and 129, sqlx 0.9.1)

- **TCP_NODELAY:** Go's `net` sets it on every TCP connection it accepts or dials; tokio and std
  leave Nagle on. A small write after one still unacknowledged (a WebSocket echo, a ping answer
  behind a transfer) then waits for the peer's delayed ACK: +180 ms of loaded latency on a
  500 kbit/s, 300 ms link, invisible on fast ones and on loopback → `set_nodelay(true)` on every
  accepted (and dialed) stream; only a shaped slow link shows it. (bitgauge accuracy harness,
  ci-500k-300ms, Go image +14 ms, Rust image +190 ms)
- **hyper's `graceful_shutdown` and upgrades:** called on a connection whose request is in flight,
  it disables keep-alive, and hyper 1.12 appends `close` to that response's `Connection` header
  and closes after it, so a `101` sent after shutdown began reads `Connection: Upgrade, close` and
  the upgrade is lost (tungstenite: `MissingConnectionUpgradeHeader`). Go's `Shutdown` never
  touches a hijacked or in-flight upgrade → on shutdown, wait until the connection has no request
  in flight (track the head start and the response body's drop), then call `graceful_shutdown`.
  An I/O wrapper whose `poll_shutdown` drains reads (to keep a `413` from an RST) holds the task
  until the client closes or the drain ends. (bitgauge connection driver, hyper 1.12.0)
- **chi to axum:** axum's `get` also answers `HEAD`, where chi served `HEAD` only when a route
  listed it → route with `any` and dispatch on the method yourself, writing chi's 405 and its
  `Allow`. A `{*rest}` catch-all needs a non-empty tail, where chi's `/*` also matched the bare
  prefix with its slash → route `prefix/` on its own, or `/api/v1/` falls to the outer 404. chi
  had no route pattern for a method a route does not list, so its metrics and logs called that
  405 unmatched; axum's `MatchedPath` names the path whatever the method → check the route
  table's methods before using it as a label. `MatchedPath` needs axum's `matched-path` feature
  and writes a tail as `{*path}`, chi as `/*`. A middleware that set headers before chi's handler
  ran is, after an axum handler, `entry().or_insert`, so a value the handler set still wins. A
  Rust handler returns before its body streams, so whatever Go did after the handler returned
  (log the request, release a limit slot) moves into the response body's end or drop.
  (bitgauge router, axum 0.8.9)
- **`net/http`'s request checks:** Go's `readRequest` refuses an HTTP/1.1 request with no
  `Host`, two of them or a malformed one (400, the reason in the status line and the body,
  `Connection: close`), answers `OPTIONS *` itself (200, empty) and routes `CONNECT host:port`'s
  empty path as `/`; hyper does none of it, so a handler sees requests Go never passed on → a
  layer outside the router with Go's answers, texts taken from a Go run over raw TCP and the host
  byte set from `httpguts.ValidHostHeader`. (runhold finding 214, Go 1.26)
- **Serving files (`http.ServeContent`):** with no `ETag` and no modification time, only
  `If-Match` without `*` (412) and `If-None-Match: *` (304) decide; an `If-Range` can never
  match, so it drops the range. Both read the method: `If-None-Match: *` is a 304 only to a GET or
  HEAD and a 412 to any other method, and `If-Range` is read only on a GET or HEAD, so a POST's
  range applies (a catch-all that serves every method sees all of it; Go run of `ServeContent`).
  A range that cannot overlap an empty file is ignored (200, not 416), the end of a range is
  signed (an empty suffix of an empty file is `bytes 0--1/0`), and the 416 bodies are
  `invalid range: failed to overlap` with `Content-Range: bytes */size`, or
  `invalid range` without it. `Header.Get` reads an empty conditional header as absent. A
  handler that `path.Clean`s a request path serves `a//b`, `./a` and `a/` as `a` → port `Clean`
  rather than refusing unclean names. The content type comes from Go's built-in table, then
  sniffing; `include_dir!` gives neither, and on a stable toolchain it does not make cargo watch
  the directory → a `build.rs` with `rerun-if-changed`. Take each case from a Go run.
  (go1.26 `ServeContent`, include_dir 0.7.4)
- **`http.FileServer` beyond `ServeContent`:** a file asked for with a trailing slash is a 301 to
  `../<name>` (the query kept); the content type is `mime.TypeByExtension`, which also reads the
  host's `/etc/mime.types` (absent from a distroless image), then sniffing; the path is
  `URL.Path`, decoded, then cleaned → port the redirect and the built-in table plus the types
  the build ships, decode before `path.Clean`, and port only the part of the sniffing table that
  a shipped file reaches.
  (runhold finding 199)
- **Prometheus (client_golang, expfmt):** no crate writes Go's text (float formats, `charset`,
  `escaping=`, HELP escaping, sort order) → an in-tree registry and encoder porting `writeFloat`
  and `Gather`'s normalisation. promhttp negotiates `escaping=` over all four formats, protobuf
  included, and gddo's encoding negotiation prefers identity on ties and is case-sensitive →
  port both even when only text is written; flate2's gzip differs in deflate bytes, so compare
  decompressed. The process collector counts 100 ticks per second (not `CLK_TCK`), reads
  `open_fds` from `st_size` of `/proc/self/fd` and namespace-wide netstat counters → an in-tree
  `/proc` reader. To diff against Go, scrape over raw TCP (Go's client adds gzip silently), pin
  the `Accept` string, and settle on the fake daemon's request log. The negotiation changed in
  prometheus/common v0.71.0 (`NegotiateAccept` lets `*/plain` or `application/*` match a
  format; v0.70.1's `Negotiate` needs the exact type and keeps reading `escaping` past a
  wildcard), and client_golang does not pin common → port the version in the Go module's
  `go.sum`, not a reused port's, and capture the answers from the Go program being replaced.
  (client_golang v1.24.1, common v0.70.1 and v0.71.0)
- **prometheus-client's text:** `register` appends a period to every help text, while a
  collector's `encode_descriptor` writes its help as given; a counter's HELP and TYPE lines
  name the family without `_total`, which only its samples carry; a histogram's `le` comes
  first in the label set and bounds print as `1.0`; and a family's children come out in
  `HashMap` order → register Go's help texts without their final period, keep it on a
  collector's, and compare a family as the sorted set of its lines, never byte for byte. A
  family with no children is left out entirely, as Go's `Gather` does. (prometheus-client
  0.25.1)
  promhttp gzips when the scrape accepts it and Go's counters and gauges are `float64`, where
  prometheus-client writes integer counters and gauges uncompressed → list both as a difference
  (a Prometheus server reads either), and floor a timestamp gauge to whole seconds as Go's
  `Time.Unix` already does. (runhold finding 204)

- **Cron (robfig/cron v3):** croner 5 has no jiff support; its search runs on its own
  `CronDateTime` trait → implement it over `jiff::Zoned` (no chrono, one zone database), and hand
  croner robfig's parsed field bits as value lists, never the text, so a form only robfig reads
  cannot parse differently; wrap the gap and fold rows that still disagree, and compare against a
  Go next-fire table (see the robfig DST entry under Time). (runhold findings 170 and 171)
- **SMTP (`net/smtp`):** `smtp.SendMail` upgrades with STARTTLS only when the server offers it
  and otherwise sends in plain text, while `smtp.PlainAuth` refuses to send a password unencrypted
  except to `localhost`, `127.0.0.1` or `::1`; lettre's `Tls::Required` refuses a server without
  STARTTLS, a new refusal → drive lettre's `AsyncSmtpConnection` step by step (EHLO, STARTTLS when
  offered, `AUTH PLAIN` under Go's rule, `MAIL`, `RCPT`, `DATA` with bare LF made CRLF, `QUIT`),
  or decide to require TLS as a listed difference. (runhold findings 189 and 201)

## 4. Concurrency and shutdown

`rust-port` maps goroutines to threads or async tasks. These entries assume tokio, the usual
choice for a Go service built on timers, network I/O and `context` cancellation.

- A Rust port is faster between reads than the Go original, so a loop that sends one message
  per read (a TTY exec pump: about 100 bytes a read under `yes`, Go and Rust alike) sends many
  more messages a second, and a peer with a bounded, non-blocking buffer counted in messages (a Go
  controller's 64-frame terminal sink, which ends the session `controller_overrun` when full)
  overflows where the Go sender, slower per send, gathered more per read → measure the read sizes
  on both before blaming the reader, then gather what arrives within a short window (2 ms, capped
  at the frame size) into one message, and keep the per-read test by sending the next chunk after
  the first frame. (Runhold finding 94: 4 of 8 runs overran, 0 of 8 after)
- A Rust peer that answers sooner than the Go one exposes start-up races the Go pair never lost: a
  Rust controller that checks agent tokens by SHA-256 (no bcrypt cost) answers the handshake before
  the agent's Docker probe has run once. A Go probe that starts from a zero snapshot reads its first
  failed check as no change and fires nothing, so the hello carries the empty snapshot over the
  startup error and the error waits for the next heartbeat tick; a sample taken on connect finds no
  reading; and a controller that writes only on a status change never stores an error that arrives
  after the status → make the probe's first observation a change even when it fails, let what
  needs the probe wait for its first completed check (bounded, ended with the session), and store
  whenever the stored pair changes, not only the status. A fix in the Go peer changes the Go build,
  so it needs the user's approval. Count a mixed cell fixed only after ten runs in a row. (runhold
  findings 195, 218 and 227: 6 to 7 failures in 10 on rust-controller/go-agent, none in 10 after)
- A blocked signal mask is per thread and inherited only by threads created later → block
  SIGTERM and SIGINT just before building the runtime, after anything that must not inherit it,
  and only on the path that serves. Go's `net.Listen` on a wildcard host is dual stack → bind
  `[::]` with `IPV6_V6ONLY` set off explicitly, falling back to `0.0.0.0`. (startup tests)
- Dropping a tokio runtime waits for `spawn_blocking` tasks → build it by hand and end it with
  `shutdown_timeout`; in tests `shutdown_background()`. Give shutdown one overall budget and hand
  each step what remains. (a test went 10 s → 0.1 s)
- `#[tokio::main]`'s multi-thread runtime starts one worker per CPU (cgroup-aware): on a 32-CPU
  host a small exporter's RSS matched Go's (18.6 vs 20.6 MB), 15.3 MB under `--cpus 2` → measure
  on the target host; cap `worker_threads` if the footprint is the point. (side-by-side, 10 min)
- A job re-deriving state when its monotonic timer fires can read before the boundary → evaluate
  at `max(clock.now(), due)`. Under a paused clock an unbounded wait spins forever → bound every
  wait. (frozen-clock tests)
- `recover()` → poll the step inside `std::panic::catch_unwind` yourself (futures' `CatchUnwind`
  cannot silence the hook or keep the backtrace), with a chaining hook that stores
  `Backtrace::force_capture()` on a marked thread; keep `panic = "unwind"`. (recover tests)
- `sync.Map.LoadOrStore` never overwrites, so a "log when changed" cache on it keeps the first key
  → `entry().or_insert()`, pinned by a test, or list the fix. (Go source read)
- `time.Ticker` drops overrun ticks; tokio's `interval` bursts by default →
  `MissedTickBehavior::Skip`, consuming the immediate first tick. (3 of 3 slow-poll cases)
- Go's two locks with a lock order can often become one `std::sync::Mutex` held briefly, never
  across `.await`, by moving the second structure's key set into the first. (port review)
- A Go mutex held across a whole transaction that makes a context-bound call in the middle (a
  re-inspect before a mutation) → run the transaction in `spawn_blocking`, take the
  `std::sync::Mutex` inside it, and drive the call with `Handle::block_on` under the caller's
  context; await the `JoinHandle` to completion, so a dropped caller never ends the mutation.
  On a `current_thread` test runtime `block_on` works because the test thread drives the timers
  and I/O while it awaits the handle. (reconcile cancellation test)
- A Go call under `context.WithTimeout` that times out inside net/http fails with a `url.Error`
  (`Get "<url>": context deadline exceeded`), which moby passes through; a
  `tokio::time::timeout` around the Rust call yields only the bare text → make the context
  visible to the client for the call (a task-local) and race each request against it there.
  (Go program against a socket that never answers, moby v0.6.0)
- A Go caller that reserves a key, works and releases it cannot be stopped between the steps; a
  Rust future can be dropped there (a `timeout` or `select!` around it), which either leaks the
  reservation or, with a drop guard, frees it while the work still runs → run the reserved work
  on a tracked task of its own that releases the key itself, and have the caller await its
  handle; shutdown waits for the tracker. (coordinator mutation test: an inline hold fails both
  regression tests)
- moby's `Events` returns once the request has been answered or has failed, and reports a
  failed request on the stream's error channel, so Go logs "subscribed" and then a stream error;
  a Rust `events()` that fails the call itself skips the first line → keep the refusal as the
  stream's first item. (moby v0.6.0 `Events` source)
- Go's one-slot wake channel with a non-blocking send (`select { case ch <- x: default: }`) is
  `Notify::notify_one`: its single stored permit is the slot. (coordinator port)
- Under `start_paused`, a running `spawn_blocking` task stops the clock from auto-advancing
  (tokio 1.23, #5115), so a test whose blocking task waits for the test hangs on any tokio sleep
  → signal entry with a token and move time with `tokio::time::advance`. (coordinator regression
  test)
- A Go callback (`func([]LogLine) error`) ported as an `AsyncFnMut` or `AsyncFnOnce` parameter
  compiles until the caller boxes or `tokio::spawn`s the stream: the future of a borrowing async
  closure cannot be shown `Send` for every lifetime ("implementation of `Send` is not general
  enough", rustc 1.98), and no bound at the call site helps → take `FnMut(T) -> Fut` with
  `Fut: Future + Send + 'static` (the closure clones what it needs into an `async move`), and keep
  any adapter inside the library as a trait whose method returns `impl Future + Send + '_`. The
  same error from `stream::iter(..).map(|x| async move { .. }).buffered(n)` goes away when the
  futures are built by an iterator first and then wrapped. (runhold-docker log streams and stats,
  M3 phase 5)

- A Go shutdown step that is not cut runs to its own end and reports in its own words; a Rust
  sequence that cuts the step at the deadline drops it, so a close that waits up to that same
  deadline loses the race, its error is never reported and its cancellations never run → stop
  the inner wait a margin (100 ms) before the outer deadline, and cancel the tokens from a drop
  guard, in Go's order, so a cut close still cancels them. Test both with a step that overruns.
  (runhold findings 135 and 141)
- A Go handler that passes the operation's context through a commit and then a teardown fails
  only the teardown's writes when the context expires between them, and still answers success; a
  Rust `timeout` around the whole call drops the teardown and answers 500 for a change that took
  effect → bound only the commit, then always finish the teardown, and list the writes that now
  land. (runhold finding 137)
- A Go mutex held across a decision and the writes it allows, which synchronous accessors also
  take, cannot be one lock in Rust: a std mutex cannot be held across `.await`, and a tokio mutex
  makes the accessors async → split it into an async lock that serialises each decision with its
  writes and a std lock for the decision and the reads, and record that an accessor can name a
  holder whose writes are still being applied. (runhold finding 122)
- A Go test that hands several chunks over at once and relies on goroutine scheduling to let a
  reader run between them fails on tokio's `current_thread` runtime, where the producer takes all
  of them first → deliver and read one chunk at a time, and run the race tests on a multi-thread
  runtime. (runhold finding 140)

- A Go job cancelled through its context does not stop where it is: every later step still runs,
  the writes on that context fail, and what runs without it (an event published, a report, a
  pass on a detached context) still happens; a Rust job that `select!`s on a cancellation token
  drops all of it → on cancellation start no further target, read a dispatch under way as
  `context canceled`, skip the writes Go's cancelled context fails, and still do what Go still
  does, each pinned by a test. (runhold findings 174 and 181)

## 5. Tooling, lints and packaging

- **Lints:** golangci-lint maps to clippy (exhaustive → `wildcard_enum_match_arm`, varnamelen →
  `min_ident_chars`, forbidigo → `print_stdout`/`disallowed_methods`, depguard → a meta-test over
  the Cargo manifests), `//nolint` → `#[expect(lint, reason)]` with `allow_attributes` denied.
  `[lints]` is not inherited → `[workspace.lints]` plus `[lints] workspace = true` in every
  member, tested. (spike)
- clippy's test allowances do not cover helpers in `tests/*.rs` → `unwrap_or_else(|error|
  panic!(…))` or a file-level `#![expect]`. `tests/support/mod.rs` compiles once per test crate,
  so a helper one crate leaves unused is dead code there → `#[expect(dead_code)]` on that crate's
  `mod support;`. (clippy 1.98)
- A Go build tag → a Cargo feature, which `--workspace --all-targets` (and so `rust-port`'s
  verify commands) neither builds nor lints → `--all-features` for build and clippy,
  `required-features` on the test target that needs a daemon. libtest's filter is a substring, so
  `'^TestNode_'` selects nothing and passes → a `harness = false` runner with Go's `-run`
  semantics that fails on zero selected. (10 hidden lint errors)
- A Go image's `.dockerignore` that drops `tests/` and never had a `target/` to drop breaks the
  Rust build stage: cargo refuses a manifest whose `[[test]]` target file is missing, and the
  host's `target/` floods the context → a `Dockerfile.<name>.dockerignore` beside the Rust
  Dockerfile, which BuildKit reads in place of the root one, re-including `tests/*.rs` and
  excluding `target`. (bitgauge candidate image) Such an allow-list goes stale silently: a
  workspace member added later and not re-included fails the image build alone (cargo reads every
  member's manifest), which no host build or test sees → a meta-test that the context re-includes
  every `[workspace] members` entry, or one shared list across the Rust images. (runhold
  `contract/`, finding 207)
- `t.Skip` has no libtest equivalent → a gated test returns early with a note, and an
  environment variable CI sets turns the missing tool into a failure. (ported meta-tests)
- An integration test that must read kernel state only root may read (the BPF programs attached
  to a cgroup: `BPF_PROG_QUERY` answers `EPERM` to the runner's user) cannot do it in-process, and
  a second helper binary or a shell tool (`bpftool` is not on the CI image) duplicates the
  daemon's reading → give the `harness = false` runner a hidden mode (`--dump-device-programs
  <pid>`) that prints the raw state, run the suite's own binary through `sudo -n`, and classify
  the output unprivileged with the daemon's public code. Keep the root side to the read alone.
  (swarm-device-access, `TestUpgrade_GoToRustAndBack`; a non-root run of the mode resolved the
  cgroup and stopped at `bpf_prog_query(BPF_CGROUP_DEVICE) failed: operation not permitted`)
- Teaching the shell check scripts Rust (`#[expect]` counting, the header rules) means rewrapping
  their prose, and ShellCheck parses any comment line whose first word is `shellcheck` as a
  directive (SC1073, SC1072) → never start a wrapped comment line with that word. Keep a Rust-only
  rule (a `testdata/` exemption, a header check) scoped to `*.rs`, with a Go case in the script's
  tests as the control that the Go side did not move. (ShellCheck 0.11, swarm-device-access)
- cargo-deny 0.20: webpki-roots is `CDLA-Permissive-2.0` (allow with a comment); `{ crate = … }`
  ignores only yanked versions → ignore advisories by ID with a reason. (cargo-deny warnings)
- cargo-deny 0.20.2 leaves workspace members' dev-dependencies out of its graph: with only a meta
  crate's dev-dependencies, `cargo deny --workspace list` names the members alone, and
  `exclude-dev = false` changes nothing. Their licences and advisories are never checked → decide
  the dev graph's licences in `deny.toml` by hand, with a comment, and expect a
  `license-not-encountered` warning for them. (`cargo deny list`, swarm-device-access)
- **Static builds:** cargo-zigbuild builds static musl for amd64 and arm64 from one platform; it
  publishes no aarch64 musl asset (an arm64 build host takes `aarch64-unknown-linux-gnu` in a
  glibc stage). Alpine's rust links dynamically; `+crt-static` needs `--target`. (failed builds)
  For a host-architecture test binary only, plain `cargo build --release --target
  <arch>-unknown-linux-musl` on a glibc host with the rustup target is enough: it links
  static-pie with the target's self-contained musl CRT, no linker setting or zig. Check static by
  the absence of `PT_INTERP`, not by `file`'s wording. (Rust 1.98.1, x86_64)
- A release build remapped only by `--remap-path-prefix` for the checkout and the cargo home
  still carries host paths when the toolchain has `rust-src` installed: rustc rewrites the
  standard library's `/rustc/<commit-hash>/library/...` panic locations to the local copy under the
  rustup home, so a developer machine and CI's minimal profile build different bytes → also map
  `$(rustc --print sysroot)/lib/rustlib/src/rust` back to `/rustc/<commit-hash>` (from `rustc
  -vV`), set `RUSTFLAGS` in the recipe rather than inheriting it, and check with `strings | grep
  "$HOME/"`. cargo-zigbuild links a musl target as a static non-PIE executable (`file`:
  "statically linked"), where plain `cargo build` gives static-pie; both have no `PT_INTERP`.
  (swarm-device-access `rust-release-binaries`, Rust 1.98.1 with rust-src, zig 0.17.0,
  cargo-zigbuild 0.24.0: 53 `.rustup` paths before the third remap, none after)
- A Go meta-test that walks the working tree with `filepath.WalkDir` (rather than `git ls-files`)
  also walks cargo's `target/`, so a generated `Dockerfile` there (a throwaway test image) fails
  "the shipped Dockerfile is the only one" → feed such a Dockerfile to `docker build --file -` on
  stdin and keep only the context on disk. (swarm-device-access `test/dockerfiles`)
- `dhi.io/rust` has no rustup; its `-debian*-dev` variant takes a target from
  `rust-std-<exact version>-<triple>.tar.xz` and `install.sh --prefix=/usr/local`. Its tag carries
  its own patch, so a copied `rust-toolchain.toml` can build the release binaries with another
  compiler than the image → one exact release in the toolchain file, every CI step and the tag,
  tested patch included, bumped by hand with the `rust-std` digests. (cutover review)
- A strict Rust config loader that refuses unknown `PREFIX_*` environment variables (where Go's
  koanf ignored them) turns every globally exported make variable with that prefix into a start-up
  failure of any binary a recipe runs: `export RUNHOLD_TEST_BINARY ?= …` in an included `.mk` made
  `make run` refuse `test_binary: unknown key` → pass a suite's settings as a prefix of its own
  commands (`$(SUITE_ENV) cargo test …`), never `export` them globally; target-specific `export`
  works too but checkmake reads repeated lines as duplicate targets. (Runhold finding 96)
- The same refusal catches make-common's stamps: `RUST_STAMP_PREFIX := RUNHOLD` makes `rust-run`
  run `cargo run` under `RUNHOLD_VERSION`, `RUNHOLD_COMMIT` and `RUNHOLD_DATE`, which the binary
  inherits and refuses (`commit: unknown key`), and a run recipe that exports the version stamp for
  its cargo builds leaks it to the binaries it then starts → start each binary under `env -u` for
  every stamp variable, pinned by a meta-test that reads the started binary's environment through
  the real recipe, with a control that drops the `env -u`; for `rust-run` itself, make-common
  `v1.17.1` has `RUST_RUN_UNSTAMPED := 1`. (Runhold finding 225: `make run CONTROLLER_IMPL=rust`
  stopped at `version: unknown key`)
- make-common's `BUILD_DATE ?= $(shell date …)` is recursive, so every expansion reads the clock:
  `image.mk` expands it once per image, and a parallel run whose targets build a shared image twice
  (`make -j3 image-build-test`, each agent's full tier building the prebuilt controller) stamps one
  tag with two dates a second apart → take it once per make run (make-common `v1.17.1` reads its
  default once; a consumer's own recursive `BUILD_DATE` still needs `BUILD_DATE := $(BUILD_DATE)`
  after the includes), held by a dry run with a `date` stub that moves a second per call. (Runhold
  finding 228)
- droast's DF074 (the OCI labels) reads only the default target's own stage, not what it inherits,
  so labels moved into a `base` stage that the `prebuilt` and `runtime` targets share fail the
  hook on `FROM base AS runtime` → repeat the labels in each target (BitGauge), or keep them in
  `base` with `# droast ignore=DF074` and its reason on each target and a meta-test that the labels
  live in `base` alone. (Runhold finding 226)
- A shared make target that gains a Rust tool (`audit-deps` running `cargo-deny`) breaks every CI
  job that calls it but sets up only Go and Node, and a disabled workflow shows nothing → a
  meta-test that each job running the target sets up every tool the target runs, shown failing on
  a job that lacked one. (Runhold finding 233: three jobs) Moving the cargo hooks into a
  `pre-commit-all` job has the same shape: a hook it skips must run in a job `ci-result` needs
  (rust-common's `CiGates`), and `sqlx-prepare-check` needs a sqlx-cli of the locked sqlx's
  version, which a meta-test reads from `Cargo.lock` (local 0.9.0 against the lock's 0.9.1).
  (Runhold finding 238)
- A vacuous-flag scan's `\bif:` matches rust-cache's `save-if: false` after the hyphen → allowlist
  that line with its reason, as BitGauge does, rather than loosening the pattern, and keep the
  allowance's own control. (Runhold finding 234)
- An image identity check that told the Go build from the Rust one loses its negative control at
  the cutover, and any foreign binary in the image fails an earlier tier first (the asset's
  sha256, then `--version`) → make the control hand the other Rust role's binary (the controller
  asset as the agent), which the identity check refuses on its own. (runhold finding 255)
- `SOURCE_DATE_EPOCH` makes a BuildKit image's config and history times reproducible, not its
  layers: a `COPY` of a release asset keeps the asset's file time and stamps the directories it
  creates with the build time, so two clean builds of the same commit, byte-identical binaries
  included, give different platform manifests → add `rewrite-timestamp=true` to the image
  exporter's `--output`, and compare platform manifest digests from two clones, never the index,
  whose attestations carry build times. (runhold finding 259: six of six platform manifests
  differed, six of six matched with the option; buildx 0.39.1)
- An idle comparison with Go reads RSS per window, not VmHWM alone: Linux updates `hiwater_rss`
  only on some events, so a peak the Go runtime hands back with `madvise` in between is not
  counted (Go's agent: VmHWM 19.07 MiB under a 21.57 MiB window reading), and a Rust agent's RSS
  that rises for an hour may be a late allocator plateau or a leak → take the larger of VmHWM and
  the highest window VmRSS, run both builds back to back on the same lab, and give a rising
  series a longer run before calling it either. (runhold findings 241 and 242)
- Version stamps via `option_env!` make a golden test need a stamped build → build a stamped copy
  once into `CARGO_TARGET_TMPDIR` behind a `OnceLock`, not in the shared target dir. (11 s once)
- **Calibration:** an MQTT controller: Go 12 MB binary, 18 MB RSS; Rust 4.9–6.3 MB, about 5 MB.
  A Docker Swarm exporter: Go 11.2/10.5 MB binaries (amd64/arm64), 13.1 MB image, 20.6 MB idle
  RSS; Rust 4.4/3.9 MB, 6.3 MB image, 18.6 MB on 32 CPUs and 15.3 MB on 2 (§4). Clean release
  builds take 36–110 s per target.

Verified against (2026-10): Rust 1.98.1, tokio 1.54, hyper 1.12.0, hyper-util 0.1.21, jiff
0.2.38, clap 4.6.7, serde_json 1.0, serde_yaml_ng 0.10.0, ureq 3.5.0, rustls 0.23.46, flate2
1.1.10, bollard 0.21.1, tracing-subscriber 0.3.23, sunrise 3.0.0, cargo-deny 0.20.2,
cargo-zigbuild 0.24.0, zig 0.17.0; Go baselines from go1.25 and go1.26.
