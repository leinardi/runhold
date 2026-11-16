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

//! Go reference values for `Config::load` and `Config::permit`, printed by a portgen run of
//! `internal/composeauth` (go1.26.11): `$DIR` and `$ROOT` stand for the test's directory.

use std::fmt::Write as _;
use std::fs;
use std::os::unix::fs::PermissionsExt as _;

use super::{dir_str, dir_with};
use crate::compose::auth::{CONFIG_FILE_NAME, Config, MAX_HOSTS, PermitError, Resolution};

/// What Go's `Load` returned: the refusal's text, or the advertised hosts and the reason the set
/// is incomplete.
#[derive(Debug)]
enum Want {
    Refused(&'static str),
    Loaded {
        hosts: &'static [&'static str],
        incomplete: Option<&'static str>,
    },
}

struct Row {
    name: &'static str,
    input: &'static [u8],
    want: Want,
}

/// What Go's `Permit` returned when it refused.
enum Kind {
    Refused(&'static str),
    NoCredential(&'static str),
}

fn check(name: &str, got: Result<Config, String>, want: &Want, root: &str) {
    match (got, want) {
        (Err(text), Want::Refused(expected)) => {
            let expected = expected.replace("$DIR", root).replace("$ROOT", root);
            assert_eq!(text, expected, "{name}");
        }
        (Ok(config), Want::Loaded { hosts, incomplete }) => {
            assert_eq!(config.hosts(), *hosts, "{name}");
            assert_eq!(config.incomplete_reason(), *incomplete, "{name}");
            assert_eq!(config.is_complete(), incomplete.is_none(), "{name}");
        }
        (got, want) => panic!("{name}: got {got:?}, want {want:?}"),
    }
}

fn load_bytes(input: &[u8]) -> (tempfile::TempDir, Result<Config, String>) {
    let dir = dir_with(input);
    let got = Config::load(dir_str(dir.path())).map_err(|refusal| refusal.to_string());
    (dir, got)
}

#[test]
fn load_matches_go() {
    for row in LOAD {
        let (dir, got) = load_bytes(row.input);
        check(row.name, got, &row.want, dir_str(dir.path()));
    }
}

/// Go's scanner allows 10,000 levels of nesting, counted from the document: three objects here,
/// then the arrays. `serde_json` would stop at 128.
#[test]
fn load_nests_as_deep_as_go() {
    let refused = Want::Refused("docker config refused: $DIR/config.json is not a JSON object");
    let loaded = Want::Loaded {
        hosts: &["h.io"],
        incomplete: None,
    };
    for (depth, want) in [
        (200, &loaded),
        (9997, &loaded),
        (9998, &refused),
        (10_001, &refused),
    ] {
        let input = format!(
            r#"{{"auths": {{"h.io": {{"auth": "x", "email": {}{}}}}}}}"#,
            "[".repeat(depth),
            "]".repeat(depth)
        );
        let (dir, got) = load_bytes(input.as_bytes());
        check(&format!("nesting {depth}"), got, want, dir_str(dir.path()));
    }
}

fn many(count: usize, extra: &str) -> String {
    let mut out = String::from(r#"{"auths": {"#);
    for index in 0..count {
        if index > 0 {
            out.push(',');
        }
        write!(out, r#""r{index:03}.example": {{"auth": "x"}}"#).expect("write");
    }
    out.push_str(extra);
    out.push_str("}}");
    out
}

#[test]
fn load_caps_as_go_does() {
    let capped: Vec<String> = (0..MAX_HOSTS)
        .map(|index| format!("r{index:03}.example"))
        .collect();
    let mut folded = vec!["index.docker.io".to_owned()];
    folded.extend((0..MAX_HOSTS - 1).map(|index| format!("r{index:03}.example")));
    let cases = [
        (
            many(MAX_HOSTS + 1, ""),
            &capped,
            Some("the agent holds credentials for more than 64 registries"),
        ),
        (many(MAX_HOSTS, ""), &capped, None),
        (
            many(MAX_HOSTS + 2, r#","https://": {"auth": "x"}"#),
            &capped,
            Some("the agent's Docker config names a registry that is not a host (and more)"),
        ),
        (
            many(
                MAX_HOSTS - 1,
                r#","docker.io": {"auth": "x"},"index.docker.io": {"auth": "x"}"#,
            ),
            &folded,
            None,
        ),
    ];
    for (input, hosts, incomplete) in cases {
        let (_dir, got) = load_bytes(input.as_bytes());
        let config = got.expect("loaded");
        assert_eq!(config.hosts(), hosts.as_slice());
        assert_eq!(config.incomplete_reason(), incomplete);
    }
}

/// The path a refusal names is `filepath.Join`'s, cleaned; a missing directory is no config.
#[test]
#[expect(
    clippy::disallowed_methods,
    reason = "a test lays out the directories it reads"
)]
fn load_names_paths_as_go_does() {
    let root_dir = tempfile::tempdir().expect("temp dir");
    let root = dir_str(root_dir.path());
    let at = |relative: &str| root_dir.path().join(relative);
    fs::create_dir(at("paths")).expect("mkdir");
    fs::write(at("paths").join(CONFIG_FILE_NAME), "[]").expect("write");
    fs::create_dir(at("paths/sub")).expect("mkdir");
    fs::create_dir_all(at("isdir").join(CONFIG_FILE_NAME)).expect("mkdir");
    fs::write(at("afile"), "{}").expect("write");
    fs::create_dir(at("unreadable")).expect("mkdir");
    let unreadable = at("unreadable").join(CONFIG_FILE_NAME);
    fs::write(&unreadable, "{}").expect("write");
    fs::set_permissions(&unreadable, fs::Permissions::from_mode(0o000)).expect("chmod");
    // Root reads a mode-0 file, so that row says nothing there.
    let as_root = fs::read(&unreadable).is_ok();

    for (dir, want) in &PATHS {
        if as_root && dir.contains("unreadable") {
            continue;
        }
        let dir = dir.replace("$ROOT", root);
        let got = Config::load(&dir).map_err(|refusal| refusal.to_string());
        if let Ok(config) = &got {
            // An absent config.json keeps the directory as given, uncleaned.
            assert_eq!(config.dir(), dir);
        }
        check(&dir, got, want, root);
    }
}

#[test]
fn permit_and_holds_match_go() {
    let (_dir, got) = load_bytes(
        r#"{"auths": {"ghcr.io": {"auth": "x"}, "docker.io": {"auth": "x"}, "régistry.io": {"auth": "x"}}}"#
            .as_bytes(),
    );
    let config = got.expect("loaded");
    for (host, anonymous, holds, want) in &PERMIT {
        let got = config.permit(host, Resolution::from_anonymously_resolved(*anonymous));
        let text = got.as_ref().err().map(ToString::to_string);
        let matched = match (&got, want) {
            (Ok(()), Ok(())) => true,
            (Err(PermitError::Refused(_)), Err(Kind::Refused(want)))
            | (Err(PermitError::NoCredential(_)), Err(Kind::NoCredential(want))) => {
                text.as_deref() == Some(*want)
            }
            (Ok(()) | Err(_), Ok(()) | Err(_)) => false,
        };
        assert!(matched, "permit({host:?}, {anonymous}) = {got:?}");
        assert_eq!(config.holds(host), *holds, "holds({host:?})");
    }
}

/// Go's `Permit` on `"\xff"` (`Holds` false, `no registry credential: … for �`) has no row: a
/// Rust `&str` cannot hold that byte, and every caller's host is already UTF-8 wire text.
const PERMIT: [(&str, bool, bool, Result<(), Kind>); 34] = [
    (
        "",
        false,
        false,
        Err(Kind::Refused(
            "docker config refused: the image's registry host is blank, so no credential can be matched to it",
        )),
    ),
    ("", true, false, Ok(())),
    (
        "  ",
        false,
        false,
        Err(Kind::Refused(
            "docker config refused: the image's registry host is blank, so no credential can be matched to it",
        )),
    ),
    ("  ", true, false, Ok(())),
    (
        "\u{9}",
        false,
        false,
        Err(Kind::Refused(
            "docker config refused: the image's registry host is blank, so no credential can be matched to it",
        )),
    ),
    ("\u{9}", true, false, Ok(())),
    ("docker.io", false, true, Ok(())),
    ("docker.io", true, true, Ok(())),
    ("https://index.docker.io/v1/", false, true, Ok(())),
    ("https://index.docker.io/v1/", true, true, Ok(())),
    ("ghcr.io", false, true, Ok(())),
    ("ghcr.io", true, true, Ok(())),
    ("GHCR.IO", false, true, Ok(())),
    ("GHCR.IO", true, true, Ok(())),
    (" https://ghcr.io/ ", false, true, Ok(())),
    (" https://ghcr.io/ ", true, true, Ok(())),
    (
        "https://",
        false,
        false,
        Err(Kind::Refused(
            "docker config refused: \"https://\" is not a registry host",
        )),
    ),
    ("https://", true, false, Ok(())),
    (
        "/",
        false,
        false,
        Err(Kind::Refused(
            "docker config refused: \"/\" is not a registry host",
        )),
    ),
    ("/", true, false, Ok(())),
    (
        "a b",
        false,
        false,
        Err(Kind::Refused(
            "docker config refused: \"a b\" is not a registry host",
        )),
    ),
    ("a b", true, false, Ok(())),
    (
        "registry.example",
        false,
        false,
        Err(Kind::NoCredential(
            "no registry credential: the agent holds no registry credential for registry.example",
        )),
    ),
    ("registry.example", true, false, Ok(())),
    (
        "registry.example:5000",
        false,
        false,
        Err(Kind::NoCredential(
            "no registry credential: the agent holds no registry credential for registry.example:5000",
        )),
    ),
    ("registry.example:5000", true, false, Ok(())),
    (
        "a\u{1}b",
        false,
        false,
        Err(Kind::Refused(
            "docker config refused: \"a?b\" is not a registry host",
        )),
    ),
    ("a\u{1}b", true, false, Ok(())),
    (
        "a\"b",
        false,
        false,
        Err(Kind::NoCredential(
            "no registry credential: the agent holds no registry credential for a\"b",
        )),
    ),
    ("a\"b", true, false, Ok(())),
    ("régistry.io", false, true, Ok(())),
    ("régistry.io", true, true, Ok(())),
    (
        "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx y",
        false,
        false,
        Err(Kind::Refused(
            "docker config refused: \"xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx…\" is not a registry host",
        )),
    ),
    (
        "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx y",
        true,
        false,
        Ok(()),
    ),
];

const PATHS: [(&str, Want); 10] = [
    (
        "$ROOT/paths/",
        Want::Refused("docker config refused: $ROOT/paths/config.json is not a JSON object"),
    ),
    (
        "$ROOT/paths//",
        Want::Refused("docker config refused: $ROOT/paths/config.json is not a JSON object"),
    ),
    (
        "$ROOT/paths/sub/..",
        Want::Refused("docker config refused: $ROOT/paths/config.json is not a JSON object"),
    ),
    (
        "$ROOT/paths/./sub/../",
        Want::Refused("docker config refused: $ROOT/paths/config.json is not a JSON object"),
    ),
    (
        "$ROOT//paths",
        Want::Refused("docker config refused: $ROOT/paths/config.json is not a JSON object"),
    ),
    (
        "$ROOT/isdir",
        Want::Refused("docker config refused: $ROOT/isdir/config.json could not be read"),
    ),
    (
        "$ROOT/afile",
        Want::Refused("docker config refused: $ROOT/afile/config.json could not be read"),
    ),
    (
        "$ROOT/unreadable",
        Want::Refused("docker config refused: $ROOT/unreadable/config.json could not be read"),
    ),
    (
        "$ROOT/missing",
        Want::Loaded {
            hosts: &[],
            incomplete: None,
        },
    ),
    (
        "$ROOT/missing/deeper/",
        Want::Loaded {
            hosts: &[],
            incomplete: None,
        },
    ),
];

const LOAD: &[Row] = &[
    Row {
        name: "null document",
        input: b"null",
        want: Want::Loaded { hosts: &[], incomplete: None },
    },
    Row {
        name: "empty object with white space",
        input: b" \x09\x0d\n{} \n",
        want: Want::Loaded { hosts: &[], incomplete: None },
    },
    Row {
        name: "auths null",
        input: b"{\"auths\": null}",
        want: Want::Loaded { hosts: &[], incomplete: None },
    },
    Row {
        name: "auths empty",
        input: b"{\"auths\": {}}",
        want: Want::Loaded { hosts: &[], incomplete: None },
    },
    Row {
        name: "entry null",
        input: b"{\"auths\": {\"h.io\": null}}",
        want: Want::Loaded { hosts: &[], incomplete: None },
    },
    Row {
        name: "material null",
        input: b"{\"auths\": {\"h.io\": {\"auth\": null}}}",
        want: Want::Loaded { hosts: &[], incomplete: None },
    },
    Row {
        name: "material empty and one usable",
        input: b"{\"auths\": {\"h.io\": {\"auth\": \"\"}, \"g.io\": {\"auth\": \"x\"}}}",
        want: Want::Loaded { hosts: &["g.io"], incomplete: None },
    },
    Row {
        name: "trailing object",
        input: b"{} {}",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "trailing garbage",
        input: b"{}x",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "empty file",
        input: b"",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "white space only",
        input: b"  \n",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "byte order mark",
        input: b"\xef\xbb\xbf{}",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "duplicate auths last wins",
        input: b"{\"auths\": {\"a.io\": {\"auth\": \"x\"}}, \"auths\": {\"b.io\": {\"auth\": \"x\"}}}",
        want: Want::Loaded { hosts: &["b.io"], incomplete: None },
    },
    Row {
        name: "duplicate auths first invalid",
        input: b"{\"auths\": 1, \"auths\": {}}",
        want: Want::Loaded { hosts: &[], incomplete: None },
    },
    Row {
        name: "duplicate auths last invalid",
        input: b"{\"auths\": {}, \"auths\": 1}",
        want: Want::Refused("docker config refused: $DIR/config.json does not map \"auths\" to registry entries"),
    },
    Row {
        name: "duplicate host last wins",
        input: b"{\"auths\": {\"a.io\": {\"auth\": \"x\"}, \"a.io\": {\"email\": \"e\"}}}",
        want: Want::Loaded { hosts: &[], incomplete: None },
    },
    Row {
        name: "duplicate host first refused",
        input: b"{\"auths\": {\"a.io\": {\"helper\": \"x\"}, \"a.io\": {\"auth\": \"x\"}}}",
        want: Want::Loaded { hosts: &["a.io"], incomplete: None },
    },
    Row {
        name: "duplicate host first not a map",
        input: b"{\"auths\": {\"a.io\": 1, \"a.io\": {\"auth\": \"x\"}}}",
        want: Want::Refused("docker config refused: $DIR/config.json does not map \"auths\" to registry entries"),
    },
    Row {
        name: "duplicate field last wins",
        input: b"{\"auths\": {\"a.io\": {\"auth\": 1, \"auth\": \"x\"}}}",
        want: Want::Loaded { hosts: &["a.io"], incomplete: None },
    },
    Row {
        name: "duplicate field last invalid",
        input: b"{\"auths\": {\"a.io\": {\"auth\": \"x\", \"auth\": 1}}}",
        want: Want::Refused("docker config refused: the \"a.io\" entry in $DIR/config.json has a \"auth\" that is not a string"),
    },
    Row {
        name: "top key case differs",
        input: b"{\"Auths\": {}}",
        want: Want::Refused("docker config refused: $DIR/config.json carries Auths, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "entry field case differs",
        input: b"{\"auths\": {\"a.io\": {\"Auth\": \"x\"}}}",
        want: Want::Refused("docker config refused: the \"a.io\" entry in $DIR/config.json carries Auth, which is not an inline-auth field"),
    },
    Row {
        name: "email not a string",
        input: b"{\"auths\": {\"a.io\": {\"email\": 42}}}",
        want: Want::Loaded { hosts: &[], incomplete: None },
    },
    Row {
        name: "serveraddress object",
        input: b"{\"auths\": {\"a.io\": {\"serveraddress\": {\"x\": 1}, \"auth\": \"x\"}}}",
        want: Want::Loaded { hosts: &["a.io"], incomplete: None },
    },
    Row {
        name: "first material wins before a bad one",
        input: b"{\"auths\": {\"a.io\": {\"auth\": \"x\", \"password\": 5}}}",
        want: Want::Loaded { hosts: &["a.io"], incomplete: None },
    },
    Row {
        name: "bad material after an empty one",
        input: b"{\"auths\": {\"a.io\": {\"username\": \"\", \"password\": 5}}}",
        want: Want::Refused("docker config refused: the \"a.io\" entry in $DIR/config.json has a \"password\" that is not a string"),
    },
    Row {
        name: "bad material before a good one",
        input: b"{\"auths\": {\"a.io\": {\"auth\": 5, \"username\": \"u\"}}}",
        want: Want::Refused("docker config refused: the \"a.io\" entry in $DIR/config.json has a \"auth\" that is not a string"),
    },
    Row {
        name: "identitytoken only",
        input: b"{\"auths\": {\"a.io\": {\"identitytoken\": \"t\"}}}",
        want: Want::Loaded { hosts: &["a.io"], incomplete: None },
    },
    Row {
        name: "registrytoken only",
        input: b"{\"auths\": {\"a.io\": {\"registrytoken\": \"t\"}}}",
        want: Want::Loaded { hosts: &["a.io"], incomplete: None },
    },
    Row {
        name: "material true",
        input: b"{\"auths\": {\"a.io\": {\"auth\": true}}}",
        want: Want::Refused("docker config refused: the \"a.io\" entry in $DIR/config.json has a \"auth\" that is not a string"),
    },
    Row {
        name: "material array",
        input: b"{\"auths\": {\"a.io\": {\"auth\": [\"x\"]}}}",
        want: Want::Refused("docker config refused: the \"a.io\" entry in $DIR/config.json has a \"auth\" that is not a string"),
    },
    Row {
        name: "material escaped",
        input: b"{\"auths\": {\"a.io\": {\"auth\": \"\\u0041\"}}}",
        want: Want::Loaded { hosts: &["a.io"], incomplete: None },
    },
    Row {
        name: "material lone surrogate",
        input: b"{\"auths\": {\"a.io\": {\"auth\": \"\\ud800\"}}}",
        want: Want::Loaded { hosts: &["a.io"], incomplete: None },
    },
    Row {
        name: "material invalid utf-8",
        input: b"{\"auths\": {\"a.io\": {\"auth\": \"\xff\"}}}",
        want: Want::Loaded { hosts: &["a.io"], incomplete: None },
    },
    Row {
        name: "lone surrogate key",
        input: b"{\"\\ud800x\": 1}",
        want: Want::Refused("docker config refused: $DIR/config.json carries �x, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "surrogate pair key",
        input: b"{\"\\ud83d\\ude00\": 1}",
        want: Want::Refused("docker config refused: $DIR/config.json carries 😀, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "high then high surrogate key",
        input: b"{\"\\ud83d\\ud83d\": 1}",
        want: Want::Refused("docker config refused: $DIR/config.json carries ��, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "low surrogate key",
        input: b"{\"\\ude00\": 1}",
        want: Want::Refused("docker config refused: $DIR/config.json carries �, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "invalid utf-8 key",
        input: b"{\"\xff\xe2\x82b\": 1}",
        want: Want::Refused("docker config refused: $DIR/config.json carries ���b, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "encoded surrogate key",
        input: b"{\"\xed\xa0\x80\": 1}",
        want: Want::Refused("docker config refused: $DIR/config.json carries ���, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "truncated four-byte key",
        input: b"{\"\xf0\x90\x80x\": 1}",
        want: Want::Refused("docker config refused: $DIR/config.json carries ���x, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "control escape key",
        input: b"{\"a\\u0007b\": 1}",
        want: Want::Refused("docker config refused: $DIR/config.json carries a?b, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "del key",
        input: b"{\"a\x7fb\": 1}",
        want: Want::Refused("docker config refused: $DIR/config.json carries a?b, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "raw control in key",
        input: b"{\"a\x01b\": 1}",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "raw tab in string",
        input: b"{\"auths\": {\"a.io\": {\"auth\": \"a\x09b\"}}}",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "quote in top key",
        input: b"{\"a\\\"b\\\\c\": 1}",
        want: Want::Refused("docker config refused: $DIR/config.json carries a\"b\\c, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "long key",
        input: b"{\"auths\": {}, \"kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk\\u0007\": 1}",
        want: Want::Refused("docker config refused: $DIR/config.json carries kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk…, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "long key cut inside a rune",
        input: b"{\"kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk\xc3\xa9 tail\": 1}",
        want: Want::Refused("docker config refused: $DIR/config.json carries kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk…, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "long key exactly 64 bytes",
        input: b"{\"kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk\": 1}",
        want: Want::Refused("docker config refused: $DIR/config.json carries kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "long key 65 bytes",
        input: b"{\"kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk\": 1}",
        want: Want::Refused("docker config refused: $DIR/config.json carries kkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkkk…, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "eight rejected keys",
        input: b"{\"k1\":1,\"k2\":1,\"k3\":1,\"k4\":1,\"k5\":1,\"k6\":1,\"k7\":1,\"k8\":1}",
        want: Want::Refused("docker config refused: $DIR/config.json carries k1, k2, k3, k4, k5, k6, k7, k8, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "ten rejected keys",
        input: b"{\"k1\":1,\"k2\":1,\"k3\":1,\"k4\":1,\"k5\":1,\"k6\":1,\"k7\":1,\"k8\":1,\"k9\":1,\"k10\":1,\"auths\":{}}",
        want: Want::Refused("docker config refused: $DIR/config.json carries k1, k10, k2, k3, k4, k5, k6, k7, and 2 more, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "duplicate rejected key",
        input: b"{\"x\":1,\"x\":2}",
        want: Want::Refused("docker config refused: $DIR/config.json carries x, and only \"auths\" is accepted: Runhold hands this file to the Compose CLI unchanged, and every other key is either behavior-bearing or unclassified"),
    },
    Row {
        name: "many rejected entry fields",
        input: b"{\"auths\":{\"a.io\":{\"f1\":1,\"f2\":1,\"f3\":1,\"f4\":1,\"f5\":1,\"f6\":1,\"f7\":1,\"f8\":1,\"f9\":1}}}",
        want: Want::Refused("docker config refused: the \"a.io\" entry in $DIR/config.json carries f1, f2, f3, f4, f5, f6, f7, f8, and 1 more, which is not an inline-auth field"),
    },
    Row {
        name: "top array",
        input: b"[\"x\"]",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "top string",
        input: b"\"x\"",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "top number",
        input: b"1",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "top true",
        input: b"true",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "auths array",
        input: b"{\"auths\": []}",
        want: Want::Refused("docker config refused: $DIR/config.json does not map \"auths\" to registry entries"),
    },
    Row {
        name: "auths string",
        input: b"{\"auths\": \"x\"}",
        want: Want::Refused("docker config refused: $DIR/config.json does not map \"auths\" to registry entries"),
    },
    Row {
        name: "entry array",
        input: b"{\"auths\": {\"h.io\": []}}",
        want: Want::Refused("docker config refused: $DIR/config.json does not map \"auths\" to registry entries"),
    },
    Row {
        name: "entry string",
        input: b"{\"auths\": {\"h.io\": \"x\"}}",
        want: Want::Refused("docker config refused: $DIR/config.json does not map \"auths\" to registry entries"),
    },
    Row {
        name: "entry not a map and a refused entry",
        input: b"{\"auths\": {\"a.io\": \"x\", \"b.io\": {\"helper\": 1}}}",
        want: Want::Refused("docker config refused: $DIR/config.json does not map \"auths\" to registry entries"),
    },
    Row {
        name: "truncated",
        input: b"{\"auths\": {\"ghcr.io\": {\"auth\": \"x\"}",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "leading zero",
        input: b"{\"auths\": {\"h.io\": {\"email\": 01}}}",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "number forms",
        input: b"{\"auths\": {\"h.io\": {\"email\": [-0, 1e5, 1.5E-3, -12]}}}",
        want: Want::Loaded { hosts: &[], incomplete: None },
    },
    Row {
        name: "dot number",
        input: b"{\"auths\": {\"h.io\": {\"email\": 1.}}}",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "plus number",
        input: b"{\"auths\": {\"h.io\": {\"email\": +1}}}",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "invalid escape",
        input: b"{\"auths\": {\"h.io\": {\"email\": \"\\x\"}}}",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "short unicode escape",
        input: b"{\"auths\": {\"h.io\": {\"email\": \"\\u12\"}}}",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "single quotes",
        input: b"{'auths': {}}",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "trailing comma",
        input: b"{\"auths\": {},}",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "comment",
        input: b"{\"auths\": {}} // x",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "nan",
        input: b"{\"auths\": {\"h.io\": {\"email\": NaN}}}",
        want: Want::Refused("docker config refused: $DIR/config.json is not a JSON object"),
    },
    Row {
        name: "host normalized",
        input: b"{\"auths\": {\"HTTPS://GHCR.IO/\": {\"auth\": \"x\"}, \"http://Quay.io//\": {\"auth\": \"x\"}}}",
        want: Want::Loaded { hosts: &["ghcr.io", "quay.io"], incomplete: None },
    },
    Row {
        name: "docker hub spellings",
        input: b"{\"auths\": {\"docker.io\": {\"auth\": \"x\"}, \"registry-1.docker.io\": {\"auth\": \"x\"}, \"https://index.docker.io/v1/\": {\"auth\": \"x\"}}}",
        want: Want::Loaded { hosts: &["index.docker.io"], incomplete: None },
    },
    Row {
        name: "blank host key",
        input: b"{\"auths\": {\"\": {\"auth\": \"x\"}}}",
        want: Want::Loaded { hosts: &[], incomplete: Some("the agent's Docker config names a registry that is not a host") },
    },
    Row {
        name: "spaces host key",
        input: b"{\"auths\": {\"  \": {\"auth\": \"x\"}, \"g.io\": {\"auth\": \"x\"}}}",
        want: Want::Loaded { hosts: &["g.io"], incomplete: Some("the agent's Docker config names a registry that is not a host") },
    },
    Row {
        name: "scheme only host key",
        input: b"{\"auths\": {\"https://\": {\"auth\": \"x\"}}}",
        want: Want::Loaded { hosts: &[], incomplete: Some("the agent's Docker config names a registry that is not a host") },
    },
    Row {
        name: "not an authority host key",
        input: b"{\"auths\": {\"a b\": {\"auth\": \"x\"}, \"c/d\": {\"auth\": \"x\"}}}",
        want: Want::Loaded { hosts: &[], incomplete: Some("the agent's Docker config names a registry that is not a host") },
    },
    Row {
        name: "unusable bad host key",
        input: b"{\"auths\": {\"a b\": {\"email\": \"x\"}}}",
        want: Want::Loaded { hosts: &[], incomplete: None },
    },
    Row {
        name: "refused entry with control in host",
        input: b"{\"auths\": {\"a\\u0001\\\"\": {\"helper\": 1}}}",
        want: Want::Refused("docker config refused: the \"a?\\\"\" entry in $DIR/config.json carries helper, which is not an inline-auth field"),
    },
    Row {
        name: "not a string with quote in host",
        input: b"{\"auths\": {\"a\\\"b\": {\"auth\": 1}}}",
        want: Want::Refused("docker config refused: the \"a\\\"b\" entry in $DIR/config.json has a \"auth\" that is not a string"),
    },
    Row {
        name: "refused entry long host",
        input: b"{\"auths\": {\"hhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhh\": {\"helper\": 1}}}",
        want: Want::Refused("docker config refused: the \"hhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhhh…\" entry in $DIR/config.json carries helper, which is not an inline-auth field"),
    },
    Row {
        name: "unicode host key",
        input: b"{\"auths\": {\"r\xc3\xa9gistry.io\": {\"auth\": \"x\"}}}",
        want: Want::Loaded { hosts: &["régistry.io"], incomplete: None },
    },
];
