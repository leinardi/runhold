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

//! Addresses and prefixes as moby's types hold them: Go's `netip.Addr` and `netip.Prefix`, read
//! from the engine's text (`UnmarshalText`, where an empty text is the zero value) and written back
//! with `String`. The engine writes them canonically; reading them again checks the text as Go's
//! decoder does, so an answer Go would refuse is refused here too.

use std::net::{IpAddr, Ipv6Addr};

/// `netip.ParseAddr` then `String`: `None` for the zero value (an empty text), an error for a text
/// Go refuses. An IPv6 zone (`fe80::1%eth0`) is kept.
pub(crate) fn addr(text: &str) -> Result<Option<String>, String> {
    if text.is_empty() {
        return Ok(None);
    }
    let refused = || format!("ParseAddr({}): unable to parse IP", go_quote(text));
    if let Some((address, zone)) = text.split_once('%') {
        let address: Ipv6Addr = address.parse().map_err(|_| refused())?;
        if zone.is_empty() {
            return Err(format!(
                "ParseAddr({}): zone must be a non-empty string",
                go_quote(text)
            ));
        }
        return Ok(Some(format!("{address}%{zone}")));
    }
    let address: IpAddr = text.parse().map_err(|_| refused())?;
    Ok(Some(address.to_string()))
}

/// `netip.ParsePrefix` then `String`: `None` for the zero value (an empty text), an error with
/// Go's text for a text Go refuses (a zone, bits with a sign or a leading zero, or out of range).
pub(crate) fn prefix(text: &str) -> Result<Option<String>, String> {
    if text.is_empty() {
        return Ok(None);
    }
    let refused = |why: &str| format!("netip.ParsePrefix({}): {why}", go_quote(text));
    let (address, bits) = text.rsplit_once('/').ok_or_else(|| refused("no '/'"))?;
    let parsed = addr(address).map_err(|error| refused(&error))?;
    let parsed = parsed.ok_or_else(|| {
        refused(&format!(
            "ParseAddr({}): unable to parse IP",
            go_quote(address)
        ))
    })?;
    if parsed.contains('%') {
        return Err(refused("IPv6 zones cannot be present in a prefix"));
    }
    // strconv.Atoi takes a sign, which Go refuses separately, as it does a leading zero.
    let bad_bits = || refused(&format!("bad bits after slash: {}", go_quote(bits)));
    if bits.len() > 1 && !matches!(bits.as_bytes()[0], b'1'..=b'9') {
        return Err(bad_bits());
    }
    let bits: u32 = if bits.bytes().all(|byte| byte.is_ascii_digit()) {
        bits.parse().map_err(|_| bad_bits())?
    } else {
        return Err(bad_bits());
    };
    let max = if parsed.contains(':') { 128 } else { 32 };
    if bits > max {
        return Err(refused("prefix length out of range"));
    }
    Ok(Some(format!("{parsed}/{bits}")))
}

fn go_quote(text: &str) -> String {
    runhold_protocol::go_text::quote(text)
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Go: `netip.ParseAddr` and `netip.ParsePrefix` of each text, then `String` (go1.26). An
    /// address Go refuses for a reason other than an empty zone is refused here with Go's
    /// catch-all text (finding 53).
    #[test]
    fn texts_read_as_go_reads_them() {
        let addresses = [
            ("", None),
            ("0.0.0.0", Some("0.0.0.0")),
            ("::", Some("::")),
            ("FD00:0::1", Some("fd00::1")),
            ("fe80::1%eth0", Some("fe80::1%eth0")),
            ("::ffff:1.2.3.4", Some("::ffff:1.2.3.4")),
            ("::1.2.3.4", Some("::102:304")),
            ("::ffff:0:1.2.3.4", Some("::ffff:0:102:304")),
            ("1:0:0:0:0:0:0:8", Some("1::8")),
            ("1:0:0:2:0:0:0:8", Some("1:0:0:2::8")),
            ("64:ff9b::1.2.3.4", Some("64:ff9b::102:304")),
        ];
        for (text, want) in addresses {
            assert_eq!(addr(text), Ok(want.map(str::to_owned)), "{text:?}");
        }
        for refused in [
            "10.0.0.256",
            "010.0.0.1",
            "1.2.3.4%eth0",
            "abc",
            "1.2.3",
            "::ffff:01.2.3.4",
            " 1.2.3.4",
            "[::1]",
        ] {
            assert!(addr(refused).is_err(), "{refused:?}");
        }
        assert_eq!(
            addr("fe80::1%"),
            Err(r#"ParseAddr("fe80::1%"): zone must be a non-empty string"#.to_owned())
        );
        let prefixes = [
            ("10.0.0.0/8", Ok("10.0.0.0/8")),
            ("fd00::/64", Ok("fd00::/64")),
            ("10.0.0.1/8", Ok("10.0.0.1/8")),
            ("::ffff:1.2.3.4/104", Ok("::ffff:1.2.3.4/104")),
            ("0.0.0.0/0", Ok("0.0.0.0/0")),
            ("::/0", Ok("::/0")),
            ("FD00::/64", Ok("fd00::/64")),
            ("::1.2.3.4/128", Ok("::102:304/128")),
            (
                "10.0.0.0/33",
                Err(r#"netip.ParsePrefix("10.0.0.0/33"): prefix length out of range"#),
            ),
            (
                "10.0.0.0/08",
                Err(r#"netip.ParsePrefix("10.0.0.0/08"): bad bits after slash: "08""#),
            ),
            (
                "10.0.0.0/+8",
                Err(r#"netip.ParsePrefix("10.0.0.0/+8"): bad bits after slash: "+8""#),
            ),
            (
                "fe80::%x/64",
                Err(
                    r#"netip.ParsePrefix("fe80::%x/64"): IPv6 zones cannot be present in a prefix"#,
                ),
            ),
            ("10.0.0.0", Err(r#"netip.ParsePrefix("10.0.0.0"): no '/'"#)),
            (
                "10.0.0.0/",
                Err(r#"netip.ParsePrefix("10.0.0.0/"): bad bits after slash: """#),
            ),
            (
                "/8",
                Err(r#"netip.ParsePrefix("/8"): ParseAddr(""): unable to parse IP"#),
            ),
            (
                "10.0.0.0/ 8",
                Err(r#"netip.ParsePrefix("10.0.0.0/ 8"): bad bits after slash: " 8""#),
            ),
            (
                "10.0.0.0/00",
                Err(r#"netip.ParsePrefix("10.0.0.0/00"): bad bits after slash: "00""#),
            ),
        ];
        for (text, want) in prefixes {
            let want = want
                .map(|value| Some(value.to_owned()))
                .map_err(str::to_owned);
            assert_eq!(prefix(text), want, "{text:?}");
        }
        assert_eq!(prefix(""), Ok(None));
        assert!(prefix("10.0.0.0/8/8").is_err());
    }
}
