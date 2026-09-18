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

// Package buildinfo is what this binary says it is. The controller and the agent read the same
// variables, so both report their build the same way and the console can compare them.
//
// The linker stamps the three variables (-X github.com/leinardi/runhold/internal/buildinfo.version=…,
// see the Makefile and the Dockerfiles). A binary built without them — `go run`, `go test`, a plain
// `go build` — falls back to what the toolchain recorded: the module version of a released build,
// or the VCS revision of a local one.
package buildinfo

import (
	"runtime/debug"
)

// develVersion is what a binary reports when neither the linker nor the toolchain recorded a
// version.
const develVersion = "devel"

// Set by the linker; empty in a binary built without version stamping.
//
//nolint:gochecknoglobals // the linker can only stamp package-level string variables
var (
	version string
	commit  string
	date    string
)

// Version is the build version: the stamped one, else the module version or VCS revision the
// toolchain recorded, else "devel".
func Version() string {
	if version != "" {
		return version
	}

	return fromBuildInfo(debug.ReadBuildInfo())
}

// Commit is the stamped commit, or "" when the binary was built without one.
func Commit() string {
	return commit
}

// Date is the stamped build date, or "" when the binary was built without one.
func Date() string {
	return date
}

func fromBuildInfo(info *debug.BuildInfo, ok bool) string {
	if !ok || info == nil {
		return develVersion
	}

	if info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}

	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" && setting.Value != "" {
			return setting.Value
		}
	}

	return develVersion
}
