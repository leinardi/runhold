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

//! One spelling per registry host, so that config entries, resolved image references and
//! credential lookups agree (`internal/registry/hostnorm`).

use std::net::Ipv6Addr;

use crate::go_text;

/// go-containerregistry's `name.DefaultRegistry`, where every Docker Hub spelling folds.
pub const DEFAULT_REGISTRY: &str = "index.docker.io";

/// The historical spellings of Docker Hub's registry; the last is `https://index.docker.io/v1/`
/// with its scheme and trailing slash stripped.
const DOCKER_HUB_ALIASES: [&str; 4] = [
    "docker.io",
    "index.docker.io",
    "registry-1.docker.io",
    "index.docker.io/v1",
];

/// A host that does not name a registry.
#[derive(Clone, Debug, PartialEq, Eq, thiserror::Error)]
pub enum HostError {
    /// The host strips down to nothing, though it was not blank.
    #[error("registry host {}: strips down to an empty authority", go_text::quote(.0))]
    EmptyAuthority(String),
    /// The host is not an RFC 3986 authority.
    #[error(
        "registry host {}: registries must be valid RFC 3986 URI authorities: {}",
        go_text::quote(.host),
        .stripped
    )]
    NotAnAuthority {
        /// The host as given.
        host: String,
        /// What was left of it after normalisation.
        stripped: String,
    },
}

/// The canonical spelling of a registry host (`hostnorm.Normalize`): surrounding white space, an
/// `https://` or `http://` scheme and trailing slashes stripped, lower-cased as Go does, every
/// Docker Hub alias folded onto [`DEFAULT_REGISTRY`]. A blank host is Docker Hub too.
///
/// # Errors
///
/// When the host strips down to nothing without being blank (`https://`, `/`), which must not
/// silently bind credentials to Docker Hub, or is not an authority go-containerregistry accepts.
pub fn normalize(host: &str) -> Result<String, HostError> {
    let original = host.trim();
    let lowered = go_text::to_lower(original);
    let without_scheme = lowered.strip_prefix("https://").unwrap_or(&lowered);
    let without_scheme = without_scheme
        .strip_prefix("http://")
        .unwrap_or(without_scheme);
    let stripped = without_scheme.trim_end_matches('/');
    if stripped.is_empty() {
        if original.is_empty() {
            return Ok(DEFAULT_REGISTRY.to_owned());
        }
        return Err(HostError::EmptyAuthority(host.to_owned()));
    }
    if DOCKER_HUB_ALIASES.contains(&stripped) {
        return Ok(DEFAULT_REGISTRY.to_owned());
    }
    if !is_authority(stripped) {
        return Err(HostError::NotAnAuthority {
            host: host.to_owned(),
            stripped: stripped.to_owned(),
        });
    }
    Ok(stripped.to_owned())
}

/// go-containerregistry's `checkRegistry`: `url.Parse("//" + name)` succeeds and its host is
/// `name` itself, under Go 1.26's `net/url`.
///
/// That holds when nothing in `name` ends the authority or is decoded by the parse: no `/`, `?`,
/// `#` or `@`, no `%` (an escape either fails or changes the host), no control byte, and only the
/// ASCII bytes `net/url` allows in a host. A port after the last colon is digits; a bracketed
/// host must open the name, close before the port and be an IPv6 address that is not IPv4.
fn is_authority(name: &str) -> bool {
    if name
        .bytes()
        .any(|byte| byte.is_ascii() && !allowed_in_host(byte))
    {
        return false;
    }
    match name.rfind('[') {
        Some(0) => {
            let Some(close) = name.rfind(']') else {
                return false;
            };
            // Ipv6Addr refuses a plain IPv4 address and takes an IPv4-mapped one, as
            // netip.ParseAddr with Is4 does.
            valid_optional_port(&name[close + 1..]) && name[1..close].parse::<Ipv6Addr>().is_ok()
        }
        Some(_) => false,
        None => match name.rfind(':') {
            Some(colon) => valid_optional_port(&name[colon..]),
            None => true,
        },
    }
}

/// Go's `validOptionalPort`: empty, or a colon and digits.
fn valid_optional_port(port: &str) -> bool {
    port.is_empty()
        || port
            .strip_prefix(':')
            .is_some_and(|digits| digits.bytes().all(|byte| byte.is_ascii_digit()))
}

/// The ASCII bytes `net/url` leaves unescaped in a host (`shouldEscape(c, encodeHost)` is false),
/// less `%`, which never survives a parse unchanged.
const fn allowed_in_host(byte: u8) -> bool {
    byte.is_ascii_alphanumeric()
        || matches!(
            byte,
            b'-' | b'_'
                | b'.'
                | b'~'
                | b'!'
                | b'$'
                | b'&'
                | b'\''
                | b'('
                | b')'
                | b'*'
                | b'+'
                | b','
                | b';'
                | b'='
                | b':'
                | b'['
                | b']'
                | b'<'
                | b'>'
                | b'"'
        )
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Go: `TestNormalize` (`internal/registry/hostnorm`)
    #[test]
    fn normalize_cases() {
        let cases = [
            ("", Some("index.docker.io")),
            ("docker.io", Some("index.docker.io")),
            ("index.docker.io", Some("index.docker.io")),
            ("registry-1.docker.io", Some("index.docker.io")),
            ("https://index.docker.io/v1/", Some("index.docker.io")),
            ("GHCR.IO", Some("ghcr.io")),
            ("https://ghcr.io/", Some("ghcr.io")),
            (
                "registry.example.com:5000",
                Some("registry.example.com:5000"),
            ),
            ("not a host/with spaces", None),
            ("https://", None),
            ("http:///", None),
            ("/", None),
        ];
        for (host, want) in cases {
            assert_eq!(normalize(host).ok().as_deref(), want, "{host:?}");
        }
    }
}
