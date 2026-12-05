# Releasing

The short version. How it works, the one-time setup and what to do when something fails are in
[docs/internal/release.md](docs/internal/release.md).

Needs the GitHub CLI (`gh`) with write access to the repository. Run it on `main` once CI and the
integration suite have run on the commit's push to `main`: the workflow's `ci-green` job waits
for each run and fails unless it passed.

## A release

Rehearse first: the dry run resolves the version and the mode and runs every packaging step
against a job-local registry, and publishes nothing.

```sh
gh workflow run release.yaml -f dry_run=true
```

Once it has passed, release the version the commits produce:

```sh
gh workflow run release.yaml
```

Left empty, the version is derived by `svu` from the Conventional Commits since the last tag. The
first release has no tag to derive from, so it needs `-f version=X.Y.Z`; pass it too to force a
version. The workflow builds, scans and verifies everything, and only then pushes the tag and
publishes; nobody pushes a tag by hand.

## When something fails

Failed before the tag was pushed: nothing is published; fix the cause on `main` and dispatch again.
Failed after it: use "Re-run all jobs" on the failed run, which keeps its commit and inputs
([Recovering a failed publish](docs/internal/release.md#recovering-a-failed-publish)).
