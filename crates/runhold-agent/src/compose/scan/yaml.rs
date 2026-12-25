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

//! A Compose file's one YAML document as the `yaml.Node` tree compose-go reads it into (yaml.v3),
//! or why the file gives none.
//!
//! The tree is built from granit-parser's events. granit is a YAML 1.2 parser and yaml.v3 is
//! libyaml (YAML 1.1), so the scan reads only what the two read alike:
//!
//! - the file is UTF-8, NEL is read as the line feed libyaml makes it, and U+2028 and U+2029,
//!   line breaks to libyaml and text to granit, refuse it ([`reader`]);
//! - the whole stream is parsed, and a second document refuses the file, since compose-go loads
//!   every document;
//! - a `#` right after a quoted scalar is a comment to libyaml: [`Repair`] puts a blank before it,
//!   as many times as the file needs, so granit reads it so too;
//! - granit reads a byte order mark inside a document, and a block scalar ending the file without
//!   a line break, as libyaml does ([`options`]);
//! - a shape libyaml refuses and granit reads (a `%YAML` but 1.1, a `:` with no key, a tab after
//!   an indicator) is left to Compose, which refuses it, or reads it as granit does.
//!
//! A file granit refuses is refused with granit's message and line:column.

mod reader;

use std::borrow::Cow;
use std::collections::HashMap;
use std::convert::Infallible;
use std::fmt;

use granit_parser::{ErrorKind, Event, Options, Parser, ScalarStyle, ScanError, Span};

/// The parser's nesting bound, libyaml's (`max_flow_level`, `max_indents`) rather than granit's
/// 255, so a deep file meets the scan's own depth limit, with its reason, long before this one.
const NESTING_LIMIT: usize = 10_000;

/// The YAML core schema's tag prefix, which yaml.v3 shortens to `!!`.
const CORE_TAG_PREFIX: &str = "tag:yaml.org,2002:";

/// A `yaml.Node`'s kind. A document node never reaches the scan: it reads `doc.Content[0]`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum Kind {
    Scalar,
    Sequence,
    Mapping,
    Alias,
}

/// A node's resolved short tag, as far as the scan reads it: `!!bool` for `yamlBool`, `!!merge`
/// for the merge-key refusal, and `!!null`, which the manifest decode skips.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(super) enum Tag {
    Bool,
    Null,
    Merge,
    Other,
}

/// A `yaml.Node`: its kind, short tag, value (a scalar's text, an alias's anchor name, empty for
/// a collection), anchor name (empty for none), children (a mapping's alternate keys and values)
/// and 1-based line.
#[derive(Debug)]
pub(super) struct Node {
    pub(super) kind: Kind,
    pub(super) tag: Tag,
    pub(super) value: String,
    pub(super) anchor: String,
    pub(super) content: Vec<Node>,
    pub(super) line: usize,
}

impl Drop for Node {
    // A nesting of thousands of flow collections would otherwise be dropped recursively.
    fn drop(&mut self) {
        let mut pending = std::mem::take(&mut self.content);
        while let Some(mut node) = pending.pop() {
            pending.append(&mut node.content);
        }
    }
}

/// Why a file gave no tree.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) enum YamlError {
    /// The text is not YAML granit reads: its message, at a line and column.
    Syntax(String),
    /// YAML the scan does not read, and why, worded to follow the file's name.
    Unsupported(String),
}

impl fmt::Display for YamlError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Syntax(text) | Self::Unsupported(text) => formatter.write_str(text),
        }
    }
}

/// Parses the one document of `source`, keeping nodes down to `keep_depth` below the root.
/// The whole stream is read: an error anywhere refuses it, and so does a second document. A
/// deeper node is parsed but not kept: nothing reads past the depth limit, and the walk refuses
/// at the first node beyond it.
///
/// `Ok(None)` is a stream with no document (an empty or comment-only file).
pub(super) fn parse(source: &[u8], keep_depth: usize) -> Result<Option<Node>, YamlError> {
    match parse_within(source, keep_depth, || Ok::<(), Infallible>(())) {
        Ok(parsed) => parsed,
        Err(never) => match never {},
    }
}

/// [`parse`], asking `between` before every reparse whether to go on.
///
/// Each repair (a `#` right after a token) costs a reparse and removes one place granit refuses,
/// so the loop always ends; what bounds its cost on a large file is the caller's deadline,
/// checked here between attempts, rather than a count that would refuse a file Compose reads.
///
/// # Errors
///
/// The outer error is `between`'s; the inner one says why the file gives no tree.
pub(super) fn parse_within<E>(
    source: &[u8],
    keep_depth: usize,
    mut between: impl FnMut() -> Result<(), E>,
) -> Result<Result<Option<Node>, YamlError>, E> {
    let mut text = match reader::decode(source) {
        Ok(text) => text,
        Err(error) => return Ok(Err(error)),
    };
    loop {
        match attempt(&text, keep_depth) {
            Attempt::Done(result) => return Ok(result),
            Attempt::Repair(repair) => {
                between()?;
                repair.apply(&mut text);
            }
        }
    }
}

enum Attempt {
    Done(Result<Option<Node>, YamlError>),
    Repair(Repair),
}

/// A change to the text that libyaml would not need and granit does, which changes no value and
/// no line, so every later answer is the one libyaml gives the original.
enum Repair {
    /// A `#` right after a token (`'v'#c`) is a comment to libyaml; granit wants a blank before it.
    /// The byte is the `#`, where granit reports the error: a blank goes in right before it, and
    /// nowhere else, so a `#` inside a scalar is never touched.
    SeparateComment(usize),
}

impl Repair {
    /// The repair for granit's `error`, if it is one: only a comment glued to the token before it,
    /// at the `#` granit reports.
    fn of(error: &ScanError, text: &str) -> Option<Self> {
        if !matches!(error.kind(), ErrorKind::CommentNotSeparated) {
            return None;
        }
        let byte = error
            .marker()
            .byte_offset()
            .unwrap_or_else(|| byte_of(text, error.marker().index()));
        text.get(byte..)
            .is_some_and(|rest| rest.starts_with('#'))
            .then_some(Self::SeparateComment(byte))
    }

    fn apply(self, text: &mut String) {
        match self {
            Self::SeparateComment(byte) => text.insert(byte, ' '),
        }
    }
}

fn attempt(text: &str, keep_depth: usize) -> Attempt {
    let mut builder = Builder {
        text,
        keep_depth,
        stack: Vec::new(),
        root: None,
        pending: None,
        anchors: HashMap::new(),
        documents: 0,
    };
    let mut parser = Parser::new_from_str_with_options(text, options());
    while let Some(next) = parser.next_event() {
        match next {
            Ok((event, span)) => match builder.event(event, span) {
                Ok(false) => {}
                Ok(true) => break,
                Err(error) => return Attempt::Done(Err(error)),
            },
            Err(error) => {
                if let Some(repair) = Repair::of(&error, text) {
                    return Attempt::Repair(repair);
                }
                return Attempt::Done(Err(syntax(&error)));
            }
        }
    }
    Attempt::Done(Ok(builder.root.take()))
}

/// granit's error: its message and where it was found.
fn syntax(error: &ScanError) -> YamlError {
    let marker = error.marker();
    YamlError::Syntax(format!(
        "line {}, column {}: {}",
        marker.line(),
        marker.col() + 1,
        error.info()
    ))
}

/// The byte offset of character `index` in `text`.
fn byte_of(text: &str, index: usize) -> usize {
    text.char_indices()
        .nth(index)
        .map_or(text.len(), |(byte, _)| byte)
}

/// The parser's options: no comment events, anchor names as events, libyaml's nesting bound
/// rather than granit's, a byte order mark inside a document read as text and a block scalar
/// that ends the file without a line break given none, both as libyaml reads them.
fn options() -> Options {
    let mut options = Options::default();
    options.set_emit_comments(false);
    options.emit_anchor_events = true;
    options.bom_inside_document_as_content = true;
    options.block_scalar_eof_without_line_feed = true;
    options.flow_nesting_limit = NESTING_LIMIT;
    options.block_nesting_limit = NESTING_LIMIT;
    options
}

struct Builder<'text> {
    text: &'text str,
    keep_depth: usize,
    /// The collections still open, outermost first.
    stack: Vec<Node>,
    root: Option<Node>,
    /// The scalar just read, held back for the anchor event that can follow it.
    pending: Option<Node>,
    /// Anchor names by granit's anchor ID, for the aliases that name them.
    anchors: HashMap<usize, String>,
    /// The documents started so far.
    documents: usize,
}

impl Builder<'_> {
    /// Takes one event; `Ok(true)` at the end of the stream.
    fn event(&mut self, event: Event<'_>, span: Span) -> Result<bool, YamlError> {
        // An anchor event follows the node it names, a collection before its children.
        if let Event::Anchor {
            anchor_id: id,
            name,
            ..
        } = event
        {
            let name = name.into_owned();
            if let Some(node) = self.pending.as_mut().or(self.stack.last_mut()) {
                node.anchor.clone_from(&name);
            }
            self.anchors.insert(id, name);
            return Ok(false);
        }
        if let Some(node) = self.pending.take() {
            self.add(node);
        }
        let line = span.start.line();
        match event {
            Event::StreamEnd { .. } => return Ok(true),
            Event::DocumentStart { .. } => {
                self.documents += 1;
                // compose-go loads every document of a file; a scan that read only the first
                // would prove the paths of a project Compose does not run.
                if self.documents > 1 {
                    return Err(YamlError::Unsupported(format!(
                        "holds more than one YAML document (the second starts on line {line}): \
                         split them into separate -f files"
                    )));
                }
            }
            Event::Alias { anchor_id: id, .. } => {
                let name = self.anchors.get(&id).cloned().unwrap_or_default();
                self.add(Node::new(
                    Kind::Alias,
                    Tag::Other,
                    name,
                    String::new(),
                    line,
                ));
            }
            Event::Scalar {
                value, style, tag, ..
            } => {
                // granit writes an empty node as `~`; yaml.v3 keeps the empty text.
                let empty = style.is_plain() && value == "~" && span.slice(self.text) != Some("~");
                let value = if empty { Cow::Borrowed("") } else { value };
                let tag = scalar_tag(&value, style, tag.as_deref());
                self.pending = Some(Node::new(
                    Kind::Scalar,
                    tag,
                    value.into_owned(),
                    String::new(),
                    line,
                ));
            }
            Event::SequenceStart { tag, .. } => self.open(Kind::Sequence, tag.as_deref(), line),
            Event::MappingStart { tag, .. } => self.open(Kind::Mapping, tag.as_deref(), line),
            Event::SequenceEnd { .. } | Event::MappingEnd { .. } => {
                if let Some(node) = self.stack.pop() {
                    self.add(node);
                }
            }
            Event::StreamStart { .. } | Event::DocumentEnd { .. } | _ => {}
        }
        Ok(false)
    }

    fn open(&mut self, kind: Kind, tag: Option<&granit_parser::Tag>, line: usize) {
        let tag = explicit_tag(tag).unwrap_or(Tag::Other);
        self.stack
            .push(Node::new(kind, tag, String::new(), String::new(), line));
    }

    fn add(&mut self, node: Node) {
        let depth = self.stack.len();
        match self.stack.last_mut() {
            Some(parent) => {
                if depth <= self.keep_depth {
                    parent.content.push(node);
                }
            }
            None => self.root = Some(node),
        }
    }
}

impl Node {
    fn new(kind: Kind, tag: Tag, value: String, anchor: String, line: usize) -> Self {
        Self {
            kind,
            tag,
            value,
            anchor,
            content: Vec::new(),
            line,
        }
    }
}

/// yaml.v3's `shortTag` of an explicit tag, or `None` for no tag or the non-specific `!`,
/// which yaml.v3 resolves as if untagged.
fn explicit_tag(tag: Option<&granit_parser::Tag>) -> Option<Tag> {
    let tag = tag?;
    let full = format!("{}{}", tag.handle(), tag.suffix());
    if full.is_empty() || full == "!" {
        return None;
    }
    Some(match full.strip_prefix(CORE_TAG_PREFIX) {
        Some("bool") => Tag::Bool,
        Some("null") => Tag::Null,
        Some("merge") => Tag::Merge,
        _ => Tag::Other,
    })
}

/// yaml.v3's tag of a scalar: an explicit one, `!!str` for a quoted or block scalar, `!!merge`
/// for a plain `<<`, and otherwise what `resolve` makes of the text, where only `true`, `True`,
/// `TRUE`, `false`, `False` and `FALSE` are booleans.
fn scalar_tag(value: &str, style: ScalarStyle, tag: Option<&granit_parser::Tag>) -> Tag {
    if let Some(tag) = explicit_tag(tag) {
        return tag;
    }
    if !style.is_plain() {
        return Tag::Other;
    }
    match value {
        "<<" => Tag::Merge,
        "true" | "True" | "TRUE" | "false" | "False" | "FALSE" => Tag::Bool,
        "" | "~" | "null" | "Null" | "NULL" => Tag::Null,
        _ => Tag::Other,
    }
}
