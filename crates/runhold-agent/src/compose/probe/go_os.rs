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

//! The texts Go's `os` and `syscall` packages give the failures this module reports: an errno, a
//! `*PathError`, a child's exit status. Rust's `io::Error` prints `Permission denied (os error
//! 13)` where Go prints `permission denied`, and the refusals carry Go's wording.

use std::io;
use std::os::unix::process::ExitStatusExt as _;
use std::process::ExitStatus;

/// Go's `syscall.Errno.Error()` on Linux, indexed by errno; an empty entry has no text, and Go
/// prints `errno <n>` for it. Generated from a Go run (go1.26.11, linux/amd64).
const ERRNO_TEXT: [&str; 133] = [
    "",
    "operation not permitted",
    "no such file or directory",
    "no such process",
    "interrupted system call",
    "input/output error",
    "no such device or address",
    "argument list too long",
    "exec format error",
    "bad file descriptor",
    "no child processes",
    "resource temporarily unavailable",
    "cannot allocate memory",
    "permission denied",
    "bad address",
    "block device required",
    "device or resource busy",
    "file exists",
    "invalid cross-device link",
    "no such device",
    "not a directory",
    "is a directory",
    "invalid argument",
    "too many open files in system",
    "too many open files",
    "inappropriate ioctl for device",
    "text file busy",
    "file too large",
    "no space left on device",
    "illegal seek",
    "read-only file system",
    "too many links",
    "broken pipe",
    "numerical argument out of domain",
    "numerical result out of range",
    "resource deadlock avoided",
    "file name too long",
    "no locks available",
    "function not implemented",
    "directory not empty",
    "too many levels of symbolic links",
    "",
    "no message of desired type",
    "identifier removed",
    "channel number out of range",
    "level 2 not synchronized",
    "level 3 halted",
    "level 3 reset",
    "link number out of range",
    "protocol driver not attached",
    "no CSI structure available",
    "level 2 halted",
    "invalid exchange",
    "invalid request descriptor",
    "exchange full",
    "no anode",
    "invalid request code",
    "invalid slot",
    "",
    "bad font file format",
    "device not a stream",
    "no data available",
    "timer expired",
    "out of streams resources",
    "machine is not on the network",
    "package not installed",
    "object is remote",
    "link has been severed",
    "advertise error",
    "srmount error",
    "communication error on send",
    "protocol error",
    "multihop attempted",
    "RFS specific error",
    "bad message",
    "value too large for defined data type",
    "name not unique on network",
    "file descriptor in bad state",
    "remote address changed",
    "can not access a needed shared library",
    "accessing a corrupted shared library",
    ".lib section in a.out corrupted",
    "attempting to link in too many shared libraries",
    "cannot exec a shared library directly",
    "invalid or incomplete multibyte or wide character",
    "interrupted system call should be restarted",
    "streams pipe error",
    "too many users",
    "socket operation on non-socket",
    "destination address required",
    "message too long",
    "protocol wrong type for socket",
    "protocol not available",
    "protocol not supported",
    "socket type not supported",
    "operation not supported",
    "protocol family not supported",
    "address family not supported by protocol",
    "address already in use",
    "cannot assign requested address",
    "network is down",
    "network is unreachable",
    "network dropped connection on reset",
    "software caused connection abort",
    "connection reset by peer",
    "no buffer space available",
    "transport endpoint is already connected",
    "transport endpoint is not connected",
    "cannot send after transport endpoint shutdown",
    "too many references: cannot splice",
    "connection timed out",
    "connection refused",
    "host is down",
    "no route to host",
    "operation already in progress",
    "operation now in progress",
    "stale file handle",
    "structure needs cleaning",
    "not a XENIX named type file",
    "no XENIX semaphores available",
    "is a named type file",
    "remote I/O error",
    "disk quota exceeded",
    "no medium found",
    "wrong medium type",
    "operation canceled",
    "required key not available",
    "key has expired",
    "key has been revoked",
    "key was rejected by service",
    "owner died",
    "state not recoverable",
    "operation not possible due to RF-kill",
];

/// Go's `syscall.Signal.String()` for the standard signals, indexed by number; any other prints as
/// `signal <n>`. From the same Go run.
const SIGNAL_TEXT: [&str; 32] = [
    "",
    "hangup",
    "interrupt",
    "quit",
    "illegal instruction",
    "trace/breakpoint trap",
    "aborted",
    "bus error",
    "floating point exception",
    "killed",
    "user defined signal 1",
    "segmentation fault",
    "user defined signal 2",
    "broken pipe",
    "alarm clock",
    "terminated",
    "stack fault",
    "child exited",
    "continued",
    "stopped (signal)",
    "stopped",
    "stopped (tty input)",
    "stopped (tty output)",
    "urgent I/O condition",
    "CPU time limit exceeded",
    "file size limit exceeded",
    "virtual timer expired",
    "profiling timer expired",
    "window changed",
    "I/O possible",
    "power failure",
    "bad system call",
];

/// `ENOENT`, the one errno Go's `fs.ErrNotExist` matches.
const ENOENT: i32 = 2;
/// `EINVAL`, Go's answer to a path holding a NUL byte.
const EINVAL: i32 = 22;

/// Go's text of an errno.
pub(super) fn errno_text(errno: i32) -> String {
    usize::try_from(errno)
        .ok()
        .and_then(|index| ERRNO_TEXT.get(index))
        .filter(|text| !text.is_empty())
        .map_or_else(|| format!("errno {errno}"), |text| (*text).to_owned())
}

/// Go's text of the error an `os` call gave, without the operation and path a `*PathError` adds.
///
/// A path holding a NUL byte never reaches the kernel in Rust, which refuses it with an
/// `InvalidInput` that carries no errno; Go answers `EINVAL` there.
pub(super) fn os_error_text(error: &io::Error) -> String {
    match error.raw_os_error() {
        Some(errno) => errno_text(errno),
        None if error.kind() == io::ErrorKind::InvalidInput => errno_text(EINVAL),
        None => error.to_string(),
    }
}

/// Go's `*os.PathError` text: `<op> <path>: <errno>`.
pub(super) fn path_error(op: &str, path: &str, error: &io::Error) -> String {
    format!("{op} {path}: {}", os_error_text(error))
}

/// Whether an `os` error is Go's `fs.ErrNotExist`, which only `ENOENT` matches.
pub(crate) fn is_not_exist(error: &io::Error) -> bool {
    error.raw_os_error() == Some(ENOENT)
}

/// Go's `ProcessState.String()` for a child that was waited for: `exit status <n>`, or
/// `signal: <name>`, with ` (core dumped)` when the kernel says so.
pub(super) fn exit_status_text(status: ExitStatus) -> String {
    let mut text = match (status.code(), status.signal()) {
        (Some(code), _) => format!("exit status {code}"),
        (None, Some(signal)) => format!("signal: {}", signal_text(signal)),
        (None, None) => String::new(),
    };
    if status.core_dumped() {
        text.push_str(" (core dumped)");
    }
    text
}

fn signal_text(signal: i32) -> String {
    usize::try_from(signal)
        .ok()
        .and_then(|index| SIGNAL_TEXT.get(index))
        .filter(|text| !text.is_empty())
        .map_or_else(|| format!("signal {signal}"), |text| (*text).to_owned())
}
