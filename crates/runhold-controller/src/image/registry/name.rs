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
//! go-containerregistry's naming rules the client depends on (`pkg/name`, `internal/ipaddr`,
//! `internal/redact`), and the parts of Go's `net/url` its texts and checks read: a request URL
//! is kept as Go built it ([`GoUrl`]), because its host is compared as written (`matchesHost`)
//! and its text appears in a failure's detail.

use std::fmt;
use std::net::{IpAddr, Ipv4Addr, Ipv6Addr};

use runhold_protocol::registry::hostnorm::DEFAULT_REGISTRY;

/// Docker Hub's short name, which go-containerregistry rewrites to [`DEFAULT_REGISTRY`].
const DEFAULT_REGISTRY_ALIAS: &str = "docker.io";

/// A registry as go-containerregistry names it (`name.Registry`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct Registry(String);

impl Registry {
    /// `name.NewRegistry` of a reference's registry, which image parsing has already checked.
    pub(super) fn new(host: &str) -> Self {
        Self(match host {
            "" | DEFAULT_REGISTRY_ALIAS => DEFAULT_REGISTRY.to_owned(),
            other => other.to_owned(),
        })
    }

    /// `RegistryStr`.
    pub(super) fn as_str(&self) -> &str {
        &self.0
    }

    /// `Scheme`: plain HTTP for a private IPv4 address, `localhost:<port>`, `*.localhost` and a
    /// loopback, HTTPS for everything else. A plain-HTTP registry is still pinged over HTTPS
    /// first.
    pub(super) fn scheme(&self) -> &'static str {
        let name = self.0.as_str();
        let insecure = is_rfc1918(name)
            || name.starts_with("localhost:")
            || is_dot_localhost(name)
            || strip_port(name.strip_prefix("127.0.0.1"))
            || name == "::1"
            || strip_port(name.strip_prefix("[::1]"));
        if insecure { "http" } else { "https" }
    }
}

/// `isRFC1918`: the text before the first colon is a private IPv4 address.
fn is_rfc1918(name: &str) -> bool {
    let first = name.split(':').next().unwrap_or_default();
    first
        .parse::<Ipv4Addr>()
        .is_ok_and(|address| address.is_private())
}

/// `reLocal`: `.*\.localhost(?::\d{1,5})?$`.
fn is_dot_localhost(name: &str) -> bool {
    name.match_indices(".localhost")
        .any(|(at, found)| strip_port(Some(&name[at + found.len()..])))
}

/// Whether `rest` is empty or a port of one to five ASCII digits.
fn strip_port(rest: Option<&str>) -> bool {
    rest.is_some_and(|rest| {
        rest.is_empty()
            || rest.strip_prefix(':').is_some_and(|digits| {
                (1..=5).contains(&digits.len()) && digits.bytes().all(|byte| byte.is_ascii_digit())
            })
    })
}

/// A repository of a registry (`name.Repository`).
#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct Repository {
    pub(super) registry: Registry,
    pub(super) path: String,
}

impl Repository {
    /// The repository `path` of `host`; a single-component Docker Hub path gains `library/`.
    pub(super) fn new(host: &str, path: &str) -> Self {
        let registry = Registry::new(host);
        let path = if registry.as_str() == DEFAULT_REGISTRY && !path.contains('/') {
            format!("library/{path}")
        } else {
            path.to_owned()
        };
        Self { registry, path }
    }

    /// `Name`: the registry and the path.
    pub(super) fn name(&self) -> String {
        format!("{}/{}", self.registry.as_str(), self.path)
    }

    /// `Scope(transport.PullScope)`.
    pub(super) fn pull_scope(&self) -> String {
        format!("repository:{}:pull", self.path)
    }
}

/// A URL as Go's `url.URL` holds it after `url.Parse`: the scheme, the host as written, and the
/// path and query as sent.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(super) struct GoUrl {
    pub(super) scheme: String,
    /// `URL.Host`: the host and port as written, an IPv6 address in brackets.
    pub(super) host: String,
    /// The escaped path, `/` first (or empty).
    pub(super) path: String,
    /// `RawQuery`, without the `?`.
    pub(super) query: String,
}

impl GoUrl {
    /// `scheme://host/path?query`, built by the client.
    pub(super) fn new(scheme: &str, host: &str, path: &str, query: &str) -> Self {
        Self {
            scheme: scheme.to_owned(),
            host: host.to_owned(),
            path: path.to_owned(),
            query: query.to_owned(),
        }
    }

    /// An absolute URL a registry sent (a realm, a `Location`, a `Link`), split as `url.Parse`
    /// splits it; `None` when it is not absolute.
    pub(super) fn parse(text: &str) -> Option<Self> {
        let (scheme, rest) = text.split_once("://")?;
        if scheme.is_empty()
            || !scheme.starts_with(|first: char| first.is_ascii_alphabetic())
            || !scheme
                .chars()
                .all(|character| character.is_ascii_alphanumeric() || "+-.".contains(character))
        {
            return None;
        }
        let rest = rest.split_once('#').map_or(rest, |(before, _)| before);
        let authority_end = rest.find(['/', '?']).unwrap_or(rest.len());
        let authority = &rest[..authority_end];
        // A user name and password in the authority are not part of the host.
        let host = authority
            .rsplit_once('@')
            .map_or(authority, |(_, host)| host);
        let tail = &rest[authority_end..];
        let (path, query) = tail.split_once('?').unwrap_or((tail, ""));
        Some(Self {
            scheme: scheme.to_ascii_lowercase(),
            host: host.to_owned(),
            path: path.to_owned(),
            query: query.to_owned(),
        })
    }

    /// `URL.Hostname`: the host without its port or brackets.
    pub(super) fn hostname(&self) -> &str {
        hostname(&self.host)
    }

    /// The URL the request is sent to.
    pub(super) fn to_url(&self) -> Option<reqwest::Url> {
        reqwest::Url::parse(&self.to_string()).ok()
    }

    /// The URL as `redact.URL` writes it into an error: every query value except the allowed
    /// ones replaced, the query re-encoded in key order.
    pub(super) fn redacted(&self) -> String {
        let mut redacted = self.clone();
        redacted.query = encode_values(
            parse_query(&self.query)
                .into_iter()
                .map(|(key, values)| {
                    let values = if REDACT_ALLOWED.contains(&key.as_str()) {
                        values
                    } else {
                        vec!["REDACTED".to_owned(); values.len()]
                    };
                    (key, values)
                })
                .collect(),
        );
        redacted.to_string()
    }

    /// A URL built from a reqwest one (a resolved `Location` or `Link`).
    pub(super) fn from_url(url: &reqwest::Url) -> Self {
        let host = url.host_str().unwrap_or_default();
        let host = url
            .port()
            .map_or_else(|| host.to_owned(), |port| format!("{host}:{port}"));
        Self {
            scheme: url.scheme().to_owned(),
            host,
            path: url.path().to_owned(),
            query: url.query().unwrap_or_default().to_owned(),
        }
    }
}

impl fmt::Display for GoUrl {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(formatter, "{}://{}{}", self.scheme, self.host, self.path)?;
        if !self.query.is_empty() {
            write!(formatter, "?{}", self.query)?;
        }
        Ok(())
    }
}

/// The query keys `redact.URL` leaves readable.
const REDACT_ALLOWED: [&str; 7] = ["scope", "service", "mount", "from", "digest", "n", "last"];

/// `url.URL.Hostname` of a host as written.
pub(super) fn hostname(host: &str) -> &str {
    if let Some(rest) = host.strip_prefix('[') {
        return rest.find(']').map_or(rest, |end| &rest[..end]);
    }
    host.rfind(':').map_or(host, |colon| &host[..colon])
}

/// `url.ParseQuery` as `URL.Query` uses it, errors dropped: the pairs in order, grouped by key.
pub(super) fn parse_query(query: &str) -> Vec<(String, Vec<String>)> {
    let mut grouped: Vec<(String, Vec<String>)> = Vec::new();
    for pair in query.split('&') {
        if pair.is_empty() || pair.contains(';') {
            continue;
        }
        let (key, value) = pair.split_once('=').unwrap_or((pair, ""));
        let (Some(key), Some(value)) = (query_unescape(key), query_unescape(value)) else {
            continue;
        };
        match grouped.iter_mut().find(|(existing, _)| *existing == key) {
            Some((_, values)) => values.push(value),
            None => grouped.push((key, vec![value])),
        }
    }
    grouped
}

/// `url.Values.Encode`: keys in byte order, each value escaped with `QueryEscape`.
pub(super) fn encode_values(mut values: Vec<(String, Vec<String>)>) -> String {
    values.sort_by(|left, right| left.0.cmp(&right.0));
    let mut out = String::new();
    for (key, list) in &values {
        for value in list {
            if !out.is_empty() {
                out.push('&');
            }
            out.push_str(&query_escape(key));
            out.push('=');
            out.push_str(&query_escape(value));
        }
    }
    out
}

/// `url.QueryEscape`.
pub(super) fn query_escape(text: &str) -> String {
    let mut out = String::with_capacity(text.len());
    for byte in text.bytes() {
        match byte {
            b'A'..=b'Z' | b'a'..=b'z' | b'0'..=b'9' | b'-' | b'_' | b'.' | b'~' => {
                out.push(char::from(byte));
            }
            b' ' => out.push('+'),
            other => {
                out.push('%');
                out.push(char::from(b"0123456789ABCDEF"[usize::from(other >> 4)]));
                out.push(char::from(b"0123456789ABCDEF"[usize::from(other & 0x0f)]));
            }
        }
    }
    out
}

/// `url.QueryUnescape`; `None` on a malformed escape.
fn query_unescape(text: &str) -> Option<String> {
    let bytes = text.as_bytes();
    let mut out = Vec::with_capacity(bytes.len());
    let mut index = 0;
    while index < bytes.len() {
        match bytes[index] {
            b'%' => {
                let high = char::from(*bytes.get(index + 1)?).to_digit(16)?;
                let low = char::from(*bytes.get(index + 2)?).to_digit(16)?;
                out.push(u8::try_from(high * 16 + low).ok()?);
                index += 3;
            }
            b'+' => {
                out.push(b' ');
                index += 1;
            }
            other => {
                out.push(other);
                index += 1;
            }
        }
    }
    Some(String::from_utf8_lossy(&out).into_owned())
}

/// `canonicalAddress`: `host` with the scheme's default port when it names none.
fn canonical_address(host: &str, scheme: &str) -> String {
    let default_port = match scheme {
        "http" => "80",
        "https" => "443",
        _ => "",
    };
    let colons = host.matches(':').count();
    if colons == 1 || (colons >= 2 && host.contains("]:")) {
        let Some((name, port)) = split_host_port(host) else {
            return host.to_owned();
        };
        return join_host_port(name, if port.is_empty() { default_port } else { port });
    }
    join_host_port(host, default_port)
}

/// `net.SplitHostPort`, enough for a URL's host.
fn split_host_port(host: &str) -> Option<(&str, &str)> {
    let colon = host.rfind(':')?;
    let (name, port) = (&host[..colon], &host[colon + 1..]);
    if let Some(inner) = name.strip_prefix('[') {
        return inner.strip_suffix(']').map(|inner| (inner, port));
    }
    (!name.contains(':') && !name.contains('[') && !name.contains(']')).then_some((name, port))
}

/// `net.JoinHostPort`.
fn join_host_port(host: &str, port: &str) -> String {
    if host.contains(':') {
        format!("[{host}]:{port}")
    } else {
        format!("{host}:{port}")
    }
}

/// `matchesHost`: whether `url`'s host is `registry`'s, each with `scheme`'s default port.
pub(super) fn matches_host(registry: &str, url: &GoUrl, scheme: &str) -> bool {
    canonical_address(&url.host, scheme) == canonical_address(registry, scheme)
}

/// `ipaddr.IsPrivateOrLinkLocal`: a loopback, link-local, private or unspecified address,
/// spelled as `netip` or as `inet_aton` reads it.
pub(super) fn is_private_or_link_local(host: &str) -> bool {
    let host = host.split_once('%').map_or(host, |(address, _)| address);
    let address = host
        .parse::<IpAddr>()
        .ok()
        .map(|address| match address {
            IpAddr::V6(v6) => v6.to_ipv4_mapped().map_or(IpAddr::V6(v6), IpAddr::V4),
            v4 @ IpAddr::V4(_) => v4,
        })
        .or_else(|| legacy_ipv4(host).map(IpAddr::V4));
    match address {
        Some(IpAddr::V4(v4)) => {
            v4.is_loopback()
                || v4.is_link_local()
                || (v4.octets()[..3] == [224, 0, 0])
                || v4.is_private()
                || v4.is_unspecified()
        }
        Some(IpAddr::V6(v6)) => {
            v6.is_loopback()
                || is_v6_link_local_unicast(v6)
                || v6.segments()[0] == 0xff02
                || (v6.segments()[0] & 0xfe00) == 0xfc00
                || v6.is_unspecified()
        }
        None => false,
    }
}

const fn is_v6_link_local_unicast(address: Ipv6Addr) -> bool {
    (address.segments()[0] & 0xffc0) == 0xfe80
}

/// `parseLegacyIPv4`: one to four parts, each in Go's base-0 syntax, the last filling the rest.
fn legacy_ipv4(host: &str) -> Option<Ipv4Addr> {
    let parts: Vec<&str> = host.split('.').collect();
    if parts.is_empty() || parts.len() > 4 {
        return None;
    }
    let mut octets = [0_u8; 4];
    let (last, leading) = parts.split_last()?;
    for (index, part) in leading.iter().enumerate() {
        octets[index] = u8::try_from(parse_base0(part)?).ok()?;
    }
    let bits = [32_u32, 24, 16, 8][leading.len()];
    let value = parse_base0(last)?;
    if bits < 32 && value >> bits != 0 {
        return None;
    }
    let value = u32::try_from(value).ok()?;
    for (index, octet) in octets.iter_mut().enumerate().skip(leading.len()) {
        let shift = 8 * (3 - u32::try_from(index).ok()?);
        *octet = u8::try_from((value >> shift) & 0xff).ok()?;
    }
    Some(Ipv4Addr::from(octets))
}

/// `strconv.ParseUint(text, 0, 64)` without underscores: `0x`, `0o`, `0b` or a leading `0`
/// choose the base.
fn parse_base0(text: &str) -> Option<u64> {
    let lower = text.to_ascii_lowercase();
    let (digits, radix) = if let Some(hex) = lower.strip_prefix("0x") {
        (hex, 16)
    } else if let Some(octal) = lower.strip_prefix("0o") {
        (octal, 8)
    } else if let Some(binary) = lower.strip_prefix("0b") {
        (binary, 2)
    } else if lower.len() > 1 && lower.starts_with('0') {
        (&lower[1..], 8)
    } else {
        (lower.as_str(), 10)
    };
    if digits.is_empty() || digits.starts_with('+') {
        return None;
    }
    u64::from_str_radix(digits, radix).ok()
}
