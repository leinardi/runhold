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

//! The Go library behaviour the rules lean on, against what Go 1.26.11 answered for the same
//! inputs (a scratch test over `ParseByteSize`, `netip.ParsePrefix`, `hostnorm.Normalize`,
//! `url.Parse`, `time.LoadLocation` and robfig's `ParseStandard`), and the cron fixture's rows.

use serde_json::Value;

use super::maintenance::is_zone;
use super::{cron, hostnorm, url};
use crate::config::{IpPrefix, parse_byte_size};

/// Go: `TestParseByteSize`
#[test]
fn parse_byte_size_reads_go_sizes() {
    for (text, want) in [
        ("5GB", Some(5_000_000_000)),
        ("512MB", Some(512_000_000)),
        ("1.5GB", Some(1_500_000_000)),
        ("100", Some(100)),
        ("0", Some(0)),
        ("not-a-size", None),
        ("-5GB", None),
    ] {
        assert_eq!(parse_byte_size(text).ok(), want, "{text}");
    }
}

/// `ParseByteSize` on Go's float syntax and its errors; past `u64` (and a NaN) the value is
/// arm64's conversion, where amd64 answers 2^63.
#[test]
fn parse_byte_size_matches_go() {
    const AMD64_OVERFLOW: u64 = 9_223_372_036_854_775_808;
    let cases: &[(&str, Result<u64, &str>)] = &[
        ("5gb", Ok(5_000_000_000)),
        ("5 GB", Ok(5_000_000_000)),
        (" 5GB ", Ok(5_000_000_000)),
        ("5B", Ok(5)),
        ("5kb", Ok(5000)),
        ("5TB", Ok(5_000_000_000_000)),
        ("5PB", Ok(5_000_000_000_000_000)),
        (
            "5KiB",
            Err("parse byte size \"5KiB\": strconv.ParseFloat: parsing \"5Ki\": invalid syntax"),
        ),
        ("1e3", Ok(1000)),
        ("1e3KB", Ok(1_000_000)),
        ("-0", Ok(0)),
        ("-0GB", Ok(0)),
        ("+5", Ok(5)),
        ("1_000", Ok(1000)),
        ("1_0.5", Ok(10)),
        ("1__0", Err("byte size \"1__0\": unrecognized unit")),
        ("_1", Err("byte size \"_1\": unrecognized unit")),
        ("0x10", Err("byte size \"0x10\": unrecognized unit")),
        ("0x1", Err("byte size \"0x1\": unrecognized unit")),
        ("0x", Err("byte size \"0x\": unrecognized unit")),
        ("0b101", Err("byte size \"0b101\": unrecognized unit")),
        ("0x1p4", Ok(16)),
        ("0x1p4KB", Ok(16_000)),
        ("0x_1p0", Ok(1)),
        ("1e400", Err("byte size \"1e400\": unrecognized unit")),
        ("1e-400", Ok(0)),
        (".5KB", Ok(500)),
        ("5.", Ok(5)),
        (".", Err("byte size \".\": unrecognized unit")),
        ("", Err("byte size \"\": unrecognized unit")),
        ("1e", Err("byte size \"1e\": unrecognized unit")),
        (
            "GB",
            Err("parse byte size \"GB\": strconv.ParseFloat: parsing \"\": invalid syntax"),
        ),
        (
            "1,5GB",
            Err("parse byte size \"1,5GB\": strconv.ParseFloat: parsing \"1,5\": invalid syntax"),
        ),
        ("+nan", Err("byte size \"+nan\": unrecognized unit")),
        ("1e19", Ok(10_000_000_000_000_000_000)),
        ("inf", Ok(u64::MAX)),
        ("+Inf", Ok(u64::MAX)),
        ("infinity", Ok(u64::MAX)),
        ("1e20", Ok(u64::MAX)),
        ("nan", Ok(0)),
    ];
    for (text, want) in cases {
        let got = parse_byte_size(text).map_err(|error| error.to_string());
        assert_eq!(got, want.map_err(str::to_owned), "{text}");
    }
    assert_ne!(
        u64::MAX,
        AMD64_OVERFLOW,
        "the documented difference between the two"
    );
}

/// `netip.ParsePrefix` after `strings.TrimSpace`, as `clientip.ParsePrefixes` reads an entry.
#[test]
fn ip_prefix_parses_as_go() {
    for (text, valid) in [
        ("10.0.0.0/24", true),
        ("fd00::/64", true),
        ("10.0.0.1/24", true),
        (" 10.0.0.0/8 ", true),
        ("::ffff:10.0.0.0/104", true),
        ("0.0.0.0/0", true),
        ("::/0", true),
        ("1.2.3.4/32", true),
        ("::1.2.3.4/128", true),
        ("1:2:3:4:5:6:7:8/64", true),
        ("10.0.0.1", false),
        ("10.0.0.0/33", false),
        ("10.0.0.0/024", false),
        ("10.0.0.0/", false),
        ("/24", false),
        ("010.0.0.0/8", false),
        ("fe80::1%eth0/64", false),
        ("10.0.0.0/+8", false),
        ("1.2.3/8", false),
        ("::/129", false),
        ("10.0.0.0/8/8", false),
        ("[::1]/128", false),
        ("1::2::3/64", false),
        ("a/b", false),
    ] {
        assert_eq!(IpPrefix::parse(text).is_ok(), valid, "{text}");
    }
    let refusals = [
        ("10.0.0.1", "netip.ParsePrefix(\"10.0.0.1\"): no '/'"),
        (
            "10.0.0.0/33",
            "netip.ParsePrefix(\"10.0.0.0/33\"): prefix length out of range",
        ),
        (
            "10.0.0.0/024",
            "netip.ParsePrefix(\"10.0.0.0/024\"): bad bits after slash: \"024\"",
        ),
        (
            "fe80::1%eth0/64",
            "netip.ParsePrefix(\"fe80::1%eth0/64\"): IPv6 zones cannot be present in a prefix",
        ),
    ];
    for (text, reason) in refusals {
        assert_eq!(IpPrefix::parse(text), Err(reason.to_owned()));
    }
}

/// Go: `TestNormalize` (`internal/registry/hostnorm`), and the hosts the scratch run added.
#[test]
fn normalize_registry_hosts_as_go() {
    for (host, want) in [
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
        ("[::1]:5000", Some("[::1]:5000")),
        ("ex_ample.com", Some("ex_ample.com")),
        ("é.com", Some("é.com")),
        ("a:5000:", Some("a:5000:")),
        ("x:", Some("x:")),
        (":5000", Some(":5000")),
        ("   ", Some("index.docker.io")),
        ("not a host/with spaces", None),
        ("https://", None),
        ("http:///", None),
        ("/", None),
        ("a@b", None),
        ("a?b", None),
        ("a#b", None),
        ("a%41b", None),
        ("a%C3%A9", None),
        ("[::1", None),
        ("a:b:c", None),
        ("host:port", None),
        ("a/b", None),
        ("a b", None),
    ] {
        assert_eq!(hostnorm::normalize(host).ok().as_deref(), want, "{host:?}");
    }
    assert_eq!(
        hostnorm::normalize("https://"),
        Err("registry host \"https://\": strips down to an empty authority".to_owned())
    );
    assert_eq!(
        hostnorm::normalize("a%C3%A9"),
        Err(
            "registry host \"a%C3%A9\": registries must be valid RFC 3986 URI authorities: \
             a%c3%a9"
                .to_owned()
        )
    );
}

/// `url.Parse`'s answer: an error, or the scheme, the host name and whether there is userinfo.
#[test]
fn url_parses_as_go() {
    let parsed =
        |text: &str| url::parse(text).map(|url| (url.scheme.clone(), url.hostname(), url.has_user));
    let ok = |scheme: &str, hostname: &str, user: bool| {
        Ok::<_, String>((scheme.to_owned(), hostname.to_owned(), user))
    };
    for (text, want) in [
        (
            "https://example.local/audit",
            ok("https", "example.local", false),
        ),
        ("/audit", ok("", "", false)),
        ("ftp://collector/audit", ok("ftp", "collector", false)),
        ("https:///audit", ok("https", "", false)),
        ("http://:8080/audit", ok("http", "", false)),
        (
            "https://user:pass@example.local/audit",
            ok("https", "example.local", true),
        ),
        ("https://user@x/", ok("https", "x", true)),
        ("HTTPS://X/", ok("https", "X", false)),
        ("http://[::1]:80/", ok("http", "::1", false)),
        ("http://x/a b", ok("http", "x", false)),
        ("http://x%c3%a9/", ok("http", "xé", false)),
        (
            "http://[fe80::1%25eth0]/",
            ok("http", "fe80::1%eth0", false),
        ),
        ("https://x?q", ok("https", "x", false)),
        ("http://x", ok("http", "x", false)),
        ("https:x", ok("https", "", false)),
        ("http:", ok("http", "", false)),
        ("http://x/?%zz", ok("http", "x", false)),
        ("http://u@s@x/", ok("http", "x", true)),
        ("http://x:/", ok("http", "x", false)),
        ("http://*/", ok("http", "*", false)),
    ] {
        assert_eq!(parsed(text), want, "{text}");
    }
    for (text, reason) in [
        ("http://x:y:z/", "invalid port \":y:z\" after host"),
        ("http://[1.2.3.4]/", "invalid IP-literal"),
        ("http://x/%zz", "invalid URL escape \"%zz\""),
        ("http://x/#%zz", "invalid URL escape \"%zz\""),
        ("http://x y/", "invalid character \" \" in host name"),
        (
            "http://x\u{1}/",
            "net/url: invalid control character in URL",
        ),
        ("http://x%41/", "invalid URL escape \"%41\""),
        ("http://x:80a/", "invalid port \":80a\" after host"),
        (
            "1http://x",
            "first path segment in URL cannot contain colon",
        ),
        ("http://us%zzer@x/", "invalid URL escape \"%zz\""),
        ("http://u^@x/", "net/url: invalid userinfo"),
        ("http://[::1/", "missing ']' in host"),
        ("http://a[::1]/", "invalid IP-literal"),
        ("http://[::1]x/", "invalid port \"x\" after host"),
    ] {
        let error = parsed(text).expect_err(text);
        assert!(error.ends_with(reason), "{text}: {error}");
        assert!(error.starts_with("parse \""), "{text}: {error}");
    }
}

/// `time.LoadLocation` on this host's zoneinfo: `UTC` and `Local` always, an IANA name only as
/// spelled. A name only Go's fallback `$GOROOT/lib/time/zoneinfo.zip` holds (`US/Eastern` on a
/// host without the legacy links) is not checked: a shipped image has no `GOROOT`.
#[test]
fn zones_load_as_go() {
    for name in ["UTC", "Local"] {
        assert!(is_zone(name), "{name}");
    }
    for name in [
        "utc",
        "europe/berlin",
        "Not/A_Zone",
        "../etc/passwd",
        "/etc/localtime",
        "Europe/",
        "",
    ] {
        assert!(!is_zone(name), "{name:?}");
    }
    if jiff::tz::db().get("Europe/Berlin").is_ok() {
        for name in ["Europe/Berlin", "Etc/GMT+5"] {
            assert!(is_zone(name), "{name}");
        }
    }
}

/// robfig's `ParseStandard` errors, word for word, and difference 4's refusals.
#[test]
fn cron_specs_parse_as_robfig() {
    for spec in [
        "0 4 * * *",
        "*/5 * * * *",
        "+5 * * * *",
        "*/60 * * * *",
        "0 0 1-31 1-12 0-6",
        "0 0 * * sun",
        "0 0 * * MON,WED-FRI",
        "?/5 * * * *",
        "  0  4  *  *  *  ",
        "0,,5 * * * *",
        ",0 * * * *",
        "0\t4 * * *",
        "5/10 * * * *",
        "0 0 * jan-dec/2 *",
    ] {
        assert_eq!(cron::parse_standard(spec).map(drop), Ok(()), "{spec:?}");
    }
    for (spec, reason) in [
        ("@reboot", "unrecognized descriptor: @reboot"),
        ("@Daily", "unrecognized descriptor: @Daily"),
        ("@daily ", "unrecognized descriptor: @daily "),
        (
            "0-59/0 * * * *",
            "step of range should be a positive number: 0-59/0",
        ),
        ("1-2-3 * * * *", "too many hyphens: 1-2-3"),
        ("*/5/2 * * * *", "too many slashes: */5/2"),
        (
            "-1 * * * *",
            "failed to parse int from : strconv.Atoi: parsing \"\": invalid syntax",
        ),
        (
            "5-1 * * * *",
            "beginning of range (5) beyond end of range (1): 5-1",
        ),
        ("0 0 0 * *", "beginning of range (0) below minimum (1): 0"),
        ("0 24 * * *", "end of range (24) above maximum (23): 24"),
        ("0 0 * 13 *", "end of range (13) above maximum (12): 13"),
        (
            "0 0 * * Sunday",
            "failed to parse int from Sunday: strconv.Atoi: parsing \"Sunday\": invalid syntax",
        ),
        (
            "* * * * * *",
            "expected exactly 5 fields, found 6: [* * * * * *]",
        ),
        (
            "99999999999999999999 * * * *",
            "failed to parse int from 99999999999999999999: strconv.Atoi: parsing \
             \"99999999999999999999\": value out of range",
        ),
    ] {
        assert_eq!(
            cron::parse_standard(spec).map(drop),
            Err(reason.to_owned()),
            "{spec:?}"
        );
    }
}

const CRON_FIXTURE: &str = include_str!("../../../../../testenv/fixtures/cron/next_fire.json");

/// Every row of `testenv/fixtures/cron/next_fire.json` parses where Go's did and fails where it
/// failed, with Go's text, but for the rows the fixture marks refused by difference 4.
#[test]
fn the_cron_fixture_rows_parse_as_go() {
    let fixture: Value = serde_json::from_str(CRON_FIXTURE).expect("the fixture is JSON");
    let rows = fixture["rows"].as_array().expect("rows");
    assert_eq!(rows.len(), 35, "the fixture's rows");
    for row in rows {
        let spec = row["input"].as_str().expect("an input");
        let got = cron::parse_standard(spec).map(drop);
        if row["expect"]["rust"] == "refuse" {
            assert_eq!(row["expect"]["difference"], 4, "{spec}");
            assert!(got.is_err(), "{spec}: difference 4");
            continue;
        }
        match row["go"]["error"].as_str() {
            Some(error) => assert_eq!(got, Err(error.to_owned()), "{spec}"),
            None => assert_eq!(got, Ok(()), "{spec}"),
        }
    }
}
