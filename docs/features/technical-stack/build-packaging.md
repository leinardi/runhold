# Build and Packaging

[Feature index](../README.md) / [Technical Stack](README.md) / Build and Packaging

## Development Workflow

Suggested commands:

```text
make check
make test
make lint
make build
make dev-controller
make dev-agent
make dev-web
```

## Production Build

Preferred deployment artifact:

- Controller image containing the Go controller binary and embedded or copied frontend static assets.
- Agent image containing the Go agent binary.

Alternative:

- Single image with two entrypoints:

```text
driftlock controller
driftlock agent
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
