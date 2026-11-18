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

package maintenance_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// errNoAgentSession stands in for whatever the hub returns when nothing reached the agent; only
// the fact of the failure matters here.
var errNoAgentSession = errors.New("no agent session")

// TestOutcomeOfDispatch walks every way a refresh can end, and what the durable record says about
// it.
//
// The two rows that matter most are the ones the old three-value vocabulary got wrong: an agent
// timeout used to be recorded as `failed` — asserting the mutation did not happen, which nobody
// knows — and a Compose refresh that changed nothing would have been recorded as `applied`,
// claiming a digest moved that the agent looked at and saw had not.
func TestOutcomeOfDispatch(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name   string
		result wire.ActionResultPayload
		err    error
		want   string
	}{
		{
			name:   "the agent answered success",
			result: wire.ActionResultPayload{Status: wire.ActionStatusSuccess},
			want:   maintenance.OutcomeApplied,
		},
		{
			name:   "the agent answered failure",
			result: wire.ActionResultPayload{Status: wire.ActionStatusFailure},
			want:   maintenance.OutcomeFailed,
		},
		{
			// Nothing was dispatched: a manual action holds the lease, or an unresolved outcome is
			// waiting to be acknowledged. Recording a failure would blame the workload for a guard
			// working as designed.
			name: "the target was already leased",
			err:  fmt.Errorf("refresh: %w", dispatcher.ErrTargetBusy),
			want: maintenance.OutcomeSkipped,
		},
		{
			name: "the target is quarantined",
			err:  fmt.Errorf("refresh: %w", dispatcher.ErrTargetQuarantined),
			want: maintenance.OutcomeSkipped,
		},
		{
			// The mutation was performed and only its record did not land, so it may well have
			// happened — which is what the sweep's own `indeterminate` audit event says.
			name: "the record did not land",
			err:  fmt.Errorf("settle: %w", dispatcher.ErrAuditIncomplete),
			want: maintenance.OutcomeTimeout,
		},
		{
			name: "the send never reached the agent",
			err:  errNoAgentSession,
			want: maintenance.OutcomeFailed,
		},
		{
			// The agent stopped answering, which says nothing about whether the daemon carried out
			// the mutation. The audit event records `indeterminate`; this is the history row that
			// agrees with it.
			name: "the agent stopped answering",
			err:  fmt.Errorf("dispatch: %w", dispatcher.ErrAgentTimeout),
			want: maintenance.OutcomeTimeout,
		},
		{
			// The agent's session ended after the refresh was sent: as unknown as a timeout, and
			// the audit event records it `indeterminate` too.
			name: "the agent disconnected before replying",
			err:  fmt.Errorf("dispatch: %w", &dispatcher.DisconnectedError{OperationID: "op-1"}),
			want: maintenance.OutcomeTimeout,
		},
		{
			name:   "a partial from an action carrying no terminal state",
			result: wire.ActionResultPayload{Status: wire.ActionStatusPartial},
			want:   maintenance.OutcomePartial,
		},
		{
			name:   "a status this build does not recognize",
			result: wire.ActionResultPayload{Status: wire.ActionStatus("newer")},
			want:   maintenance.OutcomeFailed,
		},
		{
			name:   "a Compose refresh that landed",
			result: composeResult(wire.ActionStatusSuccess, "refreshed"),
			want:   maintenance.OutcomeApplied,
		},
		{
			// Success on the wire, and nothing changed: the tag still resolves to what is deployed.
			// Recording it as applied would claim a digest moved.
			name:   "a Compose refresh with nothing to do",
			result: composeResult(wire.ActionStatusSuccess, "unchanged"),
			want:   maintenance.OutcomeSkipped,
		},
		{
			name:   "a Compose refresh Runhold saw end in a mixed state",
			result: composeResult(wire.ActionStatusPartial, "mixed"),
			want:   maintenance.OutcomePartial,
		},
		{
			name:   "a Compose refresh Runhold could not evaluate",
			result: composeResult(wire.ActionStatusPartial, "unevaluated"),
			want:   maintenance.OutcomeTimeout,
		},
		{
			name:   "a Compose refresh that was force-killed",
			result: composeResult(wire.ActionStatusPartial, "unknown"),
			want:   maintenance.OutcomeTimeout,
		},
		{
			name:   "a Compose refusal, which never ran",
			result: composeResult(wire.ActionStatusFailure, "refused"),
			want:   maintenance.OutcomeSkipped,
		},
		{
			// A result this build cannot read is a result it does not have — not a failure, which
			// would claim the refresh did not happen.
			name:   "a determination from a newer agent",
			result: composeResult(wire.ActionStatusPartial, "something-newer"),
			want:   maintenance.OutcomeTimeout,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			got := maintenance.OutcomeOfDispatch(testCase.result, testCase.err)
			if got != testCase.want {
				t.Errorf("outcome = %q, want %q", got, testCase.want)
			}
		})
	}
}

// TestNeedsAttention: the summary buckets, the notification and the failed-runs feed all ask one
// question — does someone have to look at this — and a half-landed refresh or one nobody can
// account for answers yes as loudly as a clean failure.
func TestNeedsAttention(t *testing.T) {
	t.Parallel()

	for outcome, want := range map[string]bool{
		maintenance.OutcomeApplied: false,
		maintenance.OutcomeSkipped: false,
		maintenance.OutcomeFailed:  true,
		maintenance.OutcomePartial: true,
		maintenance.OutcomeTimeout: true,
	} {
		got := maintenance.NeedsAttention(outcome)
		if got != want {
			t.Errorf("NeedsAttention(%q) = %v, want %v", outcome, got, want)
		}
	}
}

func composeResult(status wire.ActionStatus, determination string) wire.ActionResultPayload {
	return wire.ActionResultPayload{
		Status: status,
		ComposeRefresh: &wire.ComposeRefreshResult{
			Version:       wire.ComposeRefreshResultVersion,
			Determination: determination,
		},
	}
}
