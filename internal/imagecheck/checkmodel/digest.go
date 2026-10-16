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

package checkmodel

import "github.com/leinardi/runhold/internal/image"

// RunningIsCurrent reports whether the digest a workload runs is the one the registry's latest
// check resolved — the single question every update state is built on, asked the same way by the
// engine as it checks and by every surface that re-derives the state from the cached check.
//
// A check carries two digests, and either one is the image the tag names now: remoteDigest is the
// platform's own manifest, indexDigest the manifest list above it. What a workload reports running
// can be either, depending on how its image was pinned or pulled — a container's RepoDigests and a
// service pinned by docker stack deploy usually name the index — so matching only one of them
// would report a current image as outdated. Both sides go through image.DigestOf, so a repo digest and a bare one
// compare equal. An empty running digest is never current: nothing known is running.
func RunningIsCurrent(running, remoteDigest, indexDigest string) bool {
	bare := image.DigestOf(running)
	if bare == "" {
		return false
	}

	if remote := image.DigestOf(remoteDigest); remote != "" && bare == remote {
		return true
	}

	index := image.DigestOf(indexDigest)

	return index != "" && bare == index
}
