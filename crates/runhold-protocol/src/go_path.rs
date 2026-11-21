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

//! Go's `path/filepath` text functions on Unix (`IsAbs`, `Clean`, `Join`), for the paths a
//! Compose command names: the agent builds the argv the child runs with them, and the controller
//! the same argv an operator is shown.

/// Go's `filepath.IsAbs` on Unix.
#[must_use]
pub fn is_abs(path: &str) -> bool {
    path.starts_with('/')
}

/// Go's `filepath.Clean` on Unix.
#[must_use]
pub fn clean(path: &str) -> String {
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
#[must_use]
pub fn join(first: &str, second: &str) -> String {
    match (first.is_empty(), second.is_empty()) {
        (true, true) => String::new(),
        (true, false) => clean(second),
        (false, true) => clean(first),
        (false, false) => clean(&format!("{first}/{second}")),
    }
}
