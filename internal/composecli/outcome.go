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

package composecli

import "github.com/leinardi/runhold/internal/transport/wire"

// Determination is what the agent concluded actually happened, from what it observed after `up`.
//
// It is deliberately not "did the command succeed". `--pull always` can land a digest newer than
// the one the controller checked, `up` can exit zero having recreated nothing, and it can exit
// non-zero having already recreated everything — so the exit status is an input and this is the
// verdict.
//
// The vocabulary is closed, and the two negative values are kept apart on purpose. `mixed` means
// Runhold looked and saw instances in different states; `unevaluated` means Runhold could not see.
// Collapsing them would make an audit record claim knowledge it does not have.
type Determination string

// Every determination one refresh can reach.
const (
	// DeterminationRefreshed means every instance came back healthy on a new digest.
	DeterminationRefreshed Determination = "refreshed"
	// DeterminationUnchanged means every instance is healthy and running the digest it already had:
	// the tag still resolves to what is deployed.
	DeterminationUnchanged Determination = "unchanged"
	// DeterminationMixed means the instances did not all reach the same state — some refreshed,
	// some not, or some did not come back healthy. An observation, not an absence of one.
	DeterminationMixed Determination = "mixed"
	// DeterminationUnevaluated means the postcondition could not be established: the node stopped
	// answering, an instance was missing at the end of the wait, or a digest could not be read.
	DeterminationUnevaluated Determination = "unevaluated"
	// DeterminationUnauthorized means something changed that this operation never asked for — a
	// project network or volume created, deleted or replaced, the instance count grown, or the
	// image reference itself moved. Runhold cannot tell what else changed with it.
	DeterminationUnauthorized Determination = "unauthorized-change"
	// DeterminationUnknown means the command was force-killed or the caller went away. Killing the
	// client does not stop the daemon, so the effect is permanently unknown — see
	// Execution.Indeterminate.
	DeterminationUnknown Determination = "unknown"
	// DeterminationRefused means the preflight refused and nothing ran.
	DeterminationRefused Determination = "refused"
)

// Cause is the closed vocabulary of *why* a determination came out the way it did.
//
// Separate from Determination because the determination is what the rest of Runhold routes on and
// must stay small, while an operator reading a quarantine needs to know which of several very
// different situations they are looking at. Like Reason, it is a closed set of values built from
// validated facts — never from CLI output.
type Cause string

// Every cause one refresh can report.
const (
	// CauseNodeUnobservable means the engine could not be listed at all after the command.
	CauseNodeUnobservable Cause = "node-unobservable"
	// CauseInstancesMissing means fewer instances than the frozen count were present when the wait
	// ran out.
	CauseInstancesMissing Cause = "instances-missing"
	// CauseInstanceCountChanged means more instances than the frozen count were present.
	CauseInstanceCountChanged Cause = "instance-count-changed"
	// CauseDigestUnobservable means an instance's image digest could not be read on one side of the
	// comparison, so "did it change" has no answer.
	CauseDigestUnobservable Cause = "digest-unobservable"
	// CauseInstancesDiffer means the instances ended in different states.
	CauseInstancesDiffer Cause = "instances-differ"
	// CauseImageReferenceChanged means an instance is running a different repository or tag than
	// the one the operation was authorized against.
	CauseImageReferenceChanged Cause = "image-reference-changed"
	// CauseNetworkChanged means a project network was created, deleted or replaced.
	CauseNetworkChanged Cause = "project-network-changed"
	// CauseVolumeChanged means a project volume was created, deleted or replaced.
	CauseVolumeChanged Cause = "project-volume-changed"
	// CauseForcedTermination means the command exceeded its budget and its process group was
	// killed.
	CauseForcedTermination Cause = "forced-termination"
	// CauseCanceled means the caller went away — an agent shutting down mid-operation. The child is
	// killed the same way, so the daemon's state is just as unknown.
	CauseCanceled Cause = "canceled"
	// CausePreflightRefused means the operation never ran. The refusal itself is the Reason.
	CausePreflightRefused Cause = "preflight-refused"
)

// The durable outcome vocabularies this matrix maps onto.
//
// The values are the strings the rest of Runhold already uses — `applied`, `skipped` and `failed`
// are today's history vocabulary, `partial` and `timeout` are what 6.7 adds to it, and
// `indeterminate` is the audit result the action lifecycle introduced. They are declared here
// because the mapping is one table with one owner, and a second copy of it beside the persistence
// layer is how the same state ends up counted as success in one surface and failure in another.
//
// They are *not* audit.Result and the maintenance package's outcome constants, and the reason is
// the binary boundary rather than an oversight: this package runs in the agent, and internal/audit
// reaches the controller's database layer. Importing it to share four strings would link the
// controller's persistence into the agent. The values are identical on purpose, and the mapping
// that consumes them is exported (TerminalStateOf) so the controller converts rather than
// re-deriving.
type (
	// AuditResult is what the audit event records.
	AuditResult string
	// HistoryOutcome is what the image update history row records.
	HistoryOutcome string
	// RunCount is how a scheduled run's summary counts this target.
	RunCount string
)

// The audit results a refresh can produce.
const (
	AuditSuccess AuditResult = "success"
	AuditFailure AuditResult = "failure"
	// AuditPartial is for an observed mixed outcome: Runhold looked and saw some instances
	// refreshed and some not. Reserved for what it saw — never for what it could not see.
	AuditPartial AuditResult = "partial"
	// AuditIndeterminate is for everything Runhold could not observe. It exists so an audit record
	// never has to choose between claiming a mutation happened and claiming it did not.
	AuditIndeterminate AuditResult = "indeterminate"
)

// The history outcomes a refresh can produce.
const (
	HistoryApplied HistoryOutcome = "applied"
	HistorySkipped HistoryOutcome = "skipped"
	HistoryFailed  HistoryOutcome = "failed"
	HistoryPartial HistoryOutcome = "partial"
	HistoryTimeout HistoryOutcome = "timeout"
)

// How a scheduled run's summary counts a target.
//
// These are the summary's *exclusive* buckets, and there are only three: a run counts every target
// it scanned and then puts it in exactly one of these. There is deliberately no "scanned" value
// here — scanned is the total, so naming it as an outcome would leave a target counted in the total
// and in none of the buckets.
const (
	CountUpdated RunCount = "updated"
	CountFailed  RunCount = "failed"
	CountSkipped RunCount = "skipped"
)

// TerminalState is one row of the outcome matrix: everything downstream of a determination.
//
// One table rather than a switch in each consumer. Every surface — the wire status the controller
// reads, the audit result, the history row, the scheduled-run tally, whether a notification is
// raised, and whether the target is quarantined — is decided here, because a state counted as
// success in one place and failure in another is a bug that only shows up in an incident.
type TerminalState struct {
	Status  wire.ActionStatus
	Audit   AuditResult
	History HistoryOutcome
	Count   RunCount
	// Notify is whether this outcome raises a notification at all. A skipped refresh is
	// policy-gated downstream; a refused one raises nothing, because nothing happened.
	Notify bool
	// Quarantine is whether the target must be blocked from further dispatch until an operator
	// acknowledges it. True for exactly the outcomes Runhold could not observe: retrying into an
	// in-flight daemon operation is how one ambiguous timeout becomes two concurrent mutations.
	Quarantine bool
}

// terminal is the matrix itself.
//
// The unobservable outcomes share a row — wire `partial`, audit `indeterminate`, history `timeout`,
// quarantined — because they are the same claim: something may have happened and Runhold cannot say
// what. They keep their own Cause so an operator can tell a killed command from a resource that
// changed underneath one.
var terminal = map[Determination]TerminalState{ //nolint:gochecknoglobals // a constant table
	DeterminationRefreshed: {
		Status: wire.ActionStatusSuccess, Audit: AuditSuccess,
		History: HistoryApplied, Count: CountUpdated, Notify: true,
	},
	DeterminationUnchanged: {
		Status: wire.ActionStatusSuccess, Audit: AuditSuccess,
		History: HistorySkipped, Count: CountSkipped, Notify: true,
	},
	DeterminationMixed: {
		Status: wire.ActionStatusPartial, Audit: AuditPartial,
		History: HistoryPartial, Count: CountFailed, Notify: true,
	},
	DeterminationUnevaluated: {
		Status: wire.ActionStatusPartial, Audit: AuditIndeterminate,
		History: HistoryTimeout, Count: CountFailed, Notify: true, Quarantine: true,
	},
	// An unauthorized change was *seen*, yet it lands on the unobservable row, which is not the
	// contradiction it looks like: what could not be observed is the scope. Something changed that
	// this operation never asked for, so what else changed with it is exactly the open question the
	// indeterminate result exists to record, and the quarantine that comes with it is the point.
	DeterminationUnauthorized: {
		Status: wire.ActionStatusPartial, Audit: AuditIndeterminate,
		History: HistoryTimeout, Count: CountFailed, Notify: true, Quarantine: true,
	},
	DeterminationUnknown: {
		Status: wire.ActionStatusPartial, Audit: AuditIndeterminate,
		History: HistoryTimeout, Count: CountFailed, Notify: true, Quarantine: true,
	},
	DeterminationRefused: {
		Status: wire.ActionStatusFailure, Audit: AuditFailure,
		History: HistorySkipped, Count: CountSkipped, Notify: false,
	},
}

// TerminalStateOfResult resolves a result that crossed the wire to the same terminal state the
// agent decided on.
//
// It exists because the determination is not sufficient on its own: `unchanged` after a *failed*
// command is a failure, not a no-op, and a controller that looked the determination up in the
// table would record success and `skipped` for a refresh the agent called a failure. The exit code
// travels with the determination precisely so this override can be re-applied on the other side,
// rather than the table being consulted twice and answering differently each time.
func TerminalStateOfResult(result *wire.ComposeRefreshResult) (TerminalState, bool) {
	if result == nil {
		return TerminalState{}, false
	}

	return resolveTerminal(Determination(result.Determination), result.ExitCode)
}

// resolveTerminal is the single place the table and its one override live.
//
// The override: every instance healthy on the digest it already had means "already current" after
// a clean `up`, and after a failed one it is the proof that the command changed nothing. Same
// observation, opposite verdicts, decided by the exit status — the one input that does change the
// answer rather than merely informing it.
func resolveTerminal(determination Determination, exitCode int) (TerminalState, bool) {
	state, known := terminal[determination]
	if !known {
		return TerminalState{}, false
	}

	if determination == DeterminationUnchanged && exitCode != 0 {
		return TerminalState{
			Status: wire.ActionStatusFailure, Audit: AuditFailure,
			History: HistoryFailed, Count: CountFailed, Notify: true,
		}, true
	}

	return state, true
}

// Outcome is the terminal state of one refresh: what happened, why, and what every surface
// downstream should record.
type Outcome struct {
	TerminalState

	Determination Determination
	Cause         Cause
	// Refusal is the preflight's own vocabulary, set only when the operation never ran. It is what
	// the workload's disabled reason is built from.
	Refusal Reason
	// Detail is the refusal's own sentence, built from validated derived values — never from CLI
	// output. It is what turns a reason code into something an operator can act on.
	Detail string
	// ExitCode and Failure are the CLI's contribution: inputs to the determination, and worth
	// recording beside it. Failure is a fixed classification — the CLI's own text is never kept.
	ExitCode int
	Failure  FailureKind
	// CLIWarning is set when the command failed but the postcondition proved the refresh landed
	// anyway. The operation succeeded; something in it is still worth an operator's attention.
	CLIWarning bool
	// Digest is the digest observed after the fact, never the one expected. History is written from
	// this, so a refresh that landed something other than what was checked records what is running.
	Digest    string
	Instances []InstanceOutcome
}

// Decide names the terminal state of one refresh from the two things that can be known about it:
// how the command ended, and what the node looked like afterwards.
//
// The postcondition decides. A non-zero exit whose postcondition proves every instance moved is a
// success with a warning, not a failure — `up` reports the trouble it had, not whether the digest
// landed. The three places the exit status does change the answer are named below.
//
// A forced kill is the one input that overrides the observation entirely: killing the client does
// not stop the daemon, so no amount of looking afterwards can turn it into a known outcome.
func Decide(execution *Execution, post *Postcondition) *Outcome {
	if execution.Indeterminate() {
		cause := CauseForcedTermination
		if execution.Failure == FailureCanceled {
			cause = CauseCanceled
		}

		return newOutcome(DeterminationUnknown, cause, execution, nil)
	}

	if post == nil {
		// No observation at all, for a command that ran: the caller could not look. That is the
		// unevaluated row, not a quiet success.
		return newOutcome(DeterminationUnevaluated, CauseNodeUnobservable, execution, nil)
	}

	determination := post.Determination

	outcome := newOutcome(determination, post.Cause, execution, post)

	// A refresh that landed despite a failing command is a success the operator should still be
	// told something about.
	outcome.CLIWarning = execution.ExitCode != 0 &&
		determination == DeterminationRefreshed

	return outcome
}

// Refused is the terminal state of an operation the preflight would not admit.
//
// It is a first-class outcome rather than an error return, because "this project cannot be
// refreshed, and here is the reason" is exactly what the rest of Runhold has to record and show.
func Refused(reason Reason, detail string) *Outcome {
	return &Outcome{
		Determination: DeterminationRefused,
		Cause:         CausePreflightRefused,
		TerminalState: terminal[DeterminationRefused],
		Refusal:       reason,
		Detail:        detail,
		ExitCode:      -1,
		Failure:       FailureNone,
	}
}

func newOutcome(
	determination Determination,
	cause Cause,
	execution *Execution,
	post *Postcondition,
) *Outcome {
	state, _ := resolveTerminal(determination, execution.ExitCode)

	outcome := &Outcome{
		Determination: determination,
		Cause:         cause,
		TerminalState: state,
		ExitCode:      execution.ExitCode,
		Failure:       execution.Failure,
	}

	if post != nil {
		outcome.Digest = post.Digest
		outcome.Instances = post.Instances
	}

	return outcome
}

// WireResult is what travels back to the controller.
//
// Every field is a bounded, validated, derived value: closed-vocabulary determinations and causes,
// digests and references read from the daemon, an exit code. No CLI output of any kind — see
// Execution for why raw stderr never leaves the agent.
func (o *Outcome) WireResult() *wire.ComposeRefreshResult {
	result := &wire.ComposeRefreshResult{
		Version:       wire.ComposeRefreshResultVersion,
		Determination: string(o.Determination),
		Cause:         string(o.Cause),
		Refusal:       string(o.Refusal),
		Detail:        o.Detail,
		Quarantine:    o.Quarantine,
		CLIWarning:    o.CLIWarning,
		ExitCode:      o.ExitCode,
		Failure:       string(o.Failure),
		Digest:        o.Digest,
		Instances:     make([]wire.ComposeInstanceResult, 0, len(o.Instances)),
	}

	for idx := range o.Instances {
		instance := &o.Instances[idx]

		result.Instances = append(result.Instances, wire.ComposeInstanceResult{
			ContainerID: instance.ContainerID,
			Number:      instance.Number,
			ImageRef:    instance.ImageRef,
			Digest:      instance.Digest,
			Refreshed:   instance.Refreshed,
			Settled:     instance.Settled,
			Health:      instance.Health,
		})
	}

	return result
}
