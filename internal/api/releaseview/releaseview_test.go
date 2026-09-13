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

package releaseview_test

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/api/releaseview"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
)

// majorRow is a stored detection that found a newer major — the case where policy decides what
// each target is told.
func majorRow() *db.ImageReleaseCheck {
	return &db.ImageReleaseCheck{
		ImageRef:       "nginx:1.2.3",
		Repository:     "index.docker.io/library/nginx",
		RunningTag:     "1.2.3",
		Status:         checkmodel.ReleaseStatusMajorAvailable,
		LatestMajor:    sql.NullString{String: "2.0.0", Valid: true},
		CandidatesJSON: `[{"tag":"2.0.0","kind":"major"}]`,
		CheckedAt:      1_700_000_000,
		LastSuccessAt:  sql.NullInt64{Int64: 1_700_000_000, Valid: true},
	}
}

func policy(
	release labels.ReleaseCheckPolicy,
	source labels.PolicySource,
	update labels.UpdatePolicy,
) labels.Policy {
	return labels.Policy{
		Update:             update,
		ReleaseCheck:       release,
		ReleaseCheckSource: source,
	}
}

// TestBuild_ReportsThePolicyOfTheTargetAsking is the per-target half: one row, several targets,
// and each is told what its own policy says.
func TestBuild_ReportsThePolicyOfTheTargetAsking(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		pol        labels.Policy
		wantStatus string
		wantSource string
	}{
		{
			name:       "a target on the built-in default sees the detection",
			pol:        policy(labels.ReleaseCheckSemver, labels.SourceDefault, ""),
			wantStatus: checkmodel.ReleaseStatusMajorAvailable,
			wantSource: string(labels.SourceDefault),
		},
		{
			name:       "a target whose label turned it off is told disabled",
			pol:        policy(labels.ReleaseCheckOff, labels.SourceLabel, ""),
			wantStatus: checkmodel.ReleaseStatusDisabled,
			wantSource: string(labels.SourceLabel),
		},
		{
			// runhold.update=disabled means "ignore for update and image checks", which release
			// detection is part of.
			name: "a target with updates disabled is told disabled too",
			pol: policy(
				labels.ReleaseCheckSemver,
				labels.SourceConfig,
				labels.UpdateDisabled,
			),
			wantStatus: checkmodel.ReleaseStatusDisabled,
			wantSource: string(labels.SourceConfig),
		},
		{
			// monitor-only asks for status without action, which is all release detection produces.
			name: "a monitor-only target still sees the detection",
			pol: policy(
				labels.ReleaseCheckSemver,
				labels.SourceConfig,
				labels.UpdateMonitorOnly,
			),
			wantStatus: checkmodel.ReleaseStatusMajorAvailable,
			wantSource: string(labels.SourceConfig),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			view := releaseview.Build(majorRow(), tc.pol)

			assert.Equal(t, tc.wantStatus, view.Status)
			assert.Equal(t, tc.wantSource, view.PolicySource)
			assert.NotEqual(t, releaseview.SourceMixed, view.PolicySource,
				"a single target has one policy; mixed answers a question nobody asked")
		})
	}
}

func TestBuild_CarriesTheDetectionDetail(t *testing.T) {
	t.Parallel()

	view := releaseview.Build(
		majorRow(),
		policy(labels.ReleaseCheckSemver, labels.SourceDefault, ""),
	)

	require.NotNil(t, view.LatestMajor)
	assert.Equal(t, "2.0.0", *view.LatestMajor)
	assert.Nil(t, view.LatestMinor, "an absent kind is absent, not an empty string")
	assert.Equal(t, "1.2.3", view.RunningTag)
	require.Len(t, view.Candidates, 1)
	assert.Equal(t, "2.0.0", view.Candidates[0].Tag)
	require.NotNil(t, view.CheckedAt)
	assert.Equal(t, "2023-11-14T22:13:20Z", *view.CheckedAt)
}

// TestBuild_WithoutARowReportsNone: a reference release detection has not answered for has nothing
// newer to show, and the field is not optional in the schema.
func TestBuild_WithoutARowReportsNone(t *testing.T) {
	t.Parallel()

	view := releaseview.Build(nil, policy(labels.ReleaseCheckSemver, labels.SourceDefault, ""))

	assert.Equal(t, checkmodel.ReleaseStatusNone, view.Status)
	assert.NotNil(t, view.Candidates, "an empty list is an answer; null is not")
	assert.Empty(t, view.Candidates)
}

// TestAggregate_FoldsAcrossUsers is the Images-tab half, and the three cases D1 names.
func TestAggregate_FoldsAcrossUsers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		pols       []labels.Policy
		wantStatus string
		wantSource string
	}{
		{
			// A label saying "off" is one user's opt-out, not the row's answer: the other user is
			// still asking, so the detection stands — and the source is the *active* user's, since
			// reporting "label" would credit the policy of someone this answer is not for.
			name: "one user off, one on the default",
			pols: []labels.Policy{
				policy(labels.ReleaseCheckOff, labels.SourceLabel, ""),
				policy(labels.ReleaseCheckSemver, labels.SourceDefault, ""),
			},
			wantStatus: checkmodel.ReleaseStatusMajorAvailable,
			wantSource: string(labels.SourceDefault),
		},
		{
			name: "active users whose policies came from different places",
			pols: []labels.Policy{
				policy(labels.ReleaseCheckSemver, labels.SourceLabel, ""),
				policy(labels.ReleaseCheckSemver, labels.SourceConfig, ""),
			},
			wantStatus: checkmodel.ReleaseStatusMajorAvailable,
			wantSource: releaseview.SourceMixed,
		},
		{
			name: "every user has turned it off",
			pols: []labels.Policy{
				policy(labels.ReleaseCheckOff, labels.SourceLabel, ""),
				policy(labels.ReleaseCheckSemver, labels.SourceLabel, labels.UpdateDisabled),
			},
			wantStatus: checkmodel.ReleaseStatusDisabled,
			wantSource: string(labels.SourceLabel),
		},
		{
			name: "active users that agree report that source",
			pols: []labels.Policy{
				policy(labels.ReleaseCheckSemver, labels.SourceConfig, ""),
				policy(labels.ReleaseCheckSemver, labels.SourceConfig, ""),
			},
			wantStatus: checkmodel.ReleaseStatusMajorAvailable,
			wantSource: string(labels.SourceConfig),
		},
		{
			name:       "no users at all",
			pols:       nil,
			wantStatus: checkmodel.ReleaseStatusMajorAvailable,
			wantSource: string(labels.SourceDefault),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			view := releaseview.Aggregate(majorRow(), tc.pols)

			assert.Equal(t, tc.wantStatus, view.Status)
			assert.Equal(t, tc.wantSource, view.PolicySource)
		})
	}
}

// TestAggregate_DisabledFoldAlsoReportsMixed: when everyone has opted out, the fold still runs —
// across all of them, since "everyone turned it off" is the answer and they can have reached it
// differently.
func TestAggregate_DisabledFoldAlsoReportsMixed(t *testing.T) {
	t.Parallel()

	view := releaseview.Aggregate(majorRow(), []labels.Policy{
		policy(labels.ReleaseCheckOff, labels.SourceLabel, ""),
		policy(labels.ReleaseCheckOff, labels.SourceConfig, ""),
	})

	assert.Equal(t, checkmodel.ReleaseStatusDisabled, view.Status)
	assert.Equal(t, releaseview.SourceMixed, view.PolicySource)
}
