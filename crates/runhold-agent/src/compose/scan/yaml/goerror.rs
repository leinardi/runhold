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

//! libyaml's reader, and yaml.v3's error texts for what granit refuses.
//!
//! yaml.v3 (`decode.go`, `parser.fail`) prints `yaml: line N: <problem>`, where `N` is libyaml's
//! context mark (the collection or scalar being read) when that is past the first line, else its
//! problem mark; a parser error prints the 0-based line, a scanner error the 1-based one, and a
//! line of 0 is not printed. The context comes from the collections still open in the tree.

use granit_parser::{ErrorKind, ScanError, Span};

use super::prepass::PrePass;
use super::{ErrorContext, Located, OpenCollection, Repair, YamlError, byte_of};

/// A reader error: libyaml gives it no mark, so it has no line.
pub(super) fn plain(problem: &str) -> YamlError {
    YamlError(format!("yaml: {problem}"))
}

/// A parser error at these 0-based lines.
pub(super) fn parser(problem: &str, context_line0: usize, problem_line0: usize) -> YamlError {
    located(problem, false, context_line0, problem_line0)
}

/// A scanner error at these 0-based lines.
pub(super) fn scanner(problem: &str, context_line0: usize, problem_line0: usize) -> YamlError {
    located(problem, true, context_line0, problem_line0)
}

fn located(problem: &str, scanner: bool, context_line0: usize, problem_line0: usize) -> YamlError {
    let line = if context_line0 == 0 {
        problem_line0
    } else {
        context_line0
    };
    if line == 0 {
        return plain(problem);
    }
    let printed = if scanner { line + 1 } else { line };
    YamlError(format!("yaml: line {printed}: {problem}"))
}

/// libyaml's reader (`yaml_parser_update_buffer`): UTF-16 when the input starts with its byte
/// order mark, else UTF-8; each character checked against YAML's printable set, the first failure
/// reported; and NEL read as the line break it is to YAML 1.1 (libyaml's `read_line` makes it a
/// `\n`, which granit, a YAML 1.2 parser, would otherwise read as text).
///
/// libyaml decodes in 512-byte chunks as the scanner asks for them, so a syntax error more than
/// a chunk before a bad byte is reported first there; here the bad byte always wins.
pub(super) fn decode(source: &[u8]) -> Result<String, YamlError> {
    let characters = match source {
        [0xFF, 0xFE, rest @ ..] => utf16(rest, true)?,
        [0xFE, 0xFF, rest @ ..] => utf16(rest, false)?,
        _ => utf8(source)?,
    };
    let mut text = String::with_capacity(characters.len());
    for value in characters {
        let printable = matches!(value, 0x09 | 0x0A | 0x0D | 0x20..=0x7E | 0x85)
            || (0xA0..=0xD7FF).contains(&value)
            || (0xE000..=0xFFFD).contains(&value)
            || (0x1_0000..=0x10_FFFF).contains(&value);
        if !printable {
            return Err(plain("control characters are not allowed"));
        }
        let character = if value == 0x85 {
            '\n'
        } else {
            char::from_u32(value).ok_or_else(|| plain("invalid Unicode character"))?
        };
        text.push(character);
    }
    Ok(text)
}

fn utf8(source: &[u8]) -> Result<Vec<u32>, YamlError> {
    let mut characters = Vec::with_capacity(source.len());
    let mut index = 0;
    while let Some(&octet) = source.get(index) {
        let width = match octet {
            _ if octet & 0x80 == 0x00 => 1,
            _ if octet & 0xE0 == 0xC0 => 2,
            _ if octet & 0xF0 == 0xE0 => 3,
            _ if octet & 0xF8 == 0xF0 => 4,
            _ => return Err(plain("invalid leading UTF-8 octet")),
        };
        if width > source.len() - index {
            return Err(plain("incomplete UTF-8 octet sequence"));
        }
        let mut value = u32::from(match width {
            1 => octet & 0x7F,
            2 => octet & 0x1F,
            3 => octet & 0x0F,
            _ => octet & 0x07,
        });
        for offset in 1..width {
            let trailing = source.get(index + offset).copied().unwrap_or_default();
            if trailing & 0xC0 != 0x80 {
                return Err(plain("invalid trailing UTF-8 octet"));
            }
            value = (value << 6) + u32::from(trailing & 0x3F);
        }
        let shortest = match width {
            1 => true,
            2 => value >= 0x80,
            3 => value >= 0x800,
            _ => value >= 0x1_0000,
        };
        if !shortest {
            return Err(plain("invalid length of a UTF-8 sequence"));
        }
        if (0xD800..=0xDFFF).contains(&value) || value > 0x10_FFFF {
            return Err(plain("invalid Unicode character"));
        }
        characters.push(value);
        index += width;
    }
    Ok(characters)
}

fn utf16(source: &[u8], little_endian: bool) -> Result<Vec<u32>, YamlError> {
    let unit = |pair: &[u8]| -> u32 {
        let (low, high) = match pair {
            [first, second] if little_endian => (*first, *second),
            [first, second] => (*second, *first),
            _ => (0, 0),
        };
        u32::from(low) | (u32::from(high) << 8)
    };
    let mut characters = Vec::with_capacity(source.len() / 2);
    let mut index = 0;
    while index < source.len() {
        let Some(first) = source.get(index..index + 2) else {
            return Err(plain("incomplete UTF-16 character"));
        };
        let value = unit(first);
        if value & 0xFC00 == 0xDC00 {
            return Err(plain("unexpected low surrogate area"));
        }
        if value & 0xFC00 == 0xD800 {
            let Some(second) = source.get(index + 2..index + 4) else {
                return Err(plain("incomplete UTF-16 surrogate pair"));
            };
            let low = unit(second);
            if low & 0xFC00 != 0xDC00 {
                return Err(plain("expected low surrogate area"));
            }
            characters.push(0x1_0000 + ((value & 0x3FF) << 10) + (low & 0x3FF));
            index += 4;
        } else {
            characters.push(value);
            index += 2;
        }
    }
    Ok(characters)
}

/// libyaml decodes each `\u`/`\U` escape on its own and refuses a surrogate, where granit joins a
/// JSON-style surrogate pair into one character.
pub(super) fn check_unicode_escapes(text: &str, span: &Span) -> Result<(), Located> {
    let Some(source) = span.slice(text) else {
        return Ok(());
    };
    let mut chars = source.chars();
    while let Some(character) = chars.next() {
        if character != '\\' {
            continue;
        }
        let digits = match chars.next() {
            Some('u') => 4,
            Some('U') => 8,
            _ => continue,
        };
        let hex: String = chars.by_ref().take(digits).collect();
        let Ok(value) = u32::from_str_radix(&hex, 16) else {
            continue;
        };
        if (0xD800..=0xDFFF).contains(&value) || value > 0x10_FFFF {
            let line0 = span.start.line().saturating_sub(1);
            return Err(Located {
                index: span.start.index(),
                error: scanner("found invalid Unicode character escape code", line0, line0),
            });
        }
    }
    Ok(())
}

/// Whether yaml.v3 meets `error`, which granit raised after the root node was complete. libyaml
/// reads exactly one more token to end the document, so only its scanner failing on that token
/// counts; any later refusal, and any parser refusal, is never reached.
pub(super) fn reads_past_root(error: &ScanError, pre: &PrePass) -> bool {
    let scanning = scanner_problem(error.kind()).is_some()
        || matches!(
            error.kind(),
            ErrorKind::UnclosedQuotedScalar
                | ErrorKind::DocumentIndicatorInQuotedScalar
                | ErrorKind::InvalidQuotedScalarIndent
                | ErrorKind::InvalidTrailingSingleQuotedScalar
                | ErrorKind::InvalidTrailingDoubleQuotedScalar
        );
    scanning
        && pre
            .after_root
            .is_none_or(|next| error.marker().index() <= next)
}

/// The error libyaml reports when granit's parser fails at `error`: its scanner's failure later
/// on the same line, when there is one. libyaml's scanner resolves a possible simple key (up to
/// its `:` on that line) before the parser gets the key's token; granit's hands it over first.
pub(super) fn scanner_first(error: ScanError, scan_error: Option<&ScanError>) -> ScanError {
    match scan_error {
        Some(scan)
            if scanner_problem(error.kind()).is_none()
                && scanner_problem(scan.kind()).is_some()
                && scan.marker().line() == error.marker().line()
                && scan.marker().index() > error.marker().index() =>
        {
            scan.clone()
        }
        _ => error,
    }
}

/// The repair that lets granit read on where libyaml does, if `error` is one.
#[expect(
    clippy::wildcard_enum_match_arm,
    reason = "granit's ErrorKind is non_exhaustive; only these two kinds have a repair"
)]
pub(super) fn repair(error: &ScanError, pre: &PrePass, text: &str) -> Option<Repair> {
    match error.kind() {
        ErrorKind::CommentNotSeparated => Some(Repair::SeparateComment(
            error
                .marker()
                .byte_offset()
                .unwrap_or_else(|| byte_of(text, error.marker().index())),
        )),
        ErrorKind::InvalidQuotedScalarIndent => match quoted_scalar(text, pre.last_end) {
            Some(Quoted::Closes { start, end }) => {
                let column = text.get(..start).map_or(0, |before| {
                    before.chars().rev().take_while(|&ch| ch != '\n').count()
                });
                let line_starts = text
                    .get(start..end)
                    .unwrap_or_default()
                    .match_indices('\n')
                    .map(|(offset, _)| start + offset + 1)
                    .collect();
                Some(Repair::Indent {
                    line_starts,
                    width: column + 1,
                })
            }
            Some(Quoted::Refused(_)) | None => None,
        },
        _ => None,
    }
}

/// yaml.v3's text for a scanner error granit and libyaml agree on, if `error` is one.
pub(super) fn scanner_text(error: &ScanError, text: &str) -> Option<YamlError> {
    let marker = error.marker();
    if matches!(
        error.kind(),
        ErrorKind::UnclosedQuotedScalar | ErrorKind::DocumentIndicatorInQuotedScalar
    ) {
        // granit marks the opening quote, libyaml the line it stops on.
        return match quoted_scalar(text, byte_of(text, marker.index())) {
            Some(Quoted::Refused(refusal)) => Some(refusal),
            Some(Quoted::Closes { .. }) | None => None,
        };
    }
    let line0 = marker.line().saturating_sub(1);
    scanner_problem(error.kind()).map(|problem| scanner(problem, line0, line0))
}

/// The libyaml problem of a scanner error granit and libyaml agree on, if `kind` is one.
#[expect(
    clippy::wildcard_enum_match_arm,
    reason = "granit's ErrorKind is non_exhaustive; every other kind is not a scanner error both \
              parsers make"
)]
fn scanner_problem(kind: &ErrorKind) -> Option<&'static str> {
    Some(match kind {
        ErrorKind::MappingValueNotAllowed => "mapping values are not allowed in this context",
        ErrorKind::BlockSequenceEntryNotAllowed => {
            "block sequence entries are not allowed in this context"
        }
        ErrorKind::UnexpectedCharacter { .. }
        | ErrorKind::TabInBlockIndentation
        | ErrorKind::TabInIndentation
        | ErrorKind::TabNotAllowed => "found character that cannot start any token",
        ErrorKind::SimpleKeyExpected => "could not find expected ':'",
        ErrorKind::UnknownQuotedScalarEscape => "found unknown escape character",
        ErrorKind::InvalidQuotedScalarHexEscape | ErrorKind::InvalidLowSurrogateHexEscape => {
            "did not find expected hexdecimal number"
        }
        ErrorKind::InvalidUnicodeEscape
        | ErrorKind::InvalidLowSurrogate
        | ErrorKind::MissingLowSurrogate
        | ErrorKind::UnpairedLowSurrogate => "found invalid Unicode character escape code",
        ErrorKind::MissingAnchorOrAliasName => {
            "did not find expected alphabetic or numeric character"
        }
        ErrorKind::UnclosedVerbatimTag => "did not find the expected '>'",
        ErrorKind::MissingTagUri => "did not find expected tag URI",
        ErrorKind::ExpectedTagBang | ErrorKind::ExpectedTagDirectiveBang => {
            "did not find expected '!'"
        }
        ErrorKind::InvalidTagEscape => "did not find URI escaped octet",
        ErrorKind::InvalidTagUtf8LeadingByte | ErrorKind::InvalidTagUtf8 => {
            "found an incorrect leading UTF-8 octet"
        }
        ErrorKind::InvalidTagUtf8TrailingByte => "found an incorrect trailing UTF-8 octet",
        ErrorKind::InvalidTagTerminator => "did not find expected whitespace or line break",
        ErrorKind::InvalidBlockScalarHeader | ErrorKind::InvalidDirectiveTerminator => {
            "did not find expected comment or line break"
        }
        ErrorKind::ZeroBlockScalarIndent => "found an indentation indicator equal to 0",
        ErrorKind::TabAtBlockScalarStart => {
            "found a tab character where an indentation space is expected"
        }
        ErrorKind::MissingDirectiveName | ErrorKind::InvalidDirectiveName => {
            "could not find expected directive name"
        }
        ErrorKind::MissingYamlVersion | ErrorKind::MissingYamlVersionSeparator => {
            "did not find expected digit or '.' character"
        }
        ErrorKind::YamlVersionTooLong => "found extremely long version number",
        ErrorKind::InvalidTagDirectiveTerminator => "did not find expected whitespace",
        ErrorKind::RecursionLimitExceeded => "exceeded max depth of 10000",
        ErrorKind::TabInPlainScalar => "found a tab character that violates indentation",
        _ => return None,
    })
}

/// yaml.v3's text for granit's `error`.
#[expect(
    clippy::wildcard_enum_match_arm,
    reason = "granit's ErrorKind is non_exhaustive, and a kind libyaml has no counterpart for \
              keeps granit's own text"
)]
pub(super) fn map(
    error: &ScanError,
    context: &ErrorContext,
    pre: &PrePass,
    text: &str,
) -> YamlError {
    if let Some(refusal) = scanner_text(error, text) {
        return refusal;
    }
    let line0 = error.marker().line().saturating_sub(1);
    let fallback = || YamlError(format!("yaml: {}", error.info()));
    let at = byte_of(text, error.marker().index());
    match error.kind() {
        ErrorKind::InvalidQuotedScalarIndent => match quoted_scalar(text, pre.last_end) {
            Some(Quoted::Refused(error)) => error,
            Some(Quoted::Closes { .. }) | None => fallback(),
        },
        ErrorKind::InvalidTrailingSingleQuotedScalar
        | ErrorKind::InvalidTrailingDoubleQuotedScalar => {
            // A quoted scalar over two lines cannot be a key, so libyaml refuses the `:` after it.
            if text.get(at..).is_some_and(|rest| rest.starts_with(':')) {
                scanner(
                    "mapping values are not allowed in this context",
                    line0,
                    line0,
                )
            } else {
                fallback()
            }
        }
        ErrorKind::ExpectedBlockMappingKey => {
            let open = innermost(context, |open| open.mapping && !open.flow);
            parser("did not find expected key", context_line(open), line0)
        }
        ErrorKind::ExpectedBlockSequenceEntry => {
            let open = innermost(context, |open| !open.mapping && !open.flow);
            parser(
                "did not find expected '-' indicator",
                context_line(open),
                line0,
            )
        }
        ErrorKind::ExpectedFlowSequenceSeparator => flow_separator(context, false, line0),
        ErrorKind::ExpectedFlowMappingSeparator => {
            // A `[a: b]` entry is a single-pair mapping to granit and a sequence state to libyaml.
            let implicit = context
                .open
                .last()
                .is_some_and(|open| open.mapping && !open.bracketed);
            flow_separator(context, !implicit, line0)
        }
        ErrorKind::UnclosedFlowCollection { open } => {
            let eof = eof_line0(text);
            if expects_node(text, text.len()) {
                parser("did not find expected node content", 0, eof)
            } else {
                flow_separator(context, *open == '{', eof)
            }
        }
        ErrorKind::MisplacedFlowCollectionEnd => misplaced(context, expects_node(text, at), line0),
        ErrorKind::MismatchedFlowCollectionEnd { close, .. } => {
            // granit marks the opening bracket; libyaml fails at the closing one.
            let close_at = text
                .get(at..)
                .and_then(|rest| rest.find(*close))
                .map_or(at, |offset| at + offset);
            misplaced(
                context,
                expects_node(text, close_at),
                line0_at(text, close_at),
            )
        }
        ErrorKind::BlockEntryInFlowCollection | ErrorKind::ExpectedNodeContent => {
            parser("did not find expected node content", 0, line0)
        }
        ErrorKind::ExpectedDocumentStart => {
            parser("did not find expected <document start>", 0, line0)
        }
        ErrorKind::UndeclaredTagHandle => parser("found undefined tag handle", 0, line0),
        ErrorKind::DuplicateVersionDirective => parser("found duplicate %YAML directive", 0, line0),
        ErrorKind::UnsupportedYamlMajorVersion => {
            parser("found incompatible YAML document", 0, line0)
        }
        ErrorKind::DuplicateTagDirective => parser("found duplicate %TAG directive", 0, line0),
        ErrorKind::UnknownAnchor => {
            let name = pre
                .aliases
                .get(context.aliases_seen)
                .map_or("", String::as_str);
            YamlError(format!("yaml: unknown anchor '{name}' referenced"))
        }
        _ => fallback(),
    }
}

/// The line libyaml's end-of-stream mark is on: the line breaks in the input.
fn eof_line0(text: &str) -> usize {
    let mut lines = 0;
    let mut chars = text.chars().peekable();
    while let Some(character) = chars.next() {
        match character {
            '\r' => {
                if chars.peek() == Some(&'\n') {
                    chars.next();
                }
                lines += 1;
            }
            '\n' | '\u{2028}' | '\u{2029}' => lines += 1,
            _ => {}
        }
    }
    lines
}

/// The 0-based line of byte `byte` in `text`.
fn line0_at(text: &str, byte: usize) -> usize {
    text.get(..byte).map_or(0, eof_line0)
}

/// The innermost open collection that `matches`.
fn innermost(
    context: &ErrorContext,
    matches: impl Fn(&OpenCollection) -> bool,
) -> Option<OpenCollection> {
    context.open.iter().rev().copied().find(matches)
}

fn context_line(open: Option<OpenCollection>) -> usize {
    open.map_or(0, |open| open.start_line0)
}

/// libyaml's "did not find expected ',' or ']'" (or `}`), in the innermost such collection.
fn flow_separator(context: &ErrorContext, mapping: bool, problem_line0: usize) -> YamlError {
    if mapping {
        let open = innermost(context, |open| open.mapping && open.flow && open.bracketed);
        parser(
            "did not find expected ',' or '}'",
            context_line(open),
            problem_line0,
        )
    } else {
        let open = innermost(context, |open| !open.mapping && open.flow);
        parser(
            "did not find expected ',' or ']'",
            context_line(open),
            problem_line0,
        )
    }
}

/// Whether libyaml expects a node at byte `at`: the last thing before it (blanks and comments
/// aside) opened a collection, separated an entry, or introduced a key, a value or an entry.
fn expects_node(text: &str, at: usize) -> bool {
    let before = text.get(..at).unwrap_or_default();
    for line in before.lines().rev() {
        let content = match line.find(" #") {
            Some(comment) => line.get(..comment).unwrap_or_default(),
            None if line.trim_start().starts_with('#') => "",
            None => line,
        };
        let content = content.trim_end();
        if let Some(last) = content.chars().last() {
            return matches!(last, '[' | '{' | ',' | ':' | '-' | '?');
        }
    }
    true
}

/// A closing bracket with nothing open for it: libyaml reads it as a token the open
/// collection's state does not expect.
fn misplaced(context: &ErrorContext, expects_node: bool, line0: usize) -> YamlError {
    let open = context.open.last().filter(|_| !expects_node);
    let Some(open) = open else {
        return parser("did not find expected node content", 0, line0);
    };
    let problem = match (open.mapping, open.flow) {
        (true, false) => "did not find expected key",
        (false, false) => "did not find expected '-' indicator",
        (false, true) => "did not find expected ',' or ']'",
        (true, true) => "did not find expected ',' or '}'",
    };
    parser(problem, open.start_line0, line0)
}

/// How libyaml reads a quoted scalar granit refused.
enum Quoted {
    /// libyaml refuses it too, with this error.
    Refused(YamlError),
    /// It closes, at byte `end`, after opening at byte `start`.
    Closes { start: usize, end: usize },
}

/// libyaml's quoted scalar has no indentation rule: it reads on to the closing quote, refusing
/// only a document indicator at the start of a line or the end of the stream. The scalar opens
/// at the first quote from byte `after` on: the opening quote itself, or where the last token
/// before it ended.
fn quoted_scalar(text: &str, after: usize) -> Option<Quoted> {
    let rest = text.get(after..)?;
    let start = after + rest.find(['\'', '"'])?;
    let quote = text.get(start..)?.chars().next()?;
    let context_line0 = line0_at(text, start);
    let body_start = start + quote.len_utf8();
    let body = text.get(body_start..)?;
    let mut chars = body.char_indices().peekable();
    let mut at_line_start = false;
    while let Some((offset, character)) = chars.next() {
        if at_line_start {
            let line = body.get(offset..).unwrap_or_default();
            let indicator = line.starts_with("---") || line.starts_with("...");
            let blank_after = line
                .get(3..)
                .is_none_or(|tail| tail.is_empty() || tail.starts_with([' ', '\t', '\r', '\n']));
            if indicator && blank_after {
                let problem_line0 = line0_at(text, body_start + offset);
                return Some(Quoted::Refused(scanner(
                    "found unexpected document indicator",
                    context_line0,
                    problem_line0,
                )));
            }
        }
        at_line_start = character == '\n' || character == '\r';
        let closes = match character {
            '\\' if quote == '"' => {
                // An escaped line break starts a line too.
                at_line_start = chars
                    .next()
                    .is_some_and(|(_, escaped)| escaped == '\n' || escaped == '\r');
                false
            }
            '\'' if quote == '\'' => {
                if chars.peek().is_some_and(|&(_, next)| next == '\'') {
                    chars.next();
                    false
                } else {
                    true
                }
            }
            '"' => quote == '"',
            _ => false,
        };
        if closes {
            return Some(Quoted::Closes {
                start,
                end: body_start + offset,
            });
        }
    }
    Some(Quoted::Refused(scanner(
        "found unexpected end of stream",
        context_line0,
        eof_line0(text),
    )))
}
