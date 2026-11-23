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
//! Test doubles for the registry client: a stub HTTP server on the loopback and an in-memory
//! registry standing in for go-containerregistry's `registry.New()`, which the Go tests push
//! random images to. Only manifests and tags are served: the client reads nothing else.

use std::collections::{BTreeMap, HashMap};
use std::convert::Infallible;
use std::net::SocketAddr;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex, PoisonError};

use bytes::Bytes;
use futures_util::future::BoxFuture;
use http_body_util::Full;
use hyper::service::service_fn;
use hyper_util::rt::TokioIo;
use serde_json::json;
use sha2::{Digest as _, Sha256};
use tokio::net::TcpListener;
use tokio::task::JoinHandle;

use super::manifest::OCI_INDEX;

/// The media type of the manifests pushed.
pub(super) const OCI_MANIFEST: &str = "application/vnd.oci.image.manifest.v1+json";

/// A request the stub received.
#[derive(Debug, Clone)]
pub(super) struct Seen {
    pub(super) method: String,
    pub(super) path: String,
    pub(super) query: String,
    pub(super) headers: http::HeaderMap,
}

impl Seen {
    /// A query parameter's first value, undecoded.
    pub(super) fn param(&self, name: &str) -> Option<&str> {
        self.query
            .split('&')
            .filter_map(|pair| pair.split_once('='))
            .find(|(key, _)| *key == name)
            .map(|(_, value)| value)
    }
}

/// What the stub answers.
#[derive(Debug, Clone, Default)]
pub(super) struct Reply {
    pub(super) status: u16,
    pub(super) headers: Vec<(String, String)>,
    pub(super) body: Vec<u8>,
}

impl Reply {
    pub(super) fn status(status: u16) -> Self {
        Self {
            status,
            ..Self::default()
        }
    }

    pub(super) fn json(status: u16, body: &serde_json::Value) -> Self {
        Self::status(status)
            .header("Content-Type", "application/json")
            .body(body.to_string().into_bytes())
    }

    #[must_use]
    pub(super) fn header(mut self, name: &str, value: &str) -> Self {
        self.headers.push((name.to_owned(), value.to_owned()));
        self
    }

    #[must_use]
    pub(super) fn body(mut self, body: Vec<u8>) -> Self {
        self.body = body;
        self
    }
}

/// A handler: every request in, a reply out.
pub(super) type Handler = Arc<dyn Fn(Seen) -> BoxFuture<'static, Reply> + Send + Sync>;

/// A handler from a closure returning a future.
pub(super) fn handler<F, Fut>(answer: F) -> Handler
where
    F: Fn(Seen) -> Fut + Send + Sync + 'static,
    Fut: Future<Output = Reply> + Send + 'static,
{
    Arc::new(move |seen| Box::pin(answer(seen)))
}

/// An HTTP/1 server on `127.0.0.1:<free port>`, stopped when dropped.
#[derive(Debug)]
pub(super) struct Stub {
    addr: SocketAddr,
    task: JoinHandle<()>,
}

impl Drop for Stub {
    fn drop(&mut self) {
        self.task.abort();
    }
}

impl Stub {
    pub(super) async fn start(handler: Handler) -> Self {
        let listener = TcpListener::bind("127.0.0.1:0").await.expect("bind a port");
        let addr = listener.local_addr().expect("the bound address");
        let task = tokio::spawn(async move {
            while let Ok((stream, _)) = listener.accept().await {
                let handler = Arc::clone(&handler);
                tokio::spawn(async move {
                    let service =
                        service_fn(move |request: hyper::Request<hyper::body::Incoming>| {
                            let handler = Arc::clone(&handler);
                            async move {
                                let seen = Seen {
                                    method: request.method().to_string(),
                                    path: request.uri().path().to_owned(),
                                    query: request.uri().query().unwrap_or_default().to_owned(),
                                    headers: request.headers().clone(),
                                };
                                let reply = handler(seen).await;
                                let mut response = hyper::Response::builder().status(reply.status);
                                for (name, value) in &reply.headers {
                                    response = response.header(name, value);
                                }
                                Ok::<_, Infallible>(
                                    response
                                        .body(Full::new(Bytes::from(reply.body)))
                                        .expect("a valid reply"),
                                )
                            }
                        });
                    // A TLS hello from the client's HTTPS ping is not HTTP; that connection
                    // simply fails.
                    let _ = hyper::server::conn::http1::Builder::new()
                        .serve_connection(TokioIo::new(stream), service)
                        .await;
                });
            }
        });
        Self { addr, task }
    }

    /// `127.0.0.1:<port>`, the registry part of a reference.
    pub(super) fn host(&self) -> String {
        self.addr.to_string()
    }
}

/// `sha256:<hex>` of `bytes`.
pub(super) fn digest_of(bytes: &[u8]) -> String {
    use std::fmt::Write as _;
    Sha256::digest(bytes)
        .iter()
        .fold(String::from("sha256:"), |mut out, byte| {
            let _ = write!(out, "{byte:02x}");
            out
        })
}

/// An image as its manifest declares it: the config's size and each layer's. Different sizes
/// give different manifests, as Go's `random.Image` does.
#[derive(Debug, Clone)]
pub(super) struct FakeImage {
    pub(super) config: i64,
    pub(super) layers: Vec<i64>,
}

impl FakeImage {
    pub(super) fn new(config: i64, layers: &[i64]) -> Self {
        Self {
            config,
            layers: layers.to_vec(),
        }
    }

    /// The test's `declaredSize`: the config plus every layer.
    pub(super) fn declared_size(&self) -> i64 {
        self.config + self.layers.iter().sum::<i64>()
    }

    fn manifest(&self) -> Vec<u8> {
        let blob = |seed: String| digest_of(seed.as_bytes());
        json!({
            "schemaVersion": 2,
            "mediaType": OCI_MANIFEST,
            "config": {
                "mediaType": "application/vnd.oci.image.config.v1+json",
                "size": self.config,
                "digest": blob(format!("config-{}-{:?}", self.config, self.layers)),
            },
            "layers": self.layers.iter().enumerate().map(|(index, size)| json!({
                "mediaType": "application/vnd.oci.image.layer.v1.tar+gzip",
                "size": size,
                "digest": blob(format!("layer-{index}-{size}-{}", self.config)),
            })).collect::<Vec<_>>(),
        })
        .to_string()
        .into_bytes()
    }
}

#[derive(Debug, Default)]
struct Store {
    /// `(repository, tag or digest)` to the manifest and its media type.
    manifests: HashMap<(String, String), (Vec<u8>, String)>,
    /// Each repository's tags.
    tags: BTreeMap<String, Vec<String>>,
}

/// An in-memory registry (`gcrreg.New()`): `/v2/`, manifests by tag or digest, tag lists.
#[derive(Debug, Clone, Default)]
pub(super) struct FakeRegistry {
    store: Arc<Mutex<Store>>,
    requests: Arc<AtomicUsize>,
}

impl FakeRegistry {
    fn store(&self) -> std::sync::MutexGuard<'_, Store> {
        self.store.lock().unwrap_or_else(PoisonError::into_inner)
    }

    fn put(
        &self,
        repository: &str,
        reference: &str,
        manifest: Vec<u8>,
        media_type: &str,
    ) -> String {
        let digest = digest_of(&manifest);
        let mut store = self.store();
        store.manifests.insert(
            (repository.to_owned(), digest.clone()),
            (manifest.clone(), media_type.to_owned()),
        );
        if !reference.starts_with("sha256:") {
            store.manifests.insert(
                (repository.to_owned(), reference.to_owned()),
                (manifest, media_type.to_owned()),
            );
            let tags = store.tags.entry(repository.to_owned()).or_default();
            if !tags.iter().any(|tag| tag == reference) {
                tags.push(reference.to_owned());
                tags.sort();
            }
        }
        digest
    }

    /// Pushes `image` as `repository:tag` (Go's `remote.Write`) and returns its digest.
    pub(super) fn push(&self, repository: &str, tag: &str, image: &FakeImage) -> String {
        self.put(repository, tag, image.manifest(), OCI_MANIFEST)
    }

    /// Pushes an index of `entries` (os, architecture, image) as `repository:tag` (Go's
    /// `remote.WriteIndex`) and returns its digest.
    pub(super) fn push_index(
        &self,
        repository: &str,
        tag: &str,
        entries: &[(&str, &str, &FakeImage)],
    ) -> String {
        let manifests: Vec<serde_json::Value> = entries
            .iter()
            .map(|(os, architecture, image)| {
                let manifest = image.manifest();
                let size = manifest.len();
                let digest = self.put(repository, &digest_of(&manifest), manifest, OCI_MANIFEST);
                json!({
                    "mediaType": OCI_MANIFEST,
                    "size": size,
                    "digest": digest,
                    "platform": {"os": os, "architecture": architecture},
                })
            })
            .collect();
        let index = json!({"schemaVersion": 2, "mediaType": OCI_INDEX, "manifests": manifests})
            .to_string()
            .into_bytes();
        self.put(repository, tag, index, OCI_INDEX)
    }

    /// Requests answered since the last [`Self::reset`].
    pub(super) fn count(&self) -> usize {
        self.requests.load(Ordering::SeqCst)
    }

    pub(super) fn reset(&self) {
        self.requests.store(0, Ordering::SeqCst);
    }

    /// The registry's answer to `seen`.
    pub(super) fn answer(&self, seen: &Seen) -> Reply {
        self.requests.fetch_add(1, Ordering::SeqCst);
        let error = |status: u16, code: &str, message: &str| {
            Reply::json(
                status,
                &json!({"errors": [{"code": code, "message": message}]}),
            )
        };
        if seen.path == "/v2/" || seen.path == "/v2" {
            return Reply::status(200);
        }
        let Some(rest) = seen.path.strip_prefix("/v2/") else {
            return error(404, "NOT_FOUND", "not found");
        };
        let store = self.store();
        if let Some((repository, reference)) = rest.rsplit_once("/manifests/") {
            return match store
                .manifests
                .get(&(repository.to_owned(), reference.to_owned()))
            {
                Some((manifest, media_type)) => Reply::status(200)
                    .header("Content-Type", media_type)
                    .header("Docker-Content-Digest", &digest_of(manifest))
                    .body(if seen.method == "HEAD" {
                        Vec::new()
                    } else {
                        manifest.clone()
                    }),
                None => error(404, "MANIFEST_UNKNOWN", "Unknown manifest"),
            };
        }
        if let Some(repository) = rest.strip_suffix("/tags/list") {
            return match store.tags.get(repository) {
                Some(tags) => Reply::json(200, &json!({"name": repository, "tags": tags})),
                None => error(404, "NAME_UNKNOWN", "Unknown name"),
            };
        }
        error(404, "NOT_FOUND", "not found")
    }

    /// The registry as a stub's handler.
    pub(super) fn handler(&self) -> Handler {
        let registry = self.clone();
        handler(move |seen| {
            let reply = registry.answer(&seen);
            async move { reply }
        })
    }
}
