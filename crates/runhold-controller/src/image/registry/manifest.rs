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
//! Manifests as go-containerregistry fetches and reads them (`remote.Get`, `fetcher.go`,
//! `descriptor.go`, `v1.ParseManifest`, `v1.ParseIndexManifest`): the digest of the bytes the
//! registry sent, the media type it named, and the sizes or the per-platform entry inside.

use std::collections::HashMap;

use reqwest::header::ACCEPT;
use serde::Deserialize;
use sha2::{Digest as _, Sha256};

use super::error::Failure;
use super::name::{GoUrl, Repository};
use super::session::{Redirects, Session};
use super::wire::{self, Outgoing};

/// `manifestLimit`: the most of a manifest read.
const MANIFEST_LIMIT: usize = 100 * 1024 * 1024;

const DOCKER_SCHEMA1: &str = "application/vnd.docker.distribution.manifest.v1+json";
const DOCKER_SCHEMA1_SIGNED: &str = "application/vnd.docker.distribution.manifest.v1+prettyjws";
pub(super) const DOCKER_LIST: &str = "application/vnd.docker.distribution.manifest.list.v2+json";
pub(super) const OCI_INDEX: &str = "application/vnd.oci.image.index.v1+json";

/// `allManifestMediaTypes`, in go-containerregistry's order: what `remote.Get` accepts.
const ACCEPT_ALL: &str = "application/vnd.docker.distribution.manifest.v1+json,\
application/vnd.docker.distribution.manifest.v1+prettyjws,\
application/vnd.docker.distribution.manifest.v2+json,\
application/vnd.oci.image.manifest.v1+json,\
application/vnd.docker.distribution.manifest.list.v2+json,\
application/vnd.oci.image.index.v1+json";

/// A fetched manifest (`remote.Descriptor`): its bytes, media type and digest.
#[derive(Debug, Clone)]
pub(super) struct Fetched {
    pub(super) bytes: Vec<u8>,
    pub(super) media_type: String,
    pub(super) digest: String,
}

impl Fetched {
    /// Whether it is an index or a manifest list.
    pub(super) fn is_index(&self) -> bool {
        self.media_type == OCI_INDEX || self.media_type == DOCKER_LIST
    }
}

/// `fetcher.fetchManifest` of `identifier` (a tag, or a digest it must match) in `repository`.
pub(super) async fn fetch(
    session: &Session,
    repository: &Repository,
    identifier: &str,
) -> Result<Fetched, Failure> {
    let url = GoUrl::new(
        repository.registry.scheme(),
        repository.registry.as_str(),
        &format!("/v2/{}/manifests/{identifier}", repository.path),
        "",
    );
    let mut request = Outgoing::get(url);
    request.set(ACCEPT, ACCEPT_ALL);
    let answer = session.send(request, Redirects::Ssrf).await?;
    let mut answer = wire::check_error(answer, &[200]).await?;
    let bytes = answer.body.read_all(MANIFEST_LIMIT).await?;
    let media_type = answer.header("content-type").to_owned();
    let by_digest = identifier.contains(':').then_some(identifier);
    let algorithm = by_digest.map_or("sha256", |digest| {
        digest.split(':').next().unwrap_or("sha256")
    });
    let mut digest = match algorithm {
        "sha256" => format!("sha256:{}", hex(&Sha256::digest(&bytes))),
        "sha512" => format!("sha512:{}", hex(&sha2::Sha512::digest(&bytes))),
        other => {
            return Err(Failure::message(format!(
                "unsupported hash: {}",
                runhold_protocol::go_text::quote(other)
            )));
        }
    };
    let content_digest = answer.header("docker-content-digest");
    if media_type == DOCKER_SCHEMA1_SIGNED && valid_hash(content_digest) {
        content_digest.clone_into(&mut digest);
    }
    if let Some(wanted) = by_digest
        && digest != wanted
    {
        return Err(Failure::message(format!(
            "manifest digest: {} does not match requested digest: {} for {}",
            runhold_protocol::go_text::quote(&digest),
            runhold_protocol::go_text::quote(wanted),
            runhold_protocol::go_text::quote(&format!("{}@{wanted}", repository.name()))
        )));
    }
    Ok(Fetched {
        bytes,
        media_type,
        digest,
    })
}

fn hex(bytes: &[u8]) -> String {
    use std::fmt::Write as _;
    bytes
        .iter()
        .fold(String::with_capacity(bytes.len() * 2), |mut out, byte| {
            let _ = write!(out, "{byte:02x}");
            out
        })
}

/// `v1.NewHash` succeeds: `sha256:` or `sha512:` and that many lower-case hex digits.
pub(super) fn valid_hash(text: &str) -> bool {
    let Some((algorithm, body)) = text.split_once(':') else {
        return false;
    };
    let width = match algorithm {
        "sha256" => 64,
        "sha512" => 128,
        _ => return false,
    };
    body.len() == width
        && body
            .bytes()
            .all(|byte| matches!(byte, b'0'..=b'9' | b'a'..=b'f'))
}

/// A digest field, refused as `v1.Hash`'s `UnmarshalJSON` refuses it.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub(super) struct Hash(pub(super) String);

impl<'de> Deserialize<'de> for Hash {
    fn deserialize<D: serde::Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        let text = String::deserialize(deserializer)?;
        if valid_hash(&text) {
            Ok(Self(text))
        } else {
            Err(serde::de::Error::custom(format!(
                "cannot parse hash: {text:?}"
            )))
        }
    }
}

/// `v1.Platform`.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
pub(super) struct Platform {
    pub(super) architecture: String,
    pub(super) os: String,
    #[serde(rename = "os.version")]
    os_version: String,
    #[serde(rename = "os.features")]
    os_features: Option<Vec<String>>,
    pub(super) variant: String,
    features: Option<Vec<String>>,
}

/// `v1.Descriptor`, with every field Go types, so a value Go refuses is refused here.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
#[serde(rename_all = "camelCase")]
pub(super) struct Descriptor {
    media_type: String,
    pub(super) size: i64,
    pub(super) digest: Option<Hash>,
    data: Option<Base64>,
    urls: Option<Vec<String>>,
    annotations: Option<HashMap<String, String>>,
    pub(super) platform: Option<Platform>,
    artifact_type: String,
}

/// `[]byte` in JSON: standard base64.
#[derive(Debug, Clone, Default)]
struct Base64;

impl<'de> Deserialize<'de> for Base64 {
    fn deserialize<D: serde::Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        use base64::Engine as _;
        let text = String::deserialize(deserializer)?;
        let cleaned: String = text
            .chars()
            .filter(|character| !matches!(character, '\r' | '\n'))
            .collect();
        base64::engine::general_purpose::STANDARD
            .decode(cleaned)
            .map(|_| Self)
            .map_err(serde::de::Error::custom)
    }
}

/// `v1.Manifest`.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
#[serde(rename_all = "camelCase")]
struct Manifest {
    schema_version: i64,
    media_type: String,
    config: Descriptor,
    layers: Option<Vec<Descriptor>>,
    annotations: Option<HashMap<String, String>>,
    subject: Option<Descriptor>,
}

/// `v1.IndexManifest`.
#[derive(Debug, Clone, Default, Deserialize)]
#[serde(default)]
#[serde(rename_all = "camelCase")]
pub(super) struct IndexManifest {
    schema_version: i64,
    media_type: String,
    pub(super) manifests: Option<Vec<Descriptor>>,
    annotations: Option<HashMap<String, String>>,
    subject: Option<Descriptor>,
}

/// The first JSON value of `bytes`, as `json.NewDecoder(r).Decode` reads it (trailing data is
/// never read).
fn decode_first<T: for<'de> Deserialize<'de> + Default>(
    bytes: &[u8],
) -> Result<T, serde_json::Error> {
    // A `null` decodes into nothing, leaving the zero value, as in Go.
    serde_json::Deserializer::from_slice(bytes)
        .into_iter::<Option<T>>()
        .next()
        .unwrap_or_else(|| serde_json::from_slice(b""))
        .map(Option::unwrap_or_default)
}

/// `v1.ParseIndexManifest`.
pub(super) fn parse_index(bytes: &[u8]) -> Result<IndexManifest, Failure> {
    decode_first(bytes).map_err(|error| Failure::message(error.to_string()))
}

/// `descriptorSize` of a fetched image manifest: the config blob plus every layer, or 0 when
/// it is not one (a schema 1 manifest, an index, bytes that do not decode). Informational: a size
/// never fails the resolution it belongs to.
pub(super) fn image_size(fetched: &Fetched) -> i64 {
    if matches!(
        fetched.media_type.as_str(),
        DOCKER_SCHEMA1 | DOCKER_SCHEMA1_SIGNED
    ) || fetched.is_index()
    {
        return 0;
    }
    decode_first::<Manifest>(&fetched.bytes).map_or(0, |manifest| {
        manifest
            .layers
            .unwrap_or_default()
            .iter()
            .fold(manifest.config.size, |total, layer| {
                total.wrapping_add(layer.size)
            })
    })
}
