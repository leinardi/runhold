# `time.Sleep` in tests — runhold

Detail for §19 of [the Go style guide](../SKILL.md). Read it before writing a sleep in a test or
converting an existing one.

A sleep is the right tool for exactly three of the five things tests use it for. Decide which of
these a site is *before* writing or converting it; the class dictates the shape.

## Positive eventual — never a sleep

"Something another goroutine will do has happened": a row reaches the database, a session
registers, a sink records an attempt. Use `testsync.WaitFor(tb, timeout, what, cond)`. It polls
every `testsync.PollInterval` and fails naming `what`, so a slow machine costs milliseconds instead
of flaking, and the timeout message says which contract was broken rather than "unexpected nil". A
hand-rolled `for { … deadline … time.Sleep }` is this class too — convert it. When a helper serves
several callers with different reasons for expecting the thing, thread `what` through as a
parameter rather than flattening them to one message.

This class needs something *observable* to poll. Where the only honest observable is unexported,
prefer adding a small read-only seam on the production type over poking at internals:
`hub.Hub.CurrentSessionID` and `eventbus.Bus.SubscriberCount` exist for this, and both answer a
question a diagnostic endpoint could reasonably ask too. Waiting on "a session exists" is subtly
wrong for a reconnect — one already exists — so the dial helpers wait for the session id to differ
from the one they read before dialing.

## Negative assertion — a sleep, bounded and commented

"Nothing happens": a deduplicated notification never fires, a route never matches. There is no
condition to poll for; the test gives the wrong behavior a bounded chance to appear and then
asserts it did not. Say so in a comment, so the next reader does not "fix" it into a `WaitFor` that
cannot exist.

## Real elapsed window — a sleep, and the duration is the point

A dedup window, an idle timeout, a creation stamp with one-second resolution, a probe cadence
measured against `WithPingConfig`. The duration is under test; shortening it changes what is
asserted. Name the window as a constant or express it as a multiple of the interval under test
(`10 * pingInterval`), never a bare literal chosen by feel.

## Ordering barrier with no quiescence signal — a sleep, and say why no seam exists

"Let the consume loop reach the blocking Send before stopping", or a generic envelope sender that
cannot know what its caller will assert. These are the ones worth revisiting when a seam appears;
the comment is what makes that possible.

## Poll tick inside an eventual-wait helper — already correct

The sleep inside `testsync.WaitFor` itself, and the integration suite's own poll helpers. Leave
them.

## Always wrong

- A sleep whose comment says "give X time to Y" where Y is observable.
- A sleep added to make a flaky test pass without deciding which class it belongs to.
