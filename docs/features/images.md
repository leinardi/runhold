# Image Intelligence

[Feature index](README.md) / Image Intelligence

## 9. Image Digest Intelligence

### 9.1 Goals

DriftLock should answer:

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

### 9.3 Digest-Pinned Images

Images declared with an explicit digest should be monitor-only by default.

Examples:

```text
repo/image@sha256:abc...
repo/image:tag@sha256:abc...
```

Heads-up:

- Docker Swarm often resolves tags internally to `tag@sha256:digest`.
- A tool may not always know whether the digest was intentionally declared by the user or resolved by Swarm.
- Optional labels can make the intended policy explicit.

### 9.4 Image Policy Labels

Recommended labels:

```yaml
labels:
  driftlock.managed: "true"
  driftlock.update: "digest-refresh"
  driftlock.scope: "core"
```

Possible values:

```text
driftlock.update=digest-refresh
  Eligible for same-reference digest refresh.

driftlock.update=monitor-only
  Show status and release info, but never update.

driftlock.update=disabled
  Ignore for update checks.
```

Optional labels:

```yaml
labels:
  driftlock.declared-image: "dhi.io/traefik:3"
  driftlock.release-check: "semver"
  driftlock.notifications: "true"
```

Heads-up:

- Labels are optional but strongly recommended for explicit policy.
- Without labels, DriftLock can infer behavior but should show confidence/warnings.

### 9.5 Release Detection

Release detection is visual-only.

Possible statuses:

- Same-reference digest refresh available.
- Newer patch version available.
- Newer minor version available.
- Newer major version available.
- Tag scheme not understood.
- Registry check failed.
- Image appears digest-pinned.
- Image appears abandoned/stale.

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

| Result               | Example explanation                                  |
|----------------------|------------------------------------------------------|
| Auto-refresh allowed | `traefik:3` is a floating tag; remote digest differs |
| Auto-refresh blocked | `app:v1.2.3` is semver-pinned by policy              |
| Informational only   | New major release `v2` exists, but service uses `v1` |
| Unknown              | Registry auth failed                                 |
| Skipped              | Label disabled update checks                         |
| Unsafe               | Image is digest-pinned with an immutable reference   |

The explanation should include the policy source where possible: inferred, label, config, or default.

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

### 9.8 Registry Authentication

Support credentials for:

- Docker Hub.
- GHCR.
- GitLab Registry.
- Quay.
- Generic OCI registries.
- Private registries.

Sensitive registry credentials should be provided through secrets or environment variables, not stored casually in the UI.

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

| Failure class     | User-facing message              |
|-------------------|----------------------------------|
| 401               | Registry auth failed             |
| 403               | Token lacks pull permission      |
| 404               | Repository or tag not found      |
| 429               | Registry rate limit reached      |
| TLS error         | Registry certificate not trusted |
| Manifest mismatch | No image for this node platform  |

Unknown should be reserved for failures that cannot be classified after inspecting registry response details.

## Related

- [Digest refresh job](maintenance.md#103-digest-refresh-job)
- [Image policy labels](labels.md)
- [Registry failure diagnostics](images.md#99-registry-failure-diagnostics)
