//go:build unix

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

import (
	"fmt"

	"golang.org/x/sys/unix"
)

// statfsPath reads the filesystem holding path.
//
// Used, not free: what an operator is asked to act on is how full the disk is, and total minus free
// is the same number `df` reports as used. Bavail (free to unprivileged users) is deliberately not
// what is subtracted — the reserved blocks are used by nobody, and counting them as used would
// overstate the fill of every ext4 filesystem by its reserve.
//
// An error means the path could not be read at all, which for an agent in a container almost always
// means the host's data root is not mounted into it. That is a supported deployment, so the caller
// reports the reading as unavailable rather than treating it as a failure.
// Bsize is int64 on Linux and uint32 on darwin, so the conversion below is required on one platform
// and redundant on the other; Blocks and Bfree are uint64 block counts whose byte totals cannot
// approach int64 on any filesystem that exists.
//
//nolint:gosec,unconvert // see the paragraph above
func statfsPath(path string) (filesystemStat, error) {
	var stat unix.Statfs_t

	err := unix.Statfs(path, &stat)
	if err != nil {
		return filesystemStat{}, fmt.Errorf("statfs %q: %w", path, err)
	}

	blockSize := int64(stat.Bsize)

	return filesystemStat{
		TotalBytes: int64(stat.Blocks) * blockSize,
		UsedBytes:  int64(stat.Blocks-stat.Bfree) * blockSize,
	}, nil
}
