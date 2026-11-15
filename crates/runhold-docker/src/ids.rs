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

//! IDs and names on their way into a bollard call's path (decision 2 of M3's plan, finding 37).
//!
//! moby's Go client escapes an ID in a request path (`url.URL.EscapedPath`), so an ID holding `?`,
//! `#`, `%` or a space names that ID to the engine. bollard joins the ID into the URL unescaped,
//! so the same ID would reach another endpoint or another ID. The engine refuses to create a
//! container, service, volume, config or secret whose name holds such a character, and node and
//! task IDs are its own, so for those kinds Go's request can only meet a 404: [`check`] answers
//! that 404 before anything is sent. A network may be named with any of them (finding 54), so a
//! network's ID is escaped as moby escapes it, which bollard passes on as it is. The DinD test
//! `TestDocker_NamesRefuseEscapedCharacters` shows all three. The raw reads escape every ID as
//! moby does and need no check.

use std::borrow::Cow;

use crate::error::{Error, ErrorKind};

/// The kinds of object a path names, each with the text the engine answers for one that is not
/// there.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Kind {
    /// `/containers/{id}`.
    Container,
    /// `/services/{id}`.
    Service,
    /// `/networks/{id}`.
    Network,
    /// `/volumes/{name}`.
    Volume,
    /// `/configs/{id}`.
    Config,
    /// `/secrets/{id}`.
    Secret,
    /// `/nodes/{id}`.
    Node,
    /// `/tasks/{id}`.
    Task,
}

impl Kind {
    /// The kind as moby's `trimID` names it.
    #[must_use]
    pub const fn name(self) -> &'static str {
        match self {
            Self::Container => "container",
            Self::Service => "service",
            Self::Network => "network",
            Self::Volume => "volume",
            Self::Config => "config",
            Self::Secret => "secret",
            Self::Node => "node",
            Self::Task => "task",
        }
    }

    /// What the engine answers for `id` when it names nothing of this kind (Docker 29, the DinD
    /// test's texts), as moby's client reports it.
    #[must_use]
    pub fn not_found(self, id: &str) -> String {
        let message = match self {
            Self::Container => format!("No such container: {id}"),
            Self::Service => format!("service {id} not found"),
            Self::Network => format!("network {id} not found"),
            Self::Volume => format!("volume {id} not found"),
            Self::Config => format!("config {id} not found"),
            Self::Secret => format!("secret {id} not found"),
            Self::Node => format!("node {id} not found"),
            Self::Task => format!("task {id} not found"),
        };
        format!("Error response from daemon: {message}")
    }
}

/// Whether moby's client writes `byte` into a path as it is (`url.URL.EscapedPath`: an ASCII
/// letter, a digit and `-_.~$&+,/:;=@`).
const fn kept_in_path(byte: u8) -> bool {
    byte.is_ascii_alphanumeric()
        || matches!(
            byte,
            b'-' | b'_'
                | b'.'
                | b'~'
                | b'$'
                | b'&'
                | b'+'
                | b','
                | b'/'
                | b':'
                | b';'
                | b'='
                | b'@'
        )
}

/// `id` as a bollard call on an object of `kind` puts it in its path, prefixed `context` in the
/// error: trimmed of surrounding space as moby's `trimID` does, then as it is, or escaped as moby
/// escapes it for a network.
///
/// # Errors
///
/// An empty ID (after the trim) with moby's `invalid <kind> name or ID: value is empty`, sent to
/// nobody; [`ErrorKind::NotFound`] with the engine's text when `id` holds a byte moby's client
/// would escape in a path and `kind` is one no object of which can be named so; nothing is sent.
pub fn check<'id>(context: &str, kind: Kind, id: &'id str) -> Result<Cow<'id, str>, Error> {
    let id = id.trim();
    if id.is_empty() {
        return Err(Error::new(
            ErrorKind::Other,
            format!(
                "{context}: invalid {} name or ID: value is empty",
                kind.name()
            ),
        ));
    }
    if id.bytes().all(kept_in_path) {
        Ok(Cow::Borrowed(id))
    } else if kind == Kind::Network {
        Ok(Cow::Owned(docker_client::raw_get::escape_id(id)))
    } else {
        Err(Error::new(
            ErrorKind::NotFound,
            format!("{context}: {}", kind.not_found(id)),
        ))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn an_id_moby_writes_as_it_is_passes() {
        for id in ["abc123", "web_1.x-y", "a:b@c", "x~y$z&w+v,u;t=s"] {
            assert_eq!(
                check("restart", Kind::Container, id),
                Ok(Cow::Borrowed(id)),
                "{id}"
            );
        }
    }

    #[test]
    fn an_id_moby_escapes_is_not_found_before_sending() {
        for id in ["a?b", "a#b", "a%41", "a b", "é", "a\"b", "a\\b", "a\nb"] {
            let error = check("restart", Kind::Container, id).unwrap_err();
            assert_eq!(error.kind(), ErrorKind::NotFound, "{id:?}");
            assert_eq!(
                error.to_string(),
                format!("restart: Error response from daemon: No such container: {id}")
            );
        }
    }

    #[test]
    fn a_network_id_moby_escapes_is_escaped() {
        for (id, want) in [
            ("rh?names", "rh%3Fnames"),
            ("rh#names", "rh%23names"),
            ("rh%41names", "rh%2541names"),
            ("rh names", "rh%20names"),
            ("rh/names", "rh/names"),
        ] {
            assert_eq!(
                check("remove network", Kind::Network, id).unwrap(),
                want,
                "{id}"
            );
        }
    }

    #[test]
    fn each_kind_s_missing_text_is_the_engine_s() {
        for (kind, want) in [
            (Kind::Container, "No such container: x"),
            (Kind::Service, "service x not found"),
            (Kind::Network, "network x not found"),
            (Kind::Volume, "volume x not found"),
            (Kind::Config, "config x not found"),
            (Kind::Secret, "secret x not found"),
            (Kind::Node, "node x not found"),
            (Kind::Task, "task x not found"),
        ] {
            assert_eq!(
                kind.not_found("x"),
                format!("Error response from daemon: {want}")
            );
        }
    }

    /// moby's `trimID`: surrounding space goes, and nothing left is refused before sending.
    #[test]
    fn an_id_is_trimmed_and_an_empty_one_refused() {
        assert_eq!(check("restart", Kind::Container, "  abc\n").unwrap(), "abc");
        let error = check("restart", Kind::Service, " \t").unwrap_err();
        assert_eq!(
            error.to_string(),
            "restart: invalid service name or ID: value is empty"
        );
        assert_eq!(
            check("restart", Kind::Container, " a?b ")
                .unwrap_err()
                .to_string(),
            "restart: Error response from daemon: No such container: a?b"
        );
    }
}
