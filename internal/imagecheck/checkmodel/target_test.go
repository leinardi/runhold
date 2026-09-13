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

package checkmodel_test

import (
	"testing"

	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
)

func TestDetermineResolveRefForTarget_KeepsTheServicePrecedence(t *testing.T) {
	t.Parallel()

	const (
		running  = "nginx:latest"
		declared = "nginx:1.28"
		labeled  = "nginx:1.29"
	)

	cases := []struct {
		name   string
		target checkmodel.CheckTarget
		policy labels.Policy
		want   string
	}{
		{
			name:   "nothing overrides what the target runs",
			target: checkmodel.CheckTarget{ImageRef: running},
			want:   running,
		},
		{
			name:   "a spec-level declared reference outranks it",
			target: checkmodel.CheckTarget{ImageRef: running, DeclaredRef: declared},
			want:   declared,
		},
		{
			// The label is the operator's most specific statement, so it wins even over a declared
			// reference — the same order a Swarm service has always used.
			name:   "the label outranks both",
			target: checkmodel.CheckTarget{ImageRef: running, DeclaredRef: declared},
			policy: labels.Policy{DeclaredImage: labeled},
			want:   labeled,
		},
		{
			name:   "an unparseable label falls back rather than failing",
			target: checkmodel.CheckTarget{ImageRef: running},
			policy: labels.Policy{DeclaredImage: "::not a ref::"},
			want:   running,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			defaultRef := mustParseRef(t, testCase.target.ImageRef)

			_, resolved := checkmodel.DetermineResolveRefForTarget(
				&testCase.target, &testCase.policy, defaultRef)
			if resolved != testCase.want {
				t.Errorf("resolved = %q, want %q", resolved, testCase.want)
			}
		})
	}
}

func mustParseRef(t *testing.T, ref string) image.Ref {
	t.Helper()

	parsed, err := image.Parse(ref)
	if err != nil {
		t.Fatalf("parse %q: %v", ref, err)
	}

	return parsed
}
