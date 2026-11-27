# Error envelope and the 500 path — runhold

Detail for §2 of [the Rust style guide](../SKILL.md). Read it before writing an error response, a
500, or a dispatch or route error mapper. Paths are under `crates/runhold-controller/src/`.

## An operation inside an operation

`Origin::Within(&op)` (or `Op::nested`) runs an action inside an operation its caller already
detached: same caller, deadline and slot, and it neither registers nor releases. A handler that set
its own budget keeps it, so the dispatcher's budget does not silently shorten an operation the
caller owns.

## One error envelope

`api::common` is the only thing that may write an error body for the API. A new failure mode gets
a new stable code there (`CODE_*`), not a bespoke shape at one call site: the frontend switches on
those codes, and a handler that invents its own leaves a client that cannot tell what happened.

Known exceptions (do not copy them, and do not add another): `http::upgrade::plain` writes
net/http's plain-text `http.Error` answer for the WebSocket upgrade refusals, the agent hub's 401
(`hub/connect.rs`) and the debug audit route's 500 (`http/meta.rs`), and `http/server/edge.rs`
writes hyper's plain 400s. Each reproduces what Go answered; none is a pattern for a new route.

## Every 500 names what failed

`internal(action, &error)` takes the action because it is the only thing the log line will say,
and "internal error" in a log is a failure nobody can place. The action is a verb phrase for what
the handler was doing (`"look up container to restart"`, `"build agent logs start request"`),
not the error's own text, which is logged alongside it. A handler that writes its own body instead
of going through `internal` still logs: `log_failure(action, &error)` before it answers, because
a 500 with no log line at all is worse than one logged badly.

## Dispatch and route mappers

The two mappers that fall through to a 500, `api::common::dispatch_error` and
`api::common::route_error`, take different shapes because they fail at different moments:

- `dispatch_error(action, &error)` reports an action that was sent, so its action is always
  `format!("dispatch {action}")` with the wire `ActionType` being sent:
  `"dispatch container.restart"`. Do not hand-write English there: the log line, the audit row and
  the agent must all spell the action the same way. Take the `ActionType` from whoever owns the
  dispatch.
- `route_error` fails while deciding *which agent* should receive the action, before any dispatch
  exists, so there is no `ActionType` to name: it answers the routing outcome (no agent, the agent
  offline, no manager) from the `RouteError` itself.
