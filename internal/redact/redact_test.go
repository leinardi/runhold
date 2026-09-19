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

package redact_test

import (
	"testing"

	"github.com/leinardi/runhold/internal/redact"
)

func TestURLUserinfo(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, in, want string
	}{
		{
			name: "user and password",
			in:   `Get "tcp://user:hunter2@host:2376/v1.47/_ping": dial tcp: refused`,
			want: `Get "tcp://***@host:2376/v1.47/_ping": dial tcp: refused`,
		},
		{
			name: "user only",
			in:   "https://token@registry.example",
			want: "https://***@registry.example",
		},
		{
			name: "unescaped at in password",
			in:   "tcp://u:p@ss@host:2376",
			want: "tcp://***@host:2376",
		},
		{
			name: "unescaped slash in password",
			in:   "tcp://u:pa/ss@host:2376",
			want: "tcp://***@host:2376",
		},
		{
			name: "no userinfo",
			in:   "Cannot connect to the Docker daemon at unix:///var/run/docker.sock",
			want: "Cannot connect to the Docker daemon at unix:///var/run/docker.sock",
		},
		{
			name: "at sign after the URL is kept",
			in:   "tcp://host:2376 refused for admin@example.com",
			want: "tcp://host:2376 refused for admin@example.com",
		},
		{name: "several URLs", in: "a://x:y@h1 b://z@h2", want: "a://***@h1 b://***@h2"},
		{name: "empty", in: "", want: ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := redact.URLUserinfo(tc.in); got != tc.want {
				t.Errorf("URLUserinfo(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestQueryTicket(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, in, want string
	}{
		{
			"only parameter",
			"/api/stream/events?ticket=abc-DEF_123",
			"/api/stream/events?ticket=***",
		},
		{
			"followed by other parameters",
			"/api/stream/terminal?ticket=abc&containerId=c1",
			"/api/stream/terminal?ticket=***&containerId=c1",
		},
		{
			"after other parameters",
			"/api/stream/terminal?containerId=c1&ticket=abc",
			"/api/stream/terminal?containerId=c1&ticket=***",
		},
		{
			"inside quotes",
			`GET "wss://h/api/stream/events?ticket=abc": 401`,
			`GET "wss://h/api/stream/events?ticket=***": 401`,
		},
		{
			"slog-escaped quote",
			`{"err":"Get \"wss://h/api/stream/events?ticket=abc\": 401"}`,
			`{"err":"Get \"wss://h/api/stream/events?ticket=***\": 401"}`,
		},
		{"before a fragment", "/x?ticket=abc#frag", "/x?ticket=***#frag"},
		{"several", "/a?ticket=1 /b?ticket=2", "/a?ticket=*** /b?ticket=***"},
		{"not a query parameter", "the ticket=abc was rejected", "the ticket=abc was rejected"},
		{"similar parameter name", "/x?subticket=abc", "/x?subticket=abc"},
		{"empty", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := redact.QueryTicket(tc.in); got != tc.want {
				t.Errorf("QueryTicket(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestCredentials_AppliesEveryScrubber(t *testing.T) {
	t.Parallel()

	in := "dial wss://u:p@host/api/stream/events?ticket=abc failed"
	want := "dial wss://***@host/api/stream/events?ticket=*** failed"

	if got := redact.Credentials(in); got != want {
		t.Errorf("Credentials(%q) = %q, want %q", in, got, want)
	}
}
