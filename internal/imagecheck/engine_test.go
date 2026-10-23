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

package imagecheck

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/registry"
)

func TestComputeState_MonitorPolicy(t *testing.T) {
	t.Parallel()

	pol := &labels.Policy{Update: labels.UpdateMonitorOnly}

	state, _ := computeState(
		pol,
		"sha256:old",
		&registry.RemoteDigest{Digest: "sha256:abc"},
		"nginx:latest",
	)

	if state != checkmodel.StateMonitor {
		t.Errorf("state: got %q, want %q", state, checkmodel.StateMonitor)
	}
}

func TestComputeState_Current(t *testing.T) {
	t.Parallel()

	const digest = "sha256:aaaa"

	state, _ := computeState(
		&labels.Policy{},
		digest,
		&registry.RemoteDigest{Digest: digest},
		"nginx:latest",
	)

	if state != checkmodel.StateCurrent {
		t.Errorf("state: got %q, want %q", state, checkmodel.StateCurrent)
	}
}

// TestComputeState_IndexDigestIsCurrent: a running digest that names the manifest list rather than
// the platform manifest is the same image the tag names, in either spelling — a container's
// RepoDigests entry included.
func TestComputeState_IndexDigestIsCurrent(t *testing.T) {
	t.Parallel()

	remote := &registry.RemoteDigest{Digest: "sha256:platform", IndexDigest: "sha256:index"}

	for _, running := range []string{"sha256:index", "registry.example/app@sha256:index", "app@sha256:platform"} {
		state, _ := computeState(&labels.Policy{}, running, remote, "app:latest")
		if state != checkmodel.StateCurrent {
			t.Errorf("running %q: state %q, want %q", running, state, checkmodel.StateCurrent)
		}
	}

	state, _ := computeState(&labels.Policy{}, "sha256:other", remote, "app:latest")
	if state != checkmodel.StateUpdateAvailable {
		t.Errorf(
			"an unrelated running digest: state %q, want %q",
			state,
			checkmodel.StateUpdateAvailable,
		)
	}
}

func TestComputeState_UpdateAvailable(t *testing.T) {
	t.Parallel()

	state, _ := computeState(
		&labels.Policy{},
		"sha256:old",
		&registry.RemoteDigest{Digest: "sha256:new"},
		"nginx:latest",
	)

	if state != checkmodel.StateUpdateAvailable {
		t.Errorf("state: got %q, want %q", state, checkmodel.StateUpdateAvailable)
	}
}

func TestComputeState_NoRunningDigest_UpdateAvailable(t *testing.T) {
	t.Parallel()

	state, _ := computeState(
		&labels.Policy{},
		"",
		&registry.RemoteDigest{Digest: "sha256:new"},
		"nginx:latest",
	)

	if state != checkmodel.StateUpdateAvailable {
		t.Errorf("state: got %q, want %q", state, checkmodel.StateUpdateAvailable)
	}
}

// classifyFailure -------------------------------------------------------------

func TestClassifyFailure(t *testing.T) {
	t.Parallel()

	cases := []struct {
		err  error
		want string
	}{
		{registry.ErrAuthFailed, "auth"},
		{registry.ErrForbidden, "forbidden"},
		{registry.ErrNotFound, "not_found"},
		{registry.ErrRateLimited, "rate_limited"},
		{registry.ErrTLS, "tls"},
		{registry.ErrManifestMismatch, "manifest_mismatch"},
	}

	for _, tc := range cases {
		got := classifyFailure(tc.err)

		if got != tc.want {
			t.Errorf("classifyFailure(%v): got %q, want %q", tc.err, got, tc.want)
		}
	}
}

// errNoManifestForPlatform is what the fake registry answers for a platform its index does not list.
var errNoManifestForPlatform = errors.New("no manifest for this platform")

// TestCheck_KernelArchNodeChecksTheOCIPlatform: Docker reports a node's architecture as the kernel
// does. A node saying x86_64 runs linux/amd64, the platform the index lists; checked as given it
// would match no manifest and write a row nothing else ever reads. The row an older scan wrote
// under the kernel name is reconciled away by the next one.
func TestCheck_KernelArchNodeChecksTheOCIPlatform(t *testing.T) {
	t.Parallel()

	const (
		svcID  = "svc-kernel-arch"
		digest = "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	)

	queries := newCheckTestDB(t)
	insertCheckSvc(t, queries, svcID, "nginx:latest", digest, "")
	insertTestNodeAndTask(t, queries, "node-kernel", "task-kernel", svcID, "x86_64", digest)
	insertTestNodeAndTask(t, queries, "node-oci", "task-oci", svcID, "amd64", digest)

	err := queries.UpsertImageCheck(context.Background(), &db.UpsertImageCheckParams{
		ImageRef:      "nginx:latest",
		Platform:      "linux/x86_64",
		FailureClass:  sql.NullString{String: checkmodel.FailureClassManifestMismatch, Valid: true},
		FailureDetail: sql.NullString{String: "no manifest for linux/x86_64", Valid: true},
		LastCheckAt:   time.Now().UTC().Add(-time.Hour).Unix(),
	})
	if err != nil {
		t.Fatalf("seed the kernel-named row: %v", err)
	}

	client := &perPlatformFakeClient{
		byPlatform: map[string]fakeRegistryClient{
			"linux/amd64": {remote: registry.RemoteDigest{Digest: digest}},
		},
		fallback: fakeRegistryClient{err: errNoManifestForPlatform},
	}
	eng := New(queries, client, eventbus.New(), labels.Defaults{})

	result, err := eng.Check(context.Background(), fetchCheckSvc(t, queries, svcID))
	if err != nil {
		t.Fatalf("Check: %v", err)
	}

	if result.UpdateState != checkmodel.StateCurrent {
		t.Errorf("state = %q, want %q", result.UpdateState, checkmodel.StateCurrent)
	}

	_, getErr := queries.GetImageCheck(context.Background(), "nginx:latest", "linux/amd64")
	if getErr != nil {
		t.Errorf("linux/amd64 row: %v", getErr)
	}

	_, getErr = queries.GetImageCheck(context.Background(), "nginx:latest", "linux/x86_64")
	if !errors.Is(getErr, sql.ErrNoRows) {
		t.Errorf("linux/x86_64 row should have been reconciled away, got err=%v", getErr)
	}
}
