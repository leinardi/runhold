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

//! Go's lexical path functions on Unix (`filepath.Clean`, `Join`, `IsAbs`, `SplitList`) and the
//! file checks plugin resolution is built on (`exec.LookPath` and its `findExecutable`).
//!
//! `std::path` normalises differently (`Path::components` keeps a `..` and drops a trailing
//! `.`), and the resolved path is what a refusal names and what the agent executes, so Go's
//! algorithm is ported as it is. Paths are bytes, as Go's strings are.

use std::ffi::OsStr;
use std::fs;
use std::io;
use std::os::unix::ffi::OsStrExt as _;
use std::os::unix::fs::PermissionsExt as _;

use rustix::fs::{Access, AtFlags, CWD};

/// The execute bits of a mode.
const EXECUTE_BITS: u32 = 0o111;

/// Go's `filepath.Clean`: the shortest lexically equivalent path.
pub(super) fn clean(path: &[u8]) -> Vec<u8> {
    if path.is_empty() {
        return b".".to_vec();
    }
    let rooted = path.first() == Some(&b'/');
    let at = |index: usize| path.get(index).copied();
    let mut out: Vec<u8> = Vec::with_capacity(path.len());
    let (mut read, mut dotdot) = (0, 0);
    if rooted {
        out.push(b'/');
        (read, dotdot) = (1, 1);
    }
    while read < path.len() {
        let ends_at = |index: usize| at(index).is_none_or(|byte| byte == b'/');
        // An empty element, or a `.` one.
        if at(read) == Some(b'/') || (at(read) == Some(b'.') && ends_at(read + 1)) {
            read += 1;
        } else if at(read) == Some(b'.') && at(read + 1) == Some(b'.') && ends_at(read + 2) {
            read += 2;
            if out.len() > dotdot {
                out.pop();
                while out.len() > dotdot && out.last() != Some(&b'/') {
                    out.pop();
                }
            } else if !rooted {
                if !out.is_empty() {
                    out.push(b'/');
                }
                out.extend_from_slice(b"..");
                dotdot = out.len();
            }
        } else {
            if (rooted && out.len() != 1) || (!rooted && !out.is_empty()) {
                out.push(b'/');
            }
            while let Some(byte) = at(read).filter(|byte| *byte != b'/') {
                out.push(byte);
                read += 1;
            }
        }
    }
    if out.is_empty() {
        return b".".to_vec();
    }
    out
}

/// Go's `filepath.Join`: the non-empty elements joined by `/` and cleaned, or empty when every
/// element is.
pub(super) fn join(elements: &[&[u8]]) -> Vec<u8> {
    let kept: Vec<&[u8]> = elements
        .iter()
        .copied()
        .filter(|element| !element.is_empty())
        .collect();
    if kept.is_empty() {
        return Vec::new();
    }
    clean(&kept.join(&b'/'))
}

/// Go's `filepath.IsAbs` on Unix.
pub(super) fn is_abs(path: &[u8]) -> bool {
    path.first() == Some(&b'/')
}

/// Go's `filepath.SplitList` on Unix: an empty list has no element, where `split` yields one
/// empty element (which `exec.LookPath` would read as `.`).
pub(super) fn split_list(list: &[u8]) -> Vec<&[u8]> {
    if list.is_empty() {
        return Vec::new();
    }
    list.split(|byte| *byte == b':').collect()
}

fn os_path(path: &[u8]) -> &OsStr {
    OsStr::from_bytes(path)
}

/// The probe's own test (`executableFile`): a regular file, symlinks followed, with an execute
/// bit. A directory or a non-executable placeholder at the pinned location is not a plugin.
pub(super) fn executable_file(path: &[u8]) -> bool {
    fs::metadata(os_path(path)).is_ok_and(|metadata| {
        metadata.is_file() && metadata.permissions().mode() & EXECUTE_BITS != 0
    })
}

/// Go's `exec.LookPath` on Unix, with the `PATH` value given rather than read, so a test can
/// establish "nothing on `PATH`" without changing the process environment.
///
/// `None` is every failure Go reports: not found, and a match under a relative `PATH` entry, which
/// Go answers with the path and `exec.ErrDot`; both of this module's callers refuse either way.
pub(super) fn exec_look_path(file: &[u8], path_list: &[u8]) -> Option<Vec<u8>> {
    if file.contains(&b'/') {
        return find_executable(file).then(|| file.to_vec());
    }
    for dir in split_list(path_list) {
        // An empty element means the working directory, as in the shell.
        let dir: &[u8] = if dir.is_empty() { b"." } else { dir };
        let candidate = join(&[dir, file]);
        if find_executable(&candidate) {
            return is_abs(&candidate).then_some(candidate);
        }
    }
    None
}

/// Go's `findExecutable`: not a directory, and executable to this process's effective IDs, by
/// `faccessat2(AT_EACCESS)`; the mode bits decide only where the kernel cannot answer (`ENOSYS`, or
/// `EPERM` from a seccomp filter).
fn find_executable(path: &[u8]) -> bool {
    let Ok(metadata) = fs::metadata(os_path(path)) else {
        return false;
    };
    if metadata.is_dir() {
        return false;
    }
    match rustix::fs::accessat(CWD, os_path(path), Access::EXEC_OK, AtFlags::EACCESS) {
        Ok(()) => true,
        Err(errno) if errno == rustix::io::Errno::NOSYS || errno == rustix::io::Errno::PERM => {
            metadata.permissions().mode() & EXECUTE_BITS != 0
        }
        Err(_) => false,
    }
}

/// Go's `os.Stat` on a byte path: symlinks followed.
pub(super) fn stat(path: &[u8]) -> io::Result<fs::Metadata> {
    fs::metadata(os_path(path))
}
