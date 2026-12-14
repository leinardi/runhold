# Image Intelligence

[Feature index](README.md) / Image Intelligence

## 9. Image Digest Intelligence

### 9.1 Goals

Runhold should answer:

- What image reference was declared/effective?
- What image digest is currently running?
- What digest does the same reference resolve to now?
- Is a same-reference digest refresh available?
- Are newer semver-like tags available?
- Is a newer major release available?
- Is the image digest-pinned?
- Is the update policy clear or ambiguous?
- Why is an update allowed, blocked, skipped, informational, or unknown?

### 9.2 Same-Reference Digest Refresh

Allowed automated refresh:

```text
repo/image:tag old digest → repo/image:tag new digest
```

Forbidden automated refresh:

```text
repo/image:1.2.3 → repo/image:1.2.4
repo/image:1 → repo/image:2
repo/image:latest → repo/image:stable
repo/image@sha256:old → repo/image@sha256:new
```

A Swarm service whose spec still attaches networks through the deprecated top-level
`Spec.Networks` field is not refreshed: the agent refuses with `service_update_unsupported`
before sending anything, because the update would drop those networks. See
[edge cases §15.15](edge-cases.md#1515-services-with-legacy-top-level-networks).

### 9.3 Digest-Pinned Images

Images declared with an explicit digest should be monitor-only by default.

Examples:

```text
repo/image@sha256:abc...
repo/image:tag@sha256:abc...
```

Docker Swarm resolves tags to `tag@sha256:digest` in the service spec, so the spec alone cannot
say whether a digest was declared or resolved. Rule:

- A Swarm service whose `com.docker.stack.image` label (written by `docker stack deploy` with the
  reference the stack file declared) names no digest, and whose base reference (registry,
  repository and tag) equals the spec's, declares that label's reference: it is a floating tag,
  checked and refreshable like any other.
- A label that names a digest, or names a different image than the spec runs, is not that evidence,
  and the spec's pin stands.
- A `runhold.declared-image` label outranks both, as the operator's most specific statement.
- A refresh still writes only the spec's digest (`base@newDigest`); the label is never written.

### 9.4 Image Policy Labels

See [Labels](labels.md) for the canonical label catalog, including all `runhold.*` keys, possible
values, and policy rules.

Key labels for image policy:

- `runhold.update: "digest-refresh"` — enable same-reference image digest refresh.
- `runhold.update: "monitor-only"` — show status but never update.
- `runhold.scope: "<name>"` — assign to a named maintenance scope.

### 9.5 Release Detection

Release detection is visual-only.

Shipped in v0.7 (the controller's `image/check/release.rs`). The release status is its own
vocabulary, kept separate from the update state because they answer different questions: the update
state is about the reference a workload runs, the release status is about what the repository
publishes. Every value below is part of that wire vocabulary; all but `disabled` are also persisted:

| Status | Means |
| --- | --- |
| `none` | The repository publishes nothing newer than the running tag. |
| `patch-available` / `minor-available` / `major-available` | The highest kind of newer release found. Only `major-available` changes the update state; a newer minor or patch is reported beside it. |
| `scheme-not-understood` | The running tag is not a version this scheme reads — `latest`, a build date, a convention Runhold has no rule for. A fact about the repository, not a failure. |
| `check-failed` | Runhold could not find out. Deliberately distinct from `none`, which asserts there is nothing newer. |
| `digest-pinned` | The reference names a digest and no tag, so there is no version to compare and no tag list is fetched. |
| `disabled` | Release checks are off for this target by policy. Derived per target at projection time and never persisted, because one reference can be used by targets whose policies disagree. |

Two statuses an earlier draft of this list carried live elsewhere, because they are not facts about
what a repository publishes. A same-reference digest refresh being available is an *update state*
(§9.2). "Image appears abandoned/stale" is **check staleness**, not a release status: it is about
how long ago Runhold last managed to check, tracked on `image_checks.last_success_at` and reported
as the `image_check.stale` notification (§9.10.4). Keeping it here as well would have made one
condition answerable two ways.

Heads-up:

- Many images do not use clean semantic versioning.
- Some tags are date-based.
- Some tags are distro-based.
- Some tags are moving aliases.
- Some registries rate-limit tag listing.
- Some private registries require credentials.

### 9.6 Update Decision Explanation

Every image check should produce a deterministic operator-facing decision, not just a status color.

Examples:

| Result | Example explanation |
| --- | --- |
| Auto-refresh allowed | `traefik:3` is a floating tag; remote digest differs |
| Auto-refresh blocked | `app:v1.2.3` is semver-pinned by policy |
| Informational only | New major release `v2` exists, but service uses `v1` |
| Unknown | Registry auth failed |
| Unknown | The running digest could not be read (no `RepoDigests`), so nothing was compared; no update is claimed and no refresh, forced or not, is eligible |
| Informational only | Built or loaded locally: the agent inspected the image and it has no repo digest, so it never came from a registry; no registry is asked, the release check skips it, and no refresh, forced or not, is eligible |
| Skipped | Label disabled update checks, even on a semver-pinned tag |
| Unsafe | Image is digest-pinned with an immutable reference |

The explanation should include the policy source where possible: inferred, label, config, or
default.

A local image (`local-image`) is read before every other gate: its reference names a registry by
Docker's defaults (`herdquay:local` reads as `docker.io/library/herdquay:local`), but no registry
holds it, so asking one would only report a missing credential or repository. The agent marks it by
reporting the image's repo digests as an empty list; a container whose image it could not inspect
reports none, and is checked as before.

Only Compose services and standalone containers read `local-image`. A Swarm service is checked as
the service spec declares it, whatever its task containers report: Swarm resolves the image against
a registry at deploy time unless `--no-resolve-image` is given, and a service's check target
carries no container evidence.

The policy gates are read before any comparison: a digest-pinned, semver-pinned or disabled image
reads as its gate (Unsafe, Auto-refresh blocked, Skipped) whatever its running digest, as an
unforced check never resolves it. An override that lifts a gate runs the forced check, which does
compare, so an image whose running digest is unknown reads Unknown there and is still refused.

### 9.7 Multi-Architecture Images

Digest checks must account for platform.

Required:

- Detect target platform, for example `linux/amd64`.
- Compare the correct platform-specific manifest digest where applicable.
- Show manifest-list digest and platform digest if both are relevant.
- Show node-to-platform mapping for mixed-architecture clusters.

Example UI summary:

```text
Image: ghcr.io/example/app:latest
Index digest: sha256:index...
linux/amd64 digest: sha256:amd64...
linux/arm64 digest: sha256:arm64...

Node castor: linux/amd64 -> sha256:amd64...
Node pi-worker-1: linux/arm64 -> sha256:arm64...
```

Heads-up:

- A multi-arch tag may have a top-level index digest and per-platform image digests.
- Comparing the wrong digest can show false positives or false negatives.

Rule: a workload's running digest is current when it equals either the platform digest or the
index digest the latest check resolved for its platform. What a workload runs can be either,
depending on how its image was pinned or pulled — a container's repo digests and a service pinned
by `docker stack deploy` usually name the index — so matching only one of the two reports a current
image as outdated. Digests are compared bare
(`sha256:...`): a container's repo digest (`repo@sha256:...`) names the same image as its bare
digest, and the API serves every running digest in the bare form.

A Swarm service's running digest for a platform comes from its current tasks: the newest task of
each replica slot, or of each node for a global service, whose tasks have no slot, preferring a
task Swarm still runs over one it is shutting down. A platform takes the digest of a running task
before that of a stopped one, so a failed or replaced task's old digest never reports an update
that is already running (difference 55 in the
[port record](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go)).

### 9.8 Registry Authentication

Support credentials for:

- Docker Hub.
- GHCR.
- GitLab Registry.
- Quay.
- Generic OCI registries.
- Private registries.

Sensitive registry credentials should be provided through secrets or environment variables, not
stored casually in the UI.

Credential source abstraction should support file-backed secrets.

Example:

```yaml
registries:
  - host: ghcr.io
    auth:
      type: file
      username_file: /run/secrets/ghcr_user
      password_file: /run/secrets/ghcr_token
```

Credentials must never be shown in the UI, logs, traces, metrics, or audit output.

### 9.9 Registry Failure Diagnostics

Registry failures should be classified so operators can fix the right problem.

Recommended user-facing diagnostics:

| Failure class | User-facing message |
| --- | --- |
| 401 | Registry auth failed |
| 403 | Token lacks pull permission |
| 404 | Repository or tag not found |
| 429 | Registry rate limit reached |
| TLS error | Registry certificate not trusted |
| Manifest mismatch | No image for this node platform |

Unknown should be reserved for failures that cannot be classified after inspecting registry response
details.

### 9.10 Credential Resolution and Silent-Failure Hazards

A field incident with a prior tool (gantry) is the reference case for this section: an
auto-updater held credentials for Docker Hub only. Every image on a second, authenticated
registry failed its manifest lookup and was skipped. Nothing surfaced the gap, so those
images went **80 days** without updates — long enough to accumulate a 28 GB memory leak in
a service whose fix had shipped upstream weeks earlier.

The failure was never a missing feature. Multi-registry auth existed; it was silently
misconfigured, and every layer degraded quietly instead of escalating. The rules below exist
so Runhold cannot reproduce that.

#### 9.10.1 Credential host matching must be normalized

The registry host in a reference is derived from the parsed image ref, while the host in
config is operator-typed. These must be reconciled before lookup, or a credential silently
fails to apply and the request degrades to anonymous.

Config values that must resolve to the same credential:

```text
dhi.io   https://dhi.io   DHI.IO   dhi.io/
docker.io   index.docker.io   registry-1.docker.io   https://index.docker.io/v1/
```

The last group is not hypothetical: in the source incident the same deployment wrote
`https://dhi.io` in one config and `dhi.io` in another for the same registry, and stored its
Docker Hub credential under the key `""`.

Required:

- Normalize both sides before lookup: strip scheme and trailing slash, lowercase the host,
  and canonicalize the Docker Hub aliases to a single key.
- Reject an unparseable or empty `registries[].host` at config load rather than storing a
  key that can never match.
- Warn at load when a configured registry host matches no image currently tracked — a strong
  signal of a typo, and cheap to detect.

#### 9.10.2 "No credential configured" is a distinct state, not a 401

Falling back to anonymous access on a lookup miss is correct behaviour for public registries
and dangerous for everything else: it converts a *configuration* error into a *runtime* error
attributed to the registry.

Required:

- Track whether a credential was actually matched for the host, and classify accordingly:
  - no credential matched, registry accepted anonymous → succeed, but record the image as
    anonymously resolved.
  - no credential matched, registry rejected → report *"no credential configured for
    `<host>`"*, **not** *"registry auth failed"*.
  - credential matched, registry rejected → *"registry auth failed"* (a genuine 401).
- The operator-facing message must name the host, so the fix is obvious from the message
  alone.

The distinction matters because the two have opposite remedies: add a registry entry, versus
fix the credentials on an existing one.

#### 9.10.3 One registry failure must never abort the run

In the source incident a single transient Docker Hub `500` during login aborted the entire
update run — every service, including those on unrelated registries — and it did so on a
weekly schedule, so one bad second cost a full week.

Required (already satisfied — do not regress):

- Per-image checks are isolated; a failing check records its own failure state and the run
  continues. See `Engine::check_all` (`image/check/engine.rs`): a registry failure is recorded in
  that target's result, never returned as the sweep's error.
- A run-level error is reserved for infrastructure failures (listing services, DB access),
  never for a single registry's response.

#### 9.10.4 Repeated failure must escalate on duration

A per-run failure notification is not enough. The source incident failed identically every
week; each individual failure looked like transient noise, and the *pattern* was what
mattered. What made it invisible was that nothing tracked how long an image had gone without
a **successful** check.

Required:

- `image_checks.last_success_at` (already persisted, in `0001_baseline.sql`) must
  be *read*, not only written.
- Surface `image_scan.failed` when a scan run contains failures, distinctly from
  `image_scan.completed` — see [Notifications](notifications.md). A failure bundled into a
  success-named event cannot be routed on.
- Escalate an image whose `last_success_at` exceeds a configurable staleness threshold, with
  "never succeeded" (`NULL`) treated as immediately stale once the image has been checked at
  least once. An image that has *never* had a successful check is the exact signature of the
  source incident.
- Never let a recent check look healthy when it failed. A row reading *checked 2 minutes ago*
  while its last success was 80 days ago must not look healthy, so the UI marks a failed last
  check as failed ("failed 2m ago", danger tone) rather than showing its time alone.

#### 9.10.5 Do not parse human-readable CLI output

The source incident's diagnosis was itself delayed by this: `docker buildx imagetools
inspect --format '{{.Manifest.Digest}}'` silently ignored the format string on the installed
version and emitted its default report, making every digest comparison report a false
difference.

Required:

- Registry interaction goes through Runhold's own registry API client (on reqwest, with rustls),
  wrapped by its throttle, per-host 429 backoff and error classes, never by shelling out and
  scraping output
  ([decisions §8](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/decisions.md#8-registry-client-v02--runholds-own-on-reqwest)).
- This is already the design; it is recorded here because the failure mode is silent, plausible,
  and produces confidently wrong results rather than an error.

## Related

- [Digest refresh job](maintenance.md)
- [Image policy labels](labels.md)
- [Maintenance](maintenance.md)
- [Notifications](notifications.md)
