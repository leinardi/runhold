/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

package maintenance

import (
	"errors"

	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// The durable outcome vocabulary of one digest refresh: what the history row says, what the API
// serves, and what the UI renders.
//
// Declared once, here, and exported so the HTTP layer reads the same constants the refresher
// writes. Two of the five exist because the other three cannot describe what a Compose refresh can
// end in, and flattening them would make the record claim something untrue:
//
//   - `partial` is an *observation* — some instances came back on a new digest and some did not.
//     `failed` would hide that part of the workload moved; `applied` would claim all of it did.
//   - `timeout` is the *absence* of an observation — a force-killed command, a lost transport, a
//     postcondition that could not be evaluated. The audit event for these says `indeterminate`;
//     until this value existed the history row beside it said `failed`, which asserts the mutation
//     did not happen — a claim Runhold cannot make.
//
// The distinction is the whole point of adding two values rather than one: "we saw a mixed result"
// and "we could not see" are different facts, and an operator acts differently on each.
const (
	OutcomeApplied = "applied"
	OutcomeSkipped = "skipped"
	OutcomeFailed  = "failed"
	OutcomePartial = "partial"
	OutcomeTimeout = "timeout"
)

// NeedsAttention reports whether an outcome is one a run summary counts as failed, a notification
// is raised for, and the failed-runs feed lists.
//
// `partial` and `timeout` belong with `failed` here even though they are not failures: what this
// answers is "does someone have to look at this", and a half-landed refresh or one nobody can
// account for needs looking at more than a clean failure, not less.
func NeedsAttention(outcome string) bool {
	switch outcome {
	case OutcomeFailed, OutcomePartial, OutcomeTimeout:
		return true
	default:
		return false
	}
}

// DecisionOfOutcome maps a history row's outcome onto the policy-decision vocabulary the badges
// are drawn from.
//
// `partial` and `timeout` answer `unknown` for the same reason `failed` does: the decision says
// what Runhold can claim about the workload's image, and neither "some instances moved" nor
// "nobody knows" supports the claim that the refresh applied. The outcome column beside it keeps
// the distinction the decision cannot express.
//
// It lives here rather than in either HTTP handler because both of them serve the same rows, and
// two copies of this switch would eventually disagree about the same history entry.
func DecisionOfOutcome(outcome string) string {
	switch outcome {
	case OutcomeApplied:
		return string(imagecheck.DecisionApplied)
	case OutcomeFailed, OutcomePartial, OutcomeTimeout:
		return string(imagecheck.DecisionUnknown)
	default: // skipped
		return string(imagecheck.DecisionSkipped)
	}
}

// OutcomeOfDispatch maps how a dispatched refresh ended onto the durable vocabulary.
//
// Three inputs, three answers, and the middle one is why this function exists. A dispatch error is
// a failure — except an agent timeout, which is not: the agent stopped answering, which says
// nothing about whether the daemon carried out the mutation. The audit event already records that
// as `indeterminate`, and `timeout` is the history row that agrees with it.
//
// A `partial` wire status is passed through rather than folded into either neighbor. It reaches
// here only from an action that can end in a genuinely mixed state, and treating it as success —
// which is what an unhandled status does, since only `failure` was ever checked — would report a
// half-refreshed workload as refreshed.
func OutcomeOfDispatch(result wire.ActionResultPayload, err error) string {
	switch {
	case errors.Is(err, dispatcher.ErrAgentTimeout), errors.Is(err, dispatcher.ErrDispatchCanceled):
		// A cancellation ends the wait without an answer exactly as a timeout does, and the audit
		// event records both as `indeterminate`. `failed` here would disagree with the row the very
		// same operation wrote.
		return OutcomeTimeout
	case errors.Is(err, dispatcher.ErrTargetBusy), errors.Is(err, dispatcher.ErrTargetQuarantined):
		// Nothing was dispatched and nothing was mutated: a manual action holds the lease, or an
		// earlier outcome settled as indeterminate and nobody has acknowledged it. `failed` would
		// claim a refresh was attempted and did not work, would count as a failure in the metrics
		// and the notification, and would put a working guard in the feed of runs needing
		// attention.
		return OutcomeSkipped
	case errors.Is(err, dispatcher.ErrAuditIncomplete):
		// The mutation was performed and only its record did not land, so the refresh may well have
		// happened. `failed` would assert it did not, and would disagree with the `indeterminate`
		// audit event the sweep appends for the very same operation.
		return OutcomeTimeout
	case err != nil:
		return OutcomeFailed
	case result.ComposeRefresh != nil:
		// Consulted ahead of the status, not only when the status is `partial`: a Compose refresh
		// that succeeded and changed nothing reports success, and recording that as `applied` would
		// claim a digest moved when the agent looked and saw that it had not.
		return outcomeOfComposeResult(result.ComposeRefresh)
	}

	switch result.Status {
	case wire.ActionStatusFailure:
		return OutcomeFailed
	case wire.ActionStatusPartial:
		// A partial from an action that carries no terminal state of its own: something ended in a
		// mixed state and nothing here can say more than that.
		return OutcomePartial
	case wire.ActionStatusSuccess:
		return OutcomeApplied
	default:
		// An unrecognized status is not a success. A new wire value that nothing here knows how to
		// read is exactly the case where claiming the refresh landed would be a fabrication.
		return OutcomeFailed
	}
}

// outcomeOfComposeResult reads the terminal state the agent reported for a Compose refresh.
//
// Resolved from the whole result rather than from its determination alone: `unchanged` after a
// failed command is a failure rather than a no-op, and reading only the determination would record
// `skipped` for a refresh the agent called a failure. The resolution lives in composecli, beside
// the postcondition that produced it, so the agent's verdict and the controller's record cannot
// drift apart. Anything this build cannot interpret is `timeout` rather than `failed`, because a
// result it cannot read is a result it does not have.
func outcomeOfComposeResult(result *wire.ComposeRefreshResult) string {
	if result == nil {
		return OutcomeTimeout
	}

	state, known := composecli.TerminalStateOfResult(result)
	if !known {
		return OutcomeTimeout
	}

	return string(state.History)
}
