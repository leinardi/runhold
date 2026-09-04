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
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/registry"
)

// computeState ----------------------------------------------------------------

func TestComputeState_MonitorPolicy(t *testing.T) {
	t.Parallel()

	pol := &labels.Policy{Update: labels.UpdateMonitorOnly}

	state, _ := computeState(pol, "sha256:old", "sha256:abc", "nginx:latest")

	if state != StateMonitor {
		t.Errorf("state: got %q, want %q", state, StateMonitor)
	}
}

func TestComputeState_Current(t *testing.T) {
	t.Parallel()

	const digest = "sha256:aaaa"

	state, _ := computeState(&labels.Policy{}, digest, digest, "nginx:latest")

	if state != StateCurrent {
		t.Errorf("state: got %q, want %q", state, StateCurrent)
	}
}

func TestComputeState_UpdateAvailable(t *testing.T) {
	t.Parallel()

	state, _ := computeState(&labels.Policy{}, "sha256:old", "sha256:new", "nginx:latest")

	if state != StateUpdateAvailable {
		t.Errorf("state: got %q, want %q", state, StateUpdateAvailable)
	}
}

func TestComputeState_NoRunningDigest_UpdateAvailable(t *testing.T) {
	t.Parallel()

	state, _ := computeState(&labels.Policy{}, "", "sha256:new", "nginx:latest")

	if state != StateUpdateAvailable {
		t.Errorf("state: got %q, want %q", state, StateUpdateAvailable)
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

// FailureState ----------------------------------------------------------------

func TestFailureState(t *testing.T) {
	t.Parallel()

	cases := []struct {
		class string
		want  string
	}{
		{"auth", StateAuthFailed},
		{"forbidden", StateForbidden},
		{"manifest_mismatch", StateManifestMismatch},
		{"not_found", StateRegistryError},
		{"rate_limited", StateRegistryError},
		{"tls", StateRegistryError},
		{"transport", StateRegistryError},
		{"no_credential", StateNoCredential},
	}

	for _, tc := range cases {
		got := FailureState(tc.class)

		if got != tc.want {
			t.Errorf("FailureState(%q): got %q, want %q", tc.class, got, tc.want)
		}
	}
}

// FailureStateOK must report a class this package never assigns as unmapped, so that a caller
// reading image_update_history.failure_class — which also carries the refresh layer's own outcomes
// — can tell a real registry classification from one of those.
func TestFailureStateOK(t *testing.T) {
	t.Parallel()

	mapped := []string{
		"auth", "forbidden", "manifest_mismatch",
		"not_found", "rate_limited", "tls", "transport", "no_credential",
	}

	for _, class := range mapped {
		state, ok := FailureStateOK(class)
		if !ok {
			t.Errorf("FailureStateOK(%q): got ok=false, want true", class)
		}

		if want := FailureState(class); state != want {
			t.Errorf("FailureStateOK(%q): got %q, want %q", class, state, want)
		}
	}

	unmapped := []string{
		"", "refresh_error", "no_remote_digest", "compose_pull_failed",
		FailureClassDigestOnlyPinned,
	}
	for _, class := range unmapped {
		if _, ok := FailureStateOK(class); ok {
			t.Errorf("FailureStateOK(%q): got ok=true, want false", class)
		}
	}
}

// FailureReason ---------------------------------------------------------------

func TestFailureReason_NonEmpty(t *testing.T) {
	t.Parallel()

	classes := []string{
		"auth",
		"forbidden",
		"not_found",
		"rate_limited",
		"tls",
		"manifest_mismatch",
		"transport",
		"no_credential",
	}

	for _, cls := range classes {
		reason := FailureReason(cls, "registry.example.com")

		if reason == "" {
			t.Errorf("FailureReason(%q): got empty string", cls)
		}
	}
}

func TestFailureReason_NoCredentialNamesHost(t *testing.T) {
	t.Parallel()

	reason := FailureReason(failureClassNoCredential, "ghcr.io")

	if !strings.Contains(reason, "ghcr.io") {
		t.Errorf(
			"FailureReason(no_credential, %q): got %q, want it to name the host",
			"ghcr.io",
			reason,
		)
	}
}
