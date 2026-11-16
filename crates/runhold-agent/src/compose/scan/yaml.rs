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

//! Go's `yaml.Unmarshal(data, &node)` with yaml.v3: the first document as a `yaml.Node` tree, or
//! yaml.v3's error text.
//!
//! The tree is built from granit-parser's events. granit is a YAML 1.2 parser and yaml.v3 is
//! libyaml (YAML 1.1), so the two differ where the scan's refusals can see it: yaml.v3 refuses
//! any `%YAML` but 1.1, an unknown directive, a leading `...` and a `:` with no key, reads a `#`
//! right after a quoted scalar as a comment, never looks past the first document, and words its
//! errors as libyaml does, with a 0-based line for a parser error and a 1-based one for a
//! scanner error (and none on the first line). [`prepass`] and [`goerror`] put those back.

mod goerror;
mod prepass;

use std::borrow::Cow;
use std::convert::Infallible;
use std::fmt;

use granit_parser::{ErrorKind, Event, Options, Parser, ScalarStyle, Span, StructureStyle};

use self::prepass::PrePass;

/// libyaml's own nesting bound (`max_flow_level`, `max_indents`), past which yaml.v3 fails with
/// `exceeded max depth of 10000`. granit's default is 255.
const LIBYAML_MAX_DEPTH: usize = 10_000;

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

/// yaml.v3's error text, `yaml: ...`.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct YamlError(pub(super) String);

impl fmt::Display for YamlError {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(&self.0)
    }
}

/// An error and the character index it was found at, so the earliest of several wins.
#[derive(Debug, Clone)]
struct Located {
    index: usize,
    error: YamlError,
}

/// Parses the first document of `source` as yaml.v3 does, keeping nodes down to `keep_depth`
/// below the root. A deeper node is parsed but not kept: nothing reads past the depth limit, and
/// the walk refuses at the first node beyond it.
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
/// Each repair (a `#` right after a token, a quoted scalar's continuation indented) costs a
/// reparse and removes one place granit refuses, so the loop always ends; what bounds its cost
/// on a large file is the caller's deadline, checked here between attempts, rather than a count
/// that would refuse a file yaml.v3 reads.
///
/// # Errors
///
/// The outer error is `between`'s; the inner one is yaml.v3's text.
pub(super) fn parse_within<E>(
    source: &[u8],
    keep_depth: usize,
    mut between: impl FnMut() -> Result<(), E>,
) -> Result<Result<Option<Node>, YamlError>, E> {
    let mut text = match goerror::decode(source) {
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
    /// A `#` right after a token is a comment to libyaml; granit wants a blank before it.
    SeparateComment(usize),
    /// libyaml has no indentation rule inside a quoted scalar, granit does; the leading blanks of
    /// a quoted scalar's continuation line are folded away, so indenting it changes nothing.
    Indent {
        line_starts: Vec<usize>,
        width: usize,
    },
}

impl Repair {
    fn apply(self, text: &mut String) {
        match self {
            Self::SeparateComment(byte) => text.insert(byte, ' '),
            Self::Indent { line_starts, width } => {
                let blanks = " ".repeat(width);
                for start in line_starts.into_iter().rev() {
                    text.insert_str(start, &blanks);
                }
            }
        }
    }
}

fn attempt(text: &str, keep_depth: usize) -> Attempt {
    let pre = prepass::run(text);
    let mut builder = Builder {
        text,
        keep_depth,
        pre: &pre,
        stack: Vec::new(),
        root: None,
        aliases_seen: 0,
    };
    let mut parser = Parser::new_from_str_with_options(text, options());
    while let Some(next) = parser.next_event() {
        let error = match next {
            Ok((event, span)) => match builder.event(event, span) {
                Ok(false) => continue,
                Ok(true) => break,
                Err(found) => return Attempt::Done(Err(earliest(pre.error.as_ref(), found))),
            },
            Err(error) => error,
        };
        if builder.root.is_none() {
            builder.root = document_before(text, &error, &builder, keep_depth);
        }
        // yaml.v3 stops at the end of the first document, after reading one more token: only
        // libyaml's scanner can fail on that one.
        if builder.root.is_some() && !goerror::reads_past_root(&error, &pre) {
            break;
        }
        if let Some(repair) = goerror::repair(&error, &pre, text) {
            return Attempt::Repair(repair);
        }
        let error = goerror::scanner_first(error, pre.scan_error.as_ref());
        let found = Located {
            index: error.marker().index(),
            error: goerror::map(&error, &builder.context(), &pre, text),
        };
        return Attempt::Done(Err(earliest(pre.error.as_ref(), found)));
    }
    match pre.error {
        Some(found) => Attempt::Done(Err(found.error)),
        None => Attempt::Done(Ok(builder.root.take())),
    }
}

/// The first document, when granit fails past its end but before the events that close it: its
/// scanner looks ahead further than libyaml's before it lets the parser have a token.
///
/// The text before the failure is parsed on its own. That is the document libyaml read when the
/// failure is content after `...` or a directive after the document (neither of which libyaml
/// reads), or a bracket closing nothing after a root that is a flow collection.
fn document_before(
    text: &str,
    error: &granit_parser::ScanError,
    builder: &Builder<'_>,
    keep_depth: usize,
) -> Option<Node> {
    let kind = error.kind();
    let ends_document = matches!(
        kind,
        ErrorKind::InvalidDocumentEnd | ErrorKind::MissingDocumentEndBeforeDirective
    ) || (matches!(kind, ErrorKind::MisplacedFlowCollectionEnd)
        && builder.stack.iter().all(|open| open.info.flow));
    if !ends_document {
        return None;
    }
    let before = text.get(..byte_of(text, error.marker().index()))?;
    match attempt(before, keep_depth) {
        Attempt::Done(Ok(Some(root))) => Some(root),
        Attempt::Done(_) | Attempt::Repair(_) => None,
    }
}

fn earliest(pre: Option<&Located>, found: Located) -> YamlError {
    match pre {
        Some(pre) if pre.index <= found.index => pre.error.clone(),
        _ => found.error,
    }
}

/// The byte offset of character `index` in `text`.
fn byte_of(text: &str, index: usize) -> usize {
    text.char_indices()
        .nth(index)
        .map_or(text.len(), |(byte, _)| byte)
}

/// The parser and the prepass scan with the same options: no comment events, and libyaml's
/// nesting bound rather than granit's.
fn options() -> Options {
    let mut options = Options::default();
    options.set_emit_comments(false);
    options.flow_nesting_limit = LIBYAML_MAX_DEPTH;
    options.block_nesting_limit = LIBYAML_MAX_DEPTH;
    options
}

/// A collection still open when an error comes, which libyaml names as the error's context.
#[derive(Debug, Clone, Copy)]
pub(super) struct OpenCollection {
    pub(super) mapping: bool,
    pub(super) flow: bool,
    /// A flow collection written with its bracket; a `[a: b]` entry is a flow mapping without.
    pub(super) bracketed: bool,
    pub(super) start_line0: usize,
    pub(super) children: usize,
}

/// What the tree had reached when granit failed.
pub(super) struct ErrorContext {
    /// The collections still open, outermost first.
    pub(super) open: Vec<OpenCollection>,
    /// How many aliases came before, so a failed one is named from the prepass.
    pub(super) aliases_seen: usize,
}

struct Open {
    node: Node,
    info: OpenCollection,
}

struct Builder<'text> {
    text: &'text str,
    keep_depth: usize,
    pre: &'text PrePass,
    stack: Vec<Open>,
    root: Option<Node>,
    aliases_seen: usize,
}

impl Builder<'_> {
    /// Takes one event; `Ok(true)` once the first document is complete.
    fn event(&mut self, event: Event<'_>, span: Span) -> Result<bool, Located> {
        let line = span.start.line();
        match event {
            Event::DocumentEnd | Event::StreamEnd => return Ok(true),
            Event::Alias(_) => {
                let name = self
                    .pre
                    .aliases
                    .get(self.aliases_seen)
                    .cloned()
                    .unwrap_or_default();
                self.aliases_seen += 1;
                self.add(Node::new(
                    Kind::Alias,
                    Tag::Other,
                    name,
                    String::new(),
                    line,
                ));
            }
            Event::Scalar(value, style, anchor, tag) => {
                if style == ScalarStyle::DoubleQuoted {
                    goerror::check_unicode_escapes(self.text, &span)?;
                }
                // granit writes an empty node as `~`; yaml.v3 keeps the empty text.
                let empty = style == ScalarStyle::Plain
                    && value == "~"
                    && span.slice(self.text) != Some("~");
                let value = if empty { Cow::Borrowed("") } else { value };
                let tag = scalar_tag(&value, style, tag.as_deref());
                let anchor = self.anchor_name(anchor);
                self.add(Node::new(
                    Kind::Scalar,
                    tag,
                    value.into_owned(),
                    anchor,
                    line,
                ));
            }
            Event::SequenceStart(style, anchor, tag) => {
                self.open(Kind::Sequence, style, anchor, tag.as_deref(), &span);
            }
            Event::MappingStart(style, anchor, tag) => {
                self.open(Kind::Mapping, style, anchor, tag.as_deref(), &span);
            }
            Event::SequenceEnd | Event::MappingEnd => {
                if let Some(open) = self.stack.pop() {
                    self.add(open.node);
                }
            }
            Event::StreamStart | Event::DocumentStart(..) | _ => {}
        }
        Ok(false)
    }

    fn open(
        &mut self,
        kind: Kind,
        style: StructureStyle,
        anchor: usize,
        tag: Option<&granit_parser::Tag>,
        span: &Span,
    ) {
        let flow = style == StructureStyle::Flow;
        let bracketed = flow
            && span
                .byte_range()
                .and_then(|range| self.text.get(range.start..))
                .is_some_and(|rest| rest.starts_with(['[', '{']));
        let tag = explicit_tag(tag).unwrap_or(Tag::Other);
        let anchor = self.anchor_name(anchor);
        self.stack.push(Open {
            node: Node::new(kind, tag, String::new(), anchor, span.start.line()),
            info: OpenCollection {
                mapping: kind == Kind::Mapping,
                flow,
                bracketed,
                start_line0: span.start.line().saturating_sub(1),
                children: 0,
            },
        });
    }

    fn add(&mut self, node: Node) {
        let depth = self.stack.len();
        match self.stack.last_mut() {
            Some(parent) => {
                parent.info.children += 1;
                if depth <= self.keep_depth {
                    parent.node.content.push(node);
                }
            }
            None => self.root = Some(node),
        }
    }

    fn anchor_name(&self, id: usize) -> String {
        id.checked_sub(1)
            .and_then(|index| self.pre.anchors.get(index))
            .cloned()
            .unwrap_or_default()
    }

    fn context(&self) -> ErrorContext {
        ErrorContext {
            open: self.stack.iter().map(|open| open.info).collect(),
            aliases_seen: self.aliases_seen,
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
    if style != ScalarStyle::Plain {
        return Tag::Other;
    }
    match value {
        "<<" => Tag::Merge,
        "true" | "True" | "TRUE" | "false" | "False" | "FALSE" => Tag::Bool,
        "" | "~" | "null" | "Null" | "NULL" => Tag::Null,
        _ => Tag::Other,
    }
}
