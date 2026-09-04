//go:build !unix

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

package collector

import "errors"

// errNoStatfs is what every non-Unix build reports. statfs is a Unix call and Docker's data root is
// a Unix path; this file exists so the package still compiles off Unix, where the reading is simply
// reported as unavailable -- the same answer a Unix host gives when the path is not visible to it.
var errNoStatfs = errors.New("filesystem statistics are not available on this platform")

func statfsPath(_ string) (filesystemStat, error) {
	return filesystemStat{}, errNoStatfs
}
