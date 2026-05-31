/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package logger

import (
	"log/slog"
	"testing"
	"time"
)

func TestParseLevel(t *testing.T) {
	cases := []struct {
		input string
		want  slog.Level
	}{
		{"debug", slog.LevelDebug},
		{"DEBUG", slog.LevelDebug},
		{"info", slog.LevelInfo},
		{"INFO", slog.LevelInfo},
		{"warn", slog.LevelWarn},
		{"WARN", slog.LevelWarn},
		{"warning", slog.LevelWarn},
		{"error", slog.LevelError},
		{"fatal", slog.LevelError},
		{"panic", slog.LevelError},
		{"", slog.LevelInfo},
		{"unknown", slog.LevelInfo},
		{"VERBOSE", slog.LevelInfo},
	}
	for _, tc := range cases {
		got := parseLevel(tc.input)
		if got != tc.want {
			t.Errorf("parseLevel(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}
}

func TestTimeStripper_IncludeTime_ReturnsNil(t *testing.T) {
	fn := timeStripper(true)
	if fn != nil {
		t.Error("timeStripper(true) should return nil (no-op)")
	}
}

func TestTimeStripper_ExcludeTime_DropsTimeKey(t *testing.T) {
	fn := timeStripper(false)
	if fn == nil {
		t.Fatal("timeStripper(false) should return a function")
	}

	timeAttr := slog.Time(slog.TimeKey, time.Now())

	result := fn(nil, timeAttr)
	if !result.Equal(slog.Attr{}) {
		t.Errorf("expected time attr to be dropped, got %v", result)
	}
}

func TestTimeStripper_ExcludeTime_PassesOtherAttrs(t *testing.T) {
	fn := timeStripper(false)
	if fn == nil {
		t.Fatal("timeStripper(false) should return a function")
	}

	other := slog.String("service", "myapp")

	result := fn(nil, other)
	if result.Key != "service" || result.Value.String() != "myapp" {
		t.Errorf("non-time attr should pass through, got %v", result)
	}
}
