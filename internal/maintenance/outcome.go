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

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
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
		return string(checkmodel.DecisionApplied)
	case OutcomeFailed, OutcomePartial, OutcomeTimeout:
		return string(checkmodel.DecisionUnknown)
	default: // skipped
		return string(checkmodel.DecisionSkipped)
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
	case errors.Is(err, dispatcher.ErrAgentTimeout),
		errors.Is(err, dispatcher.ErrDispatchCanceled),
		errors.Is(err, dispatcher.ErrAgentDisconnected):
		// A cancellation, and an agent that disconnected after the action was sent, end the wait
		// without an answer exactly as a timeout does, and the audit event records all three as
		// `indeterminate`. `failed` here would disagree with the row the very same operation
		// wrote.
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

// skipDetail says why a dispatched refresh did nothing.
//
// A refusal carries its own reason from the agent — a closed vocabulary value plus a sentence
// built from validated facts — and that reason is the whole content of the report line: an
// operator reading "skipped" needs to know whether the workload is current or whether Runhold
// declined to touch it.
func skipDetail(result *ApplyResult) string {
	return composeSkipDetail(result.Result.ComposeRefresh)
}

// composeSkipDetail says why a dispatched Compose refresh did nothing, from the agent's own closed
// vocabulary.
//
// One implementation for both the manual endpoint and the scheduler, because the two report the same
// operation: "already current" and "the agent refused to run it" are both skips, and only the first
// means the deployed digest is what the tag resolves to. Saying that of a refusal would describe a
// workload that may be arbitrarily stale as up to date.
func composeSkipDetail(compose *wire.ComposeRefreshResult) string {
	if compose != nil && compose.Refusal != "" {
		if compose.Detail != "" {
			return "skipped: " + compose.Refusal + ": " + compose.Detail
		}

		return "skipped: " + compose.Refusal
	}

	return "no change: the deployed digest is already what the tag resolves to"
}

// attentionDetail is the sentence a target that needs looking at carries into the run report.
//
// An unresolved outcome is stated in words before anything else, because the mechanical text that
// produced it — "agent action timed out" — is the one thing that does not say what an operator
// needs to know: that the refresh may have taken effect anyway. Everything else prefers the
// specific message over a generic sentence, since a real failure usually explains itself.
func attentionDetail(result *ApplyResult, applyErr error) string {
	if result.Outcome == OutcomeTimeout {
		return "outcome unknown: the refresh may or may not have taken effect"
	}

	if result.Result.Error != nil && result.Result.Error.Message != "" {
		return result.Result.Error.Message
	}

	if applyErr != nil {
		return applyErr.Error()
	}

	if result.Outcome == OutcomePartial {
		return "partially applied: some instances refreshed and some did not"
	}

	return "the refresh did not happen"
}

// quarantineSkipDetail is the run-report text for a target passed over because it is quarantined.
func quarantineSkipDetail(reason string) string {
	return "skipped: quarantined after an unresolved outcome (" + reason +
		"); acknowledge it to unblock"
}

// registryFailureDetail returns the run-report detail text for a ClassRegistryFailure target.
// no-credential uses reason verbatim — the engine's FailureReason already names the host
// (images.md §9.10.2), and a generic "no credential configured" would drop exactly the
// information an operator needs to act. Other states keep their fixed, shorter text.
func registryFailureDetail(state, reason string) string {
	switch state {
	case checkmodel.StateAuthFailed:
		return "registry auth failed"
	case checkmodel.StateForbidden:
		return "registry access forbidden"
	case checkmodel.StateManifestMismatch:
		return "manifest mismatch"
	case checkmodel.StateNoCredential:
		return reason
	default:
		return "registry error"
	}
}

func policyBlockedDetail(state string) string {
	switch state {
	case checkmodel.StatePinned:
		return "pinned"
	case checkmodel.StateSemverPinned:
		return "semver-pinned"
	case checkmodel.StateMonitor:
		return "monitor-only"
	default:
		return "policy blocked"
	}
}

// evaluationLine fills in the report line for an evaluation that is not being applied: a dry run's
// would-refresh, or the reason nothing happens. It returns the skip the audit log should carry, and
// whether there is one.
//
// One mapping for every kind of target, so a Swarm service, a Compose service and a standalone
// container in the same run read the same state the same way.
func evaluationLine(eval *Evaluation, line *TargetResult) (refreshSkip, bool) {
	state := eval.Check.UpdateState

	switch eval.Class {
	case ClassEligible:
		line.NewDigest = eval.Check.RemoteDigest
		line.Result = resultWouldRefresh
		line.Detail = "would refresh to new digest"
	case ClassNoRemoteDigest:
		line.Result = resultFailed
		line.Detail = "registry unreachable; cannot resolve remote digest"
	case ClassRegistryFailure:
		line.Result = resultFailed
		line.Detail = registryFailureDetail(state, eval.Check.Reason)

		// The state slug, and no detail: registryFailureDetail returns the engine's own failure
		// text verbatim for a missing credential, which is arbitrary prose that can name a
		// registry URL. It stays in the run report, which is not the audit record.
		return refreshSkip{phase: audit.PhasePreflight, reason: reasonForImageState(state)}, true
	case ClassPinned, ClassPolicyBlocked:
		line.Result = resultSkipped
		line.Detail = "skipped: " + policyBlockedDetail(state)

		return refreshSkip{phase: audit.PhasePolicy, reason: reasonForImageState(state)}, true
	case ClassDigestOnlyPinned:
		line.Result = resultSkipped
		line.Detail = "skipped: pinned digest"
	case ClassNotEligible:
		line.Result = resultSkipped
		line.Detail = notEligibleDetail(state)
	}

	return refreshSkip{}, false
}

// notEligibleDetail is the line for a state no other class names. Only a current image is up to
// date; anything else says which state it is, rather than claiming a comparison that came out
// equal.
func notEligibleDetail(state string) string {
	if state == checkmodel.StateCurrent {
		return "up to date"
	}

	return "skipped: " + skipReason(state, "")
}
