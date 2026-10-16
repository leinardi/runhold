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
	"database/sql"
	"testing"

	"github.com/leinardi/runhold/internal/db"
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

// TestTargetFromContainer_RunsTheBareDigest: a container's digest is stored as the repo digest the
// agent picked from RepoDigests, and the target carries it bare — the form a Swarm task and a
// registry check use — on the target and on its platform alike.
func TestTargetFromContainer_RunsTheBareDigest(t *testing.T) {
	t.Parallel()

	const digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	target := checkmodel.TargetFromContainer(&db.Container{
		ContainerID:  "ctr-1",
		ImageRef:     "localhost:5000/team/app:latest",
		ImageDigest:  sql.NullString{String: "localhost:5000/team/app@" + digest, Valid: true},
		PlatformOS:   sql.NullString{String: "linux", Valid: true},
		PlatformArch: sql.NullString{String: "amd64", Valid: true},
	})

	if target.RunningDigest != digest {
		t.Errorf("running digest = %q, want %q", target.RunningDigest, digest)
	}

	if len(target.Platforms) != 1 || target.Platforms[0].RunningDigest != digest {
		t.Errorf("platforms = %+v, want one carrying %q", target.Platforms, digest)
	}
}

func TestRunningIsCurrent(t *testing.T) {
	t.Parallel()

	const (
		remote = "sha256:platform"
		index  = "sha256:index"
	)

	cases := []struct {
		name    string
		running string
		index   string
		want    bool
	}{
		{name: "platform manifest", running: remote, index: index, want: true},
		{name: "index", running: index, index: index, want: true},
		{name: "repo digest of the index", running: "app@" + index, index: index, want: true},
		{name: "single-arch, no index", running: remote, want: true},
		{name: "different digest", running: "sha256:other", index: index},
		{name: "nothing running", running: "", index: index},
		{name: "empty index never matches an empty running digest", running: "", index: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			got := checkmodel.RunningIsCurrent(tc.running, remote, tc.index)
			if got != tc.want {
				t.Errorf(
					"RunningIsCurrent(%q, %q, %q) = %v, want %v",
					tc.running,
					remote,
					tc.index,
					got,
					tc.want,
				)
			}
		})
	}
}

// TestTargetFromService_StackLabelDeclaresTheTag: `docker stack deploy` pins the digest into the
// service spec and keeps what the stack file wrote in com.docker.stack.image. That label is the
// declaration when it names no digest and names the image the spec runs; otherwise the pinned spec
// stands. A runhold.declared-image label outranks it.
func TestTargetFromService_StackLabelDeclaresTheTag(t *testing.T) {
	t.Parallel()

	const (
		digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		spec   = "nginx:1.27@" + digest
	)

	cases := []struct {
		name         string
		labelsJSON   string
		wantResolved string
		wantPinned   bool
	}{
		{
			name:         "a stack label without a digest makes the service floating",
			labelsJSON:   `{"com.docker.stack.image":"nginx:1.27"}`,
			wantResolved: "nginx:1.27",
		},
		{
			name:         "a stack label with a digest stays pinned",
			labelsJSON:   `{"com.docker.stack.image":"nginx:1.27@` + digest + `"}`,
			wantResolved: spec,
			wantPinned:   true,
		},
		{
			name:         "a stack label naming another image stays pinned",
			labelsJSON:   `{"com.docker.stack.image":"nginx:1.28"}`,
			wantResolved: spec,
			wantPinned:   true,
		},
		{
			name:         "a stack label naming the image in another spelling still declares it",
			labelsJSON:   `{"com.docker.stack.image":"docker.io/library/nginx:1.27"}`,
			wantResolved: "docker.io/library/nginx:1.27",
		},
		{
			name: "runhold.declared-image outranks the stack label",
			labelsJSON: `{"com.docker.stack.image":"nginx:1.27",` +
				`"runhold.declared-image":"registry.example/mirror/nginx:1.27"}`,
			wantResolved: "registry.example/mirror/nginx:1.27",
		},
		{
			name:         "no stack label leaves the spec's pin",
			labelsJSON:   `{}`,
			wantResolved: spec,
			wantPinned:   true,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			target := checkmodel.TargetFromService(&db.Service{
				ServiceID:        "svc-1",
				ImageRef:         "nginx:1.27",
				ImageDigest:      sql.NullString{String: digest, Valid: true},
				DeclaredImageRef: sql.NullString{String: spec, Valid: true},
				Labels:           sql.NullString{String: testCase.labelsJSON, Valid: true},
			})

			policy := labels.Read(labels.DecodeJSON(testCase.labelsJSON), labels.Defaults{})

			resolveRef, resolved := checkmodel.DetermineResolveRefForTarget(
				&target, &policy, mustParseRef(t, target.ImageRef))
			if resolved != testCase.wantResolved {
				t.Errorf("resolved = %q, want %q", resolved, testCase.wantResolved)
			}

			if got := image.IsDigestPinned(resolveRef); got != testCase.wantPinned {
				t.Errorf("digest-pinned = %v, want %v", got, testCase.wantPinned)
			}
		})
	}
}
