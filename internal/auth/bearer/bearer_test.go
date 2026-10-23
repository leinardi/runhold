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

package bearer_test

import (
	"testing"

	"github.com/leinardi/runhold/internal/auth/bearer"
)

func TestToken(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		header    string
		wantToken string
		wantOK    bool
	}{
		{"canonical", "Bearer abc", "abc", true},
		{"lower_case_scheme", "bearer abc", "abc", true},
		{"upper_case_scheme", "BEARER abc", "abc", true},
		{"mixed_case_scheme", "bEaReR abc", "abc", true},
		{"padded_token", "Bearer   abc  ", "abc", true},
		{"agent_credential", "Bearer agent-1:raw", "agent-1:raw", true},
		{"empty", "", "", false},
		{"scheme_only", "Bearer", "", false},
		{"scheme_and_space", "Bearer ", "", false},
		{"scheme_and_blanks", "Bearer    ", "", false},
		{"basic_scheme", "Basic dXNlcjpwYXNz", "", false},
		{"scheme_prefix_only", "Bearerabc", "", false},
		{"longer_scheme", "Bearers abc", "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			token, ok := bearer.Token(tc.header)
			if token != tc.wantToken || ok != tc.wantOK {
				t.Errorf(
					"Token(%q) = (%q, %v), want (%q, %v)",
					tc.header,
					token,
					ok,
					tc.wantToken,
					tc.wantOK,
				)
			}
		})
	}
}
