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

//! Go's `path/filepath` on Unix where the scan's refusals print the result: `Clean`, `Join`,
//! `Rel` and `EvalSymlinks`, and the text of an `os` error.
//!
//! `std::fs::canonicalize` is `realpath(3)`: it resolves `..` after the symlink before it, where
//! Go's `Join` has already removed it lexically, and its error names no path. A refusal quotes
//! Go's `lstat <path>: <errno>`, so the walk is ported, not replaced.

use std::fmt;
use std::io;

/// A failed filesystem step, printed as Go's error.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum FsError {
    /// Go's `*fs.PathError`: `<op> <path>: <errno>`.
    Path {
        op: &'static str,
        path: String,
        errno: String,
    },
    /// A bare `syscall.Errno` (`walkSymlinks` returns `ENOTDIR` without a path).
    Errno(String),
    /// `EvalSymlinks: too many links`.
    TooManyLinks,
}

impl FsError {
    pub(super) fn path(op: &'static str, path: &str, error: &io::Error) -> Self {
        Self::Path {
            op,
            path: path.to_owned(),
            errno: errno_text(error),
        }
    }
}

impl fmt::Display for FsError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Path { op, path, errno } => write!(formatter, "{op} {path}: {errno}"),
            Self::Errno(text) => formatter.write_str(text),
            Self::TooManyLinks => formatter.write_str("EvalSymlinks: too many links"),
        }
    }
}

/// Go's `syscall.Errno.Error()` on Linux, from a Go run (portgen): entry `n - 1` is errno `n`.
const ERRNO_TEXT: [&str; 133] = [
    "operation not permitted",                           // 1
    "no such file or directory",                         // 2
    "no such process",                                   // 3
    "interrupted system call",                           // 4
    "input/output error",                                // 5
    "no such device or address",                         // 6
    "argument list too long",                            // 7
    "exec format error",                                 // 8
    "bad file descriptor",                               // 9
    "no child processes",                                // 10
    "resource temporarily unavailable",                  // 11
    "cannot allocate memory",                            // 12
    "permission denied",                                 // 13
    "bad address",                                       // 14
    "block device required",                             // 15
    "device or resource busy",                           // 16
    "file exists",                                       // 17
    "invalid cross-device link",                         // 18
    "no such device",                                    // 19
    "not a directory",                                   // 20
    "is a directory",                                    // 21
    "invalid argument",                                  // 22
    "too many open files in system",                     // 23
    "too many open files",                               // 24
    "inappropriate ioctl for device",                    // 25
    "text file busy",                                    // 26
    "file too large",                                    // 27
    "no space left on device",                           // 28
    "illegal seek",                                      // 29
    "read-only file system",                             // 30
    "too many links",                                    // 31
    "broken pipe",                                       // 32
    "numerical argument out of domain",                  // 33
    "numerical result out of range",                     // 34
    "resource deadlock avoided",                         // 35
    "file name too long",                                // 36
    "no locks available",                                // 37
    "function not implemented",                          // 38
    "directory not empty",                               // 39
    "too many levels of symbolic links",                 // 40
    "errno 41",                                          // 41
    "no message of desired type",                        // 42
    "identifier removed",                                // 43
    "channel number out of range",                       // 44
    "level 2 not synchronized",                          // 45
    "level 3 halted",                                    // 46
    "level 3 reset",                                     // 47
    "link number out of range",                          // 48
    "protocol driver not attached",                      // 49
    "no CSI structure available",                        // 50
    "level 2 halted",                                    // 51
    "invalid exchange",                                  // 52
    "invalid request descriptor",                        // 53
    "exchange full",                                     // 54
    "no anode",                                          // 55
    "invalid request code",                              // 56
    "invalid slot",                                      // 57
    "errno 58",                                          // 58
    "bad font file format",                              // 59
    "device not a stream",                               // 60
    "no data available",                                 // 61
    "timer expired",                                     // 62
    "out of streams resources",                          // 63
    "machine is not on the network",                     // 64
    "package not installed",                             // 65
    "object is remote",                                  // 66
    "link has been severed",                             // 67
    "advertise error",                                   // 68
    "srmount error",                                     // 69
    "communication error on send",                       // 70
    "protocol error",                                    // 71
    "multihop attempted",                                // 72
    "RFS specific error",                                // 73
    "bad message",                                       // 74
    "value too large for defined data type",             // 75
    "name not unique on network",                        // 76
    "file descriptor in bad state",                      // 77
    "remote address changed",                            // 78
    "can not access a needed shared library",            // 79
    "accessing a corrupted shared library",              // 80
    ".lib section in a.out corrupted",                   // 81
    "attempting to link in too many shared libraries",   // 82
    "cannot exec a shared library directly",             // 83
    "invalid or incomplete multibyte or wide character", // 84
    "interrupted system call should be restarted",       // 85
    "streams pipe error",                                // 86
    "too many users",                                    // 87
    "socket operation on non-socket",                    // 88
    "destination address required",                      // 89
    "message too long",                                  // 90
    "protocol wrong type for socket",                    // 91
    "protocol not available",                            // 92
    "protocol not supported",                            // 93
    "socket type not supported",                         // 94
    "operation not supported",                           // 95
    "protocol family not supported",                     // 96
    "address family not supported by protocol",          // 97
    "address already in use",                            // 98
    "cannot assign requested address",                   // 99
    "network is down",                                   // 100
    "network is unreachable",                            // 101
    "network dropped connection on reset",               // 102
    "software caused connection abort",                  // 103
    "connection reset by peer",                          // 104
    "no buffer space available",                         // 105
    "transport endpoint is already connected",           // 106
    "transport endpoint is not connected",               // 107
    "cannot send after transport endpoint shutdown",     // 108
    "too many references: cannot splice",                // 109
    "connection timed out",                              // 110
    "connection refused",                                // 111
    "host is down",                                      // 112
    "no route to host",                                  // 113
    "operation already in progress",                     // 114
    "operation now in progress",                         // 115
    "stale file handle",                                 // 116
    "structure needs cleaning",                          // 117
    "not a XENIX named type file",                       // 118
    "no XENIX semaphores available",                     // 119
    "is a named type file",                              // 120
    "remote I/O error",                                  // 121
    "disk quota exceeded",                               // 122
    "no medium found",                                   // 123
    "wrong medium type",                                 // 124
    "operation canceled",                                // 125
    "required key not available",                        // 126
    "key has expired",                                   // 127
    "key has been revoked",                              // 128
    "key was rejected by service",                       // 129
    "owner died",                                        // 130
    "state not recoverable",                             // 131
    "operation not possible due to RF-kill",             // 132
    "errno 133",                                         // 133
];

/// Go's text for the errno behind `error`, `errno <n>` for one outside its table as Go prints
/// it. A path holding a NUL never reaches the kernel in either language: Go answers `EINVAL`.
pub(super) fn errno_text(error: &io::Error) -> String {
    match error.raw_os_error() {
        Some(code) => usize::try_from(code)
            .ok()
            .and_then(|index| index.checked_sub(1))
            .and_then(|index| ERRNO_TEXT.get(index))
            .map_or_else(|| format!("errno {code}"), |text| (*text).to_owned()),
        None if error.kind() == io::ErrorKind::InvalidInput => "invalid argument".to_owned(),
        None => error.to_string(),
    }
}

/// Go's `filepath.IsAbs` on Unix.
pub(crate) fn is_abs(path: &str) -> bool {
    path.starts_with('/')
}

/// Go's `filepath.Clean` on Unix.
pub(super) fn clean(path: &str) -> String {
    if path.is_empty() {
        return ".".to_owned();
    }
    let bytes = path.as_bytes();
    let rooted = bytes.first() == Some(&b'/');
    let length = bytes.len();
    let mut out: Vec<u8> = Vec::with_capacity(length);
    let (mut read, mut dotdot) = (0, 0);
    if rooted {
        out.push(b'/');
        read = 1;
        dotdot = 1;
    }
    while read < length {
        let at = |index: usize| bytes.get(index).copied();
        let ends_at = |index: usize| index == length || at(index) == Some(b'/');
        // An empty element, or `.`.
        if at(read) == Some(b'/') || (at(read) == Some(b'.') && ends_at(read + 1)) {
            read += 1;
        } else if at(read) == Some(b'.') && at(read + 1) == Some(b'.') && ends_at(read + 2) {
            read += 2;
            if out.len() > dotdot {
                // Back up to the last separator, which goes too.
                let mut write = out.len() - 1;
                while write > dotdot && out.get(write) != Some(&b'/') {
                    write -= 1;
                }
                out.truncate(write);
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
            while read < length && at(read) != Some(b'/') {
                if let Some(byte) = at(read) {
                    out.push(byte);
                }
                read += 1;
            }
        }
    }
    if out.is_empty() {
        out.push(b'.');
    }
    // Only whole elements of a valid string were copied, so the bytes stay valid UTF-8.
    String::from_utf8(out).unwrap_or_else(|error| String::from_utf8_lossy(error.as_bytes()).into())
}

/// Go's `filepath.Join` of two elements on Unix: the non-empty ones joined by `/`, cleaned.
pub(crate) fn join(first: &str, second: &str) -> String {
    match (first.is_empty(), second.is_empty()) {
        (true, true) => String::new(),
        (true, false) => clean(second),
        (false, true) => clean(first),
        (false, false) => clean(&format!("{first}/{second}")),
    }
}

/// Go's `filepath.Rel` on Unix. The error is only ever discarded, so it carries no text.
pub(super) fn rel(base_path: &str, target_path: &str) -> Option<String> {
    let base = clean(base_path);
    let target = clean(target_path);
    if target == base {
        return Some(".".to_owned());
    }
    let base = if base == "." { String::new() } else { base };
    if base.starts_with('/') != target.starts_with('/') {
        return None;
    }
    let (base_bytes, target_bytes) = (base.as_bytes(), target.as_bytes());
    let (base_len, target_len) = (base_bytes.len(), target_bytes.len());
    let (mut base_start, mut base_index, mut target_start, mut target_index) = (0, 0, 0, 0);
    loop {
        while base_index < base_len && base_bytes.get(base_index) != Some(&b'/') {
            base_index += 1;
        }
        while target_index < target_len && target_bytes.get(target_index) != Some(&b'/') {
            target_index += 1;
        }
        if target.get(target_start..target_index) != base.get(base_start..base_index) {
            break;
        }
        if base_index < base_len {
            base_index += 1;
        }
        if target_index < target_len {
            target_index += 1;
        }
        base_start = base_index;
        target_start = target_index;
        // Both exhausted means they were equal, which Clean already answered; this keeps the
        // loop finite when it is not.
        if base_start >= base_len && target_start >= target_len {
            break;
        }
    }
    if base.get(base_start..base_index) == Some("..") {
        return None;
    }
    if base_start != base_len {
        let rest = base.get(base_start..base_len).unwrap_or_default();
        let separators = rest.bytes().filter(|&byte| byte == b'/').count();
        let mut out = String::from("..");
        for _ in 0..separators {
            out.push_str("/..");
        }
        if target_start != target_len {
            out.push('/');
            out.push_str(target.get(target_start..).unwrap_or_default());
        }
        return Some(clean(&out));
    }
    Some(target.get(target_start..).unwrap_or_default().to_owned())
}

/// Go's `filepath.EvalSymlinks` on Unix (`walkSymlinks`): each element is `lstat`ed in turn, a
/// symlink's target replaces it, and `..` backs up over what has been resolved so far.
pub(crate) fn eval_symlinks(input: &str) -> Result<String, FsError> {
    let mut path = input.to_owned();
    let mut volume_len = usize::from(path.starts_with('/'));
    let mut volume = path.get(..volume_len).unwrap_or_default().to_owned();
    let mut dest = volume.clone();
    let mut links_walked = 0_u32;
    let mut start = volume_len;
    let mut end;
    while start < path.len() {
        let bytes = path.as_bytes();
        while start < bytes.len() && bytes.get(start) == Some(&b'/') {
            start += 1;
        }
        end = start;
        while end < bytes.len() && bytes.get(end) != Some(&b'/') {
            end += 1;
        }
        let element = path.get(start..end).unwrap_or_default().to_owned();
        if element.is_empty() {
            break;
        }
        if element == "." {
            start = end;
            continue;
        }
        if element == ".." {
            let slash = last_separator(&dest, volume_len);
            match slash {
                Some(index) if dest.get(index + 1..) != Some("..") => dest.truncate(index),
                _ => {
                    if dest.len() > volume_len {
                        dest.push('/');
                    }
                    dest.push_str("..");
                }
            }
            start = end;
            continue;
        }
        if !dest.is_empty() && !dest.ends_with('/') {
            dest.push('/');
        }
        dest.push_str(&element);

        let metadata = std::fs::symlink_metadata(&dest)
            .map_err(|error| FsError::path("lstat", &dest, &error))?;
        if !metadata.file_type().is_symlink() {
            if !metadata.is_dir() && end < path.len() {
                return Err(FsError::Errno(ERRNO_TEXT[19].to_owned()));
            }
            start = end;
            continue;
        }

        links_walked += 1;
        if links_walked > 255 {
            return Err(FsError::TooManyLinks);
        }
        let link =
            std::fs::read_link(&dest).map_err(|error| FsError::path("readlink", &dest, &error))?;
        // A non-UTF-8 target is read lossily, where Go keeps its bytes: the paths are text here.
        let link = link.to_string_lossy().into_owned();
        path = format!("{link}{}", path.get(end..).unwrap_or_default());
        if link.starts_with('/') {
            "/".clone_into(&mut dest);
            end = 1;
            "/".clone_into(&mut volume);
            volume_len = 1;
        } else {
            match last_separator(&dest, volume_len) {
                Some(index) => dest.truncate(index),
                None => dest.clone_from(&volume),
            }
            end = 0;
        }
        start = end;
    }
    Ok(clean(&dest))
}

/// The index of the last `/` in `dest` at or after `volume_len`.
fn last_separator(dest: &str, volume_len: usize) -> Option<usize> {
    dest.get(volume_len..)
        .and_then(|tail| tail.rfind('/'))
        .map(|index| index + volume_len)
}

#[cfg(test)]
mod tests {
    use super::{clean, join, rel};

    /// Go's `filepath.Clean`, `Join` and `Rel`, against values from Go's own path tests.
    #[test]
    fn clean_join_and_rel_match_go() {
        for (input, want) in [
            ("", "."),
            ("/", "/"),
            ("a/b/../c", "a/c"),
            ("/../a", "/a"),
            ("../../a/..", "../.."),
            ("a//b/./c/", "a/b/c"),
            ("abc/def/../../..", ".."),
        ] {
            assert_eq!(clean(input), want, "Clean({input:?})");
        }
        assert_eq!(join("/w", "../x"), "/x");
        assert_eq!(join("/w", ""), "/w");
        for (base, target, want) in [
            ("/a/b", "/a/b", Some(".")),
            ("/a/b", "/a/b/c", Some("c")),
            ("/a/b", "/a", Some("..")),
            ("/a/b", "/c/d", Some("../../c/d")),
            ("/a/b", "/a/bc", Some("../bc")),
            ("/", "/a", Some("a")),
            ("a", "/a", None),
        ] {
            assert_eq!(
                rel(base, target).as_deref(),
                want,
                "Rel({base:?}, {target:?})"
            );
        }
    }
}
