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

//! Image references and the update-eligibility predicates on them (`internal/image`).

pub mod reference;

use std::sync::LazyLock;

use regex::Regex;

use self::reference::{Reference, ReferenceError};
use crate::go_text;
use crate::pattern::compile;

/// Tags that look like semantic versions: `major.minor` or `major.minor.patch`, an optional
/// `v`, and pre-release identifiers that may hold hyphens. Go's `\d` is ASCII.
static SEMVER_TAG: LazyLock<Regex> =
    LazyLock::new(|| compile("^v?[0-9]+(\\.[0-9]+){1,2}(-[0-9A-Za-z-]+(\\.[0-9A-Za-z-]+)*)?$"));

/// An image ID rather than a name, with or without its algorithm, short or full.
static BARE_IMAGE_ID: LazyLock<Regex> = LazyLock::new(|| compile("^(sha256:)?[0-9a-f]{12,64}$"));

/// A parsed, normalised image reference (`image.Ref`).
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Ref {
    /// The registry host, with its port.
    pub registry: String,
    /// The path without the registry (`library/nginx`).
    pub repository: String,
    /// The tag, `latest` for a bare name.
    pub tag: String,
    /// The digest (`sha256:…`).
    pub digest: String,
    /// Whether the reference has a tag (a bare name gets `latest`).
    pub has_tag: bool,
    /// Whether the reference has a digest.
    pub has_digest: bool,
}

/// A reference that does not parse (`parse image reference %q: …`).
#[derive(Clone, Debug, PartialEq, Eq, thiserror::Error)]
#[error("parse image reference {}: {source}", go_text::quote(.input))]
pub struct ParseError {
    input: String,
    source: ReferenceError,
}

/// Normalises and parses `image` (`image.Parse`): a bare name gets Docker Hub, `library/` and
/// `latest`; a digest-only reference gets no tag.
///
/// # Errors
///
/// When `image` is not a reference.
pub fn parse(image: &str) -> Result<Ref, ParseError> {
    let named = Reference::parse_normalized_named(image)
        .map_err(|source| ParseError {
            input: image.to_owned(),
            source,
        })?
        .tag_name_only();
    Ok(Ref {
        registry: named.domain().to_owned(),
        repository: named.path().to_owned(),
        tag: named.tag().unwrap_or_default().to_owned(),
        digest: named.digest().unwrap_or_default().to_owned(),
        has_tag: named.tag().is_some(),
        has_digest: named.digest().is_some(),
    })
}

/// Whether `next` is a same-reference digest upgrade of `prev` (`IsSameReferenceUpgrade`): the
/// registry, repository and tag identical, the digest different. The core IaC-safety predicate;
/// a reference without a tag has no mutable tag to re-resolve.
#[must_use]
pub fn is_same_reference_upgrade(prev: &Ref, next: &Ref) -> bool {
    prev.has_tag
        && next.has_tag
        && prev.registry == next.registry
        && prev.repository == next.repository
        && prev.tag == next.tag
        && prev.digest != next.digest
}

/// Whether the reference pins a digest (`IsDigestPinned`).
#[must_use]
pub const fn is_digest_pinned(reference: &Ref) -> bool {
    reference.has_digest
}

/// Whether the tag looks like a semantic version pin (`IsSemverPinned`), by its shape.
#[must_use]
pub fn is_semver_pinned(reference: &Ref) -> bool {
    reference.has_tag && SEMVER_TAG.is_match(&reference.tag)
}

/// The registry, repository and tag without the digest (`BaseRef`).
#[must_use]
pub fn base_ref(reference: &Ref) -> String {
    let mut out = format!("{}/{}", reference.registry, reference.repository);
    if reference.has_tag {
        out.push(':');
        out.push_str(&reference.tag);
    }
    out
}

/// [`base_ref`] of a reference not yet parsed, or the text itself when it does not parse
/// (`BaseRefOf`).
#[must_use]
pub fn base_ref_of(image: &str) -> String {
    parse(image).map_or_else(|_| image.to_owned(), |reference| base_ref(&reference))
}

/// The bare digest a value names, bare or as `repo@algorithm:hex` (`DigestOf`).
#[must_use]
pub fn digest_of(value: &str) -> &str {
    value.rfind('@').map_or(value, |at| &value[at + 1..])
}

/// Whether `value` is an image ID rather than a reference anyone could pull (`IsImageID`).
#[must_use]
pub fn is_image_id(value: &str) -> bool {
    BARE_IMAGE_ID.is_match(value)
}

#[cfg(test)]
mod tests {
    use super::*;

    const DIGEST: &str = "sha256:abcdef1234567890abcdef1234567890abcdef1234567890abcdef1234567890";

    /// Go: `TestParse`
    #[test]
    fn parse_cases() {
        let ok = |input: &str| parse(input).unwrap();
        let nginx = ok("nginx");
        assert_eq!(
            (
                nginx.registry.as_str(),
                nginx.repository.as_str(),
                nginx.tag.as_str()
            ),
            ("docker.io", "library/nginx", "latest")
        );
        assert!(nginx.has_tag && !nginx.has_digest);
        assert_eq!(ok("nginx:1.27").tag, "1.27");
        let digest_only = ok(&format!("nginx@{DIGEST}"));
        assert_eq!(digest_only.digest, DIGEST);
        assert!(
            !digest_only.has_tag && digest_only.has_digest,
            "no implicit tag"
        );
        let both = ok(&format!("traefik:3@{DIGEST}"));
        assert_eq!(
            (both.repository.as_str(), both.tag.as_str()),
            ("library/traefik", "3")
        );
        assert!(both.has_tag && both.has_digest);
        let private = ok("registry.example.com:5000/myorg/myapp:v2.1.0");
        assert_eq!(
            (
                private.registry.as_str(),
                private.repository.as_str(),
                private.tag.as_str()
            ),
            ("registry.example.com:5000", "myorg/myapp", "v2.1.0")
        );
        let ghcr = ok("ghcr.io/owner/repo:latest");
        assert_eq!(
            (ghcr.registry.as_str(), ghcr.repository.as_str()),
            ("ghcr.io", "owner/repo")
        );
        assert!(parse("INVALID:tag!@#$").is_err());
    }

    /// Go: `TestIsSameReferenceUpgrade`
    #[test]
    fn is_same_reference_upgrade_cases() {
        let digest_a = format!("sha256:{}", "a".repeat(64));
        let digest_b = format!("sha256:{}", "b".repeat(64));
        let cases = [
            (
                format!("traefik:3@{digest_a}"),
                format!("traefik:3@{digest_b}"),
                true,
            ),
            (
                format!("traefik:3@{digest_a}"),
                format!("traefik:3@{digest_a}"),
                false,
            ),
            ("nginx:1.26".to_owned(), "nginx:1.27".to_owned(), false),
            (
                "nginx:latest".to_owned(),
                "traefik:latest".to_owned(),
                false,
            ),
            (
                "docker.io/library/nginx:latest".to_owned(),
                "ghcr.io/nginxinc/nginx:latest".to_owned(),
                false,
            ),
            (
                format!("nginx@{digest_a}"),
                format!("nginx@{digest_b}"),
                false,
            ),
        ];
        for (prev, next, want) in cases {
            let got = is_same_reference_upgrade(&parse(&prev).unwrap(), &parse(&next).unwrap());
            assert_eq!(got, want, "{prev} -> {next}");
        }
    }

    /// Go: `TestIsImageID`
    #[test]
    fn is_image_id_cases() {
        let cases = [
            (format!("sha256:{}", "a".repeat(64)), true),
            ("a".repeat(64), true),
            ("0123456789ab".to_owned(), true),
            ("0123456789a".to_owned(), false),
            ("sha256:XYZ".to_owned(), false),
            ("nginx".to_owned(), false),
            ("nginx:1.27".to_owned(), false),
            (format!("nginx@sha256:{}", "a".repeat(64)), false),
            (String::new(), false),
        ];
        for (value, want) in cases {
            assert_eq!(is_image_id(&value), want, "{value:?}");
        }
    }

    /// Go: `TestIsDigestPinned`
    #[test]
    fn is_digest_pinned_cases() {
        for (input, want) in [
            ("traefik:3".to_owned(), false),
            (format!("traefik:3@{DIGEST}"), true),
            (format!("nginx@{DIGEST}"), true),
            ("nginx".to_owned(), false),
        ] {
            assert_eq!(is_digest_pinned(&parse(&input).unwrap()), want, "{input}");
        }
    }

    /// Go: `TestIsSemverPinned`
    #[test]
    fn is_semver_pinned_cases() {
        for (input, want) in [
            ("nginx:v1.27.0", true),
            ("nginx:1.27.0", true),
            ("nginx:1.27", true),
            ("nginx:1", false),
            ("nginx:latest", false),
            ("nginx:edge", false),
            ("nginx:20240115", false),
            ("nginx:v1.27.0-alpine", true),
            ("nginx:1.2.3-rc-1", true),
            ("nginx:1.2.3-alpha.1", true),
        ] {
            assert_eq!(is_semver_pinned(&parse(input).unwrap()), want, "{input}");
        }
    }

    /// Go: `TestBaseRef`
    #[test]
    fn base_ref_ignores_the_digest() {
        let first = parse(&format!("traefik:3@{DIGEST}")).unwrap();
        let second = parse(&format!("traefik:3@sha256:{}", "c".repeat(64))).unwrap();
        assert_eq!(base_ref(&first), base_ref(&second));
    }

    /// Go: `TestBaseRefOf`
    #[test]
    fn base_ref_of_cases() {
        for spelling in [
            "nginx:1.27".to_owned(),
            format!("nginx:1.27@{DIGEST}"),
            "docker.io/library/nginx:1.27".to_owned(),
        ] {
            assert_eq!(
                base_ref_of(&spelling),
                "docker.io/library/nginx:1.27",
                "{spelling}"
            );
        }
        assert_eq!(base_ref_of("::not a ref::"), "::not a ref::");
    }

    /// Go: `TestDigestOf`
    #[test]
    fn digest_of_cases() {
        let digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
        for (input, want) in [
            (digest.to_owned(), digest),
            (format!("nginx@{digest}"), digest),
            (format!("localhost:5000/team/app@{digest}"), digest),
            (String::new(), ""),
        ] {
            assert_eq!(digest_of(&input), want, "{input}");
        }
    }
}
