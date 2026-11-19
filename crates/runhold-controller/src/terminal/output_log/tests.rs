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
 *
 */

use std::sync::Arc;
use std::sync::atomic::{AtomicBool, Ordering};

use super::*;

/// Go: `TestOutputLog_EmptyRead`
#[test]
fn output_log_empty_read() {
    let log = OutputLog::new();
    let (data, next) = log.read_from(0).expect("an empty read");
    assert!(data.is_empty());
    assert_eq!(next, 0);
    assert!(!log.truncated(), "an empty log reports truncation");
}

/// Go: `TestOutputLog_AppendAndReadByOffset`
#[test]
fn output_log_append_and_read_by_offset() {
    let log = OutputLog::new();
    log.append(b"hello ");
    log.append(b"world");
    let (data, next) = log.read_from(0).expect("a read");
    assert_eq!(data, b"hello world");
    assert_eq!(next, 11);
    let (rest, also_next) = log.read_from(next).expect("a read at the end");
    assert!(rest.is_empty());
    assert_eq!(also_next, next);
    let (tail, _) = log.read_from(6).expect("a mid-stream read");
    assert_eq!(tail, b"world");
}

/// Go: `TestOutputLog_WrapKeepsNewestAndOverruns`
#[test]
fn output_log_wrap_keeps_newest_and_overruns() {
    let log = OutputLog::new();
    let filler = vec![b'a'; 4096];
    let mut written = 0;
    while written < OUTPUT_LOG_SIZE {
        log.append(&filler);
        written += filler.len();
    }
    assert!(!log.truncated(), "truncation before anything was dropped");
    let marker = b"TAIL-MARKER";
    log.append(marker);
    assert!(log.truncated(), "no truncation after wrapping");
    let (start, end) = log.bounds();
    assert_eq!(end, (OUTPUT_LOG_SIZE + marker.len()) as u64);
    assert_eq!(end - start, OUTPUT_LOG_SIZE as u64);
    assert_eq!(log.read_from(0), Err(Overrun));
    let (data, next) = log.read_from(start).expect("a read from the start");
    assert_eq!(next, end);
    assert_eq!(data.len(), OUTPUT_LOG_SIZE);
    assert!(data.ends_with(marker), "the newest bytes are not last");
}

/// Go: `TestOutputLog_OversizeAppendKeepsTail`
#[test]
fn output_log_oversize_append_keeps_tail() {
    let log = OutputLog::new();
    log.append(b"earlier");
    let mut oversize = vec![b'x'; OUTPUT_LOG_SIZE];
    oversize.extend_from_slice(b"LAST");
    log.append(&oversize);
    let (start, end) = log.bounds();
    assert_eq!(end, (b"earlier".len() + oversize.len()) as u64);
    assert_eq!(end - start, OUTPUT_LOG_SIZE as u64);
    let (data, _) = log.read_from(start).expect("a read");
    assert!(data.ends_with(b"LAST"), "the tail was not kept");
    assert!(
        !data.windows(7).any(|window| window == b"earlier"),
        "older output survived an oversize append"
    );
}

/// Go: `TestOutputLog_EmptyAppendIsNoop`
#[test]
fn output_log_empty_append_is_noop() {
    let log = OutputLog::new();
    log.append(&[]);
    assert_eq!(log.bounds().1, 0);
}

/// Go: `TestOutputLog_ConcurrentAppendAndRead`. Readers accept an overrun; they must never read
/// a torn or unwritten slice.
#[test]
fn output_log_concurrent_append_and_read() {
    let log = Arc::new(OutputLog::new());
    let stop = Arc::new(AtomicBool::new(false));
    let readers: Vec<_> = (0..4)
        .map(|_| {
            let (log, stop) = (Arc::clone(&log), Arc::clone(&stop));
            std::thread::spawn(move || {
                let mut cursor = 0;
                while !stop.load(Ordering::SeqCst) {
                    match log.read_from(cursor) {
                        Err(Overrun) => cursor = log.bounds().0,
                        Ok((data, next)) => {
                            assert!(!data.contains(&0), "read returned unwritten bytes");
                            cursor = next;
                        }
                    }
                }
            })
        })
        .collect();
    let payload = vec![b'z'; 8192];
    for _ in 0..500 {
        log.append(&payload);
    }
    stop.store(true, Ordering::SeqCst);
    for reader in readers {
        reader.join().expect("a reader");
    }
}
