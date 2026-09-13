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
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
)

// FailureState ----------------------------------------------------------------

func TestFailureState(t *testing.T) {
	t.Parallel()

	cases := []struct {
		class string
		want  string
	}{
		{"auth", checkmodel.StateAuthFailed},
		{"forbidden", checkmodel.StateForbidden},
		{"manifest_mismatch", checkmodel.StateManifestMismatch},
		{"not_found", checkmodel.StateRegistryError},
		{"rate_limited", checkmodel.StateRegistryError},
		{"tls", checkmodel.StateRegistryError},
		{"transport", checkmodel.StateRegistryError},
		{"no_credential", checkmodel.StateNoCredential},
	}

	for _, tc := range cases {
		got := checkmodel.FailureState(tc.class)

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
		state, ok := checkmodel.FailureStateOK(class)
		if !ok {
			t.Errorf("FailureStateOK(%q): got ok=false, want true", class)
		}

		if want := checkmodel.FailureState(class); state != want {
			t.Errorf("FailureStateOK(%q): got %q, want %q", class, state, want)
		}
	}

	unmapped := []string{
		"", "refresh_error", "no_remote_digest", "compose_pull_failed",
		checkmodel.FailureClassDigestOnlyPinned,
	}
	for _, class := range unmapped {
		if _, ok := checkmodel.FailureStateOK(class); ok {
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
		reason := checkmodel.FailureReason(cls, "registry.example.com")

		if reason == "" {
			t.Errorf("FailureReason(%q): got empty string", cls)
		}
	}
}

func TestFailureReason_NoCredentialNamesHost(t *testing.T) {
	t.Parallel()

	reason := checkmodel.FailureReason(checkmodel.FailureClassNoCredential, "ghcr.io")

	if !strings.Contains(reason, "ghcr.io") {
		t.Errorf(
			"FailureReason(no_credential, %q): got %q, want it to name the host",
			"ghcr.io",
			reason,
		)
	}
}
