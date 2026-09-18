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

package buildinfo

import (
	"runtime/debug"
	"testing"
)

func TestVersionPrefersTheStampedVersion(t *testing.T) {
	saved := version

	t.Cleanup(func() { version = saved })

	version = "v0.9.0"

	if got := Version(); got != "v0.9.0" {
		t.Errorf("Version() = %q, want the stamped v0.9.0", got)
	}
}

func TestFromBuildInfo(t *testing.T) {
	cases := []struct {
		name string
		info *debug.BuildInfo
		ok   bool
		want string
	}{
		{name: "no build info", info: nil, ok: false, want: "devel"},
		{
			name: "module version",
			info: &debug.BuildInfo{Main: debug.Module{Version: "v0.8.1"}},
			ok:   true,
			want: "v0.8.1",
		},
		{
			name: "local build falls back to the revision",
			info: &debug.BuildInfo{
				Main:     debug.Module{Version: "(devel)"},
				Settings: []debug.BuildSetting{{Key: "vcs.revision", Value: "abc123"}},
			},
			ok:   true,
			want: "abc123",
		},
		{
			name: "nothing recorded",
			info: &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}},
			ok:   true,
			want: "devel",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := fromBuildInfo(tc.info, tc.ok); got != tc.want {
				t.Errorf("fromBuildInfo() = %q, want %q", got, tc.want)
			}
		})
	}
}
