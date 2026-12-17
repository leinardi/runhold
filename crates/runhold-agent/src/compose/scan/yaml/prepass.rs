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

//! One pass over the first document's tokens before the events, for what the events do not
//! carry: anchor and alias names (granit's events number anchors), where the document's root
//! ends, and the refusals libyaml makes and granit does not.

use granit_parser::{ScalarStyle, ScanError, Scanner, Span, StrInput, TokenType};

use super::{Located, YamlError, goerror, options};

/// What the tokens of the first document say.
#[derive(Debug, Default)]
pub(in crate::compose::scan) struct PrePass {
    /// Anchor names in order: granit's anchor ID `n` is the `n`th.
    pub(super) anchors: Vec<String>,
    /// Alias names in order, one per alias event.
    pub(super) aliases: Vec<String>,
    /// The first refusal libyaml makes that granit does not.
    pub(super) error: Option<Located>,
    /// The byte where the last token read ends.
    pub(super) last_end: usize,
    /// Where the token after the root node starts, the one token libyaml reads past it, when it
    /// scanned; `None` when the scanner failed on it (or never got there).
    pub(super) after_root: Option<usize>,
    /// granit's scanner's own failure, which can lie past where its parser fails.
    pub(super) scan_error: Option<ScanError>,
}

/// A collection opened by a token: a block mapping tracks whether its key has been given, and
/// whether with `?`.
#[expect(
    clippy::struct_excessive_bools,
    reason = "independent facts libyaml keeps per open collection, not a state machine"
)]
struct Level {
    /// granit's single-pair mapping in a flow sequence, which libyaml does not open.
    implicit: bool,
    key_line0: usize,
    block_mapping: bool,
    flow_mapping: bool,
    flow: bool,
    key_open: bool,
    explicit_key: bool,
    start_line0: usize,
}

/// Whether the pass reads on.
enum Next {
    Continue,
    Stop,
}

#[expect(
    clippy::struct_excessive_bools,
    reason = "independent facts libyaml's scanner and parser keep about the stream"
)]
struct Pass<'text> {
    text: &'text str,
    pre: PrePass,
    levels: Vec<Level>,
    flow_depth: usize,
    content: bool,
    explicit_start: bool,
    directive: bool,
    version: bool,
    tag_handles: Vec<String>,
    root_done: bool,
    /// The line of the last directive read, while no document has started.
    directive_line0: Option<usize>,
    /// Whether the document's `...` has been read after its root.
    after_end: bool,
    /// Whether the token past the root could start a simple key, so one more is read.
    past_key: bool,
    /// Whether the last token opened a flow collection or separated its entries.
    entry_start: bool,
}

pub(super) fn run(text: &str) -> PrePass {
    let mut pass = Pass {
        text,
        pre: PrePass::default(),
        levels: Vec::new(),
        flow_depth: 0,
        content: false,
        explicit_start: false,
        directive: false,
        version: false,
        tag_handles: Vec::new(),
        root_done: false,
        directive_line0: None,
        after_end: false,
        past_key: false,
        entry_start: false,
    };
    for token in Scanner::with_options(StrInput::new(text), options()) {
        let token = match token {
            Ok(token) => token,
            Err(error) => {
                // Past the root, libyaml reads one token more: its scanner fails there too.
                if pass.root_done
                    && pass.pre.error.is_none()
                    && let Some(mapped) = goerror::scanner_text(&error, text)
                {
                    pass.pre.error = Some(Located {
                        index: error.marker().index(),
                        error: mapped,
                    });
                }
                pass.pre.scan_error = Some(error);
                break;
            }
        };
        let (span, kind) = token.into_parts();
        if let Next::Stop = pass.leading_tabs(&span) {
            break;
        }
        // granit opens a `[a: b]` entry's single-pair mapping with an empty token; only a real
        // bracket starts an entry.
        let bracket = span.end.index() > span.start.index();
        let entry_start = matches!(kind, TokenType::FlowEntry)
            || (bracket
                && matches!(
                    kind,
                    TokenType::FlowSequenceStart | TokenType::FlowMappingStart
                ));
        let next = pass.token(&span, kind);
        pass.entry_start = entry_start;
        pass.pre.last_end = span.end.byte_offset().unwrap_or(pass.pre.last_end);
        if matches!(next, Next::Stop) {
            break;
        }
    }
    pass.pre
}

impl Pass<'_> {
    fn refuse(&mut self, index: usize, error: YamlError) -> Next {
        self.pre.error = Some(Located { index, error });
        Next::Stop
    }

    #[expect(
        clippy::too_many_lines,
        reason = "one arm per token type, in libyaml's order; splitting it scatters the rules"
    )]
    fn token(&mut self, span: &Span, kind: TokenType<'_>) -> Next {
        let index = span.start.index();
        let line0 = span.start.line().saturating_sub(1);
        if self.root_done {
            // An explicit end `...` is part of the document: the one token read past the root
            // is the one after it.
            if matches!(kind, TokenType::DocumentEnd) && !self.after_end {
                self.after_end = true;
                return Next::Continue;
            }
            // libyaml reads one token past the root to end the document, and its scanner
            // refuses an unknown directive there too.
            if matches!(kind, TokenType::ReservedDirective(..)) {
                let error = goerror::scanner("found unknown directive name", line0, line0);
                return self.refuse(index, error);
            }
            self.pre.after_root = Some(index);
            // A token that may start a simple key makes libyaml's scanner read the token after
            // it as well, to see whether a `:` follows.
            let simple_key = matches!(
                kind,
                TokenType::Scalar(..)
                    | TokenType::Alias(..)
                    | TokenType::Anchor(..)
                    | TokenType::Tag(..)
            );
            if simple_key && !self.past_key {
                self.past_key = true;
                return Next::Continue;
            }
            return Next::Stop;
        }
        match kind {
            // libyaml's parser checks each directive as it reads it: a second %YAML, then any
            // version but 1.1, then a second %TAG handle; its scanner refuses any other name.
            TokenType::VersionDirective(major, minor) => {
                self.directive = true;
                self.directive_line0 = Some(line0);
                if self.version {
                    return self.refuse(
                        index,
                        goerror::parser("found duplicate %YAML directive", 0, line0),
                    );
                }
                self.version = true;
                if (major, minor) != (1, 1) {
                    return self.refuse(
                        index,
                        goerror::parser("found incompatible YAML document", 0, line0),
                    );
                }
            }
            TokenType::TagDirective(handle, _) => {
                self.directive = true;
                self.directive_line0 = Some(line0);
                if self.tag_handles.iter().any(|seen| *seen == handle) {
                    return self.refuse(
                        index,
                        goerror::parser("found duplicate %TAG directive", 0, line0),
                    );
                }
                self.tag_handles.push(handle.into_owned());
            }
            TokenType::ReservedDirective(..) => {
                let error = goerror::scanner("found unknown directive name", line0, line0);
                return self.refuse(index, error);
            }
            TokenType::DocumentStart => {
                self.explicit_start = true;
                self.directive_line0 = None;
            }
            TokenType::DocumentEnd => {
                // Before the first document libyaml skips no `...`: it starts an implicit one and
                // then finds no node in it.
                if !self.content && !self.explicit_start && !self.directive {
                    let error = goerror::parser("did not find expected node content", 0, line0);
                    return self.refuse(index, error);
                }
                return Next::Stop;
            }
            TokenType::StreamEnd => return Next::Stop,
            TokenType::BlockMappingStart | TokenType::BlockSequenceStart => {
                self.open(matches!(kind, TokenType::BlockMappingStart), line0);
            }
            TokenType::FlowSequenceStart | TokenType::FlowMappingStart => {
                self.flow_depth += 1;
                let mapping = matches!(kind, TokenType::FlowMappingStart);
                let implicit = span.end.index() == span.start.index();
                self.open_level(false, true, mapping, line0);
                if let Some(level) = self.levels.last_mut() {
                    level.implicit = implicit;
                }
            }
            TokenType::BlockEnd | TokenType::FlowSequenceEnd | TokenType::FlowMappingEnd => {
                if !matches!(kind, TokenType::BlockEnd) {
                    self.flow_depth = self.flow_depth.saturating_sub(1);
                }
                self.levels.pop();
                self.root_done = self.levels.is_empty();
            }
            TokenType::Key => {
                // libyaml's directive scanner eats its own line break, so the line after a
                // directive starts with simple keys disallowed: its `:` is then refused.
                let after_directive = self.directive_line0.is_some_and(|line| line + 1 == line0);
                if after_directive && span.end.index() == span.start.index() {
                    let error = goerror::scanner(
                        "mapping values are not allowed in this context",
                        line0,
                        line0,
                    );
                    return self.refuse(index, error);
                }
                return self.key(span);
            }
            TokenType::Value => return self.value(span, index, line0),
            TokenType::BlockEntry => {
                self.content = true;
                return self.no_tab_after(span, '-');
            }
            TokenType::Anchor(name) => {
                self.content = true;
                let Some(name) = libyaml_name(&name) else {
                    return self.refuse(index, name_error(line0));
                };
                self.pre.anchors.push(name);
            }
            TokenType::Alias(name) => {
                let Some(name) = libyaml_name(&name) else {
                    return self.refuse(index, name_error(line0));
                };
                self.pre.aliases.push(name);
                self.scalar();
            }
            TokenType::Scalar(style, value) => {
                // libyaml reads `-`, `?` or `:` before a blank as an indicator, and the blank may
                // be a tab, which then starts no token; granit reads a plain scalar.
                let indicator_then_tab = style == ScalarStyle::Plain
                    && self.flow_depth == 0
                    && ["-\t", "?\t", ":\t"]
                        .iter()
                        .any(|start| value.starts_with(start));
                if indicator_then_tab {
                    let error = goerror::scanner(
                        "found character that cannot start any token",
                        line0,
                        line0,
                    );
                    return self.refuse(index + 1, error);
                }
                // In a flow collection libyaml reads a `:` as a value indicator whatever follows
                // it, so a plain scalar cannot start with one.
                if style == ScalarStyle::Plain && self.flow_depth > 0 && value.starts_with(':') {
                    let error = goerror::parser("did not find expected node content", 0, line0);
                    return self.refuse(index, error);
                }
                // libyaml ends a plain scalar at a `?` in a flow collection, and the `?` then
                // starts a key where the collection wants a separator.
                if style == ScalarStyle::Plain
                    && self.flow_depth > 0
                    && let Some(offset) = value.char_indices().skip(1).find(|&(_, ch)| ch == '?')
                {
                    let problem_line0 = line0
                        + value
                            .get(..offset.0)
                            .map_or(0, |head| head.matches('\n').count());
                    let error = self.flow_separator(problem_line0);
                    return self.refuse(index + offset.0, error);
                }
                self.scalar();
            }
            TokenType::StreamStart => {}
            TokenType::FlowEntry => {
                self.content = true;
                if let Some(level) = self.levels.last_mut() {
                    level.key_open = false;
                }
            }
            TokenType::Tag(..) | _ => self.content = true,
        }
        Next::Continue
    }

    fn open(&mut self, block_mapping: bool, start_line0: usize) {
        self.open_level(block_mapping, false, false, start_line0);
    }

    fn open_level(
        &mut self,
        block_mapping: bool,
        flow: bool,
        flow_mapping: bool,
        start_line0: usize,
    ) {
        self.content = true;
        self.levels.push(Level {
            implicit: false,
            key_line0: start_line0,
            block_mapping,
            flow_mapping,
            flow,
            key_open: false,
            explicit_key: false,
            start_line0,
        });
    }

    /// A scalar or an alias outside every collection is the whole root.
    fn scalar(&mut self) {
        self.content = true;
        self.root_done = self.levels.is_empty();
    }

    fn key(&mut self, span: &Span) -> Next {
        self.content = true;
        // An implicit key's token is empty; `?` is one character.
        let explicit = span.end.index() > span.start.index();
        if let Some(level) = self.levels.last_mut() {
            level.key_open = true;
            level.explicit_key = explicit;
            level.key_line0 = span.start.line().saturating_sub(1);
        }
        if explicit {
            return self.no_tab_after(span, '?');
        }
        Next::Continue
    }

    fn value(&mut self, span: &Span, index: usize, line0: usize) -> Next {
        self.content = true;
        if let Some(level) = self.levels.last_mut().filter(|level| level.flow) {
            // In a flow collection libyaml takes a `:` with no key before it as a node it cannot
            // read, and a key's `:` on a later line as no `:` of that key's.
            let (key_open, explicit, key_line0) =
                (level.key_open, level.explicit_key, level.key_line0);
            level.key_open = false;
            if !key_open {
                // After a node, its `:` makes it a key where a separator is wanted.
                if !self.entry_start {
                    let error = self.flow_separator(line0);
                    return self.refuse(index, error);
                }
                let error = goerror::parser("did not find expected node content", 0, line0);
                return self.refuse(index, error);
            }
            if !explicit && key_line0 != line0 {
                let error = self.flow_separator(line0);
                return self.refuse(index, error);
            }
            return Next::Continue;
        }
        let Some(level) = self.levels.last_mut().filter(|level| level.block_mapping) else {
            return Next::Continue;
        };
        // libyaml's block mapping takes a value only after a key; granit reads `: x` as a value
        // for an empty key.
        if !level.key_open {
            let context = level.start_line0;
            return self.refuse(
                index,
                goerror::parser("did not find expected key", context, line0),
            );
        }
        level.key_open = false;
        if level.explicit_key {
            return self.no_tab_after(span, ':');
        }
        Next::Continue
    }

    /// libyaml's "did not find expected ',' or ']'" (or `}`) in the innermost flow collection.
    fn flow_separator(&self, problem_line0: usize) -> YamlError {
        let open = self
            .levels
            .iter()
            .rev()
            .find(|level| level.flow && !level.implicit);
        let problem = if open.is_some_and(|level| level.flow_mapping) {
            "did not find expected ',' or '}'"
        } else {
            "did not find expected ',' or ']'"
        };
        goerror::parser(
            problem,
            open.map_or(0, |level| level.start_line0),
            problem_line0,
        )
    }

    /// At the start of a line in block context libyaml may start a simple key, so it takes no
    /// tab as indentation: a tab among the blanks that start a line before a token starts no
    /// token itself. granit takes a tab after a space.
    fn leading_tabs(&mut self, span: &Span) -> Next {
        if self.flow_depth > 0 {
            return Next::Continue;
        }
        let Some(start) = span.start.byte_offset() else {
            return Next::Continue;
        };
        let from = self.pre.last_end.min(start);
        let gap = self.text.get(from..start).unwrap_or_default();
        let mut line_start = (from == 0).then_some(0);
        let mut offset = 0;
        for line in gap.split_inclusive('\n') {
            if let Some(begin) = line_start {
                let blanks: &str = &line[..line.len() - line.trim_start_matches([' ', '\t']).len()];
                if let Some(tab) = blanks.find('\t') {
                    let byte = from + begin + tab;
                    let prefix = self.text.get(..byte).unwrap_or_default();
                    let line0 = prefix.matches('\n').count();
                    let error = goerror::scanner(
                        "found character that cannot start any token",
                        line0,
                        line0,
                    );
                    return self.refuse(prefix.chars().count(), error);
                }
            }
            offset += line.len();
            line_start = line.ends_with('\n').then_some(offset);
        }
        Next::Continue
    }

    /// libyaml takes a tab as a separator only where a simple key cannot start: in a flow
    /// collection, or after a simple key's `:`. After `-`, `?` or a complex key's `:` in block
    /// context it stops at the tab, which then starts no token; granit takes it.
    fn no_tab_after(&mut self, span: &Span, indicator: char) -> Next {
        if self.flow_depth > 0 {
            return Next::Continue;
        }
        // granit places an indicator's token at the indicator or past the blanks after it.
        let Some(at) = span.start.byte_offset() else {
            return Next::Continue;
        };
        let before = self.text.get(..at).unwrap_or_default();
        let blanks = before.len() - before.trim_end_matches([' ', '\t']).len();
        let found = at - blanks;
        let start =
            if self.text.get(found.saturating_sub(1)..found) == Some(&*indicator.to_string()) {
                found
            } else if self
                .text
                .get(at..)
                .is_some_and(|rest| rest.starts_with(indicator))
            {
                at + indicator.len_utf8()
            } else {
                return Next::Continue;
            };
        let rest = self.text.get(start..).unwrap_or_default();
        let spaces = rest.len() - rest.trim_start_matches(' ').len();
        if !rest
            .get(spaces..)
            .is_some_and(|tail| tail.starts_with('\t'))
        {
            return Next::Continue;
        }
        let tab = start + spaces;
        let prefix = self.text.get(..tab).unwrap_or_default();
        let line0 = prefix.matches('\n').count();
        let error = goerror::scanner("found character that cannot start any token", line0, line0);
        self.refuse(prefix.chars().count(), error)
    }
}

/// libyaml's anchor or alias name: letters, digits, `-` and `_`, followed by a blank or one of
/// ``?:,]}%@` ``. granit takes more; `None` where libyaml refuses the name.
fn libyaml_name(name: &str) -> Option<String> {
    let end = name
        .find(|ch: char| !(ch.is_ascii_alphanumeric() || ch == '-' || ch == '_'))
        .unwrap_or(name.len());
    let (head, rest) = name.split_at(end);
    let ends_well = rest.is_empty() || rest.starts_with(['?', ':', ',', ']', '}', '%', '@', '`']);
    (!head.is_empty() && ends_well).then(|| head.to_owned())
}

fn name_error(line0: usize) -> YamlError {
    goerror::scanner(
        "did not find expected alphabetic or numeric character",
        line0,
        line0,
    )
}
