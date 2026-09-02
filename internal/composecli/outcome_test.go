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

package composecli_test

import (
	"testing"

	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestTerminalStateMatrix walks every row of the outcome matrix.
//
// The rows are the whole point of having a table at all: the same state counted as a success in one
// surface and a failure in another is a bug that only ever shows up during an incident, so every
// determination's wire status, audit result, history outcome, run-summary tally and quarantine flag
// are asserted together rather than wherever each is consumed.
func TestTerminalStateMatrix(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		execution  *composecli.Execution
		post       *composecli.Postcondition
		determined composecli.Determination
		status     wire.ActionStatus
		audit      composecli.AuditResult
		history    composecli.HistoryOutcome
		count      composecli.RunCount
		quarantine bool
		warning    bool
	}{
		{
			name:       "exit 0, every instance refreshed",
			execution:  completed(0),
			post:       &composecli.Postcondition{Determination: composecli.DeterminationRefreshed},
			determined: composecli.DeterminationRefreshed,
			status:     wire.ActionStatusSuccess,
			audit:      composecli.AuditSuccess,
			history:    composecli.HistoryApplied,
			count:      composecli.CountUpdated,
		},
		{
			name:       "exit 0, nothing changed because it was already current",
			execution:  completed(0),
			post:       &composecli.Postcondition{Determination: composecli.DeterminationUnchanged},
			determined: composecli.DeterminationUnchanged,
			status:     wire.ActionStatusSuccess,
			audit:      composecli.AuditSuccess,
			history:    composecli.HistorySkipped,
			count:      composecli.CountSkipped,
		},
		{
			// The postcondition decides, not the exit code: `up` reports the trouble it had, not
			// whether the digest landed.
			name:       "non-zero exit, but the postcondition proves every instance refreshed",
			execution:  completed(1),
			post:       &composecli.Postcondition{Determination: composecli.DeterminationRefreshed},
			determined: composecli.DeterminationRefreshed,
			status:     wire.ActionStatusSuccess,
			audit:      composecli.AuditSuccess,
			history:    composecli.HistoryApplied,
			count:      composecli.CountUpdated,
			warning:    true,
		},
		{
			name:       "non-zero exit, and the postcondition proves nothing changed",
			execution:  completed(1),
			post:       &composecli.Postcondition{Determination: composecli.DeterminationUnchanged},
			determined: composecli.DeterminationUnchanged,
			status:     wire.ActionStatusFailure,
			audit:      composecli.AuditFailure,
			history:    composecli.HistoryFailed,
			count:      composecli.CountFailed,
		},
		{
			// Observed mixed: Runhold looked and saw some instances refreshed and some not. `partial`
			// rather than `indeterminate`, because this is knowledge rather than the lack of it.
			name:      "observed mixed",
			execution: completed(0),
			post: &composecli.Postcondition{
				Determination: composecli.DeterminationMixed,
				Cause:         composecli.CauseInstancesDiffer,
			},
			determined: composecli.DeterminationMixed,
			status:     wire.ActionStatusPartial,
			audit:      composecli.AuditPartial,
			history:    composecli.HistoryPartial,
			count:      composecli.CountFailed,
		},
		{
			name:      "the postcondition could not be evaluated",
			execution: completed(0),
			post: &composecli.Postcondition{
				Determination: composecli.DeterminationUnevaluated,
				Cause:         composecli.CauseNodeUnobservable,
			},
			determined: composecli.DeterminationUnevaluated,
			status:     wire.ActionStatusPartial,
			audit:      composecli.AuditIndeterminate,
			history:    composecli.HistoryTimeout,
			count:      composecli.CountFailed,
			quarantine: true,
		},
		{
			name:      "a project resource was created, deleted or replaced",
			execution: completed(0),
			post: &composecli.Postcondition{
				Determination: composecli.DeterminationUnauthorized,
				Cause:         composecli.CauseVolumeChanged,
			},
			determined: composecli.DeterminationUnauthorized,
			status:     wire.ActionStatusPartial,
			audit:      composecli.AuditIndeterminate,
			history:    composecli.HistoryTimeout,
			count:      composecli.CountFailed,
			quarantine: true,
		},
		{
			// A forced kill is never conclusive, whatever the node looks like afterwards: killing
			// the client does not stop the daemon.
			name: "forced kill",
			execution: &composecli.Execution{
				ExitCode:    -1,
				Termination: composecli.TerminationForced,
				Failure:     composecli.FailureTimeout,
			},
			post:       &composecli.Postcondition{Determination: composecli.DeterminationRefreshed},
			determined: composecli.DeterminationUnknown,
			status:     wire.ActionStatusPartial,
			audit:      composecli.AuditIndeterminate,
			history:    composecli.HistoryTimeout,
			count:      composecli.CountFailed,
			quarantine: true,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			outcome := composecli.Decide(testCase.execution, testCase.post)

			if outcome.Determination != testCase.determined {
				t.Errorf("determination = %q, want %q",
					outcome.Determination, testCase.determined)
			}

			if outcome.Status != testCase.status {
				t.Errorf("wire status = %q, want %q", outcome.Status, testCase.status)
			}

			if outcome.Audit != testCase.audit {
				t.Errorf("audit result = %q, want %q", outcome.Audit, testCase.audit)
			}

			if outcome.History != testCase.history {
				t.Errorf("history outcome = %q, want %q", outcome.History, testCase.history)
			}

			if outcome.Count != testCase.count {
				t.Errorf("run summary count = %q, want %q", outcome.Count, testCase.count)
			}

			if outcome.Quarantine != testCase.quarantine {
				t.Errorf("quarantine = %v, want %v", outcome.Quarantine, testCase.quarantine)
			}

			if outcome.CLIWarning != testCase.warning {
				t.Errorf("CLI warning = %v, want %v", outcome.CLIWarning, testCase.warning)
			}
		})
	}
}

// TestForcedKillIsNeverUpgradedByWhatIsSeenAfterwards states the rule 6.5 turns on in the one place
// it could still be undone: the decision that names the outcome.
func TestForcedKillIsNeverUpgradedByWhatIsSeenAfterwards(t *testing.T) {
	t.Parallel()

	killed := &composecli.Execution{
		ExitCode:    -1,
		Termination: composecli.TerminationForced,
		Failure:     composecli.FailureTimeout,
	}

	// Even the most favorable possible observation: every instance back, healthy, on a new digest.
	perfect := &composecli.Postcondition{
		Determination: composecli.DeterminationRefreshed,
		Digest:        "sha256:new",
	}

	outcome := composecli.Decide(killed, perfect)

	if outcome.Determination != composecli.DeterminationUnknown {
		t.Errorf("determination = %q, want unknown: a stable sample only shows that nothing has "+
			"changed yet", outcome.Determination)
	}

	if !outcome.Quarantine {
		t.Error("a forced kill did not quarantine the target")
	}

	if outcome.Cause != composecli.CauseForcedTermination {
		t.Errorf("cause = %q, want the forced termination", outcome.Cause)
	}
}

// TestCanceledIsItsOwnCause: an agent shutting down kills the child the same way a budget does, so
// the daemon's state is just as unknown — but an operator reading the quarantine should be able to
// tell the two apart.
func TestCanceledIsItsOwnCause(t *testing.T) {
	t.Parallel()

	outcome := composecli.Decide(&composecli.Execution{
		ExitCode:    -1,
		Termination: composecli.TerminationForced,
		Failure:     composecli.FailureCanceled,
	}, nil)

	if outcome.Determination != composecli.DeterminationUnknown || !outcome.Quarantine {
		t.Errorf("determination = %q, quarantine = %v; want an unknown, quarantined outcome",
			outcome.Determination, outcome.Quarantine)
	}

	if outcome.Cause != composecli.CauseCanceled {
		t.Errorf("cause = %q, want the cancellation", outcome.Cause)
	}
}

// TestRefusedOutcome: a preflight refusal is a terminal state with a reason, not an error the rest
// of Runhold has to invent a rendering for.
func TestRefusedOutcome(t *testing.T) {
	t.Parallel()

	outcome := composecli.Refused(composecli.ReasonNoCredential, "no credential for docker.io")

	if outcome.Status != wire.ActionStatusFailure || outcome.Audit != composecli.AuditFailure {
		t.Errorf("status = %q, audit = %q; want a plain failure", outcome.Status, outcome.Audit)
	}

	// Nothing ran, so nothing is uncertain and nothing is worth telling an operator twice about.
	if outcome.Quarantine {
		t.Error("a refusal quarantined the target; nothing ran")
	}

	if outcome.Notify {
		t.Error("a refusal raised a notification; the operation never started")
	}

	if outcome.History != composecli.HistorySkipped || outcome.Count != composecli.CountSkipped {
		t.Errorf("history = %q, count = %q; want the skipped row",
			outcome.History, outcome.Count)
	}

	if outcome.Refusal != composecli.ReasonNoCredential {
		t.Errorf("refusal = %q, want the credential reason", outcome.Refusal)
	}
}

// TestWireResultCarriesOnlyDerivedValues: what crosses to the controller is the closed vocabulary
// and values read from the daemon. Raw command output has no field to travel in, and this is the
// assertion that keeps it that way.
func TestWireResultCarriesOnlyDerivedValues(t *testing.T) {
	t.Parallel()

	outcome := composecli.Decide(completed(0), &composecli.Postcondition{
		Determination: composecli.DeterminationMixed,
		Cause:         composecli.CauseInstancesDiffer,
		Digest:        "",
		Instances: []composecli.InstanceOutcome{
			{
				ContainerID: "container-1", Number: 1, ImageRef: "nginx:1",
				Digest: "sha256:new", Refreshed: true, Settled: true, Health: "healthy",
			},
			{
				ContainerID: "container-2", Number: 2, ImageRef: "nginx:1",
				Digest: "sha256:old", Settled: true,
			},
		},
	})

	result := outcome.WireResult()

	if result.Version != wire.ComposeRefreshResultVersion {
		t.Errorf("version = %d, want the current one", result.Version)
	}

	if result.Determination != string(composecli.DeterminationMixed) {
		t.Errorf("determination = %q, want mixed", result.Determination)
	}

	if len(result.Instances) != 2 {
		t.Fatalf("instances = %d, want the per-instance table a mixed outcome is rendered from",
			len(result.Instances))
	}

	if !result.Instances[0].Refreshed || result.Instances[1].Refreshed {
		t.Errorf("instances = %+v, want the first refreshed and the second not", result.Instances)
	}

	// Empty rather than one instance's value: history is written from this, and a single digest
	// standing for a set that does not share one would record something no instance is running.
	if result.Digest != "" {
		t.Errorf("digest = %q, want none for instances that do not agree", result.Digest)
	}
}

func completed(exitCode int) *composecli.Execution {
	failure := composecli.FailureNone
	if exitCode != 0 {
		failure = composecli.FailureUnclassified
	}

	return &composecli.Execution{
		ExitCode:    exitCode,
		Termination: composecli.TerminationCompleted,
		Failure:     failure,
	}
}
