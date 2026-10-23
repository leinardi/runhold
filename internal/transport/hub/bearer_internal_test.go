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

package hub

import (
	"errors"
	"testing"
)

// The agent's connect credential is agentID:token in the Bearer scheme, whose name is matched
// case-insensitively.
func TestParseBearerToken(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		header      string
		wantAgentID string
		wantRaw     string
		wantErr     error
	}{
		{"canonical", "Bearer agent-1:secret", "agent-1", "secret", nil},
		{"lower_case_scheme", "bearer agent-1:secret", "agent-1", "secret", nil},
		{"upper_case_scheme", "BEARER agent-1:secret", "agent-1", "secret", nil},
		{"padded_token", "Bearer  agent-1:secret ", "agent-1", "secret", nil},
		{"empty", "", "", "", errMissingBearerPrefix},
		{"other_scheme", "Basic agent-1:secret", "", "", errMissingBearerPrefix},
		{"no_credential", "Bearer ", "", "", errMissingBearerPrefix},
		{"no_separator", "Bearer agent-1", "", "", errMalformedBearerToken},
		{"empty_agent", "Bearer :secret", "", "", errMalformedBearerToken},
		{"empty_token", "Bearer agent-1:", "", "", errMalformedBearerToken},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			agentID, raw, err := parseBearerToken(tc.header)
			if !errors.Is(err, tc.wantErr) || agentID != tc.wantAgentID || raw != tc.wantRaw {
				t.Errorf("parseBearerToken(%q) = (%q, %q, %v), want (%q, %q, %v)",
					tc.header, agentID, raw, err, tc.wantAgentID, tc.wantRaw, tc.wantErr)
			}
		})
	}
}
