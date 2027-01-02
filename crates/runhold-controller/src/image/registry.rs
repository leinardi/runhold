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
//! The controller's registry client (`internal/registry`): a tag's current digest per platform,
//! with the size the registry would send, and a repository's tags. Credentials come from files or
//! the environment, never `config.json`, and are never logged, stored or returned.
//!
//! Written on reqwest rather than oci-client (finding 164): the per-host 429 backoff must see every
//! answer's status and `Retry-After`, the token endpoint's included, tag listing follows the
//! `Link` header, and a tag-list body is capped as it streams. The protocol is
//! go-containerregistry v0.22.1's, as Go's client speaks it: the `/v2/` ping (HTTPS, then plain
//! HTTP for a registry named as local), Basic or a bearer token from the challenge's realm, the
//! retry of a 408, 429 or 5xx, and its error texts, which a check row keeps as its detail.

mod backoff_db;
mod challenge;
mod credentials;
mod error;
mod go_json;
mod manifest;
mod name;
mod session;
mod tags;
mod throttle;
mod wire;

#[cfg(test)]
mod testing;
#[cfg(test)]
mod tests;

use std::collections::HashMap;
use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use clock::{Clock, SystemClock};
use jiff::{SignedDuration, Timestamp};
use runhold_protocol::image::{self, Ref};
use runhold_protocol::platform::Platform;
use runhold_protocol::registry::hostnorm;
use tokio::sync::{OwnedSemaphorePermit, Semaphore};

pub use self::backoff_db::DbBackoffStore;
pub use self::credentials::{Credential, CredentialError, CredentialStore, Secret};
pub use self::error::{Error, Kind};
use self::error::{Failure, classify};
use self::name::Repository;
use self::session::Session;
pub use self::tags::DEFAULT_TAG_HARD_LIMIT;
use self::throttle::Throttle;
pub use self::throttle::{BackoffState, BackoffStore, MemoryBackoffStore, OpClass, StoreError};
use self::wire::Wire;
use crate::http::client::{self, ClientError};

/// How long a resolved digest is cached when the caller names no TTL.
pub const DEFAULT_CACHE_TTL: Duration = Duration::from_mins(5);
/// How many requests one registry host has in flight at once (edge-cases §15.6).
const HOST_CONCURRENCY: usize = 2;
/// The bound on the extra manifest fetch an index's size costs, made under the host's slot.
const SIZE_FETCH_TIMEOUT: Duration = Duration::from_secs(3);
/// How long a connection may take to open, TLS included (Go's dial timeout).
const CONNECT_TIMEOUT: Duration = Duration::from_secs(30);

/// `os/arch`, or `os/arch/variant` (`Platform.String`).
#[must_use]
pub fn platform_label(platform: &Platform) -> String {
    if platform.variant.is_empty() {
        format!("{}/{}", platform.os, platform.arch)
    } else {
        format!("{}/{}/{}", platform.os, platform.arch, platform.variant)
    }
}

/// A resolved digest (`RemoteDigest`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct RemoteDigest {
    /// The platform's manifest digest; the only one for a single-platform image.
    pub digest: String,
    /// The index digest, empty for a single-platform image.
    pub index_digest: String,
    /// The registry answered without a matched credential.
    pub anonymous: bool,
    /// What the platform's manifest declares the registry would send (the config and every
    /// layer, compressed); 0 when it was not established, which never fails a resolution.
    pub size_bytes: i64,
}

/// The registry client (`registry.New`'s `Client` and `TagLister` in one): cheap to clone,
/// every clone sharing one cache, one set of host gates and one backoff store.
#[derive(Debug, Clone)]
pub struct Client {
    inner: Arc<Inner>,
}

struct Inner {
    credentials: Option<CredentialStore>,
    http: reqwest::Client,
    cache: Mutex<HashMap<String, (RemoteDigest, Timestamp)>>,
    cache_ttl: Duration,
    gates: Mutex<HashMap<String, Arc<Semaphore>>>,
    backoff: Arc<dyn BackoffStore>,
    clock: Arc<dyn Clock>,
    tag_hard_limit: usize,
}

impl std::fmt::Debug for Inner {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Inner")
            .field("cache_ttl", &self.cache_ttl)
            .field("tag_hard_limit", &self.tag_hard_limit)
            .field("backoff", &self.backoff)
            .finish_non_exhaustive()
    }
}

/// A [`Client`] being configured (`registry.New`'s options).
pub struct Builder {
    credentials: Option<CredentialStore>,
    cache_ttl: Duration,
    backoff: Arc<dyn BackoffStore>,
    clock: Arc<dyn Clock>,
    tag_hard_limit: usize,
}

impl std::fmt::Debug for Builder {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Builder")
            .field("cache_ttl", &self.cache_ttl)
            .field("tag_hard_limit", &self.tag_hard_limit)
            .finish_non_exhaustive()
    }
}

/// The HTTP client could not be built (its TLS configuration).
#[derive(Debug)]
pub struct BuildError(ClientError);

impl std::fmt::Display for BuildError {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(formatter, "build the registry HTTP client: {}", self.0)
    }
}

impl std::error::Error for BuildError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        Some(&self.0)
    }
}

impl Builder {
    /// The digest cache's TTL; zero keeps [`DEFAULT_CACHE_TTL`].
    #[must_use]
    pub fn cache_ttl(mut self, ttl: Duration) -> Self {
        if !ttl.is_zero() {
            self.cache_ttl = ttl;
        }
        self
    }

    /// How many tags a listing gathers before it gives up (`WithTagHardLimit`); zero keeps
    /// [`DEFAULT_TAG_HARD_LIMIT`].
    #[must_use]
    pub const fn tag_hard_limit(mut self, limit: usize) -> Self {
        if limit > 0 {
            self.tag_hard_limit = limit;
        }
        self
    }

    /// Where host backoff is kept (`WithBackoffStore`), in memory by default.
    #[must_use]
    pub fn backoff_store(mut self, store: Arc<dyn BackoffStore>) -> Self {
        self.backoff = store;
        self
    }

    /// The clock of the cache's expiry and the backoff (`WithClock`).
    #[must_use]
    pub fn clock(mut self, clock: Arc<dyn Clock>) -> Self {
        self.clock = clock;
        self
    }

    /// The client.
    ///
    /// # Errors
    ///
    /// The HTTP client's TLS could not be set up.
    pub fn build(self) -> Result<Client, BuildError> {
        let http = client::build(|builder| {
            builder
                .redirect(reqwest::redirect::Policy::none())
                .connect_timeout(CONNECT_TIMEOUT)
        })
        .map_err(BuildError)?;
        Ok(Client {
            inner: Arc::new(Inner {
                credentials: self.credentials,
                http,
                cache: Mutex::default(),
                cache_ttl: self.cache_ttl,
                gates: Mutex::default(),
                backoff: self.backoff,
                clock: self.clock,
                tag_hard_limit: self.tag_hard_limit,
            }),
        })
    }
}

impl Client {
    /// A client asking with `credentials` (`None`: anonymously everywhere).
    #[must_use]
    pub fn builder(credentials: Option<CredentialStore>) -> Builder {
        Builder {
            credentials,
            cache_ttl: DEFAULT_CACHE_TTL,
            backoff: Arc::new(MemoryBackoffStore::new()),
            clock: Arc::new(SystemClock),
            tag_hard_limit: DEFAULT_TAG_HARD_LIMIT,
        }
    }

    /// The current digest of `reference`'s tag for `platform` (`ResolveDigest`): for an index,
    /// the platform's manifest digest and the index's; cached for the TTL, size included.
    ///
    /// # Errors
    ///
    /// The registry failed, classified (a digest-only reference is
    /// [`Kind::ManifestMismatch`]: its declared digest is the intent).
    pub async fn resolve_digest(
        &self,
        reference: &Ref,
        platform: &Platform,
    ) -> Result<RemoteDigest, Error> {
        if !reference.has_tag {
            return Err(Error::new(
                Kind::ManifestMismatch,
                format!(
                    "no image manifest for this platform: digest-only reference {} cannot be re-resolved; the declared digest is the intent",
                    runhold_protocol::go_text::quote(&image::base_ref(reference))
                ),
            ));
        }
        let key = format!(
            "{}|{}",
            image::base_ref(reference),
            platform_label(platform)
        );
        if let Some(cached) = self.cached(&key) {
            return Ok(cached);
        }
        let resolved = self.fetch_digest(reference, platform).await?;
        let expires = self
            .inner
            .clock
            .now()
            .saturating_add(
                SignedDuration::try_from(self.inner.cache_ttl).unwrap_or(SignedDuration::MAX),
            )
            .unwrap_or(Timestamp::MAX);
        self.inner
            .cache
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .insert(key, (resolved.clone(), expires));
        Ok(resolved)
    }

    /// Every tag of the repository `reference` belongs to (`ListTags`); its own tag is not
    /// read. Never through the Docker CLI, whose credential path Runhold does not control.
    ///
    /// # Errors
    ///
    /// The registry failed, classified, or the repository has more tags than the hard limit
    /// ([`Error::is_tag_list_too_large`]).
    pub async fn list_tags(&self, reference: &Ref) -> Result<Vec<String>, Error> {
        let repository = Repository::new(&reference.registry, &reference.repository);
        let credential = self.credential(&reference.registry);
        let matched = credential.is_some();
        let classified = |failure: Failure| classify(&failure, matched, &reference.registry);
        let wire = self.wire(&reference.registry, OpClass::Tags);
        let (session, mut page) = {
            let _slot = self.slot(&reference.registry).await;
            let session = Session::open(
                wire,
                repository.registry.clone(),
                credential,
                vec![repository.pull_scope()],
            )
            .await
            .map_err(classified)?;
            let page = tags::list_page(&session, &repository, tags::first_page(&repository))
                .await
                .map_err(classified)?;
            (session, page)
        };
        let limit = self.inner.tag_hard_limit;
        let mut collected: Vec<String> = Vec::with_capacity(1000);
        let mut pages = 0;
        loop {
            if pages >= tags::MAX_PAGES {
                return Err(tags::too_large(&format!(
                    "{} served more than {} pages",
                    repository.name(),
                    tags::MAX_PAGES
                )));
            }
            if pages > 0 {
                let Some(next) = page.next.take() else {
                    break;
                };
                let _slot = self.slot(&reference.registry).await;
                page = tags::list_page(&session, &repository, next)
                    .await
                    .map_err(classified)?;
            } else {
                // The first page was fetched with the session; Go's lister takes a slot again to
                // hand it out.
                let _slot = self.slot(&reference.registry).await;
            }
            if page.tags.is_empty() && page.next.is_some() {
                return Err(Error::new(
                    Kind::Transport,
                    format!(
                        "registry transport error: {} advertised another tag-list page after an empty one",
                        repository.name()
                    ),
                ));
            }
            collected.append(&mut page.tags);
            if collected.len() > limit {
                return Err(tags::too_large(&format!(
                    "{} lists more than {limit} tags",
                    repository.name()
                )));
            }
            pages += 1;
        }
        Ok(collected)
    }

    fn cached(&self, key: &str) -> Option<RemoteDigest> {
        let cache = self
            .inner
            .cache
            .lock()
            .unwrap_or_else(PoisonError::into_inner);
        let (digest, expires) = cache.get(key)?;
        (self.inner.clock.now() <= *expires).then(|| digest.clone())
    }

    fn credential(&self, host: &str) -> Option<&Credential> {
        self.inner
            .credentials
            .as_ref()
            .and_then(|store| store.credential_for(host))
    }

    fn wire(&self, host: &str, class: OpClass) -> Wire {
        Wire {
            http: self.inner.http.clone(),
            throttle: Throttle {
                store: Arc::clone(&self.inner.backoff),
                clock: Arc::clone(&self.inner.clock),
                host: host.to_owned(),
                class,
            },
        }
    }

    /// A slot of `host`'s gate (`hostGates.acquire`), held until dropped. The key is the
    /// canonical host, so every spelling shares one budget; one that does not normalize keys
    /// off its raw spelling, since a gate is a courtesy, not a correctness check. Not
    /// re-entrant: a nested call runs under its caller's slot.
    async fn slot(&self, host: &str) -> OwnedSemaphorePermit {
        let key = hostnorm::normalize(host).unwrap_or_else(|_| host.to_owned());
        let gate = Arc::clone(
            self.inner
                .gates
                .lock()
                .unwrap_or_else(PoisonError::into_inner)
                .entry(key)
                .or_insert_with(|| Arc::new(Semaphore::new(HOST_CONCURRENCY))),
        );
        // The semaphore is never closed, so acquiring cannot fail.
        gate.acquire_owned()
            .await
            .unwrap_or_else(|_| unreachable!("a host gate is never closed"))
    }

    /// `fetchDigest`: the manifest of the tag under the host's slot, then, for an index, the
    /// platform's own manifest for its size, on a deadline of its own.
    async fn fetch_digest(
        &self,
        reference: &Ref,
        platform: &Platform,
    ) -> Result<RemoteDigest, Error> {
        let repository = Repository::new(&reference.registry, &reference.repository);
        let credential = self.credential(&reference.registry);
        let matched = credential.is_some();
        let classified = |failure: Failure| classify(&failure, matched, &reference.registry);
        let _slot = self.slot(&reference.registry).await;
        let session = Session::open(
            self.wire(&reference.registry, OpClass::Manifests),
            repository.registry.clone(),
            credential,
            vec![repository.pull_scope()],
        )
        .await
        .map_err(classified)?;
        let fetched = manifest::fetch(&session, &repository, &reference.tag)
            .await
            .map_err(classified)?;
        let mut resolved = if fetched.is_index() {
            resolve_index(&fetched, platform)?
        } else {
            RemoteDigest {
                digest: fetched.digest.clone(),
                size_bytes: manifest::image_size(&fetched),
                ..RemoteDigest::default()
            }
        };
        resolved.anonymous = !matched;
        if !resolved.index_digest.is_empty() && resolved.size_bytes == 0 {
            resolved.size_bytes = tokio::time::timeout(
                SIZE_FETCH_TIMEOUT,
                self.child_size(
                    &repository,
                    &resolved.digest,
                    credential,
                    &reference.registry,
                ),
            )
            .await
            .unwrap_or(0);
        }
        Ok(resolved)
    }

    /// `childManifestSize`: best effort in every direction; a refused, failed or late fetch is
    /// a size of 0.
    async fn child_size(
        &self,
        repository: &Repository,
        digest: &str,
        credential: Option<&Credential>,
        host: &str,
    ) -> i64 {
        // name.NewDigest takes only a sha256 digest's length.
        if digest.len() != 71 {
            return 0;
        }
        let Ok(session) = Session::open(
            self.wire(host, OpClass::Manifests),
            repository.registry.clone(),
            credential,
            vec![repository.pull_scope()],
        )
        .await
        else {
            return 0;
        };
        manifest::fetch(&session, repository, digest)
            .await
            .map_or(0, |child| manifest::image_size(&child))
    }
}

/// `platformMatches`: an index entry's platform satisfies `want`; a wanted variant must match
/// exactly (`arm/v7` is not `arm/v8`), and none wanted accepts any.
fn platform_matches(entry: Option<&manifest::Platform>, want: &Platform) -> bool {
    entry.is_some_and(|entry| {
        entry.os == want.os
            && entry.architecture == want.arch
            && (want.variant.is_empty() || entry.variant == want.variant)
    })
}

/// `resolveIndexDigest`: the first entry for `platform` (a wanted variant must match; none
/// wanted accepts any).
fn resolve_index(fetched: &manifest::Fetched, platform: &Platform) -> Result<RemoteDigest, Error> {
    let index = manifest::parse_index(&fetched.bytes)
        .map_err(|failure| Error::new(Kind::Other, format!("get index manifest: {failure}")))?;
    let entry = index
        .manifests
        .unwrap_or_default()
        .into_iter()
        .find(|entry| platform_matches(entry.platform.as_ref(), platform));
    entry.map_or_else(
        || {
            Err(Error::new(
                Kind::ManifestMismatch,
                format!(
                    "no image manifest for this platform: {} not in index {}",
                    platform_label(platform),
                    fetched.digest
                ),
            ))
        },
        |entry| {
            Ok(RemoteDigest {
                digest: entry.digest.map(|hash| hash.0).unwrap_or_default(),
                index_digest: fetched.digest.clone(),
                ..RemoteDigest::default()
            })
        },
    )
}
