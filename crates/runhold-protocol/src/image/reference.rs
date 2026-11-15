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

//! Docker's image reference grammar and normalisation, as `github.com/distribution/reference`
//! v0.6.0 (with `opencontainers/go-digest` v1.0.0) parses them: `ParseNormalizedNamed`,
//! `TagNameOnly` and `FamiliarString`.
//!
//! The patterns are the module's own, with its `\w` and `[[:xdigit:]]` spelled out as ASCII
//! classes; Rust's `regex`, like Go's, matches leftmost-first.

use std::fmt;
use std::sync::LazyLock;

use regex::Regex;

use crate::go_text;
use crate::pattern::compile;

/// The domain a name without one gets.
const DEFAULT_DOMAIN: &str = "docker.io";
/// Docker Hub's legacy domain, read as [`DEFAULT_DOMAIN`].
const LEGACY_DEFAULT_DOMAIN: &str = "index.docker.io";
/// The namespace of Docker Hub's official images.
const OFFICIAL_REPO_PREFIX: &str = "library/";
/// The tag [`Reference::tag_name_only`] adds.
const DEFAULT_TAG: &str = "latest";
/// The longest repository path, in bytes.
const NAME_TOTAL_LENGTH_MAX: usize = 255;

const ALPHANUMERIC: &str = "[a-z0-9]+";
const SEPARATOR: &str = "(?:[._]|__|[-]+)";
const DOMAIN_NAME_COMPONENT: &str = "(?:[a-zA-Z0-9]|[a-zA-Z0-9][a-zA-Z0-9-]*[a-zA-Z0-9])";
const OPTIONAL_PORT: &str = "(?::[0-9]+)?";
const TAG: &str = "[0-9A-Za-z_][0-9A-Za-z_.-]{0,127}";
const DIGEST: &str = "[A-Za-z][A-Za-z0-9]*(?:[-_+.][A-Za-z][A-Za-z0-9]*)*[:][0-9A-Fa-f]{32,}";
const IPV6_ADDRESS: &str = r"\[(?:[a-fA-F0-9:]+)\]";

fn domain_and_port() -> String {
    format!(
        "(?:{DOMAIN_NAME_COMPONENT}(?:\\.{DOMAIN_NAME_COMPONENT})*|{IPV6_ADDRESS}){OPTIONAL_PORT}"
    )
}

fn remote_name() -> String {
    let path_component = format!("{ALPHANUMERIC}(?:{SEPARATOR}{ALPHANUMERIC})*");
    format!("{path_component}(?:/{path_component})*")
}

/// `ReferenceRegexp`: the name, then an optional tag and digest, each captured.
static REFERENCE: LazyLock<Regex> = LazyLock::new(|| {
    compile(&format!(
        "^((?:{}/)?{})(?::({TAG}))?(?:@({DIGEST}))?$",
        domain_and_port(),
        remote_name()
    ))
});

/// `anchoredNameRegexp`: the domain and the path of a name, each captured.
static ANCHORED_NAME: LazyLock<Regex> = LazyLock::new(|| {
    compile(&format!(
        "^(?:({})/)?({})$",
        domain_and_port(),
        remote_name()
    ))
});

/// `anchoredIdentifierRegexp`: 64 hexadecimal digits, an image ID rather than a name.
static ANCHORED_IDENTIFIER: LazyLock<Regex> = LazyLock::new(|| compile("^([a-f0-9]{64})$"));

/// go-digest's `DigestRegexpAnchored`.
static DIGEST_ANCHORED: LazyLock<Regex> =
    LazyLock::new(|| compile("^[a-z0-9]+(?:[.+_-][a-z0-9]+)*:[a-zA-Z0-9=_-]+$"));

/// A reference that does not parse, with the module's own texts.
#[derive(Clone, Debug, PartialEq, Eq, thiserror::Error)]
pub enum ReferenceError {
    /// `ErrReferenceInvalidFormat`.
    #[error("invalid reference format")]
    InvalidFormat,
    /// `ErrNameContainsUppercase`.
    #[error("repository name must be lowercase")]
    NameContainsUppercase,
    /// `ErrNameEmpty`.
    #[error("repository name must have at least one component")]
    NameEmpty,
    /// `ErrNameTooLong`.
    #[error("repository name must not be more than 255 characters")]
    NameTooLong,
    /// 64 hexadecimal digits, which name an image ID.
    #[error("invalid repository name ({0}), cannot specify 64-byte hexadecimal strings")]
    Identifier(String),
    /// A remote name with upper-case letters.
    #[error("invalid reference format: repository name ({0}) must be lowercase")]
    RemoteNotLowercase(String),
    /// go-digest's `ErrDigestInvalidFormat`.
    #[error("invalid checksum digest format")]
    DigestInvalidFormat,
    /// go-digest's `ErrDigestInvalidLength`.
    #[error("invalid checksum digest length")]
    DigestInvalidLength,
    /// go-digest's `ErrDigestUnsupported`.
    #[error("unsupported digest algorithm")]
    DigestUnsupported,
}

/// A named image reference: a domain, a path, and an optional tag and digest.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Reference {
    domain: String,
    path: String,
    tag: Option<String>,
    digest: Option<String>,
}

impl Reference {
    /// `reference.ParseNormalizedNamed`: `s` with Docker's defaults applied (`docker.io`, and
    /// `library/` for a one-component Hub name).
    ///
    /// # Errors
    ///
    /// When `text` is an image ID, has an upper-case remote name, or is not a reference.
    pub fn parse_normalized_named(text: &str) -> Result<Self, ReferenceError> {
        if ANCHORED_IDENTIFIER.is_match(text) {
            return Err(ReferenceError::Identifier(text.to_owned()));
        }
        let (domain, remainder) = split_docker_domain(text);
        let remote = remainder
            .find(':')
            .map_or(remainder.as_str(), |colon| &remainder[..colon]);
        if go_text::to_lower(remote) != remote {
            return Err(ReferenceError::RemoteNotLowercase(remote.to_owned()));
        }
        parse(&format!("{domain}/{remainder}"))
    }

    /// The domain, `docker.io` for Docker Hub.
    #[must_use]
    pub fn domain(&self) -> &str {
        &self.domain
    }

    /// The path, without the domain (`library/nginx`).
    #[must_use]
    pub fn path(&self) -> &str {
        &self.path
    }

    /// The tag, if the reference has one.
    #[must_use]
    pub fn tag(&self) -> Option<&str> {
        self.tag.as_deref()
    }

    /// The digest, if the reference has one.
    #[must_use]
    pub fn digest(&self) -> Option<&str> {
        self.digest.as_deref()
    }

    /// The domain and path (`Named.Name`).
    #[must_use]
    pub fn name(&self) -> String {
        if self.domain.is_empty() {
            self.path.clone()
        } else {
            format!("{}/{}", self.domain, self.path)
        }
    }

    /// `reference.TagNameOnly`: `latest` added to a reference with neither tag nor digest.
    #[must_use]
    pub fn tag_name_only(mut self) -> Self {
        if self.tag.is_none() && self.digest.is_none() {
            self.tag = Some(DEFAULT_TAG.to_owned());
        }
        self
    }

    /// `reference.FamiliarString`: the short form the docker CLI shows, without `docker.io/`
    /// and, for an official image, without `library/`.
    #[must_use]
    pub fn familiar_string(&self) -> String {
        let mut familiar = self.clone();
        if familiar.domain == DEFAULT_DOMAIN {
            familiar.domain.clear();
            if let Some(remainder) = familiar.path.strip_prefix(OFFICIAL_REPO_PREFIX)
                && !remainder.contains('/')
            {
                familiar.path = remainder.to_owned();
            }
        }
        familiar.to_string()
    }
}

impl fmt::Display for Reference {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(&self.name())?;
        if let Some(tag) = &self.tag {
            write!(formatter, ":{tag}")?;
        }
        if let Some(digest) = &self.digest {
            write!(formatter, "@{digest}")?;
        }
        Ok(())
    }
}

/// `splitDockerDomain`.
fn split_docker_domain(name: &str) -> (String, String) {
    let Some((maybe_domain, maybe_remote)) = name.split_once('/') else {
        return (
            DEFAULT_DOMAIN.to_owned(),
            format!("{OFFICIAL_REPO_PREFIX}{name}"),
        );
    };
    // Go's switch, in its order: the legacy Hub domain is checked before the dot rule.
    let (domain, mut remote) = if maybe_domain == "localhost" {
        (maybe_domain.to_owned(), maybe_remote.to_owned())
    } else if maybe_domain == LEGACY_DEFAULT_DOMAIN {
        (DEFAULT_DOMAIN.to_owned(), maybe_remote.to_owned())
    } else if maybe_domain.contains(['.', ':']) || go_text::to_lower(maybe_domain) != maybe_domain {
        (maybe_domain.to_owned(), maybe_remote.to_owned())
    } else {
        (DEFAULT_DOMAIN.to_owned(), name.to_owned())
    };
    if domain == DEFAULT_DOMAIN && !remote.contains('/') {
        remote = format!("{OFFICIAL_REPO_PREFIX}{remote}");
    }
    (domain, remote)
}

/// `reference.Parse`, for a name that always has a domain (as `ParseNormalizedNamed` calls it).
fn parse(text: &str) -> Result<Reference, ReferenceError> {
    let Some(matches) = REFERENCE.captures(text) else {
        if text.is_empty() {
            return Err(ReferenceError::NameEmpty);
        }
        if REFERENCE.is_match(&go_text::to_lower(text)) {
            return Err(ReferenceError::NameContainsUppercase);
        }
        return Err(ReferenceError::InvalidFormat);
    };
    let group = |index: usize| matches.get(index).map_or("", |found| found.as_str());
    let name = group(1);
    let (domain, path) = ANCHORED_NAME.captures(name).map_or_else(
        || (String::new(), name.to_owned()),
        |parts| {
            let part = |index: usize| parts.get(index).map_or("", |found| found.as_str());
            (part(1).to_owned(), part(2).to_owned())
        },
    );
    if path.len() > NAME_TOTAL_LENGTH_MAX {
        return Err(ReferenceError::NameTooLong);
    }
    let digest = match group(3) {
        "" => None,
        digest => {
            validate_digest(digest)?;
            Some(digest.to_owned())
        }
    };
    if domain.is_empty() && path.is_empty() {
        return Err(ReferenceError::NameEmpty);
    }
    let tag = Some(group(2))
        .filter(|tag| !tag.is_empty())
        .map(str::to_owned);
    Ok(Reference {
        domain,
        path,
        tag,
        digest,
    })
}

/// go-digest's `Digest.Validate`, with SHA-256, SHA-384 and SHA-512 available (both Runhold
/// binaries link them).
fn validate_digest(digest: &str) -> Result<(), ReferenceError> {
    let separator = digest.find(':').unwrap_or(0);
    if separator == 0 || separator + 1 == digest.len() {
        return Err(ReferenceError::DigestInvalidFormat);
    }
    let (algorithm, encoded) = (&digest[..separator], &digest[separator + 1..]);
    let size = match algorithm {
        "sha256" => 32,
        "sha384" => 48,
        "sha512" => 64,
        _ if DIGEST_ANCHORED.is_match(digest) => return Err(ReferenceError::DigestUnsupported),
        _ => return Err(ReferenceError::DigestInvalidFormat),
    };
    if encoded.len() != size * 2 {
        return Err(ReferenceError::DigestInvalidLength);
    }
    if !encoded
        .bytes()
        .all(|byte| byte.is_ascii_digit() || (b'a'..=b'f').contains(&byte))
    {
        return Err(ReferenceError::DigestInvalidFormat);
    }
    Ok(())
}
