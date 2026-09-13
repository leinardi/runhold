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

// Package releaseview is the JSON shape every surface uses to report release availability, and the
// one place that decides what a stored release row means for a particular target.
//
// It exists because the row does not carry that answer. image_release_checks is keyed by image
// reference, so one row is shared by every workload running it — and those workloads can disagree
// about whether they want release detection at all. A service whose label says `off`, a Compose
// service inheriting the config default and a container on the built-in default all read the same
// row and must be told different things. Deriving that per target, here, is what keeps one
// target's opt-out from being reported as everyone's.
package releaseview

import (
	"encoding/json"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
)

// SourceMixed is the policy source of an Image-tab row whose users disagree about where their
// release policy came from. It is the one value a per-target view never emits: a single target has
// exactly one policy, and reporting "mixed" for it would answer a question nobody asked.
const SourceMixed = "mixed"

// Candidate mirrors the OpenAPI ReleaseCandidate schema.
type Candidate struct {
	Tag  string `json:"tag"`
	Kind string `json:"kind"`
}

// ReleaseJSON mirrors the OpenAPI ReleaseInfo schema: what Runhold knows about newer releases of
// one image reference, from the point of view of whoever is asking.
//
// It is informational in its entirety. Every field here describes a version that exists somewhere
// else; none of them is something Runhold will act on, because adopting a release means changing a
// declared image reference, and that is the deployment's to change.
type ReleaseJSON struct {
	Status     string `json:"status"`
	RunningTag string `json:"runningTag"`
	// LatestPatch, LatestMinor and LatestMajor are the highest candidate of each kind, absent when
	// there is none. They are reported separately because they are separate decisions: a patch is
	// usually safe to adopt and a major usually is not.
	LatestPatch *string `json:"latestPatch,omitempty"`
	LatestMinor *string `json:"latestMinor,omitempty"`
	LatestMajor *string `json:"latestMajor,omitempty"`
	// Candidates is never null — an empty list means "nothing newer", a real answer, where null
	// would read as "no information".
	Candidates    []Candidate `json:"candidates"`
	CheckedAt     *string     `json:"checkedAt,omitempty"`
	LastSuccessAt *string     `json:"lastSuccessAt,omitempty"`
	FailureClass  *string     `json:"failureClass,omitempty"`
	FailureDetail *string     `json:"failureDetail,omitempty"`
	// PolicySource says where the release policy behind this answer came from: label, config,
	// default, or — on the Images tab only — mixed.
	PolicySource string `json:"policySource"`
}

// Build projects a stored release row for one target, under that target's own effective policy.
//
// pol is what labels.Read returned for the target, so the answer reflects the label the target
// carries, the configured default, or the built-in one, in that order — and says which applied.
//
// A target that has turned release detection off, or updates off entirely, is told `disabled`
// rather than the detection status. The row may well hold a real answer for other targets; this
// one asked not to be told, and reporting the detection anyway would ignore its policy while
// claiming to honor it.
// the projection take the same shape callers already hold from labels.Read
//
//nolint:gocritic // the policy is passed by value here and in Aggregate's slice, so both halves of
func Build(row *db.ImageReleaseCheck, pol labels.Policy) ReleaseJSON {
	view := fromRow(row)
	view.PolicySource = string(pol.ReleaseCheckSource)

	if DisabledFor(&pol) {
		view.Status = checkmodel.ReleaseStatusDisabled
	}

	return view
}

// Aggregate projects one row for the Images tab, where the row is not a target's answer but a
// reference's, shared by everyone running it.
//
// Users are partitioned into those release detection applies to and those it does not. If anyone
// is still asking, the detection status is the answer and the policy source is folded across those
// users only — a single shared source is reported as-is, and disagreement is reported as mixed
// rather than as whichever user happened to be first. If nobody is asking, the row is disabled and
// the fold runs across all of them, since "everyone turned it off" is itself the answer.
//
// A reference with no users at all keeps the detection status and reports the default source:
// there is no policy to fold, and claiming otherwise would be inventing one.
func Aggregate(row *db.ImageReleaseCheck, pols []labels.Policy) ReleaseJSON {
	view := fromRow(row)

	active := make([]labels.Policy, 0, len(pols))

	for idx := range pols {
		if !DisabledFor(&pols[idx]) {
			active = append(active, pols[idx])
		}
	}

	if len(pols) == 0 {
		view.PolicySource = string(labels.SourceDefault)

		return view
	}

	if len(active) == 0 {
		view.Status = checkmodel.ReleaseStatusDisabled
		view.PolicySource = foldSources(pols)

		return view
	}

	view.PolicySource = foldSources(active)

	return view
}

// DisabledFor reports whether release detection applies to a target at all.
//
// Two labels can switch it off, and they say different things: runhold.release-check=off declines
// release detection specifically, while runhold.update=disabled means "ignore this for update and
// image checks", which release detection is part of. Either way the target has asked not to be
// told.
//
// It is exported because a caller that has no release row still needs the answer: a target that
// opted out reports disabled whether or not anything checked the reference, and that must not
// depend on whether some unrelated workload kept the reference in the pass.
func DisabledFor(pol *labels.Policy) bool {
	return pol.ReleaseCheck == labels.ReleaseCheckOff || pol.Update == labels.UpdateDisabled
}

// foldSources reports the one source every policy agrees on, or mixed.
func foldSources(pols []labels.Policy) string {
	source := string(pols[0].ReleaseCheckSource)

	// Indexed rather than ranged by value: labels.Policy is large enough that gocritic flags the
	// per-iteration copy, and only one field is read.
	for idx := 1; idx < len(pols); idx++ {
		if string(pols[idx].ReleaseCheckSource) != source {
			return SourceMixed
		}
	}

	return source
}

// fromRow maps the stored detection state onto the wire shape, without any policy applied.
//
// A reference release detection has never answered for reports `none` rather than an empty
// string: the field is not optional in the schema, and an absent row means nothing newer has been
// found — which is what a client showing this needs to render.
func fromRow(row *db.ImageReleaseCheck) ReleaseJSON {
	if row == nil {
		return ReleaseJSON{
			Status:     checkmodel.ReleaseStatusNone,
			Candidates: []Candidate{},
		}
	}

	view := ReleaseJSON{
		Status:        row.Status,
		RunningTag:    row.RunningTag,
		LatestPatch:   nullableString(row.LatestPatch.String),
		LatestMinor:   nullableString(row.LatestMinor.String),
		LatestMajor:   nullableString(row.LatestMajor.String),
		Candidates:    decodeCandidates(row.CandidatesJSON),
		CheckedAt:     unixToRFC3339(row.CheckedAt, true),
		LastSuccessAt: unixToRFC3339(row.LastSuccessAt.Int64, row.LastSuccessAt.Valid),
		FailureClass:  nullableString(row.FailureClass.String),
		FailureDetail: nullableString(row.FailureDetail.String),
	}

	return view
}

// decodeCandidates reads the stored list. Content that will not decode yields an empty list rather
// than an error: the row's own status still carries the answer, and failing a whole response over
// an unreadable auxiliary field would hide the part that is fine.
func decodeCandidates(raw string) []Candidate {
	candidates := []Candidate{}

	if raw == "" {
		return candidates
	}

	err := json.Unmarshal([]byte(raw), &candidates)
	if err != nil {
		return []Candidate{}
	}

	return candidates
}

func nullableString(value string) *string {
	if value == "" {
		return nil
	}

	return &value
}

func unixToRFC3339(seconds int64, valid bool) *string {
	if !valid || seconds == 0 {
		return nil
	}

	formatted := time.Unix(seconds, 0).UTC().Format(time.RFC3339)

	return &formatted
}
