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

//! What Go 1.26's `url.Parse` (`net/url/url.go`) decides about a URL, as far as the loader asks:
//! whether it parses, with Go's reason when not, and its scheme, host and whether it has
//! userinfo. The `url` crate is WHATWG's parser and disagrees with Go on what parses (a second
//! colon in an http host, an ASCII `%XX` in a host, a malformed escape in a path), so the rules
//! are Go's, line for line where they decide.

use std::net::{IpAddr, Ipv6Addr};

/// The parts of a parsed URL the loader reads.
pub(super) struct Url {
    /// Lowercased.
    pub(super) scheme: String,
    /// Unescaped, with its port: `[::1]:80`, `example.com`. Bytes, as Go's string may hold
    /// any.
    pub(super) host: Vec<u8>,
    /// Whether it has userinfo (`user@`, `user:password@`).
    pub(super) has_user: bool,
}

impl Url {
    /// Go's `URL.Hostname`: the host without a numeric port and without brackets.
    pub(super) fn hostname(&self) -> String {
        let mut host = self.host.as_slice();
        if let Some(colon) = host.iter().rposition(|&byte| byte == b':')
            && valid_optional_port(&host[colon..])
        {
            host = &host[..colon];
        }
        if let [b'[', inner @ .., b']'] = host {
            host = inner;
        }
        String::from_utf8_lossy(host).into_owned()
    }
}

/// The section a text is unescaped for, as Go's `encoding` modes.
#[derive(Clone, Copy, PartialEq, Eq)]
enum Mode {
    Path,
    Host,
    Zone,
    UserPassword,
    Fragment,
}

/// Go's `url.Parse`.
///
/// # Errors
///
/// Go's `url.Error` text, `parse "<url>": <reason>`.
pub(super) fn parse(raw: &str) -> Result<Url, String> {
    let (without_fragment, fragment) = raw.split_once('#').unwrap_or((raw, ""));
    let url = parse_reference(without_fragment)
        .map_err(|reason| format!("parse {without_fragment:?}: {reason}"))?;
    if !fragment.is_empty() {
        unescape(fragment.as_bytes(), Mode::Fragment)
            .map_err(|reason| format!("parse {raw:?}: {reason}"))?;
    }
    Ok(url)
}

/// Go's `parse(rawURL, false)`.
fn parse_reference(raw: &str) -> Result<Url, String> {
    if raw.bytes().any(|byte| byte < b' ' || byte == 0x7f) {
        return Err("net/url: invalid control character in URL".to_owned());
    }
    let mut url = Url {
        scheme: String::new(),
        host: Vec::new(),
        has_user: false,
    };
    if raw == "*" {
        return Ok(url);
    }
    let (scheme, rest) = scheme(raw)?;
    url.scheme = scheme.to_ascii_lowercase();
    let rest = if rest.ends_with('?') && rest.matches('?').count() == 1 {
        &rest[..rest.len() - 1]
    } else {
        rest.split_once('?').map_or(rest, |(before, _)| before)
    };
    if !rest.starts_with('/') {
        if !url.scheme.is_empty() {
            // A rootless path is opaque.
            return Ok(url);
        }
        let segment = rest.split_once('/').map_or(rest, |(segment, _)| segment);
        if segment.contains(':') {
            return Err("first path segment in URL cannot contain colon".to_owned());
        }
    }
    let mut path = rest;
    if (!url.scheme.is_empty() || !rest.starts_with("///")) && rest.starts_with("//") {
        let authority = &rest[2..];
        let (authority, remainder) = authority
            .find('/')
            .map_or((authority, ""), |slash| authority.split_at(slash));
        let (has_user, host) = parse_authority(&url.scheme, authority)?;
        url.has_user = has_user;
        url.host = host;
        path = remainder;
    }
    unescape(path.as_bytes(), Mode::Path)?;
    Ok(url)
}

/// Go's `getScheme`: the scheme and the rest, or no scheme when the text does not start with
/// one.
fn scheme(raw: &str) -> Result<(&str, &str), String> {
    for (index, byte) in raw.bytes().enumerate() {
        match byte {
            b'a'..=b'z' | b'A'..=b'Z' => {}
            b'0'..=b'9' | b'+' | b'-' | b'.' if index > 0 => {}
            b':' if index == 0 => return Err("missing protocol scheme".to_owned()),
            b':' => return Ok((&raw[..index], &raw[index + 1..])),
            _ => return Ok(("", raw)),
        }
    }
    Ok(("", raw))
}

/// Go's `parseAuthority`: whether there is userinfo, and the host.
fn parse_authority(scheme: &str, authority: &str) -> Result<(bool, Vec<u8>), String> {
    let at = authority.rfind('@');
    let host = parse_host(scheme, at.map_or(authority, |at| &authority[at + 1..]))?;
    let Some(at) = at else {
        return Ok((false, host));
    };
    let userinfo = &authority[..at];
    if !userinfo
        .chars()
        .all(|char| char.is_ascii_alphanumeric() || "-._:~!$&'()*+,;=%@".contains(char))
    {
        return Err("net/url: invalid userinfo".to_owned());
    }
    match userinfo.split_once(':') {
        None => {
            unescape(userinfo.as_bytes(), Mode::UserPassword)?;
        }
        Some((user, password)) => {
            unescape(user.as_bytes(), Mode::UserPassword)?;
            unescape(password.as_bytes(), Mode::UserPassword)?;
        }
    }
    Ok((true, host))
}

/// Go's `parseHost`: `host[:port]`, an IP literal in brackets, with Go 1.26's strict colons for
/// `http` and `https` (`urlstrictcolons=1`, the default).
fn parse_host(scheme: &str, host: &str) -> Result<Vec<u8>, String> {
    if let Some(open) = host.rfind('[') {
        if open > 0 {
            return Err("invalid IP-literal".to_owned());
        }
        let Some(close) = host.rfind(']') else {
            return Err("missing ']' in host".to_owned());
        };
        let colon_port = &host[close + 1..];
        if !valid_optional_port(colon_port.as_bytes()) {
            return Err(format!("invalid port {colon_port:?} after host"));
        }
        let unescaped_port = unescape(colon_port.as_bytes(), Mode::Host)?;
        let hostname = host.get(1..close).unwrap_or_default();
        let unescaped = match hostname.find("%25") {
            Some(zone) => {
                let mut address = unescape(&hostname.as_bytes()[..zone], Mode::Host)?;
                address.extend(unescape(&hostname.as_bytes()[zone..], Mode::Zone)?);
                address
            }
            None => unescape(hostname.as_bytes(), Mode::Host)?,
        };
        let text = String::from_utf8_lossy(&unescaped).into_owned();
        // Only an IPv6 address may be in brackets; an IPv4-mapped one is IPv6.
        match parse_addr(&text) {
            None => {
                return Err(format!(
                    "invalid host: ParseAddr({text:?}): unable to parse IP"
                ));
            }
            Some(IpAddr::V4(_)) => return Err("invalid IP-literal".to_owned()),
            Some(IpAddr::V6(_)) => {}
        }
        let mut literal = vec![b'['];
        literal.extend(unescaped);
        literal.push(b']');
        literal.extend(unescaped_port);
        return Ok(literal);
    }
    if let Some(first) = host.find(':') {
        let last = host.rfind(':').unwrap_or(first);
        let colon = if matches!(scheme, "http" | "https") {
            first
        } else {
            last
        };
        let colon_port = &host[colon..];
        if !valid_optional_port(colon_port.as_bytes()) {
            return Err(format!("invalid port {colon_port:?} after host"));
        }
    }
    unescape(host.as_bytes(), Mode::Host)
}

/// Go's `netip.ParseAddr` as `parseHost` uses it: an IPv4 or IPv6 address, the latter with an
/// optional non-empty zone.
fn parse_addr(text: &str) -> Option<IpAddr> {
    match text.split_once('%') {
        Some((address, zone)) if !zone.is_empty() => {
            address.parse::<Ipv6Addr>().ok().map(IpAddr::V6)
        }
        Some(_) => None,
        None => text.parse().ok(),
    }
}

/// Go's `validOptionalPort`: empty, or `:` and decimal digits.
fn valid_optional_port(port: &[u8]) -> bool {
    match port.split_first() {
        None => true,
        Some((b':', digits)) => digits.iter().all(u8::is_ascii_digit),
        Some(_) => false,
    }
}

/// Go's `unescape` for `mode`: the text with every `%XX` decoded, or Go's reason.
fn unescape(text: &[u8], mode: Mode) -> Result<Vec<u8>, String> {
    let escape_error = |from: usize| {
        let end = text.len().min(from + 3);
        format!(
            "invalid URL escape {:?}",
            String::from_utf8_lossy(&text[from..end])
        )
    };
    let host_like = matches!(mode, Mode::Host | Mode::Zone);
    let mut decoded = Vec::with_capacity(text.len());
    let mut index = 0;
    while let Some(&byte) = text.get(index) {
        if byte == b'%' {
            let (Some(&high), Some(&low)) = (text.get(index + 1), text.get(index + 2)) else {
                return Err(escape_error(index));
            };
            let (Some(high), Some(low)) = (hex(high), hex(low)) else {
                return Err(escape_error(index));
            };
            let is_percent = &text[index..index + 3] == b"%25";
            // A host may escape only non-ASCII bytes, and `%25`, which starts an IPv6 zone.
            if mode == Mode::Host && high < 8 && !is_percent {
                return Err(escape_error(index));
            }
            let value = high << 4 | low;
            // A zone may escape only what it could hold unescaped (and Windows' spaces).
            if mode == Mode::Zone && !is_percent && value != b' ' && host_escaped(value) {
                return Err(escape_error(index));
            }
            decoded.push(value);
            index += 3;
            continue;
        }
        if host_like && byte < 0x80 && host_escaped(byte) {
            return Err(format!(
                "invalid character {:?} in host name",
                char::from(byte).to_string()
            ));
        }
        decoded.push(byte);
        index += 1;
    }
    Ok(decoded)
}

const fn hex(byte: u8) -> Option<u8> {
    match byte {
        b'0'..=b'9' => Some(byte - b'0'),
        b'a'..=b'f' => Some(byte - b'a' + 10),
        b'A'..=b'F' => Some(byte - b'A' + 10),
        _ => None,
    }
}

/// Go's `shouldEscape(byte, encodeHost)`, the same for `encodeZone`: a host holds the
/// unreserved characters, the sub-delimiters, and `:`, `[`, `]`, `<`, `>` and `"`.
fn host_escaped(byte: u8) -> bool {
    !(byte.is_ascii_alphanumeric() || b"-_.~!$&'()*+,;=:[]<>\"".contains(&byte))
}
