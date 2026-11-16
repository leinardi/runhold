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

//! What a file looked like, by metadata alone, at one moment (`fileStamp`, `stampOf`, `racy`).

use jiff::Timestamp;

/// How close to the moment a stamp was taken a file's mtime or ctime may be before the stamp
/// stops proving anything (`racyWindow`), in nanoseconds. Filesystem timestamps are coarse (one
/// second on some filesystems), and a write landing in the same tick as the stamp leaves it
/// unchanged, so a file touched this recently could change again without its stamp moving.
const RACY_WINDOW_NANOS: i128 = 2_000_000_000;

/// A file's metadata at one moment.
///
/// ctime is the field that makes it trustworthy: a same-inode, same-size rewrite whose mtime was
/// restored afterwards leaves every other field as it was, but the kernel moves ctime on every
/// write and on chmod and chown, and nothing outside the kernel can set it back. `dev` and `ino`
/// come from the file a symlink points at, so a retargeted link changes the stamp.
///
/// Equality is Go's `same`: every field, the times to the nanosecond.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub(super) struct FileStamp {
    exists: bool,
    dev: u64,
    ino: u64,
    size: u64,
    /// The raw `st_mode`, whose type, permission and set-id bits are what Go's `FileMode` holds.
    mode: u32,
    /// Nanoseconds since the Unix epoch.
    mtime: i128,
    ctime: i128,
}

impl FileStamp {
    /// Whether this stamp, taken at `taken_at`, cannot be trusted to change with the file: its
    /// mtime or ctime lies within the racy window of `taken_at`, or after it. A stamp of a
    /// missing file is never racy.
    pub(super) fn racy(&self, taken_at: Timestamp) -> bool {
        if !self.exists {
            return false;
        }
        let taken_at = taken_at.as_nanosecond();
        taken_at - self.mtime < RACY_WINDOW_NANOS || taken_at - self.ctime < RACY_WINDOW_NANOS
    }
}

/// Stamps the file at `path`, following symlinks. A file that does not exist has a valid stamp
/// (its appearance is a change), while any other failure is uncacheable: `None`, and nothing may
/// be reused on its strength.
#[cfg(target_os = "linux")]
pub(super) fn stamp_of(path: &str) -> Option<FileStamp> {
    use std::os::unix::fs::MetadataExt as _;

    use crate::compose::probe::go_os::is_not_exist;

    let nanos = |seconds: i64, nanoseconds: i64| {
        i128::from(seconds) * 1_000_000_000 + i128::from(nanoseconds)
    };
    match std::fs::metadata(path) {
        Ok(found) => Some(FileStamp {
            exists: true,
            dev: found.dev(),
            ino: found.ino(),
            size: found.size(),
            mode: found.mode(),
            mtime: nanos(found.mtime(), found.mtime_nsec()),
            ctime: nanos(found.ctime(), found.ctime_nsec()),
        }),
        Err(error) if is_not_exist(&error) => Some(FileStamp::default()),
        Err(_) => None,
    }
}

/// Never a usable stamp off Linux. The agent ships for Linux; elsewhere nothing is cached on the
/// strength of a stamp and every report probes.
#[cfg(not(target_os = "linux"))]
pub(super) fn stamp_of(_path: &str) -> Option<FileStamp> {
    None
}
