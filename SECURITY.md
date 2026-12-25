# Security Policy

## Threat model

Runhold consists of two components with distinct privilege levels:

**Agent** — runs on each Docker node and connects to the host Docker socket
(`/var/run/docker.sock`). Any process with access to the Docker socket should be treated as highly
privileged. In many practical deployments, Docker socket access is equivalent to host-root-level
power. The agent must not expose unauthenticated APIs and must not be reachable from untrusted
networks.

**Controller** — mediates all browser/API access to agents. It authenticates users, authorises
actions, dispatches operations to agents, and maintains the audit log. Browser clients must not
talk directly to agents.

Key security expectations:

- Agents must not expose unauthenticated APIs.
- Agents must not be reachable from untrusted networks.
- The controller must mediate all mutating actions.
- Mutating actions must be audited.
- Terminal sessions must be treated as privileged actions.

Do not expose runhold to the public internet. Place it behind an internal reverse proxy and
restrict access to trusted admin networks or VPN users.

## Supported versions

Only the latest release on the default branch (`main`) receives security fixes.
Older releases are not patched.

## Reporting a vulnerability

**Please do not open a public GitHub issue for security vulnerabilities.**

Report it privately through GitHub's [private vulnerability
reporting](https://github.com/leinardi/runhold/security/advisories/new), not in a public issue, a
pull request or a discussion. Include the version or image digest, which component is affected
(controller, agent, web UI), how it is deployed, and the steps or input that trigger the problem.

Expected response time: acknowledgment within 7 days, patch or mitigation plan within 30 days for
confirmed issues. The fix, once released, is credited in the advisory unless you prefer otherwise.

## Scope

In scope: the controller and agent binaries, the web UI they serve, the three container images
published to GHCR (`runhold-controller`, `runhold-agent`, `runhold-agent-compose`), the release
artifacts, and the workflows that build and publish them.

Out of scope: vulnerabilities in Docker Engine, Docker Compose and the base images, which are
reported upstream. A base image or dependency vulnerability that affects a published release is
still worth reporting here if the scheduled scan has not caught it.

## Supply chain

Every GitHub Action is pinned to a commit SHA, except the maintainer's own pull request reviewer,
`leinardi/ai-code-review@v1`, which runs no code of a pull request. Every image the release
workflow and the Dockerfiles use is pinned to an index digest, except the Docker Hardened Images
(`dhi.io`) bases, which are pinned by an explicit tag because dhi.io rebuilds them too often to
follow by digest. Each release image is scanned for `HIGH` and `CRITICAL` vulnerabilities with a fix
upstream, on both platforms, before its version is tagged. The release process is described in
[docs/internal/release.md](docs/internal/release.md).

## Verifying a release

Release images carry a build provenance attestation and a keyless cosign signature from the release
workflow. Verify an image by digest before you trust it (the same for `runhold-agent` and
`runhold-agent-compose`):

```bash
IMAGE=ghcr.io/leinardi/runhold-controller
DIGEST=sha256:...   # from `docker buildx imagetools inspect $IMAGE:<version>`

gh attestation verify "oci://$IMAGE@$DIGEST" --repo leinardi/runhold \
  --signer-workflow leinardi/runhold/.github/workflows/release.yaml --source-ref refs/heads/main

cosign verify "$IMAGE@$DIGEST" \
  --certificate-identity https://github.com/leinardi/runhold/.github/workflows/release.yaml@refs/heads/main \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

The signature is stored as a Sigstore bundle in an OCI 1.1 referring artifact, so `cosign verify`
needs cosign v3, or v2.6 or later with `--new-bundle-format`.

The release binaries carry a build provenance attestation from the same workflow. Verify a
downloaded binary before you run it:

```bash
gh attestation verify controller-linux-amd64 --repo leinardi/runhold \
  --signer-workflow leinardi/runhold/.github/workflows/release.yaml --source-ref refs/heads/main
```
