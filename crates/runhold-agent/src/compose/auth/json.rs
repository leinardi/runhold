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

//! The part of `encoding/json` that `json.Unmarshal` into `map[string]json.RawMessage` (and a
//! map of those, and a `string`) reaches, so the config is accepted and refused exactly where Go
//! accepts and refuses it.
//!
//! `serde_json` differs from Go on this input in ways an operator's file can reach: it refuses
//! invalid UTF-8 and lone surrogate escapes (Go reads each as U+FFFD), and it stops at 128 levels
//! of nesting (Go at 10,000). So the document is validated as Go's scanner does, iteratively, and
//! only then split into members. Map keys match exactly and a repeated key keeps its last value,
//! as a Go map does; a value is never decoded beyond the shape Go's types ask for.

use std::collections::BTreeMap;

/// `encoding/json`'s `maxNestingDepth`: the scanner refuses a document nested deeper.
const MAX_NESTING_DEPTH: usize = 10_000;

/// An object's members by unquoted key, the last of a repeated key winning, as a Go map keeps
/// them; each value is the raw bytes `json.RawMessage` would hold.
pub(super) type Members<'data> = BTreeMap<String, &'data [u8]>;

/// Go's `checkValid`: the whole input is exactly one JSON value, with only white space around it.
pub(super) fn valid(data: &[u8]) -> bool {
    Validator { data, pos: 0 }.run()
}

/// What `json.Unmarshal` into `map[string]json.RawMessage` makes of `raw`, a validated value: its
/// members, none for `null` (a nil map), or `None` for any other shape (an `UnmarshalTypeError`).
pub(super) fn object(raw: &[u8]) -> Option<Members<'_>> {
    members_where(raw, |_| true)
}

/// What `json.Unmarshal` into `map[string]map[string]json.RawMessage` makes of `raw`: as
/// [`object`], and `None` too when a member's value is neither an object nor `null`, even one a
/// later repeat of its key replaced, since Go keeps the type error and reports it at the end.
pub(super) fn object_of_objects(raw: &[u8]) -> Option<Members<'_>> {
    members_where(raw, |value| matches!(value.first(), Some(b'{' | b'n')))
}

fn members_where(raw: &[u8], fits: impl Fn(&[u8]) -> bool) -> Option<Members<'_>> {
    let mut reader = Reader { data: raw, pos: 0 };
    reader.skip_space();
    match reader.peek() {
        Some(b'{') => {
            let (members, typed) = reader.members(fits);
            typed.then_some(members)
        }
        Some(b'n') => Some(Members::new()),
        _ => None,
    }
}

/// What `json.Unmarshal` into a `string` makes of `raw`: `Some(true)` for a non-empty string,
/// `Some(false)` for an empty one or `null`, `None` for any other shape.
///
/// The string is never unquoted: every escape and every byte unquotes to at least one character,
/// so it is empty exactly when nothing stands between its quotes, and the credential it holds is
/// never copied out of the file's bytes.
pub(super) fn non_empty_string(raw: &[u8]) -> Option<bool> {
    match raw.first() {
        Some(b'"') => Some(raw.len() > 2),
        Some(b'n') => Some(false),
        _ => None,
    }
}

/// Go's `scanner`, for validity alone.
struct Validator<'data> {
    data: &'data [u8],
    pos: usize,
}

/// An open container, as Go's `parseState` stack records it.
#[derive(Clone, Copy)]
enum Container {
    Object,
    Array,
}

impl Validator<'_> {
    fn peek(&self) -> Option<u8> {
        self.data.get(self.pos).copied()
    }

    fn eat(&mut self, byte: u8) -> bool {
        if self.peek() == Some(byte) {
            self.pos += 1;
            true
        } else {
            false
        }
    }

    fn skip_space(&mut self) {
        while matches!(self.peek(), Some(b' ' | b'\t' | b'\r' | b'\n')) {
            self.pos += 1;
        }
    }

    fn run(&mut self) -> bool {
        let mut stack: Vec<Container> = Vec::new();
        loop {
            // A value starts here.
            self.skip_space();
            match self.peek() {
                Some(open @ (b'{' | b'[')) => {
                    if stack.len() >= MAX_NESTING_DEPTH {
                        return false;
                    }
                    self.pos += 1;
                    self.skip_space();
                    if open == b'{' {
                        stack.push(Container::Object);
                        if !self.eat(b'}') {
                            if !self.member_key() {
                                return false;
                            }
                            continue;
                        }
                        stack.pop();
                    } else {
                        stack.push(Container::Array);
                        if !self.eat(b']') {
                            continue;
                        }
                        stack.pop();
                    }
                }
                Some(b'"') => {
                    if !self.string() {
                        return false;
                    }
                }
                Some(b'-' | b'0'..=b'9') => {
                    if !self.number() {
                        return false;
                    }
                }
                Some(b't') => {
                    if !self.literal(b"true") {
                        return false;
                    }
                }
                Some(b'f') => {
                    if !self.literal(b"false") {
                        return false;
                    }
                }
                Some(b'n') => {
                    if !self.literal(b"null") {
                        return false;
                    }
                }
                _ => return false,
            }
            // A value ended: close containers until one expects another value.
            loop {
                self.skip_space();
                match stack.last() {
                    None => return self.pos == self.data.len(),
                    Some(Container::Object) => {
                        if self.eat(b',') {
                            self.skip_space();
                            if !self.member_key() {
                                return false;
                            }
                            break;
                        }
                        if !self.eat(b'}') {
                            return false;
                        }
                        stack.pop();
                    }
                    Some(Container::Array) => {
                        if self.eat(b',') {
                            break;
                        }
                        if !self.eat(b']') {
                            return false;
                        }
                        stack.pop();
                    }
                }
            }
        }
    }

    /// A member's key and its colon, from the key's opening quote.
    fn member_key(&mut self) -> bool {
        if self.peek() != Some(b'"') || !self.string() {
            return false;
        }
        self.skip_space();
        self.eat(b':')
    }

    /// A string from its opening quote: no byte below 0x20, only JSON's escapes; any other byte,
    /// invalid UTF-8 included, is taken.
    fn string(&mut self) -> bool {
        self.pos += 1;
        loop {
            match self.peek() {
                Some(b'"') => {
                    self.pos += 1;
                    return true;
                }
                Some(b'\\') => {
                    self.pos += 1;
                    match self.peek() {
                        Some(b'"' | b'\\' | b'/' | b'b' | b'f' | b'n' | b'r' | b't') => {
                            self.pos += 1;
                        }
                        Some(b'u') => {
                            self.pos += 1;
                            for _ in 0..4 {
                                if !self.peek().is_some_and(|byte| byte.is_ascii_hexdigit()) {
                                    return false;
                                }
                                self.pos += 1;
                            }
                        }
                        _ => return false,
                    }
                }
                Some(byte) if byte >= 0x20 => self.pos += 1,
                _ => return false,
            }
        }
    }

    /// `-? (0 | [1-9][0-9]*) (. [0-9]+)? ([eE] [+-]? [0-9]+)?`
    fn number(&mut self) -> bool {
        self.eat(b'-');
        match self.peek() {
            Some(b'0') => self.pos += 1,
            Some(b'1'..=b'9') => self.digits(),
            _ => return false,
        }
        if self.eat(b'.') {
            if !self.peek().is_some_and(|byte| byte.is_ascii_digit()) {
                return false;
            }
            self.digits();
        }
        if matches!(self.peek(), Some(b'e' | b'E')) {
            self.pos += 1;
            if matches!(self.peek(), Some(b'+' | b'-')) {
                self.pos += 1;
            }
            if !self.peek().is_some_and(|byte| byte.is_ascii_digit()) {
                return false;
            }
            self.digits();
        }
        true
    }

    fn digits(&mut self) {
        while self.peek().is_some_and(|byte| byte.is_ascii_digit()) {
            self.pos += 1;
        }
    }

    fn literal(&mut self, word: &[u8]) -> bool {
        if self.data.get(self.pos..self.pos + word.len()) == Some(word) {
            self.pos += word.len();
            true
        } else {
            false
        }
    }
}

/// A cursor over a value [`valid`] accepted, so it only has to find where things end.
struct Reader<'data> {
    data: &'data [u8],
    pos: usize,
}

impl<'data> Reader<'data> {
    fn peek(&self) -> Option<u8> {
        self.data.get(self.pos).copied()
    }

    fn skip_space(&mut self) {
        while matches!(self.peek(), Some(b' ' | b'\t' | b'\r' | b'\n')) {
            self.pos += 1;
        }
    }

    /// The members of the object at the cursor, and whether every value passed `fits`.
    fn members(&mut self, fits: impl Fn(&[u8]) -> bool) -> (Members<'data>, bool) {
        let mut members = BTreeMap::new();
        let mut typed = true;
        self.pos += 1;
        loop {
            self.skip_space();
            match self.peek() {
                Some(b'"') => {}
                // `}` (or the end, which a validated object never reaches first).
                _ => return (members, typed),
            }
            let key_start = self.pos;
            self.skip_string();
            let key = unquote(
                self.data
                    .get(key_start + 1..self.pos - 1)
                    .unwrap_or_default(),
            );
            self.skip_space();
            self.pos += 1; // the colon
            self.skip_space();
            let value_start = self.pos;
            self.skip_value();
            let value = self.data.get(value_start..self.pos).unwrap_or_default();
            typed &= fits(value);
            members.insert(key, value);
            self.skip_space();
            if self.peek() == Some(b',') {
                self.pos += 1;
            }
        }
    }

    fn skip_string(&mut self) {
        self.pos += 1;
        while let Some(byte) = self.peek() {
            self.pos += 1;
            match byte {
                b'"' => return,
                b'\\' => self.pos += 1,
                _ => {}
            }
        }
    }

    /// Past one value; containers by counting their brackets outside strings, which needs no
    /// recursion however deep they nest.
    fn skip_value(&mut self) {
        let mut depth = 0_usize;
        while let Some(byte) = self.peek() {
            match byte {
                b'"' => self.skip_string(),
                b'{' | b'[' => {
                    depth += 1;
                    self.pos += 1;
                }
                b'}' | b']' | b',' | b' ' | b'\t' | b'\r' | b'\n' if depth == 0 => return,
                b'}' | b']' => {
                    depth -= 1;
                    self.pos += 1;
                }
                _ => self.pos += 1,
            }
            if depth == 0 && matches!(byte, b'"' | b'}' | b']') {
                return;
            }
        }
    }
}

/// Go's `unquoteBytes` on the bytes between a validated string's quotes: escapes decoded, a
/// surrogate pair joined, a lone surrogate and every byte of invalid UTF-8 read as U+FFFD.
fn unquote(raw: &[u8]) -> String {
    let mut out = String::with_capacity(raw.len());
    let mut rest = raw;
    while !rest.is_empty() {
        let plain_len = rest
            .iter()
            .position(|&byte| byte == b'\\')
            .unwrap_or(rest.len());
        let (plain, escaped) = rest.split_at(plain_len);
        push_lossy(&mut out, plain);
        rest = escaped;
        let Some((&b'\\', after)) = rest.split_first() else {
            break;
        };
        let Some((&kind, after)) = after.split_first() else {
            break;
        };
        rest = after;
        match kind {
            b'b' => out.push('\u{08}'),
            b'f' => out.push('\u{0c}'),
            b'n' => out.push('\n'),
            b'r' => out.push('\r'),
            b't' => out.push('\t'),
            b'u' => {
                let first = hex4(rest);
                rest = rest.get(4..).unwrap_or_default();
                if (0xD800..0xE000).contains(&first) {
                    // utf16.DecodeRune: a high surrogate followed by an escaped low one is one
                    // character; otherwise this one is U+FFFD and what follows is read anew.
                    let second = rest
                        .strip_prefix(b"\\u")
                        .map(hex4)
                        .filter(|second| (0xDC00..0xE000).contains(second));
                    match second {
                        Some(low) if (0xD800..0xDC00).contains(&first) => {
                            let code = 0x1_0000 + ((first - 0xD800) << 10) + (low - 0xDC00);
                            out.push(char::from_u32(code).unwrap_or(char::REPLACEMENT_CHARACTER));
                            rest = rest.get(6..).unwrap_or_default();
                        }
                        Some(_) | None => out.push(char::REPLACEMENT_CHARACTER),
                    }
                } else {
                    out.push(char::from_u32(first).unwrap_or(char::REPLACEMENT_CHARACTER));
                }
            }
            // `"`, `\` and `/` stand for themselves; nothing else passes the validator.
            other => out.push(char::from(other)),
        }
    }
    out
}

/// Four hex digits the validator has already checked.
fn hex4(digits: &[u8]) -> u32 {
    digits.iter().take(4).fold(0, |code, &digit| {
        code * 16 + char::from(digit).to_digit(16).unwrap_or(0)
    })
}

/// Go's per-byte decoding: `utf8.DecodeRune` reads each byte of an invalid sequence as its own
/// U+FFFD, where `String::from_utf8_lossy` gives one per maximal invalid subpart.
fn push_lossy(out: &mut String, bytes: &[u8]) {
    for chunk in bytes.utf8_chunks() {
        out.push_str(chunk.valid());
        for _ in chunk.invalid() {
            out.push(char::REPLACEMENT_CHARACTER);
        }
    }
}
