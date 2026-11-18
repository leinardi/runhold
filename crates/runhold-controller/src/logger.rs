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
 *
 * Adapted from bitgauge/src/logger.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! The controller's logger (`internal/logger`): rust-common's tracing-setup in the configured
//! format and level, the target and the JSON span fields hidden, writing through one redacting
//! writer to stdout (difference 1: tracing's rendering, Go's messages, fields and levels). Unlike
//! the agent's, it keeps no ring: nothing reads the controller's logs back.
//!
//! Every line is redacted after it is formatted, so the message and every field are covered
//! alike, whatever the format: URL userinfo and WebSocket ticket parameters an error carried never
//! reach stdout or a log collector.

use std::io::{self, Write};
use std::sync::{Arc, Mutex};

use runhold_protocol::redact;
use tracing::Dispatch;
use tracing::level_filters::LevelFilter;
use tracing_setup::Options;
use tracing_subscriber::fmt::MakeWriter;

use crate::config::{Log, LogFormat, LogLevel};

/// The level a `log.level` names.
#[must_use]
pub const fn level_filter(level: LogLevel) -> LevelFilter {
    match level {
        LogLevel::Debug => LevelFilter::DEBUG,
        LogLevel::Info => LevelFilter::INFO,
        LogLevel::Warn => LevelFilter::WARN,
        LogLevel::Error => LevelFilter::ERROR,
    }
}

/// The subscriber for `log`, writing through `output`.
#[must_use]
pub fn build<W>(log: Log, output: Output<W>) -> Dispatch
where
    W: Write + Send + 'static,
{
    let format = match log.format {
        LogFormat::Text => tracing_setup::Format::Text,
        LogFormat::Json => tracing_setup::Format::Json,
    };
    let options = Options::new()
        .target(false)
        .span_fields(false)
        .time(log.include_time);
    tracing_setup::build(output, format, level_filter(log.level), options)
}

/// The one writer every format writes through: each formatted line is redacted, then written to
/// the sink.
pub struct Output<W> {
    sink: Arc<Mutex<W>>,
}

impl<W> Clone for Output<W> {
    fn clone(&self) -> Self {
        Self {
            sink: Arc::clone(&self.sink),
        }
    }
}

impl<W> std::fmt::Debug for Output<W> {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter.debug_struct("Output").finish_non_exhaustive()
    }
}

impl Output<io::Stdout> {
    /// Stdout.
    #[must_use]
    pub fn stdout() -> Self {
        Self::new(io::stdout())
    }
}

impl<W> Output<W> {
    /// `sink`.
    #[must_use]
    pub fn new(sink: W) -> Self {
        Self {
            sink: Arc::new(Mutex::new(sink)),
        }
    }
}

impl<'writer, W> MakeWriter<'writer> for Output<W>
where
    W: Write + 'writer,
{
    type Writer = &'writer Self;

    fn make_writer(&'writer self) -> Self::Writer {
        self
    }
}

impl<W: Write> Write for &Output<W> {
    /// Redacts `payload` line by line; tracing writes one whole record per call, newline
    /// included. The caller's byte count is returned: a redaction that shortened the line is not
    /// a short write.
    fn write(&mut self, payload: &[u8]) -> io::Result<usize> {
        let text = String::from_utf8_lossy(payload);
        let redacted: String = text
            .split_inclusive('\n')
            .map(redact::credentials)
            .collect();
        self.sink
            .lock()
            .map_err(|_| io::Error::other("log output lock poisoned"))?
            .write_all(redacted.as_bytes())?;
        Ok(payload.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        self.sink
            .lock()
            .map_err(|_| io::Error::other("log output lock poisoned"))?
            .flush()
    }
}

#[cfg(test)]
pub(crate) mod tests;
