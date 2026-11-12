# Build and Packaging

[Feature index](../README.md) / [Technical Stack](README.md) / Build and Packaging

## Development Workflow

Current Make targets (see `AGENTS.md` for authoritative list):

```text
make go-build              # build controller + agent into ./dist/
make go-test               # go test -race ./...
make go-vet
make go-tidy               # go mod tidy + go mod verify
make check                 # pre-commit on all files
make check-stage           # pre-commit on staging area only
make docker-build          # build both container images
make docker-run-controller # run controller container locally
make docker-run-agent      # run agent container locally (mounts Docker socket)
make mk-common-update      # refresh shared Make snippets from leinardi/make-common
```

Frontend development uses `npm` directly from `web/`:

```text
cd web && npm ci
cd web && npm run dev
cd web && npm run build
```

## Production Build

Preferred deployment artifact:

- Controller image containing the Go controller binary and embedded or copied frontend static
  assets.
- Agent image containing the Go agent binary.

> **Rust implementation (from the cutover):** the controller and the agent are static musl
> executables for amd64 and arm64, built once into `dist/` with cargo-zigbuild. Each image's
> `prebuilt` target, which releases ship, copies them, so the binary in a released image is
> byte-identical to the release asset (difference 12).

Alternative:

- Single image with two entrypoints:

```text
runhold controller
runhold agent
```

## Frontend Build

```text
cd web
npm ci
npm run build
```

Output:

```text
web/dist
```

The Go controller can serve this as static content.

## Container Images

Prefer minimal images.

Options:

- Distroless/static if the binaries and runtime requirements allow it.
- Chainguard/Wolfi-style images if shell/debuggability or CA handling requires it.
- Debian/Alpine only if necessary.

Important:

- Agent may need CA certificates for registry/API communication.
- Terminal shell lives inside target containers, not inside the agent image.

## Related

- [Deployment example](../deployment-example.md)
- [Configuration](../configuration.md)
