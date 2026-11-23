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
//! Tag listing: paging, the hard limit, the page cap and the empty-page rule (`tags_test.go`).

use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex, PoisonError};
use std::time::Duration;

use futures_util::future::join_all;
use serde_json::json;

use super::super::testing::{Reply, Seen, handler};
use super::super::{Client, Error, Kind};
use super::{FakeRegistry, client, push_small, reference, serve};
use crate::image::registry::testing::Stub;

/// Lists the repository of `image` with a client of hard limit `limit` (Go's `listTagsFor`).
async fn list(image: &str, limit: Option<usize>) -> Result<Vec<String>, Error> {
    let mut builder = Client::builder(None);
    if let Some(limit) = limit {
        builder = builder.tag_hard_limit(limit);
    }
    builder.build().unwrap().list_tags(&reference(image)).await
}

/// A paginated tag list advertising each next page with a `Link` header, as a real registry
/// does, counting the pages it hands out (Go's `fakeTagRegistry`).
#[derive(Debug, Clone)]
pub(super) struct FakeTags {
    pub(super) tags: Arc<Vec<String>>,
    page_size: usize,
    delay: Duration,
    pages: Arc<AtomicUsize>,
}

impl FakeTags {
    pub(super) fn new(total: usize, page_size: usize) -> Self {
        Self {
            // Zero-padded so lexical order, which `last` pages by, is stable.
            tags: Arc::new((0..total).map(|index| format!("1.0.{index:03}")).collect()),
            page_size,
            delay: Duration::ZERO,
            pages: Arc::default(),
        }
    }

    pub(super) fn delayed(mut self, delay: Duration) -> Self {
        self.delay = delay;
        self
    }

    pub(super) fn pages(&self) -> usize {
        self.pages.load(Ordering::SeqCst)
    }

    pub(super) async fn answer(&self, seen: &Seen) -> Reply {
        if seen.path == "/v2/" {
            return Reply::status(200);
        }
        let Some(repository) = seen
            .path
            .strip_prefix("/v2/")
            .and_then(|rest| rest.strip_suffix("/tags/list"))
        else {
            return Reply::status(404);
        };
        self.pages.fetch_add(1, Ordering::SeqCst);
        tokio::time::sleep(self.delay).await;
        let start = seen
            .param("last")
            .filter(|last| !last.is_empty())
            .and_then(|last| self.tags.iter().position(|tag| tag.as_str() > last))
            .unwrap_or(0);
        let end = (start + self.page_size).min(self.tags.len());
        let page = &self.tags[start..end];
        let reply = Reply::json(200, &json!({"name": repository, "tags": page}));
        match page.last() {
            Some(last) if end < self.tags.len() => reply.header(
                "Link",
                &format!(
                    r#"</v2/{repository}/tags/list?n={}&last={last}>; rel="next""#,
                    self.page_size
                ),
            ),
            _ => reply,
        }
    }

    pub(super) async fn serve(&self) -> Stub {
        let fake = self.clone();
        Stub::start(handler(move |seen| {
            let fake = fake.clone();
            async move { fake.answer(&seen).await }
        }))
        .await
    }
}

/// A server answering `/v2/` with 200 and every other request with `reply`, counting those.
async fn answering(reply: Reply) -> (Stub, Arc<AtomicUsize>) {
    let requests = Arc::new(AtomicUsize::new(0));
    let counted = Arc::clone(&requests);
    let stub = Stub::start(handler(move |seen| {
        let reply = if seen.path == "/v2/" {
            Reply::status(200)
        } else {
            counted.fetch_add(1, Ordering::SeqCst);
            reply.clone()
        };
        async move { reply }
    }))
    .await;
    (stub, requests)
}

/// Go: `TestListTags_InProcessRegistry`
#[tokio::test]
async fn list_tags_in_process_registry() {
    let registry = FakeRegistry::default();
    let stub = serve(&registry).await;
    let want = ["1.2.3", "1.2.4", "1.3.0", "2.0.0"];
    for tag in want {
        push_small(&registry, "test/app", tag);
    }
    let mut got = list(&format!("{}/test/app:1.2.3", stub.host()), None)
        .await
        .unwrap();
    got.sort();
    assert_eq!(got, want);
}

/// Go: `TestListTags_Paginates`
#[tokio::test]
async fn list_tags_paginates() {
    let fake = FakeTags::new(7, 2);
    let stub = fake.serve().await;
    let got = list(&format!("{}/test/app:1.0.0", stub.host()), None)
        .await
        .unwrap();
    assert_eq!(got, *fake.tags, "every page must be accumulated, in order");
    assert_eq!(fake.pages(), 4, "7 tags at 2 per page is 4 pages");
}

/// Go: `TestListTags_StopsAtHardLimit`
#[tokio::test]
async fn list_tags_stops_at_hard_limit() {
    let fake = FakeTags::new(100, 2);
    let stub = fake.serve().await;
    let error = list(&format!("{}/test/app:1.0.0", stub.host()), Some(5))
        .await
        .unwrap_err();
    assert!(error.is_tag_list_too_large(), "{error}");
    assert_eq!(
        error.kind(),
        Kind::Transport,
        "a too-large tag list is a transport failure"
    );
    let text = error.to_string();
    assert!(
        text.contains("test/app"),
        "the detail must name the repository: {text}"
    );
    assert!(text.contains('5'), "the detail must name the limit: {text}");
    // 3 pages hold 6 tags, the first count above 5; a client checking only after listing would
    // have read all 50.
    assert_eq!(
        fake.pages(),
        3,
        "paging must stop as soon as the limit is exceeded"
    );
}

/// Go: `TestListTags_RepositoryNotFound`
#[tokio::test]
async fn list_tags_repository_not_found() {
    let registry = FakeRegistry::default();
    let stub = serve(&registry).await;
    let error = list(&format!("{}/test/missing:1.0.0", stub.host()), None)
        .await
        .unwrap_err();
    assert_eq!(error.kind(), Kind::NotFound, "{error}");
}

/// Go: `TestListTags_OversizedPageRejected`
#[tokio::test]
async fn list_tags_oversized_page_rejected() {
    let padding = "a".repeat(9 << 20);
    let body = format!(r#"{{"name":"test/app","tags":["1.0.0"],"padding":"{padding}"}}"#);
    let (stub, _) = answering(
        Reply::status(200)
            .header("Content-Type", "application/json")
            .body(body.into_bytes()),
    )
    .await;
    let error = list(&format!("{}/test/app:1.0.0", stub.host()), None)
        .await
        .unwrap_err();
    assert!(
        error.is_body_too_large(),
        "the failure must be the byte cap: {error}"
    );
}

/// Go: `TestListTags_EmptyPageWithMorePromised`
#[tokio::test]
async fn list_tags_empty_page_with_more_promised() {
    let (stub, requests) = answering(
        Reply::json(200, &json!({"name": "test/app", "tags": []})).header(
            "Link",
            r#"</v2/test/app/tags/list?n=1000&last=x>; rel="next""#,
        ),
    )
    .await;
    let error = list(&format!("{}/test/app:1.0.0", stub.host()), None)
        .await
        .unwrap_err();
    assert_eq!(error.kind(), Kind::Transport, "{error}");
    assert!(error.to_string().contains("empty one"), "{error}");
    assert_eq!(
        requests.load(Ordering::SeqCst),
        1,
        "listing must stop on the first empty page"
    );
}

/// Go: `TestListTags_EmptyRepository`
#[tokio::test]
async fn list_tags_empty_repository() {
    let (stub, _) = answering(Reply::json(200, &json!({"name": "test/app", "tags": []}))).await;
    let got = list(&format!("{}/test/app:1.0.0", stub.host()), None)
        .await
        .unwrap();
    assert!(got.is_empty());
}

/// Go: `TestListTags_PerHostGate`
#[tokio::test]
async fn list_tags_per_host_gate() {
    let in_flight = Arc::new(Mutex::new((0_usize, 0_usize)));
    let seen = Arc::clone(&in_flight);
    let stub = Stub::start(handler(move |request| {
        let seen = Arc::clone(&seen);
        async move {
            if request.path == "/v2/" {
                return Reply::status(200);
            }
            {
                let mut counts = seen.lock().unwrap_or_else(PoisonError::into_inner);
                counts.0 += 1;
                counts.1 = counts.1.max(counts.0);
            }
            tokio::time::sleep(Duration::from_millis(20)).await;
            seen.lock().unwrap_or_else(PoisonError::into_inner).0 -= 1;
            Reply::json(200, &json!({"name": "test/app", "tags": ["1.0.0"]}))
        }
    }))
    .await;
    let image = reference(&format!("{}/test/app:1.0.0", stub.host()));
    let client = client();
    let results = join_all((0..8).map(|_| client.list_tags(&image))).await;
    assert!(results.iter().all(Result::is_ok), "{results:?}");
    let highest = in_flight.lock().unwrap_or_else(PoisonError::into_inner).1;
    assert!(highest <= 2, "one host saw {highest} concurrent requests");
    assert!(highest > 0);
}
