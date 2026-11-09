---
name: Bug report
about: Report a bug or unexpected behavior
title: "[Bug]: "
labels: ["bug"]
assignees: []
---
## Step 1: Are you in the right place?

* [ ] I have checked that there are no duplicate active or recent issues (bugs, questions, or
  feature requests) describing this problem.
* [ ] I am using the latest Runhold release (the `ghcr.io/leinardi/runhold-*:latest` images), or
  have tested a build of `main`.
* [ ] This is not a security vulnerability (those go through the private process in SECURITY.md).

## Step 2: Describe your environment

<!-- The controller's version is in the status popover of the console's top bar and in
`GET /api/controller/status`; each agent's is under Settings -> Agents. -->

* Runhold version (controller and agents), or the image tags and digests: `?`
* Which images and how they run (`runhold-controller`, `runhold-agent` or
  `runhold-agent-compose`; release image tag and digest, or own build), and where (Docker Swarm
  service, Docker Compose, other): `?`
* Docker Engine version (`docker version`) and, for Swarm, the cluster size (managers and
  workers): `?`
* Host operating system and architecture: `?`
* Browser and version, for a web console problem: `?`

## Step 3: Describe the problem

### Steps to reproduce

1. ---
2. ---
3. ---

### Observed results

<!-- What happened? This could be a description, error message, or log output. -->

*

### Expected results

<!-- What did you expect to happen? -->

*

### Relevant code, configuration, or data

<!-- Paste the smallest service definition, Compose file or controller configuration that
reproduces the issue. Never paste a secret, such as an agent token, a password or a registry
credential. -->

```yaml
# Example snippet (replace with your own)
```

### Error / log output

<!-- If you are getting an error, paste the output here. -->

```text
<paste logs or error messages here>
```

<!-- Adding screenshots, screen recordings, or additional context is always helpful. -->
