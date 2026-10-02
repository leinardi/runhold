# Error envelope and the 500 path — runhold

Detail for §16 of [the Go style guide](../SKILL.md). Read it before writing an error response, a
500, or a dispatch or route error mapper.

## Detaching an already detached context

`opctx.Detach` on a context that is already detached reuses the outer operation and hands back a
no-op `Cancel`, so a handler that set its own budget keeps it: the dispatcher's budget does not
silently shorten an operation the caller owns.

## One error envelope

`apierr` is the only thing that may write an error body. A new failure mode gets a new stable code
there, not a bespoke shape at one call site: the frontend switches on those codes, and a handler
that invents its own leaves a client that cannot tell what happened.

Known exceptions (do not copy them, and do not add another):

- `internal/server/meta_handlers.go` (`handleMe`, `handleServerInfo` and `handleDebugAudit`,
  serving `/api/me`, `/api/server/info` and the debug audit route) writes `http.Error`. This is
  debt.
- `internal/transport/hub/session.go` (`ConnectHandler`, serving `/api/agents/connect`) writes
  `http.Error`. The response goes to an agent failing a WebSocket upgrade, not to the frontend, but
  it is still not a pattern to copy.

`grep -rn 'http\.Error(' --include='*.go' internal cmd` lists the current sites; under
`internal/api` the answer must stay empty.

## Every 500 names what failed

`WriteInternal(resp, action, err)` takes the action because it is the only thing the log line will
say, and "internal error" in a log is a failure nobody can place. The action is a verb phrase for
what the handler was doing — `"look up container to restart"`, `"build agent logs start request"` —
not the error's own text, which is logged alongside it. A handler that writes its own body instead
of going through `WriteInternal` still logs: `apierr.LogFailure(action, err)` before it answers,
because a 500 with no log line at all is worse than one logged badly.

## Dispatch and route mappers

The two mappers that fall through to a 500, `apierr.WriteDispatchError` and
`resourceremove.WriteRouteError`, take an action for the same reason and pass it down. They take
different shapes because they fail at different moments:

- `WriteDispatchError` reports an action that was sent, so its action is always
  `"dispatch " + string(...)` with the `wire.ActionType` being sent — `"dispatch container.restart"`.
  Do not hand-write English there: the log line, the audit row and the agent must all spell the
  action the same way. Take the constant from whoever owns the dispatch — a handler that reports on
  a dispatch another package issues references that package's constant rather than repeating its
  value.
- `WriteRouteError` fails while deciding *which agent* should receive the action, before any
  dispatch exists, so there is no `wire.ActionType` to name. Its action is an ordinary verb phrase
  for the routing — `"route volume removal"`, `"route config inspect to a manager"`.
