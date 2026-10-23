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

package retryafter_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/retryafter"
)

func TestSet(t *testing.T) {
	t.Parallel()

	cases := []struct {
		delay time.Duration
		want  string
	}{
		{0, "1"},
		{-time.Second, "1"},
		{time.Millisecond, "1"},
		{time.Second, "1"},
		{1500 * time.Millisecond, "2"},
		{30 * time.Second, "30"},
		{6 * time.Second, "6"},
	}

	for _, tc := range cases {
		header := http.Header{}
		retryafter.Set(header, tc.delay)

		if got := header.Get("Retry-After"); got != tc.want {
			t.Errorf("Set(%v) wrote %q, want %q", tc.delay, got, tc.want)
		}
	}
}

func TestParse(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 10, 23, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		name  string
		value string
		want  time.Duration
	}{
		{"missing", "", 0},
		{"seconds", "30", 30 * time.Second},
		{"zero", "0", 0},
		{"negative", "-5", 0},
		{"garbage", "soon", 0},
		{"http_date", now.Add(90 * time.Second).Format(http.TimeFormat), 90 * time.Second},
		{"past_date", now.Add(-time.Minute).Format(http.TimeFormat), 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if got := retryafter.Parse(tc.value, now); got != tc.want {
				t.Errorf("Parse(%q) = %v, want %v", tc.value, got, tc.want)
			}
		})
	}
}
