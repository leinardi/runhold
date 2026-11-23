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

//! A JSON request body read as Go's handlers read one: `json.NewDecoder` over
//! `http.MaxBytesReader`, `DisallowUnknownFields`, one `Decode`, then `More()` (finding 119).
//!
//! The decoder scans the body as it arrives and stops at the first byte that settles the answer,
//! so the answer is a function of what arrived before the cap and how the read ended:
//!
//! - a byte Go's scanner refuses is `invalid_body`, whatever follows;
//! - a value that ends at the cap (`MaxBytesReader` hands over exactly the cap, then its error)
//!   is the route's too-large answer, and a body that ends or breaks first is `invalid_body`;
//! - after a whole value, `More()` looks for the next byte that is not white space: none before
//!   the end, the cap or a read error is success (so white space past the cap passes, as in Go),
//!   a `}` or `]` is success too, and anything else is trailing data.
//!
//! The value is then decoded into a struct of string fields as `encoding/json` decodes one: a key
//! matches its field exactly or, failing that, case-insensitively by Go's folding (`ſ` is an `s`,
//! the Kelvin sign a `k`); a later duplicate wins; `null` leaves a field as it is; an unknown key
//! or a value that is not a string is an error; a top-level `null` decodes to every field unset.
//! Strings decode as Go's `unquote` does: each byte of invalid UTF-8 and each unpaired surrogate
//! escape is a U+FFFD.

use axum::body::Body;
use bytes::BytesMut;
use http_body_util::BodyExt as _;
use tokio::time::{Instant, timeout_at};

#[cfg(test)]
pub(crate) mod tests;

/// Why a JSON body was refused.
#[derive(Debug, Clone, Copy, PartialEq, Eq, thiserror::Error)]
pub enum JsonBodyError {
    /// The value did not end within the cap (`*http.MaxBytesError`).
    #[error("http: request body too large")]
    TooLarge,
    /// Anything else `Decode` or `More()` refuses: bad syntax, an empty body, a body that ended
    /// or broke inside the value, trailing data, an unknown key or a value of the wrong type.
    #[error("invalid request body")]
    Invalid,
}

/// A body read by [`read_value`]: the value's bytes, and whether the connection must close after
/// the answer (the cap or the deadline was reached, as Go's server closes after either).
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Read<T> {
    /// The value, or why it was refused.
    pub value: Result<T, JsonBodyError>,
    /// The cap or the deadline ended the read.
    pub close: bool,
}

/// How a read of the body ended.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum End {
    /// The body ended (`io.EOF`).
    Eof,
    /// The cap was passed (`*http.MaxBytesError`).
    TooLarge,
    /// The deadline passed or the client broke the framing.
    Failed,
}

/// Reads the first JSON value of `body`, as Go's decoder over a `cap`-byte `MaxBytesReader`
/// reads it, within `deadline`, and returns its bytes once `More()` would accept what follows.
pub async fn read_value(body: Body, cap: usize, deadline: Instant) -> Read<Vec<u8>> {
    let (value, close, _blank) = read_first(body, cap, deadline).await;
    Read { value, close }
}

/// [`read_value`] for a route whose body is optional: a body that ends before any byte but white
/// space is `None`, Go's `io.EOF` from `Decode`, which such a route reads as "no options".
/// A body that breaks or passes the cap first is still refused, as Go's read error is.
pub async fn read_optional_value(
    body: Body,
    cap: usize,
    deadline: Instant,
) -> Read<Option<Vec<u8>>> {
    let (value, close, blank) = read_first(body, cap, deadline).await;
    let value = if blank { Ok(None) } else { value.map(Some) };
    Read { value, close }
}

/// Reads the first JSON value of `body` as a plain `json.NewDecoder(body).Decode` reads it, with no
/// cap and no `More()`: the bytes after the value are never looked at, so trailing data passes
/// (the images check's body). A body that holds no value, or one Go's scanner refuses, is
/// [`JsonBodyError::Invalid`].
pub async fn read_leading_value(body: Body, deadline: Instant) -> Read<Vec<u8>> {
    leading(body, deadline).await.0
}

/// [`read_leading_value`] for a route whose body is optional: a body that ends holding only white
/// space is `None`, Go's `io.EOF` from `Decode` (the job trigger's body).
pub async fn read_optional_leading_value(body: Body, deadline: Instant) -> Read<Option<Vec<u8>>> {
    let (read, blank) = leading(body, deadline).await;
    let value = if blank {
        Ok(None)
    } else {
        read.value.map(Some)
    };
    Read {
        value,
        close: read.close,
    }
}

/// The value [`read_leading_value`] reads, and whether the body ended holding only white space.
async fn leading(body: Body, deadline: Instant) -> (Read<Vec<u8>>, bool) {
    let mut body = std::pin::pin!(body);
    let mut read = BytesMut::new();
    let end = loop {
        let frame = match timeout_at(deadline, body.as_mut().frame()).await {
            Err(_elapsed) => break End::Failed,
            Ok(None) => break End::Eof,
            Ok(Some(Err(_))) => break End::Failed,
            Ok(Some(Ok(frame))) => frame,
        };
        let Ok(data) = frame.into_data() else {
            continue;
        };
        read.extend_from_slice(&data);
        match scan(&read) {
            Scan::Syntax => {
                let refused = Read {
                    value: Err(JsonBodyError::Invalid),
                    close: false,
                };
                return (refused, false);
            }
            Scan::Complete { end } => {
                let value = Read {
                    value: Ok(read.get(..end).unwrap_or(&read).to_vec()),
                    close: false,
                };
                return (value, false);
            }
            Scan::Partial { .. } => {}
        }
    };
    let blank = end == End::Eof && read.iter().all(|byte| is_space(*byte));
    let value = match scan(&read) {
        Scan::Partial {
            complete_at_eof: true,
        } if end == End::Eof => Ok(read.to_vec()),
        Scan::Complete { .. } | Scan::Partial { .. } | Scan::Syntax => Err(JsonBodyError::Invalid),
    };
    let read = Read {
        value,
        close: end != End::Eof,
    };
    (read, blank)
}

/// The value [`read_value`] reads, whether the connection must close, and whether the body ended
/// holding only white space.
async fn read_first(
    body: Body,
    cap: usize,
    deadline: Instant,
) -> (Result<Vec<u8>, JsonBodyError>, bool, bool) {
    let mut body = std::pin::pin!(body);
    let mut read = BytesMut::new();
    let end = loop {
        let frame = match timeout_at(deadline, body.as_mut().frame()).await {
            Err(_elapsed) => break End::Failed,
            Ok(None) => break End::Eof,
            Ok(Some(Err(_))) => break End::Failed,
            Ok(Some(Ok(frame))) => frame,
        };
        let Ok(data) = frame.into_data() else {
            continue;
        };
        let room = cap + 1 - read.len();
        read.extend_from_slice(data.get(..room).unwrap_or(&data));
        if read.len() > cap {
            read.truncate(cap);
            break End::TooLarge;
        }
        if let Some(value) = decide(&read, None) {
            return (value.map(<[u8]>::to_vec), false, false);
        }
    };
    let blank = end == End::Eof && read.iter().all(|byte| is_space(*byte));
    let value = decide(&read, Some(end)).unwrap_or(Err(JsonBodyError::Invalid));
    (value.map(<[u8]>::to_vec), end != End::Eof, blank)
}

/// The answer the bytes read so far settle, given how the read ended (`None`: more may come);
/// `None` when the decoder would read on.
fn decide(read: &[u8], end: Option<End>) -> Option<Result<&[u8], JsonBodyError>> {
    match scan(read) {
        Scan::Syntax => Some(Err(JsonBodyError::Invalid)),
        Scan::Partial { complete_at_eof } => match end? {
            End::Eof if complete_at_eof => Some(Ok(read)),
            End::Eof | End::Failed => Some(Err(JsonBodyError::Invalid)),
            End::TooLarge => Some(Err(JsonBodyError::TooLarge)),
        },
        Scan::Complete { end: value_end } => {
            let value = read.get(..value_end).unwrap_or(read);
            let next = read
                .get(value_end..)
                .unwrap_or_default()
                .iter()
                .find(|byte| !is_space(**byte));
            match next {
                Some(b'}' | b']') => Some(Ok(value)),
                Some(_) => Some(Err(JsonBodyError::Invalid)),
                None => end.map(|_| Ok(value)),
            }
        }
    }
}

/// Where the scan of the first value stopped.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Scan {
    /// The value ends before `end`, and the decoder has it whole.
    Complete { end: usize },
    /// The bytes end before the value does; `complete_at_eof` when the end of the body would
    /// end it (a top-level scalar that a following byte could still extend or refuse).
    Partial { complete_at_eof: bool },
    /// A byte Go's scanner refuses.
    Syntax,
}

/// The white space of Go's scanner (`isSpace`).
const fn is_space(byte: u8) -> bool {
    matches!(byte, b' ' | b'\t' | b'\r' | b'\n')
}

/// What the scanner expects next.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Expect {
    Value,
    ValueOrArrayEnd,
    KeyOrObjectEnd,
    Key,
    Colon,
    CommaOrEnd,
}

/// How far a string, number or literal reached.
#[derive(Clone, Copy)]
enum Token {
    /// It ends before this offset.
    Ends(usize),
    /// The bytes end inside it; `whole` when what was read is already a whole token.
    Cut { whole: bool },
    /// A byte that cannot continue it.
    Bad,
}

/// Scans the first JSON value of `input` with the rules of Go's `encoding/json` scanner.
fn scan(input: &[u8]) -> Scan {
    let mut scanner = Scanner {
        input,
        stack: Vec::new(),
        expect: Expect::Value,
        index: 0,
    };
    loop {
        while input.get(scanner.index).copied().is_some_and(is_space) {
            scanner.index += 1;
        }
        let Some(&byte) = input.get(scanner.index) else {
            return Scan::Partial {
                complete_at_eof: false,
            };
        };
        if let Step::Done(scan) = scanner.step(byte) {
            return scan;
        }
    }
}

/// What one step of the scan did.
enum Step {
    /// It consumed a token; scan on.
    Next,
    /// The scan ended.
    Done(Scan),
}

/// The scanner's state between steps: the open containers, what comes next, and where.
struct Scanner<'input> {
    input: &'input [u8],
    stack: Vec<u8>,
    expect: Expect,
    index: usize,
}

impl Scanner<'_> {
    /// Reads the token starting with `byte`, at `index` past any white space.
    fn step(&mut self, byte: u8) -> Step {
        let (input, index) = (self.input, self.index);
        match self.expect {
            Expect::ValueOrArrayEnd if byte == b']' => self.close(),
            Expect::KeyOrObjectEnd if byte == b'}' => self.close(),
            Expect::Value | Expect::ValueOrArrayEnd => match byte {
                b'{' => self.open(byte, Expect::KeyOrObjectEnd),
                b'[' => self.open(byte, Expect::ValueOrArrayEnd),
                b'"' => self.scalar(string(input, index)),
                b'-' | b'0'..=b'9' => self.scalar(number(input, index)),
                b't' => self.scalar(literal(input, index, b"true")),
                b'f' => self.scalar(literal(input, index, b"false")),
                b'n' => self.scalar(literal(input, index, b"null")),
                _ => Step::Done(Scan::Syntax),
            },
            Expect::KeyOrObjectEnd | Expect::Key if byte != b'"' => Step::Done(Scan::Syntax),
            Expect::KeyOrObjectEnd | Expect::Key => match string(input, index) {
                Token::Ends(end) => {
                    self.index = end;
                    self.expect = Expect::Colon;
                    Step::Next
                }
                Token::Cut { .. } => Step::Done(Scan::Partial {
                    complete_at_eof: false,
                }),
                Token::Bad => Step::Done(Scan::Syntax),
            },
            Expect::Colon if byte == b':' => {
                self.expect = Expect::Value;
                self.index += 1;
                Step::Next
            }
            Expect::Colon => Step::Done(Scan::Syntax),
            Expect::CommaOrEnd => match (byte, self.stack.last().copied()) {
                (b',', Some(b'{')) => {
                    self.expect = Expect::Key;
                    self.index += 1;
                    Step::Next
                }
                (b',', _) => {
                    self.expect = Expect::Value;
                    self.index += 1;
                    Step::Next
                }
                (b'}', Some(b'{')) | (b']', Some(b'[')) => self.close(),
                _ => Step::Done(Scan::Syntax),
            },
        }
    }

    /// Opens an object or an array.
    fn open(&mut self, byte: u8, expect: Expect) -> Step {
        self.stack.push(byte);
        self.expect = expect;
        self.index += 1;
        Step::Next
    }

    /// Closes the innermost container; the value is complete when it was the outermost.
    fn close(&mut self) -> Step {
        self.stack.pop();
        if self.stack.is_empty() {
            return Step::Done(Scan::Complete {
                end: self.index + 1,
            });
        }
        self.expect = Expect::CommaOrEnd;
        self.index += 1;
        Step::Next
    }

    /// Moves past a string, number or literal in value position.
    fn scalar(&mut self, token: Token) -> Step {
        match token {
            Token::Bad => Step::Done(Scan::Syntax),
            Token::Cut { whole } => Step::Done(Scan::Partial {
                complete_at_eof: whole && self.stack.is_empty(),
            }),
            // A top-level scalar ends at the next byte, which must be white space.
            Token::Ends(end) if self.stack.is_empty() => Step::Done(match self.input.get(end) {
                None => Scan::Partial {
                    complete_at_eof: true,
                },
                Some(&next) if is_space(next) => Scan::Complete { end },
                Some(_) => Scan::Syntax,
            }),
            Token::Ends(end) => {
                self.index = end;
                self.expect = Expect::CommaOrEnd;
                Step::Next
            }
        }
    }
}

/// A string from its opening quote at `start`.
fn string(input: &[u8], start: usize) -> Token {
    let mut index = start + 1;
    loop {
        let Some(&byte) = input.get(index) else {
            return Token::Cut { whole: false };
        };
        match byte {
            b'"' => return Token::Ends(index + 1),
            b'\\' => {
                let Some(&escape) = input.get(index + 1) else {
                    return Token::Cut { whole: false };
                };
                match escape {
                    b'"' | b'\\' | b'/' | b'b' | b'f' | b'n' | b'r' | b't' => index += 2,
                    b'u' => {
                        for offset in 2..6 {
                            match input.get(index + offset) {
                                None => return Token::Cut { whole: false },
                                Some(digit) if digit.is_ascii_hexdigit() => {}
                                Some(_) => return Token::Bad,
                            }
                        }
                        index += 6;
                    }
                    _ => return Token::Bad,
                }
            }
            control if control < 0x20 => return Token::Bad,
            _ => index += 1,
        }
    }
}

/// A number from its first byte at `start`: `-`? (`0` | [1-9][0-9]*) (`.`[0-9]+)?
/// ([eE][+-]?[0-9]+)?, ending at the first byte that cannot extend it.
fn number(input: &[u8], start: usize) -> Token {
    let digits = |from: usize| {
        let mut index = from;
        while input.get(index).is_some_and(u8::is_ascii_digit) {
            index += 1;
        }
        index
    };
    let mut index = start;
    if input.get(index) == Some(&b'-') {
        index += 1;
    }
    match input.get(index) {
        None => return Token::Cut { whole: false },
        Some(b'0') => index += 1,
        Some(b'1'..=b'9') => index = digits(index + 1),
        Some(_) => return Token::Bad,
    }
    if input.get(index) == Some(&b'.') {
        index += 1;
        match input.get(index) {
            None => return Token::Cut { whole: false },
            Some(digit) if digit.is_ascii_digit() => index = digits(index),
            Some(_) => return Token::Bad,
        }
    }
    if matches!(input.get(index), Some(b'e' | b'E')) {
        index += 1;
        if matches!(input.get(index), Some(b'+' | b'-')) {
            index += 1;
        }
        match input.get(index) {
            None => return Token::Cut { whole: false },
            Some(digit) if digit.is_ascii_digit() => index = digits(index),
            Some(_) => return Token::Bad,
        }
    }
    if index == input.len() {
        Token::Cut { whole: true }
    } else {
        Token::Ends(index)
    }
}

/// `word` from `start`.
fn literal(input: &[u8], start: usize, word: &[u8]) -> Token {
    for (offset, expected) in word.iter().enumerate() {
        match input.get(start + offset) {
            None => return Token::Cut { whole: false },
            Some(byte) if byte == expected => {}
            Some(_) => return Token::Bad,
        }
    }
    let end = start + word.len();
    if end == input.len() {
        Token::Cut { whole: true }
    } else {
        Token::Ends(end)
    }
}

/// Whether `message` is exactly one JSON value, white space around it allowed: the check
/// `json.Unmarshal` makes before it decodes anything (`checkValid`).
#[must_use]
pub fn is_single_value(message: &[u8]) -> bool {
    match scan(message) {
        Scan::Complete { end } => message
            .get(end..)
            .unwrap_or_default()
            .iter()
            .all(|byte| is_space(*byte)),
        Scan::Partial { complete_at_eof } => complete_at_eof,
        Scan::Syntax => false,
    }
}

/// Decodes `value`, a whole JSON value [`read_value`] returned, into the string fields named
/// `fields`, as `encoding/json` with `DisallowUnknownFields` decodes it into a struct of string
/// fields: each entry is the field's last string, or `None` when it had none.
///
/// # Errors
///
/// [`JsonBodyError::Invalid`] for an unknown key, a value that is not a string or `null`, or a
/// top-level value that is not an object or `null`.
pub fn decode_strings<const N: usize>(
    value: &[u8],
    fields: [&str; N],
) -> Result<[Option<String>; N], JsonBodyError> {
    let mut decoded: [Option<String>; N] = std::array::from_fn(|_| None);
    let mut cursor = Cursor::new(value);
    cursor.skip_space();
    match cursor.peek() {
        Some(b'n') => return Ok(decoded),
        Some(b'{') => cursor.index += 1,
        _ => return Err(JsonBodyError::Invalid),
    }
    cursor.skip_space();
    if cursor.peek() == Some(b'}') {
        return Ok(decoded);
    }
    loop {
        cursor.skip_space();
        let key = cursor.string()?;
        let slot = field(&key, &fields).ok_or(JsonBodyError::Invalid)?;
        // The colon the scan saw.
        cursor.skip_space();
        cursor.index += 1;
        cursor.skip_space();
        match cursor.peek() {
            Some(b'"') => {
                let text = cursor.string()?;
                if let Some(entry) = decoded.get_mut(slot) {
                    *entry = Some(text);
                }
            }
            Some(b'n') => cursor.index += 4,
            _ => return Err(JsonBodyError::Invalid),
        }
        cursor.skip_space();
        match cursor.peek() {
            Some(b',') => cursor.index += 1,
            Some(b'}') => return Ok(decoded),
            _ => return Err(JsonBodyError::Invalid),
        }
    }
}

/// One field's value, as a struct field of a scalar type receives it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Scalar {
    /// A string, decoded as Go's `unquote` decodes it.
    String(String),
    /// `true` or `false`.
    Bool(bool),
    /// A number, as its literal.
    Number(String),
}

/// A field's value as [`decode_fields`] meets it.
enum FieldValue {
    /// `null`, which leaves the field as it was.
    Null,
    /// A scalar, admitted or not by the field's kind.
    Scalar(Scalar),
    /// An object or an array, which no scalar field takes.
    Composite,
}

/// What a decode does with a key that names no field.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum UnknownFields {
    /// Refuse the body (`DisallowUnknownFields`).
    Refuse,
    /// Skip the value, as a plain `Decode` does.
    Skip,
}

/// What a field of a decoded struct may hold (its Go type, for the scalar kinds Runhold's bodies
/// use): a value of another JSON type is `encoding/json`'s `UnmarshalTypeError`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Kind {
    /// A `string` (or `*string`) field.
    String,
    /// A `bool` (or `*bool`) field.
    Bool,
    /// An integer (`int`, `*int`) field: the literal must be an integer in `i64`'s range.
    Int,
}

impl Kind {
    fn admits(self, value: &Scalar) -> bool {
        match (self, value) {
            (Self::String, Scalar::String(_)) | (Self::Bool, Scalar::Bool(_)) => true,
            (Self::Int, Scalar::Number(literal)) => literal.parse::<i64>().is_ok(),
            (Self::String | Self::Bool | Self::Int, _) => false,
        }
    }
}

/// Decodes `value`, a whole JSON value [`read_value`] returned, into a struct of scalar fields,
/// as `encoding/json` decodes one: each field is named with its kind, and each entry is the
/// field's last value, or `None` when it had none. A key matches as [`decode_strings`] says; a
/// `null` leaves the field as it was; a key naming no field is refused or skipped as `unknown`
/// says. Go goes on past a value of the wrong type and fails the decode at its end, so any such
/// value refuses the body.
///
/// # Errors
///
/// [`JsonBodyError::Invalid`] for a refused unknown key, a value of the wrong type, or a
/// top-level value that is not an object or `null`.
pub fn decode_fields<const N: usize>(
    value: &[u8],
    fields: [(&str, Kind); N],
    unknown: UnknownFields,
) -> Result<[Option<Scalar>; N], JsonBodyError> {
    let mut decoded: [Option<Scalar>; N] = std::array::from_fn(|_| None);
    let names: [&str; N] = fields.map(|(name, _)| name);
    let mut cursor = Cursor::new(value);
    cursor.skip_space();
    match cursor.peek() {
        Some(b'n') => return Ok(decoded),
        Some(b'{') => cursor.index += 1,
        _ => return Err(JsonBodyError::Invalid),
    }
    cursor.skip_space();
    if cursor.peek() == Some(b'}') {
        return Ok(decoded);
    }
    let mut mistyped = false;
    loop {
        cursor.skip_space();
        let key = cursor.string()?;
        // The colon the scan saw.
        cursor.skip_space();
        cursor.index += 1;
        cursor.skip_space();
        match field(&key, &names) {
            None if unknown == UnknownFields::Refuse => return Err(JsonBodyError::Invalid),
            None => cursor.skip_value()?,
            Some(slot) => match cursor.field_value()? {
                FieldValue::Null => {}
                FieldValue::Scalar(scalar) => {
                    let admitted = fields
                        .get(slot)
                        .is_some_and(|(_, kind)| kind.admits(&scalar));
                    match decoded.get_mut(slot) {
                        Some(entry) if admitted => *entry = Some(scalar),
                        _ => mistyped = true,
                    }
                }
                FieldValue::Composite => mistyped = true,
            },
        }
        cursor.skip_space();
        match cursor.peek() {
            Some(b',') => cursor.index += 1,
            Some(b'}') if mistyped => return Err(JsonBodyError::Invalid),
            Some(b'}') => return Ok(decoded),
            _ => return Err(JsonBodyError::Invalid),
        }
    }
}

/// The field `key` names: an exact match first, then Go's folded match.
pub(crate) fn field(key: &str, fields: &[&str]) -> Option<usize> {
    fields.iter().position(|name| *name == key).or_else(|| {
        let folded = fold(key);
        fields.iter().position(|name| fold(name) == folded)
    })
}

/// Go's `foldName` for a key compared with an ASCII field name: ASCII letters upper-cased, and
/// the two non-ASCII runes whose fold orbit holds an ASCII letter (`ſ`, the Kelvin sign) folded
/// to it; any other rune folds to a non-ASCII rune, which no ASCII name holds.
fn fold(key: &str) -> String {
    key.chars()
        .map(|rune| match rune {
            '\u{17F}' => 'S',
            '\u{212A}' => 'K',
            other => other.to_ascii_uppercase(),
        })
        .collect()
}

/// A read position in a value the scan has already accepted.
pub(crate) struct Cursor<'input> {
    input: &'input [u8],
    index: usize,
}

impl<'input> Cursor<'input> {
    /// A cursor at the start of `input`, which [`is_single_value`] or [`read_value`] accepted.
    pub(crate) const fn new(input: &'input [u8]) -> Self {
        Self { input, index: 0 }
    }

    pub(crate) fn peek(&self) -> Option<u8> {
        self.input.get(self.index).copied()
    }

    /// Steps past `count` bytes the caller has seen (a brace, a colon, a `null`).
    pub(crate) const fn advance(&mut self, count: usize) {
        self.index += count;
    }

    /// Steps past the value at the cursor, whatever it is.
    pub(crate) fn skip_value(&mut self) -> Result<(), JsonBodyError> {
        self.skip_space();
        match self.peek() {
            Some(b'"') => self.string().map(drop),
            Some(b'{' | b'[') => {
                let mut depth = 0_usize;
                loop {
                    match self.peek().ok_or(JsonBodyError::Invalid)? {
                        b'"' => {
                            self.string()?;
                            continue;
                        }
                        b'{' | b'[' => depth += 1,
                        b'}' | b']' => {
                            depth -= 1;
                            if depth == 0 {
                                self.index += 1;
                                return Ok(());
                            }
                        }
                        _ => {}
                    }
                    self.index += 1;
                }
            }
            Some(_) => {
                while self
                    .peek()
                    .is_some_and(|byte| !is_space(byte) && !matches!(byte, b',' | b'}' | b']'))
                {
                    self.index += 1;
                }
                Ok(())
            }
            None => Err(JsonBodyError::Invalid),
        }
    }

    /// The value at the cursor, as a field of a scalar type sees it; an object or an array is
    /// stepped past.
    fn field_value(&mut self) -> Result<FieldValue, JsonBodyError> {
        let start = self.index;
        match self.peek() {
            Some(b'"') => self
                .string()
                .map(|text| FieldValue::Scalar(Scalar::String(text))),
            Some(b'n') => {
                self.index += 4;
                Ok(FieldValue::Null)
            }
            Some(b't') => {
                self.index += 4;
                Ok(FieldValue::Scalar(Scalar::Bool(true)))
            }
            Some(b'f') => {
                self.index += 5;
                Ok(FieldValue::Scalar(Scalar::Bool(false)))
            }
            Some(b'{' | b'[') => self.skip_value().map(|()| FieldValue::Composite),
            Some(_) => {
                self.skip_value()?;
                let literal = self.input.get(start..self.index).unwrap_or_default();
                Ok(FieldValue::Scalar(Scalar::Number(
                    String::from_utf8_lossy(literal).into_owned(),
                )))
            }
            None => Err(JsonBodyError::Invalid),
        }
    }

    pub(crate) fn skip_space(&mut self) {
        while self.peek().is_some_and(is_space) {
            self.index += 1;
        }
    }

    /// The string at the cursor, decoded as Go's `unquote` decodes it.
    pub(crate) fn string(&mut self) -> Result<String, JsonBodyError> {
        if self.peek() != Some(b'"') {
            return Err(JsonBodyError::Invalid);
        }
        self.index += 1;
        let mut text = String::new();
        loop {
            let byte = self.peek().ok_or(JsonBodyError::Invalid)?;
            match byte {
                b'"' => {
                    self.index += 1;
                    return Ok(text);
                }
                b'\\' => {
                    let escape = self
                        .input
                        .get(self.index + 1)
                        .copied()
                        .ok_or(JsonBodyError::Invalid)?;
                    self.index += 2;
                    match escape {
                        b'b' => text.push('\u{8}'),
                        b'f' => text.push('\u{c}'),
                        b'n' => text.push('\n'),
                        b'r' => text.push('\r'),
                        b't' => text.push('\t'),
                        b'u' => {
                            let unit = self.hex4().ok_or(JsonBodyError::Invalid)?;
                            text.push(self.escaped_rune(unit));
                        }
                        other => text.push(char::from(other)),
                    }
                }
                ascii if ascii.is_ascii() => {
                    text.push(char::from(ascii));
                    self.index += 1;
                }
                _ => {
                    let rest = self.input.get(self.index..).unwrap_or_default();
                    let head = rest.get(..4).unwrap_or(rest);
                    let valid = match std::str::from_utf8(head) {
                        Ok(text) => text,
                        Err(error) => head
                            .get(..error.valid_up_to())
                            .and_then(|valid| std::str::from_utf8(valid).ok())
                            .unwrap_or_default(),
                    };
                    if let Some(rune) = valid.chars().next() {
                        text.push(rune);
                        self.index += rune.len_utf8();
                    } else {
                        text.push(char::REPLACEMENT_CHARACTER);
                        self.index += 1;
                    }
                }
            }
        }
    }

    /// The four hex digits after a `\u`, which the scan has checked.
    fn hex4(&mut self) -> Option<u16> {
        let digits = self.input.get(self.index..self.index + 4)?;
        let text = std::str::from_utf8(digits).ok()?;
        let unit = u16::from_str_radix(text, 16).ok()?;
        self.index += 4;
        Some(unit)
    }

    /// The rune of a `\u` escape: a surrogate pair when a low surrogate escape follows a high
    /// one, consuming both; any other surrogate a U+FFFD, leaving what follows (`unquoteBytes`).
    fn escaped_rune(&mut self, unit: u16) -> char {
        if !(0xD800..0xE000).contains(&unit) {
            return char::from_u32(u32::from(unit)).unwrap_or(char::REPLACEMENT_CHARACTER);
        }
        if (0xD800..0xDC00).contains(&unit)
            && self.input.get(self.index..self.index + 2) == Some(b"\\u")
        {
            let saved = self.index;
            self.index += 2;
            if let Some(low) = self.hex4()
                && (0xDC00..0xE000).contains(&low)
            {
                let rune = 0x10000 + ((u32::from(unit) - 0xD800) << 10) + (u32::from(low) - 0xDC00);
                return char::from_u32(rune).unwrap_or(char::REPLACEMENT_CHARACTER);
            }
            self.index = saved;
        }
        char::REPLACEMENT_CHARACTER
    }
}
