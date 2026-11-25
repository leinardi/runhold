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

//! A read-only OCI registry on host loopback, adapted from Go's `quietRegistry` and
//! `pushTestImage` (`test/integration/helpers_registry_test.go`).
//!
//! Go runs go-containerregistry's in-process registry behind `httptest` and pushes a one-layer
//! image to it over the registry API. Here a test publishes the image straight into the store
//! ([`Registry::push`]), and the server only answers what a digest lookup reads: the `/v2/` ping
//! `GET`/`HEAD` of a manifest by tag or digest and of a blob by digest, and a repository's tag
//! list, which release detection reads. [`Registry::basic_auth_door`] puts a second, authenticated
//! door on the same store (Go's `basicAuthRegistry`). The image is the
//! same shape as Go's: one uncompressed tar layer holding `content.txt`, so different content
//! under the same tag gives a different manifest digest.
//!
//! As in Go, the registry is reachable at `127.0.0.1:<port>` from the host (the controller's
//! registry client treats a loopback registry as plain HTTP) and not from inside a `DinD` node, so
//! a Swarm service on such an image never runs a task: the cases that use it need only its spec.
//!
//! The other registry is a real one: [`start_private`] runs Go's `startPrivateRegistry`, a
//! `registry:2` with htpasswd authentication, on a node's daemon, for the Compose suites and the
//! registry client's own test.

use std::collections::{BTreeSet, HashMap};
use std::fmt::Write as _;
use std::future::Future;
use std::net::SocketAddr;
use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use serde_json::json;
use sha2::{Digest as _, Sha256};
use testenv_core::bollard::Docker;
use testenv_core::bollard::errors::Error as DockerError;
use testenv_core::bollard::models::{ContainerCreateBody, HostConfig, PortBinding};
use testenv_core::bollard::query_parameters::{
    CreateContainerOptions, RemoveContainerOptions, StartContainerOptions, UploadToContainerOptions,
};
use testenv_core::context::Context;

use crate::config::LABELS;
use crate::http_stub::{Request, Response, StubServer};
use crate::{Error, Node};

/// The manifest's media type: an OCI image manifest.
pub const MANIFEST_MEDIA_TYPE: &str = "application/vnd.oci.image.manifest.v1+json";
const CONFIG_MEDIA_TYPE: &str = "application/vnd.oci.image.config.v1+json";
const LAYER_MEDIA_TYPE: &str = "application/vnd.oci.image.layer.v1.tar";
/// A tar block.
const BLOCK: usize = 512;

#[derive(Debug, Default)]
struct Store {
    /// `(repository, tag or digest)` to the manifest's bytes.
    manifests: HashMap<(String, String), Vec<u8>>,
    /// Digest to the blob's bytes, for every repository.
    blobs: HashMap<String, Vec<u8>>,
    /// Each repository's tags, in the lexical order a registry lists them.
    tags: HashMap<String, BTreeSet<String>>,
}

/// A running registry; it stops when dropped.
#[derive(Debug)]
pub struct Registry {
    server: StubServer,
    store: Arc<Mutex<Store>>,
}

/// `sha256:<hex>` of `bytes`.
#[must_use]
pub fn digest_of(bytes: &[u8]) -> String {
    let mut text = String::with_capacity(7 + 64);
    text.push_str("sha256:");
    for byte in Sha256::digest(bytes) {
        let _ = write!(text, "{byte:02x}");
    }
    text
}

/// A ustar archive of one regular file, `name` holding `content`, mode 0644, mtime 0.
fn tar_one(name: &str, content: &[u8]) -> Vec<u8> {
    let mut header = [0_u8; BLOCK];
    let mut put = |offset: usize, field: &[u8]| {
        header[offset..offset + field.len()].copy_from_slice(field);
    };
    put(0, name.as_bytes());
    put(100, b"0000644\0");
    put(108, b"0000000\0");
    put(116, b"0000000\0");
    put(124, format!("{:011o}\0", content.len()).as_bytes());
    put(136, b"00000000000\0");
    put(148, b"        ");
    put(156, b"0");
    put(257, b"ustar\0");
    put(263, b"00");
    let checksum: u32 = header.iter().map(|byte| u32::from(*byte)).sum();
    header[148..156].copy_from_slice(format!("{checksum:06o}\0 ").as_bytes());
    let padded = content.len().div_ceil(BLOCK) * BLOCK;
    let mut archive = Vec::with_capacity(BLOCK + padded + 2 * BLOCK);
    archive.extend_from_slice(&header);
    archive.extend_from_slice(content);
    archive.resize(BLOCK + padded + 2 * BLOCK, 0);
    archive
}

/// The image Go's `pushTestImage` builds for `content`: its manifest, config and layer.
fn image(content: &str) -> (Vec<u8>, Vec<u8>, Vec<u8>) {
    let layer = tar_one("content.txt", content.as_bytes());
    let config = json!({
        "architecture": "amd64",
        "os": "linux",
        "config": {},
        "rootfs": {"type": "layers", "diff_ids": [digest_of(&layer)]},
    })
    .to_string()
    .into_bytes();
    let manifest = json!({
        "schemaVersion": 2,
        "mediaType": MANIFEST_MEDIA_TYPE,
        "config": {
            "mediaType": CONFIG_MEDIA_TYPE,
            "digest": digest_of(&config),
            "size": config.len(),
        },
        "layers": [{
            "mediaType": LAYER_MEDIA_TYPE,
            "digest": digest_of(&layer),
            "size": layer.len(),
        }],
    })
    .to_string()
    .into_bytes();
    (manifest, config, layer)
}

fn registry_error(status: u16, code: &str) -> Response {
    Response::json(
        status,
        &json!({"errors": [{"code": code, "message": code.to_lowercase()}]}),
    )
}

fn answer(store: &Mutex<Store>, request: &Request) -> Response {
    if request.method != "GET" && request.method != "HEAD" {
        return registry_error(405, "UNSUPPORTED");
    }
    let path = request.path();
    if path == "/v2/" || path == "/v2" {
        return Response::json(200, &json!({}))
            .header("Docker-Distribution-API-Version", "registry/2.0");
    }
    let Some(rest) = path.strip_prefix("/v2/") else {
        return registry_error(404, "NOT_FOUND");
    };
    let store = store.lock().unwrap_or_else(PoisonError::into_inner);
    if let Some((repository, reference)) = rest.rsplit_once("/manifests/") {
        return match store
            .manifests
            .get(&(repository.to_owned(), reference.to_owned()))
        {
            Some(manifest) => Response::new(200)
                .header("Content-Type", MANIFEST_MEDIA_TYPE)
                .header("Docker-Content-Digest", &digest_of(manifest))
                .body(manifest.clone()),
            None => registry_error(404, "MANIFEST_UNKNOWN"),
        };
    }
    if let Some(repository) = rest.strip_suffix("/tags/list") {
        return match store.tags.get(repository) {
            Some(tags) => Response::json(200, &json!({"name": repository, "tags": tags})),
            None => registry_error(404, "NAME_UNKNOWN"),
        };
    }
    if let Some((_, digest)) = rest.rsplit_once("/blobs/") {
        return match store.blobs.get(digest) {
            Some(blob) => Response::new(200)
                .header("Content-Type", "application/octet-stream")
                .header("Docker-Content-Digest", digest)
                .body(blob.clone()),
            None => registry_error(404, "BLOB_UNKNOWN"),
        };
    }
    registry_error(404, "NOT_FOUND")
}

impl Registry {
    /// Starts an empty registry on `127.0.0.1:<free port>`.
    ///
    /// # Errors
    ///
    /// The listener could not be bound.
    pub async fn start() -> Result<Self, Error> {
        let store = Arc::new(Mutex::new(Store::default()));
        let server = {
            let store = Arc::clone(&store);
            StubServer::start(move |request| answer(&store, request)).await?
        };
        Ok(Self { server, store })
    }

    /// `127.0.0.1:<port>`, the registry part of a reference.
    #[must_use]
    pub fn host(&self) -> String {
        self.server.addr().to_string()
    }

    /// Where it listens.
    #[must_use]
    pub fn addr(&self) -> SocketAddr {
        self.server.addr()
    }

    /// `<host>/<repository>:<tag>`.
    #[must_use]
    pub fn reference(&self, repository: &str, tag: &str) -> String {
        format!("{}/{repository}:{tag}", self.host())
    }

    /// Go's `pushTestImage`: publishes a one-layer image holding `content` as
    /// `<repository>:<tag>` (replacing what the tag named) and returns its manifest digest,
    /// `sha256:<hex>`.
    ///
    /// # Errors
    ///
    /// An empty repository or tag, or a tag that is a digest.
    pub fn push(&self, repository: &str, tag: &str, content: &str) -> Result<String, Error> {
        if repository.is_empty() || tag.is_empty() || tag.contains(':') {
            return Err(Error::new(format!(
                "registry push {repository:?}:{tag:?}: want a repository and a tag"
            )));
        }
        let (manifest, config, layer) = image(content);
        let digest = digest_of(&manifest);
        let mut store = self.store.lock().unwrap_or_else(PoisonError::into_inner);
        store.blobs.insert(digest_of(&config), config);
        store.blobs.insert(digest_of(&layer), layer);
        store
            .manifests
            .insert((repository.to_owned(), digest.clone()), manifest.clone());
        store
            .manifests
            .insert((repository.to_owned(), tag.to_owned()), manifest);
        store
            .tags
            .entry(repository.to_owned())
            .or_default()
            .insert(tag.to_owned());
        Ok(digest)
    }

    /// A second front door to the same store that demands `user` and `password` over Basic
    /// authentication, as Go's `basicAuthRegistry` wraps the in-process registry: a request
    /// without them is answered 401 with `WWW-Authenticate: Basic realm="runhold"`.
    ///
    /// # Errors
    ///
    /// The listener could not be bound.
    pub async fn basic_auth_door(&self, user: &str, password: &str) -> Result<AuthDoor, Error> {
        let expected = format!(
            "Basic {}",
            crate::stream::encode_bytes(format!("{user}:{password}").as_bytes())
        );
        let store = Arc::clone(&self.store);
        let server = StubServer::start(move |request| {
            let admitted = request
                .headers
                .iter()
                .any(|(name, value)| name == "authorization" && *value == expected);
            if admitted {
                answer(&store, request)
            } else {
                Response::new(401).header("WWW-Authenticate", r#"Basic realm="runhold""#)
            }
        })
        .await?;
        Ok(AuthDoor { server })
    }

    /// Every request answered so far, as `METHOD target`.
    #[must_use]
    pub fn seen(&self) -> Vec<String> {
        self.server.seen()
    }
}

/// A [`Registry`]'s authenticated front door; it stops when dropped.
#[derive(Debug)]
pub struct AuthDoor {
    server: StubServer,
}

impl AuthDoor {
    /// `127.0.0.1:<port>`, the registry part of a reference through this door.
    #[must_use]
    pub fn host(&self) -> String {
        self.server.addr().to_string()
    }

    /// Every request answered so far, as `METHOD target`.
    #[must_use]
    pub fn seen(&self) -> Vec<String> {
        self.server.seen()
    }
}

/// Go's `registryImage`.
pub const PRIVATE_IMAGE: &str = "registry:2";
/// Go's `registryUser`.
pub const PRIVATE_USER: &str = "runhold";
/// Go's `registryPassword`: the test registry's own throwaway password.
pub const PRIVATE_PASSWORD: &str = "correct-horse-battery-staple";
/// Go's `registryPort`.
pub const PRIVATE_PORT: u16 = 5000;
/// Go's `registryHost`: the node's loopback, which Docker treats as an insecure registry.
pub const PRIVATE_HOST: &str = "127.0.0.1:5000";
/// Go's `htpasswdLine`, for the account above. Go hashes at run time; registry:2 verifies any
/// bcrypt salt alike, so one hash printed by Go's `bcrypt.GenerateFromPassword` (the portgen run
/// under `.arl/phase7/compose/`) serves every run without a bcrypt dependency.
const HTPASSWD: &str = "runhold:$2a$10$eE.jl6ktzTTohE.0Pqh3AOjI8ibFH.GNNPgJAZMiCU1ad4bPIYl6K\n";

/// A tar archive of regular files (`name`, `content`), mode 0600, owned by root, as Go's
/// `archive/tar` writes a `Header{Name, Mode, Size}`.
#[must_use]
pub fn tar_files(files: &[(String, Vec<u8>)]) -> Vec<u8> {
    let mut archive = Vec::new();
    for (name, content) in files {
        let mut header = [0_u8; BLOCK];
        let mut put = |offset: usize, field: &[u8]| {
            header[offset..offset + field.len()].copy_from_slice(field);
        };
        put(0, name.as_bytes());
        put(100, b"0000600\0");
        put(108, b"0000000\0");
        put(116, b"0000000\0");
        put(124, format!("{:011o}\0", content.len()).as_bytes());
        put(136, b"00000000000\0");
        put(148, b"        ");
        put(156, b"0");
        put(257, b"ustar\0");
        put(263, b"00");
        let checksum: u32 = header.iter().map(|byte| u32::from(*byte)).sum();
        header[148..156].copy_from_slice(format!("{checksum:06o}\0 ").as_bytes());
        archive.extend_from_slice(&header);
        archive.extend_from_slice(content);
        archive.resize(archive.len().div_ceil(BLOCK) * BLOCK, 0);
    }
    archive.resize(archive.len() + 2 * BLOCK, 0);
    archive
}

/// One Docker call bounded by `wait` on a background context, so a call made during a
/// teardown still runs.
async fn bounded<V>(
    wait: Duration,
    what: &str,
    call: impl Future<Output = Result<V, DockerError>>,
) -> Result<V, Error> {
    Context::background()
        .with_timeout(wait)
        .run(call)
        .await
        .map_err(|ended| Error::new(format!("{what}: {ended}")))?
        .map_err(|error| Error::new(format!("{what}: {error}")))
}

/// Go's `startPrivateRegistry`, without the image pull and the cleanup, which the suite owns:
/// a container `name` of `registry:2` with htpasswd authentication on `docker`, the daemon of
/// `node`, labelled with the run's `env_id`. It is published on the node's loopback
/// ([`PRIVATE_HOST`], where its daemon pushes and pulls) and on the node's bridge address, where
/// a client on the host reaches it. Each Docker call is bounded by `wait`. Returns the
/// container's ID, for the caller to remove; a container that was created but could not start is
/// removed here.
///
/// # Errors
///
/// The container could not be created, given its password file or started.
pub async fn start_private(
    docker: &Docker,
    node: &Node,
    name: &str,
    env_id: &str,
    wait: Duration,
) -> Result<String, Error> {
    let binding = |host_ip: &str| PortBinding {
        host_ip: Some(host_ip.to_owned()),
        host_port: Some(PRIVATE_PORT.to_string()),
    };
    let body = ContainerCreateBody {
        image: Some(PRIVATE_IMAGE.to_owned()),
        env: Some(vec![
            "REGISTRY_AUTH=htpasswd".to_owned(),
            "REGISTRY_AUTH_HTPASSWD_REALM=Runhold Test Registry".to_owned(),
            "REGISTRY_AUTH_HTPASSWD_PATH=/auth/htpasswd".to_owned(),
        ]),
        labels: Some(HashMap::from([(
            LABELS.env_id.to_owned(),
            env_id.to_owned(),
        )])),
        host_config: Some(HostConfig {
            port_bindings: Some(HashMap::from([(
                format!("{PRIVATE_PORT}/tcp"),
                Some(vec![binding("127.0.0.1"), binding(&node.bridge_ip)]),
            )])),
            ..HostConfig::default()
        }),
        ..ContainerCreateBody::default()
    };
    let created = bounded(
        wait,
        "create the private registry",
        docker.create_container(
            Some(CreateContainerOptions {
                name: Some(name.to_owned()),
                ..CreateContainerOptions::default()
            }),
            body,
        ),
    )
    .await?;
    let started = async {
        bounded(
            wait,
            "copy the password file into the private registry",
            docker.upload_to_container(
                &created.id,
                Some(UploadToContainerOptions {
                    path: "/".to_owned(),
                    ..UploadToContainerOptions::default()
                }),
                testenv_core::bollard::body_full(
                    tar_files(&[("auth/htpasswd".to_owned(), HTPASSWD.as_bytes().to_vec())]).into(),
                ),
            ),
        )
        .await?;
        bounded(
            wait,
            "start the private registry",
            docker.start_container(&created.id, None::<StartContainerOptions>),
        )
        .await
    };
    if let Err(error) = started.await {
        let _ = bounded(
            wait,
            "remove the private registry",
            docker.remove_container(
                &created.id,
                Some(RemoveContainerOptions {
                    force: true,
                    ..RemoveContainerOptions::default()
                }),
            ),
        )
        .await;
        return Err(error);
    }
    Ok(created.id)
}

#[cfg(test)]
mod tests {
    use serde_json::Value;

    use super::{MANIFEST_MEDIA_TYPE, Registry, digest_of, tar_one};

    /// The ustar header checksums to what tar computes, and the archive is whole blocks ending
    /// in two zero blocks.
    #[test]
    fn the_layer_is_a_valid_tar() {
        let archive = tar_one("content.txt", b"version=1\n");
        assert_eq!(archive.len(), 512 * 4);
        let mut header = archive[..512].to_vec();
        let stored = std::str::from_utf8(&header[148..154]).unwrap().to_owned();
        header[148..156].copy_from_slice(b"        ");
        let sum: u32 = header.iter().map(|byte| u32::from(*byte)).sum();
        assert_eq!(u32::from_str_radix(&stored, 8).unwrap(), sum);
        assert_eq!(&archive[512..522], b"version=1\n");
        assert!(archive[1024..].iter().all(|byte| *byte == 0));
    }

    /// A pushed tag resolves, by `GET` and `HEAD`, to its manifest with the digest `push`
    /// returned; a second push under the same tag moves it to a new digest, and the old one stays
    /// fetchable by digest; the blobs the manifest names are served; unknown names are 404.
    #[tokio::test]
    async fn serves_what_was_pushed() {
        let registry = Registry::start().await.unwrap();
        let first = registry.push("test/app", "v1", "version=1\n").unwrap();
        let second = registry.push("test/app", "v1", "version=2\n").unwrap();
        assert_ne!(first, second);
        assert_eq!(
            registry.reference("test/app", "v1"),
            format!("127.0.0.1:{}/test/app:v1", registry.addr().port())
        );

        let client = reqwest::Client::builder().no_proxy().build().unwrap();
        let base = format!("http://{}", registry.host());
        let ping = client.get(format!("{base}/v2/")).send().await.unwrap();
        assert_eq!(ping.status().as_u16(), 200);

        let by_tag = client
            .get(format!("{base}/v2/test/app/manifests/v1"))
            .send()
            .await
            .unwrap();
        assert_eq!(by_tag.headers()["content-type"], MANIFEST_MEDIA_TYPE);
        assert_eq!(by_tag.headers()["docker-content-digest"], second.as_str());
        let manifest = by_tag.bytes().await.unwrap();
        assert_eq!(digest_of(&manifest), second);

        let head = client
            .head(format!("{base}/v2/test/app/manifests/v1"))
            .send()
            .await
            .unwrap();
        assert_eq!(head.headers()["docker-content-digest"], second.as_str());

        let old = client
            .get(format!("{base}/v2/test/app/manifests/{first}"))
            .send()
            .await
            .unwrap();
        assert_eq!(old.status().as_u16(), 200);

        let manifest: Value = serde_json::from_slice(&manifest).unwrap();
        for digest in [
            manifest["config"]["digest"].as_str().unwrap(),
            manifest["layers"][0]["digest"].as_str().unwrap(),
        ] {
            let blob = client
                .get(format!("{base}/v2/test/app/blobs/{digest}"))
                .send()
                .await
                .unwrap()
                .bytes()
                .await
                .unwrap();
            assert_eq!(digest_of(&blob), digest);
        }

        for missing in ["/v2/test/app/manifests/v2", "/v2/other/manifests/v1"] {
            let response = client.get(format!("{base}{missing}")).send().await.unwrap();
            assert_eq!(response.status().as_u16(), 404, "{missing}");
        }
        assert!(registry.push("test/app", "sha256:abc", "x").is_err());

        let tags: Value = client
            .get(format!("{base}/v2/test/app/tags/list"))
            .send()
            .await
            .unwrap()
            .json()
            .await
            .unwrap();
        assert_eq!(
            tags,
            serde_json::json!({"name": "test/app", "tags": ["v1"]})
        );
    }

    /// The authenticated door refuses a request without the credential, with the Basic challenge,
    /// and serves the same store to one with it.
    #[tokio::test]
    async fn the_auth_door_demands_the_credential() {
        let registry = Registry::start().await.unwrap();
        registry.push("test/private", "1.2.3", "x\n").unwrap();
        let door = registry.basic_auth_door("user", "secret").await.unwrap();
        let client = reqwest::Client::builder().no_proxy().build().unwrap();
        let url = format!("http://{}/v2/test/private/tags/list", door.host());

        let refused = client.get(&url).send().await.unwrap();
        assert_eq!(refused.status().as_u16(), 401);
        assert_eq!(
            refused.headers()["www-authenticate"],
            r#"Basic realm="runhold""#
        );

        let admitted = client
            .get(&url)
            .basic_auth("user", Some("secret"))
            .send()
            .await
            .unwrap();
        assert_eq!(admitted.status().as_u16(), 200);
    }
}
