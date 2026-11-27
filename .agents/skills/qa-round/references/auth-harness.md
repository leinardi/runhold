# Auth harness: throwaway controllers per mode

The lab stack runs with `auth.mode: none`, so authentication is tested on separate controllers,
one per mode, each with its own database and its own agent on the same engine (two agents on one
engine is fine for this). Leave the `:8080` stack alone.

The configuration keys are in
[Configuration §13.1.1](../../../../docs/features/configuration.md#1311-authentication-mode-authmode)
and the trust rules in [Security §5](../../../../docs/features/security.md). `.mk/run.mk` shows how
`make run` wires a controller and an agent through `RUNHOLD_*` variables.

## Layout

| Port | Mode | Notes |
| --- | --- | --- |
| `127.0.0.1:8081` | `local_admin` | bcrypt hash in a password file (`htpasswd -nbB x <password>`, keep the hash only) |
| `127.0.0.1:8082` | `api_tokens` | an admin and a viewer token, each in its own file |
| `127.0.0.1:8083` | `reverse_proxy` | `server.trusted_proxies: [127.0.0.2/32]`, a `role_map` with an admin and a viewer |
| `127.0.0.1:8084` | the test proxy | forwards to `:8083` from `127.0.0.2` and injects the user header |

Everything lives under one scratch directory (`/tmp/qa-auth/`): a config file, database, agent data
directory and log per controller, and a `pids` file. A config sketch:

```yaml
server:
  addr: 127.0.0.1:8083
  trusted_proxies: ["127.0.0.2/32"]
auth:
  mode: reverse_proxy
  bootstrap_token: <made-up token for this controller's agent>
  reverse_proxy:
    trusted_header_user: X-Forwarded-User
    role_map: { alice: admin, bob: viewer }
  # local_admin:  { password_file: /tmp/qa-auth/la/admin.hash }
  # api_tokens:   [ { name: ci-admin, role: admin, token_file: /tmp/qa-auth/tok/admin.token } ]
db:
  path: /tmp/qa-auth/rp/runhold.db
log:
  level: debug
```

Start each controller with `./dist/controller --config <file>` in the background, then its agent
with `RUNHOLD_CONTROLLER__URL=ws://127.0.0.1:<port>`, its bootstrap token and its own
`RUNHOLD_DATA_DIR`.

## The test proxy

A few dozen lines of Python (`http.server` plus `urllib`, or `aiohttp` for WebSockets) in the
scratch directory. It binds the upstream connection to `127.0.0.2` so the controller sees a trusted
peer, and on each request reads a control file that says what to do:

- inject `X-Forwarded-User: <name>`, to switch users while the console stays open;
- inject nothing, to drop authentication;
- answer `302` to a login page, as a forward-auth proxy does on an expired session.

`curl --interface 127.0.0.2` reaches the controller as the trusted peer directly, for header tests
the proxy would normalise away (a repeated header, a spoofed `X-Forwarded-For`).

## Cleanup

Stop every controller, agent and the proxy (`kill` the PIDs in `pids`, then check `ss -ltnp` for
`:8081`-`:8084`), remove any container the tests created, delete the scratch directory, and say in
the report that it is done.
