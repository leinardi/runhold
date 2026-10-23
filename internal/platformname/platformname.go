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

// Package platformname spells an OS and architecture the way image indexes do. It is a leaf so the
// agent can normalise at its boundary without importing the controller's registry client.
package platformname

import "strings"

// archAliases maps the kernel's names for an architecture (uname -m, which Docker reports for a
// node and for an engine) to the OCI name image indexes use, with the variant the kernel name
// implies.
var archAliases = map[string][2]string{
	"x86_64":  {"amd64", ""},
	"aarch64": {"arm64", ""},
	"armv7l":  {"arm", "v7"},
	"armv6l":  {"arm", "v6"},
	"i386":    {"386", ""},
	"i686":    {"386", ""},
}

// Normalize returns the OCI spelling of an OS and architecture. arch may carry its variant
// ("arm/v7"), and a value already in OCI spelling comes back unchanged, so normalising twice is
// normalising once. An architecture it does not know is passed through as given.
func Normalize(osName, arch string) (normOS, normArch, variant string) {
	normArch, variant, _ = strings.Cut(arch, "/")

	if alias, ok := archAliases[normArch]; ok {
		normArch = alias[0]
		if variant == "" {
			variant = alias[1]
		}
	}

	return osName, normArch, variant
}

// Arch is Normalize's architecture with its variant, "arm/v7" or "amd64": the single field a node
// or an engine carries.
func Arch(osName, arch string) string {
	_, normArch, variant := Normalize(osName, arch)
	if variant == "" {
		return normArch
	}

	return normArch + "/" + variant
}
