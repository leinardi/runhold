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
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/composecli"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// landedDigest is a digest of the stored shape. A shorter stand-in would be dropped by the
// constructor and the assertions below would pass for the wrong reason.
const landedDigest = "sha256:" +
	"1111111111111111111111111111111111111111111111111111111111111111"

func refreshResult(refresh *wire.ComposeRefreshResult) *wire.ActionResultPayload {
	return &wire.ActionResultPayload{ComposeRefresh: refresh}
}

// TestComposeOutcomeOf_EveryDetermination covers composecli's whole vocabulary, because the one
// thing this builder must never do is answer a determination it does not understand with a phrase
// claiming a refresh happened.
func TestComposeOutcomeOf_EveryDetermination(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name          string
		determination composecli.Determination
		exitCode      int
		wantKind      audit.OutcomeKind
		wantChange    audit.DigestChange
		// wantNone is for the determinations that resolve to indeterminate: nothing is known, so
		// nothing is claimed.
		wantNone bool
	}{
		{
			name:          "refreshed",
			determination: composecli.DeterminationRefreshed,
			wantKind:      audit.KindDigest,
			wantChange:    audit.DigestRefreshed,
		},
		{
			name:          "unchanged after a clean run",
			determination: composecli.DeterminationUnchanged,
			wantKind:      audit.KindDigest,
			wantChange:    audit.DigestUnchanged,
		},
		{
			name:          "mixed",
			determination: composecli.DeterminationMixed,
			wantKind:      audit.KindDigest,
			wantChange:    audit.DigestMixed,
		},
		{
			name:          "unevaluated",
			determination: composecli.DeterminationUnevaluated,
			wantNone:      true,
		},
		{
			name:          "unauthorized change",
			determination: composecli.DeterminationUnauthorized,
			wantNone:      true,
		},
		{
			name:          "unknown",
			determination: composecli.DeterminationUnknown,
			wantNone:      true,
		},
		{
			// A refusal with no slug: the failure arm with nothing extra to say, left to the
			// dispatcher's own error code.
			name:          "refused without a reason",
			determination: composecli.DeterminationRefused,
			wantNone:      true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			outcome, err := maintenance.ComposeOutcomeOf(refreshResult(&wire.ComposeRefreshResult{
				Version:       wire.ComposeRefreshResultVersion,
				Determination: string(tc.determination),
				ExitCode:      tc.exitCode,
				Digest:        landedDigest,
			}))
			if err != nil {
				t.Fatalf("ComposeOutcomeOf: %v", err)
			}

			if tc.wantNone {
				if outcome != nil {
					t.Fatalf("outcome = %+v, want none for %q", outcome, tc.determination)
				}

				return
			}

			if outcome == nil {
				t.Fatalf("no outcome for %q", tc.determination)
			}

			if outcome.Kind != tc.wantKind {
				t.Errorf("kind = %q, want %q", outcome.Kind, tc.wantKind)
			}

			if outcome.Digest == nil || outcome.Digest.Change != tc.wantChange {
				t.Fatalf("digest arm = %+v, want change %q", outcome.Digest, tc.wantChange)
			}

			if outcome.Digest.To != landedDigest {
				t.Errorf("to = %q, want the digest the agent saw afterwards", outcome.Digest.To)
			}

			if !outcome.Valid() {
				t.Error("the outcome must validate, or it is stored as NULL")
			}
		})
	}
}

// TestComposeOutcomeOf_Refusal is the path with its own vocabulary: the agent names which gate
// stopped it, and the row says so rather than only that the refresh failed.
func TestComposeOutcomeOf_Refusal(t *testing.T) {
	t.Parallel()

	outcome, err := maintenance.ComposeOutcomeOf(refreshResult(&wire.ComposeRefreshResult{
		Version:       wire.ComposeRefreshResultVersion,
		Determination: string(composecli.DeterminationRefused),
		Refusal:       string(composecli.ReasonNoCredential),
		// Prose the agent assembled. It must not reach the outcome.
		Detail:   "no credential configured for registry.example.internal",
		ExitCode: -1,
	}))
	if err != nil {
		t.Fatalf("ComposeOutcomeOf: %v", err)
	}

	if outcome == nil || outcome.Reason == nil {
		t.Fatalf("outcome = %+v, want a reason arm", outcome)
	}

	if outcome.Reason.Phase != audit.PhasePreflight {
		t.Errorf("phase = %q, want %q", outcome.Reason.Phase, audit.PhasePreflight)
	}

	if string(outcome.Reason.Reason) != string(composecli.ReasonNoCredential) {
		t.Errorf("reason = %q, want %q", outcome.Reason.Reason, composecli.ReasonNoCredential)
	}

	if !outcome.Valid() {
		t.Error("the outcome must validate, or it is stored as NULL")
	}

	stored := audit.MarshalOutcome(outcome)
	if strings.Contains(stored.String, "registry.example.internal") {
		t.Errorf("stored outcome %q carries the agent's own sentence", stored.String)
	}
}

// TestComposeOutcomeOf_RefusalSlugUnknown: a refusal named by a newer agent than this build knows
// falls through to the dispatcher's error code rather than being stored as NULL — an outcome that
// fails validation is dropped on write, silently, which is the one failure mode worth a test.
func TestComposeOutcomeOf_RefusalSlugUnknown(t *testing.T) {
	t.Parallel()

	outcome, err := maintenance.ComposeOutcomeOf(refreshResult(&wire.ComposeRefreshResult{
		Version:       wire.ComposeRefreshResultVersion,
		Determination: string(composecli.DeterminationRefused),
		Refusal:       "a-gate-this-build-has-never-heard-of",
		ExitCode:      -1,
	}))
	if err != nil {
		t.Fatalf("ComposeOutcomeOf: %v", err)
	}

	if outcome != nil {
		t.Fatalf("outcome = %+v, want none for a slug this build cannot render", outcome)
	}
}

// TestComposeOutcomeOf_UnchangedAfterFailure is composecli's one override, re-applied here: every
// instance on the digest it already had means "already current" after a clean run and "the command
// changed nothing" after a failed one. A digest phrase beside a failure result would contradict it.
func TestComposeOutcomeOf_UnchangedAfterFailure(t *testing.T) {
	t.Parallel()

	outcome, err := maintenance.ComposeOutcomeOf(refreshResult(&wire.ComposeRefreshResult{
		Version:       wire.ComposeRefreshResultVersion,
		Determination: string(composecli.DeterminationUnchanged),
		ExitCode:      1,
		Digest:        landedDigest,
	}))
	if err != nil {
		t.Fatalf("ComposeOutcomeOf: %v", err)
	}

	if outcome != nil {
		t.Fatalf("outcome = %+v, want none: the run failed", outcome)
	}
}

// TestComposeOutcomeOf_Instances: a mixed outcome is rendered from the per-instance tally, so the
// counts have to survive the translation.
func TestComposeOutcomeOf_Instances(t *testing.T) {
	t.Parallel()

	outcome, err := maintenance.ComposeOutcomeOf(refreshResult(&wire.ComposeRefreshResult{
		Version:       wire.ComposeRefreshResultVersion,
		Determination: string(composecli.DeterminationMixed),
		Instances: []wire.ComposeInstanceResult{
			{Number: 1, Refreshed: true, Settled: true},
			{Number: 2, Refreshed: true, Settled: false},
			{Number: 3},
		},
	}))
	if err != nil {
		t.Fatalf("ComposeOutcomeOf: %v", err)
	}

	if outcome == nil || outcome.Digest == nil || outcome.Digest.Instances == nil {
		t.Fatalf("outcome = %+v, want a digest arm with instance counts", outcome)
	}

	counts := outcome.Digest.Instances
	if counts.Total != 3 || counts.Refreshed != 2 || counts.Settled != 1 {
		t.Errorf("counts = %+v, want total 3, refreshed 2, settled 1", counts)
	}

	// The instances did not share a digest, so there is none to record — and an empty string is
	// not a digest the column may carry.
	if outcome.Digest.To != "" {
		t.Errorf("to = %q, want empty when the instances do not share a digest", outcome.Digest.To)
	}
}

// TestComposeOutcomeOf_RepoDigestIsRecordedBare: the agent reads the digest its containers run from
// RepoDigests, so it reports repo@sha256. That is the digest the refresh landed, and the outcome
// records it bare rather than as "digest unreadable".
func TestComposeOutcomeOf_RepoDigestIsRecordedBare(t *testing.T) {
	t.Parallel()

	outcome, err := maintenance.ComposeOutcomeOf(refreshResult(&wire.ComposeRefreshResult{
		Version:       wire.ComposeRefreshResultVersion,
		Determination: string(composecli.DeterminationRefreshed),
		Digest:        "localhost:5000/team/app@" + landedDigest,
	}))
	if err != nil {
		t.Fatalf("ComposeOutcomeOf: %v", err)
	}

	if outcome == nil || outcome.Digest == nil || outcome.Digest.To != landedDigest {
		t.Fatalf("outcome = %+v, want the bare %q", outcome, landedDigest)
	}
}

// TestComposeOutcomeOf_Unreadable: a determination outside the vocabulary is an answer nobody can
// read. The error makes the dispatcher record malformed_payload and indeterminate, which is the
// honest pair — not the success the status claimed.
func TestComposeOutcomeOf_Unreadable(t *testing.T) {
	t.Parallel()

	_, err := maintenance.ComposeOutcomeOf(refreshResult(&wire.ComposeRefreshResult{
		Version:       wire.ComposeRefreshResultVersion,
		Determination: "recreated-everything-twice",
	}))
	if !errors.Is(err, maintenance.ErrUnreadableRefresh) {
		t.Fatalf("err = %v, want ErrUnreadableRefresh", err)
	}
}

// TestComposeOutcomeOf_NoPayload: every other action answers without a Compose result, and the
// builder is only ever set on a Compose refresh — but nil-and-no-error is what lets the dispatcher
// fall through to what the answer itself says, so it is worth pinning.
func TestComposeOutcomeOf_NoPayload(t *testing.T) {
	t.Parallel()

	outcome, err := maintenance.ComposeOutcomeOf(&wire.ActionResultPayload{})
	if err != nil || outcome != nil {
		t.Fatalf("outcome, err = %+v, %v; want nil, nil", outcome, err)
	}

	outcome, err = maintenance.ComposeOutcomeOf(nil)
	if err != nil || outcome != nil {
		t.Fatalf("outcome, err = %+v, %v; want nil, nil for a nil payload", outcome, err)
	}
}
