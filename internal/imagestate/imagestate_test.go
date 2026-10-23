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

package imagestate_test

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/imagestate"
	"github.com/leinardi/runhold/internal/labels"
)

const runningDigest = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

const remoteDigest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"

func currentCheck() *db.ImageCheck {
	return &db.ImageCheck{
		RemoteDigest:  sql.NullString{String: runningDigest, Valid: true},
		LastCheckAt:   1_700_000_000,
		LastSuccessAt: sql.NullInt64{Int64: 1_700_000_000, Valid: true},
	}
}

func majorRelease() *db.ImageReleaseCheck {
	return &db.ImageReleaseCheck{
		RunningTag:  "1.2.3",
		Status:      checkmodel.ReleaseStatusMajorAvailable,
		LatestMajor: sql.NullString{String: "2.0.0", Valid: true},
	}
}

// TestDeriveForTarget_MajorAvailableOverlay covers the D1 rule: a workload settled on its own
// reference is raised to major-available, and one with something more actionable to say is not.
//
// The two questions are independent. The digest check answers whether the running tag moved;
// release detection answers whether a different tag exists. Letting the second replace a failure
// or an available update would hide an answer an operator can act on behind one they cannot.
func TestDeriveForTarget_MajorAvailableOverlay(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		imageRef  string
		labelsRaw string
		check     *db.ImageCheck
		release   *db.ImageReleaseCheck
		wantState string
	}{
		{
			name:      "current is raised",
			imageRef:  "nginx:stable",
			check:     currentCheck(),
			release:   majorRelease(),
			wantState: checkmodel.StateMajorAvailable,
		},
		{
			name:      "a semver pin is raised — it is exactly what release detection is for",
			imageRef:  "nginx:1.2.3",
			check:     currentCheck(),
			release:   majorRelease(),
			wantState: checkmodel.StateMajorAvailable,
		},
		{
			name:      "a digest pin is raised too; the newer major is still worth knowing",
			imageRef:  "nginx@" + runningDigest,
			check:     currentCheck(),
			release:   majorRelease(),
			wantState: checkmodel.StateMajorAvailable,
		},
		{
			name:      "monitor-only is raised",
			imageRef:  "nginx:stable",
			labelsRaw: `{"runhold.update":"monitor-only"}`,
			check:     currentCheck(),
			release:   majorRelease(),
			wantState: checkmodel.StateMajorAvailable,
		},
		{
			// The digest update is the actionable answer and Runhold can perform it; the major is
			// informational and cannot be adopted here at all.
			name:     "an available digest update outranks it",
			imageRef: "nginx:stable",
			check: &db.ImageCheck{
				RemoteDigest:  sql.NullString{String: remoteDigest, Valid: true},
				LastCheckAt:   1_700_000_000,
				LastSuccessAt: sql.NullInt64{Int64: 1_700_000_000, Valid: true},
			},
			release:   majorRelease(),
			wantState: checkmodel.StateUpdateAvailable,
		},
		{
			name:     "a registry failure outranks it",
			imageRef: "nginx:stable",
			check: &db.ImageCheck{
				FailureClass: sql.NullString{String: "auth", Valid: true},
				LastCheckAt:  1_700_000_000,
			},
			release:   majorRelease(),
			wantState: checkmodel.StateAuthFailed,
		},
		{
			name:      "a target that turned release detection off is not raised",
			imageRef:  "nginx:stable",
			labelsRaw: `{"runhold.release-check":"off"}`,
			check:     currentCheck(),
			release:   majorRelease(),
			wantState: checkmodel.StateCurrent,
		},
		{
			// runhold.update=disabled means stop observing entirely, which release detection is
			// part of.
			name:      "a target with updates disabled is not raised",
			imageRef:  "nginx:stable",
			labelsRaw: `{"runhold.update":"disabled"}`,
			check:     currentCheck(),
			release:   majorRelease(),
			wantState: checkmodel.StateMonitor,
		},
		{
			name:     "a release status other than major-available changes nothing",
			imageRef: "nginx:stable",
			check:    currentCheck(),
			release: &db.ImageReleaseCheck{
				RunningTag: "1.2.3",
				Status:     checkmodel.ReleaseStatusMinorAvailable,
			},
			wantState: checkmodel.StateCurrent,
		},
		{
			name:      "no release row at all",
			imageRef:  "nginx:stable",
			check:     currentCheck(),
			wantState: checkmodel.StateCurrent,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			target := checkmodel.CheckTarget{
				ID:            "svc-a",
				Name:          "svc-a",
				ImageRef:      tc.imageRef,
				RunningDigest: runningDigest,
				Labels:        tc.labelsRaw,
			}

			state, _, _ := imagestate.DeriveForTarget(
				&target,
				tc.check,
				tc.release,
				labels.Defaults{},
			)

			assert.Equal(t, tc.wantState, state)
		})
	}
}

// TestDeriveForTarget_MajorAvailableReasonNamesBothTags: the reason is what the badge's tooltip
// shows, so it has to say which version is running, which one exists, and that Runhold will not
// make the change.
func TestDeriveForTarget_MajorAvailableReasonNamesBothTags(t *testing.T) {
	t.Parallel()

	target := checkmodel.CheckTarget{
		ID:            "svc-a",
		Name:          "svc-a",
		ImageRef:      "nginx:1.2.3",
		RunningDigest: runningDigest,
	}

	state, _, reason := imagestate.DeriveForTarget(
		&target,
		currentCheck(),
		majorRelease(),
		labels.Defaults{},
	)

	assert.Equal(t, checkmodel.StateMajorAvailable, state)
	assert.Contains(t, reason, "running 1.2.3")
	assert.Contains(t, reason, "newer major 2.0.0")
	assert.Contains(t, reason, "IaC",
		"the reason must say adopting it is the deployment's change to make, got %q", reason)
}

// TestDecisionForState_MajorAvailableIsInformational: the decision class is what the UI keys the
// action off, and there is no action here — the workload is current on its own reference.
func TestDecisionForState_MajorAvailableIsInformational(t *testing.T) {
	t.Parallel()

	assert.Equal(
		t,
		checkmodel.DecisionInformational,
		checkmodel.DecisionForState(checkmodel.StateMajorAvailable, ""),
	)
}

// TestDeriveForTarget_EitherDigestOfTheCheckIsCurrent: a check resolves the platform manifest and
// the manifest list above it, and a workload running either one runs the image the tag names now —
// in either spelling, since a container's digest arrives as a repo digest. Anything else is an
// update.
func TestDeriveForTarget_EitherDigestOfTheCheckIsCurrent(t *testing.T) {
	t.Parallel()

	const indexDigest = "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"

	check := &db.ImageCheck{
		RemoteDigest:  sql.NullString{String: remoteDigest, Valid: true},
		IndexDigest:   sql.NullString{String: indexDigest, Valid: true},
		LastCheckAt:   1_700_000_000,
		LastSuccessAt: sql.NullInt64{Int64: 1_700_000_000, Valid: true},
	}

	tests := []struct {
		name    string
		running string
		want    string
	}{
		{name: "the platform manifest", running: remoteDigest, want: checkmodel.StateCurrent},
		{name: "the index", running: indexDigest, want: checkmodel.StateCurrent},
		{
			name:    "the index as a repo digest",
			running: "localhost:5000/team/app@" + indexDigest,
			want:    checkmodel.StateCurrent,
		},
		{name: "another digest", running: runningDigest, want: checkmodel.StateUpdateAvailable},
		{name: "nothing known", running: "", want: checkmodel.StateUpdateAvailable},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			target := checkmodel.CheckTarget{
				ID:            "ctr-a",
				Name:          "ctr-a",
				ImageRef:      "localhost:5000/team/app:latest",
				RunningDigest: tc.running,
			}

			state, _, _ := imagestate.DeriveForTarget(&target, check, nil, labels.Defaults{})

			assert.Equal(t, tc.want, state)
		})
	}
}

// TestDeriveForTarget_LabelPrecedenceOverPins pins the precedence labels.md states: a digest pin,
// then runhold.update=disabled, then a semver-pinned tag, then monitor-only. disabled reads as the
// label it is even on busybox:1.36; monitor-only on the same tag still reads pinned.
func TestDeriveForTarget_LabelPrecedenceOverPins(t *testing.T) {
	t.Parallel()

	const digestRef = "busybox@sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"

	tests := []struct {
		name       string
		imageRef   string
		labelsRaw  string
		wantState  string
		wantReason string
	}{
		{
			"disabled on a semver-pinned tag",
			"busybox:1.36",
			`{"runhold.update":"disabled"}`,
			checkmodel.StateMonitor,
			checkmodel.ReasonUpdateDisabled,
		},
		{
			"disabled on a floating tag",
			"busybox:latest",
			`{"runhold.update":"disabled"}`,
			checkmodel.StateMonitor,
			checkmodel.ReasonUpdateDisabled,
		},
		{
			"disabled on a digest pin",
			digestRef,
			`{"runhold.update":"disabled"}`,
			checkmodel.StatePinned,
			"",
		},
		{
			"monitor-only on a semver-pinned tag",
			"busybox:1.36",
			`{"runhold.update":"monitor-only"}`,
			checkmodel.StateSemverPinned,
			"",
		},
		{
			"digest-refresh on a semver-pinned tag",
			"busybox:1.36",
			`{"runhold.update":"digest-refresh"}`,
			checkmodel.StateSemverPinned,
			"",
		},
		{"no label on a semver-pinned tag", "busybox:1.36", "", checkmodel.StateSemverPinned, ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			target := checkmodel.CheckTarget{
				ID:            "svc-a",
				Name:          "svc-a",
				ImageRef:      tc.imageRef,
				RunningDigest: runningDigest,
				Labels:        tc.labelsRaw,
			}

			state, _, reason := imagestate.DeriveForTarget(
				&target,
				currentCheck(),
				nil,
				labels.Defaults{},
			)

			assert.Equal(t, tc.wantState, state)

			if tc.wantReason != "" {
				assert.Equal(t, tc.wantReason, reason)
			}

			assert.Equal(t, tc.wantState == checkmodel.StateMonitor,
				checkmodel.DecisionForState(state, reason) == checkmodel.DecisionSkipped,
				"disabled reads as skipped, and nothing else here does")
		})
	}
}
