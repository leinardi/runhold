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

package composereport

import (
	"io/fs"
	"time"
)

// racyWindow is how close to the moment a stamp was taken a file's mtime or ctime may be before the
// stamp stops proving anything. Filesystem timestamps are coarse -- one second on some filesystems,
// and a write landing in the same tick as the stamp leaves it unchanged -- so a file touched this
// recently could change again without its stamp moving.
const racyWindow = 2 * time.Second

// fileStamp is what a file looked like, by metadata alone, at one moment.
//
// ctime is the field that makes it trustworthy: a same-inode, same-size rewrite whose mtime was
// restored afterwards leaves every other field as it was, but the kernel moves ctime on every write
// and on chmod and chown, and nothing outside the kernel can set it back. dev and ino come from the
// file a symlink points at, so a retargeted link changes the stamp.
type fileStamp struct {
	exists bool
	dev    uint64
	ino    uint64
	size   int64
	mode   fs.FileMode
	mtime  time.Time
	ctime  time.Time
}

// same reports whether two stamps describe the same file, unchanged.
func (stamp *fileStamp) same(other *fileStamp) bool {
	return stamp.exists == other.exists &&
		stamp.dev == other.dev &&
		stamp.ino == other.ino &&
		stamp.size == other.size &&
		stamp.mode == other.mode &&
		stamp.mtime.Equal(other.mtime) &&
		stamp.ctime.Equal(other.ctime)
}

// racy reports whether a stamp taken at takenAt cannot be trusted to change with the file: its mtime
// or ctime lies within racyWindow of takenAt, or after it. A stamp of a missing file is never racy.
func racy(stamp *fileStamp, takenAt time.Time) bool {
	if !stamp.exists {
		return false
	}

	return takenAt.Sub(stamp.mtime) < racyWindow || takenAt.Sub(stamp.ctime) < racyWindow
}
