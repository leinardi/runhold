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

package platformname_test

import (
	"testing"

	"github.com/leinardi/runhold/internal/platformname"
)

func TestNormalize(t *testing.T) {
	t.Parallel()

	cases := []struct {
		arch, wantArch, wantVariant string
	}{
		{"x86_64", "amd64", ""},
		{"aarch64", "arm64", ""},
		{"armv7l", "arm", "v7"},
		{"armv6l", "arm", "v6"},
		{"i386", "386", ""},
		{"i686", "386", ""},
		// Already OCI: unchanged, so normalising twice is normalising once.
		{"amd64", "amd64", ""},
		{"arm64", "arm64", ""},
		{"arm/v7", "arm", "v7"},
		{"arm64/v8", "arm64", "v8"},
		// Unknown: passed through.
		{"riscv64", "riscv64", ""},
		{"s390x", "s390x", ""},
		{"", "", ""},
	}

	for _, tc := range cases {
		t.Run(tc.arch, func(t *testing.T) {
			t.Parallel()

			osName, arch, variant := platformname.Normalize("linux", tc.arch)
			if osName != "linux" || arch != tc.wantArch || variant != tc.wantVariant {
				t.Errorf("Normalize(linux, %q) = (%q, %q, %q), want (linux, %q, %q)",
					tc.arch, osName, arch, variant, tc.wantArch, tc.wantVariant)
			}

			if again := platformname.Arch(
				"linux",
				platformname.Arch("linux", tc.arch),
			); again != platformname.Arch(
				"linux",
				tc.arch,
			) {
				t.Errorf("Arch is not idempotent for %q: %q", tc.arch, again)
			}
		})
	}
}

func TestArch(t *testing.T) {
	t.Parallel()

	for arch, want := range map[string]string{"x86_64": "amd64", "armv7l": "arm/v7", "arm/v6": "arm/v6", "aarch64": "arm64"} {
		if got := platformname.Arch("linux", arch); got != want {
			t.Errorf("Arch(linux, %q) = %q, want %q", arch, got, want)
		}
	}
}
