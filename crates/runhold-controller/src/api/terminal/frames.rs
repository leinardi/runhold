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

//! The terminal socket's JSON (`handler.go`'s frame types): the browser's frames as Go's
//! `encoding/json` decodes them into `clientFrame`, and the frames written back in their
//! browser-facing shapes. The shapes are the handler's own, so a change to the agent protocol
//! cannot silently change the browser contract.

use base64::Engine as _;
use runhold_protocol::go_json::{self, base64_bytes_opt};
use runhold_protocol::wire::TerminalShellProbe;
use serde::{Deserialize, Serialize};

use crate::http::body::json::{self, Cursor};
use crate::terminal::{Attachment, Frame};

/// The browser-facing type of every failure frame (`frameTypeError`).
const FRAME_TYPE_ERROR: &str = "error";

/// One browser frame (`clientFrame`): `stdin{data}`, `resize{cols,rows}` or `ping`. Every field
/// a frame leaves out keeps Go's zero.
#[derive(Debug, Default, PartialEq, Eq)]
pub(super) struct ClientFrame {
    pub(super) kind: String,
    pub(super) data: Option<Vec<u8>>,
    pub(super) cols: u16,
    pub(super) rows: u16,
}

/// The fields `clientFrame` decodes, matched as `encoding/json` matches them.
const CLIENT_FIELDS: [&str; 4] = ["type", "data", "cols", "rows"];

/// Decodes `message` as `json.Unmarshal` decodes it into a `clientFrame`, or `None` where Go's
/// decoder reports an error: not one JSON value, not an object (or `null`), or a field of a type
/// it cannot hold. Keys fold as Go folds them and the last duplicate wins; other keys are
/// ignored; `null` leaves a field as it was.
pub(super) fn decode_client_frame(message: &[u8]) -> Option<ClientFrame> {
    if !json::is_single_value(message) {
        return None;
    }
    let mut frame = ClientFrame::default();
    let mut cursor = Cursor::new(message);
    cursor.skip_space();
    match cursor.peek() {
        Some(b'n') => return Some(frame),
        Some(b'{') => cursor.advance(1),
        _ => return None,
    }
    cursor.skip_space();
    if cursor.peek() == Some(b'}') {
        return Some(frame);
    }
    // Go's decoder records a type mismatch and carries on to the end before reporting it; the
    // answer is the same error either way.
    let mut fits = true;
    loop {
        cursor.skip_space();
        let key = cursor.string().ok()?;
        cursor.skip_space();
        cursor.advance(1);
        cursor.skip_space();
        fits &= match json::field(&key, &CLIENT_FIELDS) {
            Some(0) => text(&mut cursor).apply(&mut frame.kind),
            Some(1) => bytes(&mut cursor).apply_some(&mut frame.data),
            Some(2) => number(&mut cursor).apply(&mut frame.cols),
            Some(_) => number(&mut cursor).apply(&mut frame.rows),
            None => cursor.skip_value().is_ok(),
        };
        cursor.skip_space();
        match cursor.peek() {
            Some(b',') => cursor.advance(1),
            _ => return fits.then_some(frame),
        }
    }
}

/// One field as Go's decoder reads it into its Go type.
enum Field<T> {
    /// A value of the field's type.
    Value(T),
    /// `null`, which leaves the field as it was.
    Null,
    /// A value of another type: the frame fails to decode.
    Mismatch,
}

impl<T> Field<T> {
    /// Stores a value in `slot`; whether the field fit.
    fn apply(self, slot: &mut T) -> bool {
        match self {
            Self::Value(value) => {
                *slot = value;
                true
            }
            Self::Null => true,
            Self::Mismatch => false,
        }
    }

    /// Stores a value in an optional `slot`; whether the field fit.
    fn apply_some(self, slot: &mut Option<T>) -> bool {
        match self {
            Self::Value(value) => {
                *slot = Some(value);
                true
            }
            Self::Null => true,
            Self::Mismatch => false,
        }
    }
}

/// Steps past `null`.
fn null<T>(cursor: &mut Cursor<'_>) -> Field<T> {
    cursor.advance(4);
    Field::Null
}

/// Steps past a value of the wrong type.
fn mismatch<T>(cursor: &mut Cursor<'_>) -> Field<T> {
    let _ = cursor.skip_value();
    Field::Mismatch
}

/// A string.
fn text(cursor: &mut Cursor<'_>) -> Field<String> {
    match cursor.peek() {
        Some(b'"') => cursor.string().map_or(Field::Mismatch, Field::Value),
        Some(b'n') => null(cursor),
        _ => mismatch(cursor),
    }
}

/// A `[]byte`: base64 text as `base64.StdEncoding` decodes it, or an array of byte-sized
/// numbers.
fn bytes(cursor: &mut Cursor<'_>) -> Field<Vec<u8>> {
    match cursor.peek() {
        Some(b'"') => {
            let Ok(encoded) = cursor.string() else {
                return Field::Mismatch;
            };
            serde_json::to_string(&encoded)
                .ok()
                .and_then(|literal| serde_json::from_str::<Base64>(&literal).ok())
                .map_or(Field::Mismatch, |decoded| {
                    Field::Value(decoded.0.unwrap_or_default())
                })
        }
        Some(b'[') => byte_array(cursor).map_or(Field::Mismatch, Field::Value),
        Some(b'n') => null(cursor),
        _ => mismatch(cursor),
    }
}

/// Go's `[]byte` as base64 text.
#[derive(Deserialize)]
struct Base64(#[serde(with = "base64_bytes_opt")] Option<Vec<u8>>);

/// An array decoded element by element into a `[]byte`, `null` elements as zero.
fn byte_array(cursor: &mut Cursor<'_>) -> Option<Vec<u8>> {
    cursor.advance(1);
    let mut out = Vec::new();
    let mut fits = true;
    cursor.skip_space();
    if cursor.peek() == Some(b']') {
        cursor.advance(1);
        return Some(out);
    }
    loop {
        cursor.skip_space();
        let mut byte = 0;
        fits &= number::<u8>(cursor).apply(&mut byte);
        out.push(byte);
        cursor.skip_space();
        let more = cursor.peek() == Some(b',');
        cursor.advance(1);
        if !more {
            return fits.then_some(out);
        }
    }
}

/// An unsigned number of `T`'s size, as `strconv.ParseUint` takes it: a fraction, an exponent,
/// a sign or an overflow is a mismatch.
fn number<T: std::str::FromStr>(cursor: &mut Cursor<'_>) -> Field<T> {
    match cursor.peek() {
        Some(b'n') => null(cursor),
        Some(b'0'..=b'9' | b'-') => {
            let mut literal = String::new();
            while let Some(byte) = cursor.peek().filter(|byte| {
                byte.is_ascii_digit() || matches!(byte, b'-' | b'+' | b'.' | b'e' | b'E')
            }) {
                literal.push(char::from(byte));
                cursor.advance(1);
            }
            if literal.bytes().all(|byte| byte.is_ascii_digit()) {
                literal.parse().map_or(Field::Mismatch, Field::Value)
            } else {
                Field::Mismatch
            }
        }
        _ => mismatch(cursor),
    }
}

/// One entry of the agent's probe trace, in probe order (`shellProbeFrame`).
#[derive(Serialize)]
struct ShellProbe<'a> {
    path: &'a str,
    found: bool,
}

/// The started and attached frames, which both say how the shell was chosen (`startedFrame`,
/// `attachedFrame`).
#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct Opened<'a> {
    #[serde(rename = "type")]
    kind: &'static str,
    session_id: &'a str,
    attachment_id: &'a str,
    shell: &'a str,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    tried: Vec<ShellProbe<'a>>,
    custom: bool,
    idle_timeout_ms: i64,
    #[serde(skip_serializing_if = "Option::is_none")]
    replay_truncated: Option<bool>,
}

/// Output (`stdoutFrame`).
#[derive(Serialize)]
struct Stdout {
    #[serde(rename = "type")]
    kind: &'static str,
    /// Go's `[]byte`: standard base64 with padding.
    data: String,
}

/// The end of the session or of this attachment (`exitFrame`).
#[derive(Serialize)]
struct Exit<'a> {
    #[serde(rename = "type")]
    kind: &'static str,
    #[serde(skip_serializing_if = "Option::is_none")]
    code: Option<i64>,
    reason: &'a str,
}

/// A failure (`errorFrame`); `tried` only for `shell_not_found`.
#[derive(Serialize)]
pub(super) struct ErrorFrame<'a> {
    #[serde(rename = "type")]
    kind: &'static str,
    code: &'a str,
    message: &'a str,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    tried: Vec<ShellProbe<'a>>,
}

impl<'a> ErrorFrame<'a> {
    /// The error frame of `code` saying `message`.
    pub(super) const fn new(code: &'a str, message: &'a str) -> Self {
        Self {
            kind: FRAME_TYPE_ERROR,
            code,
            message,
            tried: Vec::new(),
        }
    }
}

/// The keepalive's answer (`pongFrame`).
#[derive(Serialize)]
struct Pong {
    #[serde(rename = "type")]
    kind: &'static str,
}

/// `{"type":"pong"}` as `wsjson.Write` writes it.
pub(super) fn pong() -> Option<String> {
    encode(&Pong { kind: "pong" })
}

/// `value` as `wsjson.Write` writes it: Go's JSON and a newline.
pub(super) fn encode<T: Serialize>(value: &T) -> Option<String> {
    let mut bytes = go_json::to_vec(value).ok()?;
    bytes.push(b'\n');
    String::from_utf8(bytes).ok()
}

fn probes(tried: &[TerminalShellProbe]) -> Vec<ShellProbe<'_>> {
    tried
        .iter()
        .map(|probe| ShellProbe {
            path: &probe.path,
            found: probe.found,
        })
        .collect()
}

/// A session frame in its browser shape, and whether it is the last (`translateFrame`).
pub(super) fn translate(frame: &Frame, attachment: &Attachment) -> (Option<String>, bool) {
    match frame {
        Frame::Started {
            session_id,
            shell,
            tried,
            custom,
            idle_timeout_ms,
        } => (
            encode(&Opened {
                kind: "started",
                session_id,
                attachment_id: &attachment.id,
                shell,
                tried: probes(tried),
                custom: *custom,
                idle_timeout_ms: *idle_timeout_ms,
                replay_truncated: None,
            }),
            false,
        ),
        Frame::Attached {
            session_id,
            shell,
            tried,
            custom,
            idle_timeout_ms,
            replay_truncated,
        } => (
            encode(&Opened {
                kind: "attached",
                session_id,
                attachment_id: &attachment.id,
                shell,
                tried: probes(tried),
                custom: *custom,
                idle_timeout_ms: *idle_timeout_ms,
                replay_truncated: Some(*replay_truncated),
            }),
            false,
        ),
        Frame::Output { data, .. } => (
            encode(&Stdout {
                kind: "stdout",
                data: base64::engine::general_purpose::STANDARD.encode(data),
            }),
            false,
        ),
        Frame::Exit {
            reason, exit_code, ..
        } => (
            encode(&Exit {
                kind: "exit",
                code: *exit_code,
                reason,
            }),
            true,
        ),
        Frame::Error {
            code,
            message,
            tried,
            ..
        } => (
            encode(&ErrorFrame {
                kind: FRAME_TYPE_ERROR,
                code,
                message,
                tried: probes(tried),
            }),
            true,
        ),
    }
}
