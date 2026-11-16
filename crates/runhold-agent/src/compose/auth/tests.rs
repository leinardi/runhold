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

use std::fmt::Write as _;
use std::fs;
use std::os::unix::fs::PermissionsExt as _;
use std::path::Path;

use super::*;

mod portgen;

/// Inline material a test config carries. Nothing derived from a config may quote it.
const SECRET: &str = "c3VwZXItc2VjcmV0OnBhc3N3b3Jk";

/// A fresh directory holding `config` as its `config.json`, which is what `DOCKER_CONFIG` names.
#[expect(
    clippy::disallowed_methods,
    reason = "a test writes the config.json it reads"
)]
fn dir_with(config: &[u8]) -> tempfile::TempDir {
    let dir = tempfile::tempdir().expect("temp dir");
    fs::write(dir.path().join(CONFIG_FILE_NAME), config).expect("write config");
    dir
}

fn dir_str(dir: &Path) -> &str {
    dir.to_str().expect("a UTF-8 temp dir")
}

/// Loads a config that is expected to be accepted.
fn load(config: &str) -> Config {
    let dir = dir_with(config.as_bytes());
    Config::load(dir_str(dir.path())).unwrap_or_else(|error| panic!("load: {error}"))
}

fn refusal(config: &str) -> Refusal {
    let dir = dir_with(config.as_bytes());
    match Config::load(dir_str(dir.path())) {
        Ok(loaded) => panic!("{config:?} loaded as {loaded:?}, want a refusal"),
        Err(refusal) => refusal,
    }
}

/// Go: `TestLoadAdvertisesOnlyRegistriesItCanAuthenticateTo`
#[test]
fn load_advertises_only_registries_it_can_authenticate_to() {
    // Three spellings of Docker Hub fold onto one entry; the helper-backed and email-only entries
    // carry no inline material, so advertising them would promise a pull that cannot happen.
    let config = load(&format!(
        r#"{{
          "auths": {{
            "ghcr.io": {{"auth": "{SECRET}"}},
            "registry.example:5000": {{"username": "u", "password": "p"}},
            "docker.io": {{"auth": "{SECRET}"}},
            "index.docker.io": {{"auth": "{SECRET}"}},
            "https://index.docker.io/v1/": {{"auth": "{SECRET}"}},
            "helper-only.example": {{}},
            "email-only.example": {{"email": "ops@example.com"}}
          }}
        }}"#
    ));
    assert_eq!(
        config.hosts(),
        ["ghcr.io", "index.docker.io", "registry.example:5000"]
    );
    assert!(config.is_complete());
    assert_eq!(config.incomplete_reason(), None);
    for host in [
        "docker.io",
        "index.docker.io",
        "https://index.docker.io/v1/",
    ] {
        assert!(config.holds(host), "holds({host:?})");
    }
    assert!(!config.holds("helper-only.example"));
    assert!(!config.holds("email-only.example"));
}

/// Go: `TestLoadKeepsNoSecretMaterial`
#[test]
fn load_keeps_no_secret_material() {
    let config = load(&format!(
        r#"{{"auths": {{"ghcr.io": {{"auth": "{SECRET}", "password": "hunter2"}}}}}}"#
    ));
    // The whole value, printed: anything retained would travel into a log line the moment
    // someone printed it.
    let rendered = format!("{config:?} {config:#?}");
    for material in [SECRET, "hunter2"] {
        assert!(
            !rendered.contains(material),
            "the loaded config carries secret material: {rendered}"
        );
    }
}

/// Go: `TestLoadRefusesAnythingButInlineAuths` (its seven subtests are the table's rows)
#[test]
fn load_refuses_anything_but_inline_auths() {
    let entry_field =
        format!(r#"{{"auths": {{"ghcr.io": {{"auth": "{SECRET}", "helper": "gcloud"}}}}}}"#);
    let cases = [
        (
            "a plugin directory the operator's file chooses",
            r#"{"auths": {}, "cliPluginsExtraDirs": ["/tmp/plugins"]}"#,
            "cliPluginsExtraDirs",
        ),
        (
            "a credential store",
            r#"{"auths": {}, "credsStore": "desktop"}"#,
            "credsStore",
        ),
        (
            "per-registry credential helpers",
            r#"{"auths": {}, "credHelpers": {"ghcr.io": "gcloud"}}"#,
            "credHelpers",
        ),
        (
            "proxy environment",
            r#"{"auths": {}, "proxies": {"default": {"httpProxy": "http://p:3128"}}}"#,
            "proxies",
        ),
        (
            "headers added to every daemon request",
            r#"{"auths": {}, "HttpHeaders": {"X-Whatever": "1"}}"#,
            "HttpHeaders",
        ),
        (
            "a key this build has never heard of",
            r#"{"auths": {}, "somethingNew": true}"#,
            "somethingNew",
        ),
        (
            "a field inside an entry that is not an inline credential",
            entry_field.as_str(),
            "helper",
        ),
    ];
    for (name, config, named) in cases {
        let text = refusal(config).to_string();
        assert!(
            text.contains(named),
            "{name}: {text:?} does not name {named:?}"
        );
        assert!(
            !text.contains(SECRET),
            "{name}: the refusal quotes the config: {text}"
        );
    }
}

/// Go: `TestLoadRefusesAConfigItCannotValidate` (its five subtests are the table's rows)
#[test]
fn load_refuses_a_config_it_cannot_validate() {
    let cases = [
        (
            "a truncated file",
            format!(r#"{{"auths": {{"ghcr.io": {{"auth": "{SECRET}"}}"#),
        ),
        ("a JSON document that is a list", format!(r#"["{SECRET}"]"#)),
        (
            "auths that is not a map",
            format!(r#"{{"auths": "{SECRET}"}}"#),
        ),
        (
            "an entry that is not a map",
            format!(r#"{{"auths": {{"ghcr.io": "{SECRET}"}}}}"#),
        ),
        (
            "material that is not a string",
            r#"{"auths": {"ghcr.io": {"auth": 42}}}"#.to_owned(),
        ),
    ];
    for (name, config) in cases {
        let text = refusal(&config).to_string();
        assert!(
            !text.contains(SECRET),
            "{name}: the refusal quotes the config: {text}"
        );
    }
}

/// Go: `TestLoadRefusesAConfigItCannotRead`
#[test]
fn load_refuses_a_config_it_cannot_read() {
    let dir = dir_with(format!(r#"{{"auths": {{"ghcr.io": {{"auth": "{SECRET}"}}}}}}"#).as_bytes());
    let file = dir.path().join(CONFIG_FILE_NAME);
    fs::set_permissions(&file, fs::Permissions::from_mode(0o000)).expect("chmod");
    // Go skips as root, which reads a mode-0 file; reading it is the same test.
    if fs::read(&file).is_ok() {
        return;
    }
    // Not "no credentials": the Compose CLI would be handed the same unreadable file.
    let refused = Config::load(dir_str(dir.path())).expect_err("a refusal");
    assert_eq!(
        refused.reason(),
        format!("{}/config.json could not be read", dir_str(dir.path()))
    );
}

/// Go: `TestLoadTreatsAnAbsentConfigAsACompleteAnswer` (its three subtests are the three blocks)
#[test]
fn load_treats_an_absent_config_as_a_complete_answer() {
    // No directory configured: nothing to hand a child, nothing held, and complete.
    let config = Config::load("").expect("load");
    assert_eq!(config.dir(), "");
    assert!(config.hosts().is_empty());
    assert!(config.is_complete());

    // A config that declares no auths at all is accepted, not refused.
    let config = load("{}");
    assert!(config.hosts().is_empty());
    assert!(config.is_complete());

    // A directory with no config.json is still what a child gets: one can appear later.
    let dir = tempfile::tempdir().expect("temp dir");
    let config = Config::load(dir_str(dir.path())).expect("load");
    assert_eq!(config.dir(), dir_str(dir.path()));
    assert!(config.hosts().is_empty());
    assert!(config.is_complete());
}

/// Go: `TestLoadStopsBeingAuthoritativeRatherThanDroppingAHostSilently`
#[test]
fn load_stops_being_authoritative_rather_than_dropping_a_host_silently() {
    // "https://" strips to an empty authority: folding it onto Docker Hub would bind a credential
    // to a registry nobody configured.
    let config = load(&format!(
        r#"{{"auths": {{"ghcr.io": {{"auth": "{SECRET}"}}, "https://": {{"auth": "{SECRET}"}}}}}}"#
    ));
    assert_eq!(config.hosts(), ["ghcr.io"]);
    assert!(!config.is_complete());
    assert!(
        config
            .incomplete_reason()
            .is_some_and(|reason| !reason.is_empty())
    );
    assert!(!config.holds("docker.io"));
}

/// Go: `TestLoadCapsWhatItAdvertisesWithoutCappingWhatItDecidesWith`
#[test]
fn load_caps_what_it_advertises_without_capping_what_it_decides_with() {
    let mut config = String::from(r#"{"auths": {"#);
    for index in 0..MAX_HOSTS + 10 {
        if index > 0 {
            config.push(',');
        }
        // Zero-padded, so the sorted order is the numeric order.
        write!(config, r#""r{index:03}.example": {{"auth": "{SECRET}"}}"#).expect("write");
    }
    config.push_str("}}");
    let config = load(&config);

    assert_eq!(config.hosts().len(), MAX_HOSTS);
    assert!(!config.is_complete());
    assert!(
        config
            .incomplete_reason()
            .is_some_and(|reason| reason.contains(&MAX_HOSTS.to_string())),
        "{:?}",
        config.incomplete_reason()
    );
    // A host past the cap must still be pulled for, or a report bound becomes a refusal.
    let beyond = format!("r{:03}.example", MAX_HOSTS + 5);
    assert!(config.holds(&beyond));
    assert_eq!(config.permit(&beyond, Resolution::NotAnonymous), Ok(()));
}

/// Go: `TestPermitRequiresACredentialOnlyWhereOneIsNeeded` (its six subtests are the rows)
#[test]
fn permit_requires_a_credential_only_where_one_is_needed() {
    #[derive(Debug)]
    enum Want {
        Permitted,
        NoCredential,
        Refused,
    }
    let config = load(&format!(
        r#"{{"auths": {{"ghcr.io": {{"auth": "{SECRET}"}}}}}}"#
    ));
    let cases = [
        ("docker.io", Resolution::Anonymous, Want::Permitted),
        ("ghcr.io", Resolution::NotAnonymous, Want::Permitted),
        (
            "https://ghcr.io/",
            Resolution::NotAnonymous,
            Want::Permitted,
        ),
        (
            "registry.example",
            Resolution::NotAnonymous,
            Want::NoCredential,
        ),
        ("  ", Resolution::NotAnonymous, Want::Refused),
        ("https://", Resolution::NotAnonymous, Want::Refused),
    ];
    for (host, resolution, want) in cases {
        let got = config.permit(host, resolution);
        let matched = match want {
            Want::Permitted => got.is_ok(),
            Want::NoCredential => matches!(got, Err(PermitError::NoCredential(_))),
            Want::Refused => matches!(got, Err(PermitError::Refused(_))),
        };
        assert!(
            matched,
            "permit({host:?}, {resolution:?}) = {got:?}, want {want:?}"
        );
    }
}

/// Go: `TestPermitNamesTheRegistryAnOperatorHasToConfigure`
#[test]
fn permit_names_the_registry_an_operator_has_to_configure() {
    let config = load(r#"{"auths": {}}"#);
    let error = config
        .permit("https://index.docker.io/v1/", Resolution::NotAnonymous)
        .expect_err("a missing credential");
    assert!(matches!(error, PermitError::NoCredential(_)), "{error:?}");
    // Normalized, so the reason names one registry however the image spelled it.
    assert!(error.to_string().contains("index.docker.io"), "{error}");
}

/// Go: `TestRefusalsQuoteOperatorKeysWithoutLettingThemRunOn`
#[test]
fn refusals_quote_operator_keys_without_letting_them_run_on() {
    let long = "k".repeat(500);
    let text = refusal(&format!(r#"{{"auths": {{}}, "{long}\u0007": 1}}"#)).to_string();
    assert!(
        !text.contains(&long),
        "an unbounded key was quoted in full: {text}"
    );
    assert!(
        text.chars()
            .all(|character| go_text::is_print(character) || character == ' '),
        "the refusal carries a control character: {text:?}"
    );
}

#[test]
fn resolution_reads_the_wire_flag() {
    assert_eq!(
        Resolution::from_anonymously_resolved(true),
        Resolution::Anonymous
    );
    assert_eq!(
        Resolution::from_anonymously_resolved(false),
        Resolution::NotAnonymous
    );
}
