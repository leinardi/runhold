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

use std::io::{self, Write};
use std::sync::{Arc, Mutex};

use clock::FakeClock;
use jiff::Timestamp;
use tracing::level_filters::LevelFilter;

use super::{DEFAULT_RING_BYTES, Output, Ring, build, level_filter};
use crate::config::{Log, LogFormat, LogLevel};

/// A sink a test reads back.
#[derive(Clone, Default)]
struct Buffer(Arc<Mutex<Vec<u8>>>);

impl Buffer {
    fn text(&self) -> String {
        String::from_utf8(self.0.lock().expect("lock").clone()).expect("UTF-8")
    }
}

impl Write for Buffer {
    fn write(&mut self, payload: &[u8]) -> io::Result<usize> {
        self.0.lock().expect("lock").extend_from_slice(payload);
        Ok(payload.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        Ok(())
    }
}

fn ring() -> Ring {
    Ring::new(
        DEFAULT_RING_BYTES,
        Arc::new(FakeClock::new(Timestamp::UNIX_EPOCH)),
    )
}

fn log(format: LogFormat, include_time: bool) -> Log {
    Log {
        format,
        level: LogLevel::Info,
        include_time,
    }
}

/// Logs `emit` through a subscriber for `log`, returning stdout.
fn logged(log: Log, ring: Option<Ring>, emit: impl FnOnce()) -> String {
    let buffer = Buffer::default();
    let dispatch = build(log, Output::new(buffer.clone(), ring));
    let _guard = tracing_setup::testing::set_default(&dispatch);
    emit();
    buffer.text()
}

/// Go: `TestParseLevel`
#[test]
fn parse_level() {
    for (text, want) in [
        ("debug", LevelFilter::DEBUG),
        ("DEBUG", LevelFilter::DEBUG),
        ("info", LevelFilter::INFO),
        ("INFO", LevelFilter::INFO),
        ("warn", LevelFilter::WARN),
        ("WARN", LevelFilter::WARN),
        ("warning", LevelFilter::WARN),
        ("error", LevelFilter::ERROR),
        ("fatal", LevelFilter::ERROR),
        ("panic", LevelFilter::ERROR),
        ("", LevelFilter::INFO),
        ("unknown", LevelFilter::INFO),
        ("VERBOSE", LevelFilter::INFO),
    ] {
        assert_eq!(level_filter(LogLevel::parse(text)), want, "{text:?}");
    }
}

/// Go: `TestTimeStripper_IncludeTime_ReturnsNil`, on the output: the time is shown.
#[test]
fn time_stripper_include_time_returns_nil() {
    for format in [LogFormat::Text, LogFormat::Json] {
        let out = logged(log(format, true), None, || tracing::info!("hello"));
        assert!(out.contains('Z'), "{format:?}: {out}");
        if format == LogFormat::Json {
            assert!(out.contains("\"timestamp\""), "{out}");
        }
    }
}

/// Go: `TestTimeStripper_ExcludeTime_DropsTimeKey`
#[test]
fn time_stripper_exclude_time_drops_time_key() {
    let out = logged(log(LogFormat::Json, false), None, || {
        tracing::info!("hello");
    });
    assert!(!out.contains("timestamp"), "{out}");
    let out = logged(log(LogFormat::Text, false), None, || {
        tracing::info!("hello");
    });
    assert!(
        out.starts_with(" INFO hello") || out.starts_with("INFO hello"),
        "{out:?}"
    );
}

/// Go: `TestTimeStripper_ExcludeTime_PassesOtherAttrs`
#[test]
fn time_stripper_exclude_time_passes_other_attrs() {
    let out = logged(log(LogFormat::Json, false), None, || {
        tracing::info!(service = "myapp", time = "kept", "hello");
    });
    assert!(out.contains("\"service\":\"myapp\""), "{out}");
    assert!(
        out.contains("\"time\":\"kept\""),
        "a field named time is not the timestamp: {out}"
    );
}

/// Go: `TestRedactedOutputReachesStdoutAndRing` (text and json; `plain` is gone, difference 1)
#[test]
fn redacted_output_reaches_stdout_and_ring() {
    for format in [LogFormat::Text, LogFormat::Json] {
        let ring = ring();
        let out = logged(log(format, false), Some(ring.clone()), || {
            tracing::error!(
                err = r#"Get "tcp://user:hunter2@host:2376/_ping": refused"#,
                "docker ping failed"
            );
        });
        assert!(
            !out.contains("hunter2"),
            "{format:?}: stdout carries the password: {out}"
        );
        assert!(out.contains("tcp://***@host:2376"), "{format:?}: {out}");
        let lines = ring.snapshot(0);
        assert_eq!(lines.len(), 1, "{format:?}: {lines:?}");
        assert!(!lines[0].text.contains("hunter2"), "{format:?}: {lines:?}");
        assert!(
            lines[0].text.contains("tcp://***@host:2376"),
            "{format:?}: {lines:?}"
        );
        assert!(
            !lines[0].text.ends_with('\n'),
            "the ring line kept its newline"
        );
        assert_eq!(
            format!("{}\n", lines[0].text),
            out,
            "the ring holds what stdout got"
        );
    }
}

/// The level filters what is written.
#[test]
fn the_level_filters_records() {
    let warn = Log {
        level: LogLevel::Warn,
        ..log(LogFormat::Text, false)
    };
    let out = logged(warn, None, || {
        tracing::info!("quiet");
        tracing::warn!("loud");
    });
    assert!(!out.contains("quiet") && out.contains("loud"), "{out}");
}
