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
	"testing"

	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/registry"
)

func TestComputeState_MonitorPolicy(t *testing.T) {
	t.Parallel()

	pol := &labels.Policy{Update: labels.UpdateMonitorOnly}

	state, _ := computeState(pol, "sha256:old", "sha256:abc", "nginx:latest")

	if state != checkmodel.StateMonitor {
		t.Errorf("state: got %q, want %q", state, checkmodel.StateMonitor)
	}
}

func TestComputeState_Current(t *testing.T) {
	t.Parallel()

	const digest = "sha256:aaaa"

	state, _ := computeState(&labels.Policy{}, digest, digest, "nginx:latest")

	if state != checkmodel.StateCurrent {
		t.Errorf("state: got %q, want %q", state, checkmodel.StateCurrent)
	}
}

func TestComputeState_UpdateAvailable(t *testing.T) {
	t.Parallel()

	state, _ := computeState(&labels.Policy{}, "sha256:old", "sha256:new", "nginx:latest")

	if state != checkmodel.StateUpdateAvailable {
		t.Errorf("state: got %q, want %q", state, checkmodel.StateUpdateAvailable)
	}
}

func TestComputeState_NoRunningDigest_UpdateAvailable(t *testing.T) {
	t.Parallel()

	state, _ := computeState(&labels.Policy{}, "", "sha256:new", "nginx:latest")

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
