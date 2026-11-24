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
 *
 */

//! `internal/server/static_test.go`, on a tree of the test's own (`testDist`), and the file
//! server's rules beyond it: the redirect of a file asked for as a directory, the escapes, the
//! ranges and the conditional headers.

use http::{Method, Request, StatusCode};
use http_body_util::BodyExt as _;
use include_dir::{Dir, DirEntry, File};

use super::{CONTENT_SECURITY_POLICY_VALUE, Spa};

/// The index of `testDist`.
pub(crate) const TEST_INDEX: &str = r#"<!doctype html><title>Runhold</title><script type="module" src="/assets/index-abc.js"></script>"#;

const ASSETS: Dir<'static> = Dir::new(
    "assets",
    &[
        DirEntry::File(File::new("assets/index-abc.js", b"console.log(1)")),
        DirEntry::File(File::new("assets/index-abc.css", b"body{}")),
    ],
);

/// Go's `testDist`.
pub(crate) static TEST_DIST: Dir<'static> = Dir::new(
    "",
    &[
        DirEntry::File(File::new("index.html", TEST_INDEX.as_bytes())),
        DirEntry::File(File::new("favicon.svg", b"<svg/>")),
        DirEntry::Dir(ASSETS),
    ],
);

/// A build with no `index.html`: `web/dist` on a clean checkout.
static EMPTY_DIST: Dir<'static> = Dir::new("", &[DirEntry::File(File::new(".gitkeep", b""))]);

/// What the SPA answered.
pub(crate) struct Served {
    pub(crate) status: StatusCode,
    pub(crate) headers: http::HeaderMap,
    pub(crate) body: String,
}

impl Served {
    pub(crate) fn header(&self, name: &str) -> &str {
        self.headers
            .get(name)
            .map_or("", |value| value.to_str().expect("a text header"))
    }
}

async fn serve_with(dist: &'static Dir<'static>, request: Request<()>) -> Served {
    let (parts, ()) = request.into_parts();
    let response = Spa::new(dist).serve(&parts);
    let (head, body) = response.into_parts();
    let bytes = body.collect().await.expect("a body").to_bytes();
    Served {
        status: head.status,
        headers: head.headers,
        body: String::from_utf8(bytes.to_vec()).expect("UTF-8"),
    }
}

async fn serve(dist: &'static Dir<'static>, path: &str) -> Served {
    serve_with(dist, Request::get(path).body(()).expect("a request")).await
}

/// Go: `TestSPA_DirectoryFallsBackToTheApp`
#[tokio::test]
async fn directory_falls_back_to_the_app() {
    for path in [
        "/assets/",
        "/assets",
        "/",
        "/workloads/svc-1",
        "/index.html",
    ] {
        let served = serve(&TEST_DIST, path).await;
        assert_eq!(served.status, StatusCode::OK, "GET {path}");
        assert_eq!(served.body, TEST_INDEX, "GET {path}");
        assert!(
            !served.body.contains("index-abc.css"),
            "GET {path} listed the directory"
        );
    }
}

/// Go: `TestSPA_CacheHeadersAndCSP`
#[tokio::test]
async fn cache_headers_and_csp() {
    let asset = serve(&TEST_DIST, "/assets/index-abc.js").await;
    assert_eq!(
        asset.header("cache-control"),
        "public, max-age=31536000, immutable"
    );
    assert_eq!(asset.body, "console.log(1)");
    assert_eq!(
        asset.header("content-type"),
        "text/javascript; charset=utf-8"
    );
    for path in ["/", "/settings"] {
        let page = serve(&TEST_DIST, path).await;
        assert_eq!(page.header("cache-control"), "no-cache", "GET {path}");
        let csp = page.header("content-security-policy");
        assert_eq!(csp, CONTENT_SECURITY_POLICY_VALUE, "GET {path}");
        for directive in [
            "default-src 'self'",
            "script-src 'self';",
            "frame-ancestors 'none'",
            "object-src 'none'",
        ] {
            assert!(
                csp.contains(directive),
                "GET {path} CSP {csp:?} lacks {directive:?}"
            );
        }
        assert!(
            page.header("content-type").starts_with("text/html"),
            "GET {path}"
        );
    }
    let favicon = serve(&TEST_DIST, "/favicon.svg").await;
    assert_eq!(
        favicon.header("cache-control"),
        "",
        "an unhashed file outside /assets/"
    );
    assert_eq!(favicon.header("content-type"), "image/svg+xml");
    assert_eq!(favicon.header("content-security-policy"), "");
}

/// Go: `TestSPA_MissingIndexIsNotFound`
#[tokio::test]
async fn missing_index_is_not_found() {
    let served = serve(&EMPTY_DIST, "/").await;
    assert_eq!(served.status, StatusCode::NOT_FOUND);
    assert!(!served.body.contains(".gitkeep"), "{}", served.body);
    assert_eq!(served.body, "404 page not found\n");
    assert_eq!(served.header("content-type"), "text/plain; charset=utf-8");
    // Go's all:dist embeds the dotfile, and its file server serves it, sniffed as text.
    let gitkeep = serve(&EMPTY_DIST, "/.gitkeep").await;
    assert_eq!(gitkeep.status, StatusCode::OK);
    assert_eq!(gitkeep.header("content-type"), "text/plain; charset=utf-8");
}

/// Go: `TestSPA_MissingAssetIsNotFound`
#[tokio::test]
async fn missing_asset_is_not_found() {
    for path in [
        "/assets/index-old.js",
        "/assets/chunks/gone.css",
        "/assets/../assets/x.js",
        "/assets/%2e%2e/assets/x.js",
    ] {
        let served = serve(&TEST_DIST, path).await;
        assert_eq!(served.status, StatusCode::NOT_FOUND, "GET {path}");
        assert_ne!(
            served.body, TEST_INDEX,
            "GET {path} answered with the SPA's index"
        );
        assert_eq!(served.header("cache-control"), "no-store", "GET {path}");
        assert_eq!(served.header("content-security-policy"), "", "GET {path}");
    }
}

/// The path is read as Go's `URL.Path` holds it: escapes decoded, then cleaned.
#[tokio::test]
async fn the_path_is_decoded_and_cleaned() {
    let escaped = serve(&TEST_DIST, "/assets/index%2Dabc.js").await;
    assert_eq!(escaped.body, "console.log(1)");
    let climbing = serve(&TEST_DIST, "/x/../favicon.svg").await;
    assert_eq!(climbing.body, "<svg/>");
    let above_root = serve(&TEST_DIST, "/../../favicon.svg").await;
    assert_eq!(above_root.body, "<svg/>");
}

/// The file server's `localRedirect`: a file asked for with a trailing slash moves to its name,
/// the query kept, an asset's caching too.
#[tokio::test]
async fn a_file_asked_for_as_a_directory_redirects() {
    let served = serve(&TEST_DIST, "/favicon.svg/?v=1").await;
    assert_eq!(served.status, StatusCode::MOVED_PERMANENTLY);
    assert_eq!(served.header("location"), "../favicon.svg?v=1");
    assert_eq!(served.header("cache-control"), "");
    assert!(served.body.is_empty());
    let asset = serve(&TEST_DIST, "/assets/index-abc.js/").await;
    assert_eq!(asset.status, StatusCode::MOVED_PERMANENTLY);
    assert_eq!(asset.header("location"), "../index-abc.js");
    assert_eq!(
        asset.header("cache-control"),
        "public, max-age=31536000, immutable"
    );
}

/// `http.ServeContent` for a file with no `ETag` and no modification time: one range is a
/// 206, a range overflow the end a 416 without the caching headers, `If-None-Match: *` a 304 and an
/// `If-Match` that is not `*` a 412.
#[tokio::test]
async fn ranges_and_conditions_follow_serve_content() {
    let request = |path: &str, name: &str, value: &str| {
        Request::get(path)
            .header(name, value)
            .body(())
            .expect("a request")
    };
    let part = serve_with(
        &TEST_DIST,
        request("/assets/index-abc.js", "range", "bytes=0-6"),
    )
    .await;
    assert_eq!(part.status, StatusCode::PARTIAL_CONTENT);
    assert_eq!(part.body, "console");
    assert_eq!(part.header("content-range"), "bytes 0-6/14");
    assert_eq!(part.header("accept-ranges"), "bytes");
    let overflow = serve_with(&TEST_DIST, request("/", "range", "bytes=1000-")).await;
    assert_eq!(overflow.status, StatusCode::RANGE_NOT_SATISFIABLE);
    assert_eq!(overflow.body, "invalid range: failed to overlap\n");
    assert_eq!(overflow.header("cache-control"), "");
    assert_eq!(
        overflow.header("content-security-policy"),
        CONTENT_SECURITY_POLICY_VALUE
    );
    let cached = serve_with(&TEST_DIST, request("/", "if-none-match", "*")).await;
    assert_eq!(cached.status, StatusCode::NOT_MODIFIED);
    assert_eq!(cached.header("cache-control"), "no-cache");
    let refused = serve_with(&TEST_DIST, request("/favicon.svg", "if-match", "\"x\"")).await;
    assert_eq!(refused.status, StatusCode::PRECONDITION_FAILED);
}

/// The method decides two conditions, as Go's `checkPreconditions` and `checkIfRange` read it
/// (a Go run of `http.ServeContent`): `If-None-Match: *` is a 304 to a GET or HEAD and a 412 to
/// any other method, and `If-Range` drops a GET's range but not a POST's or a DELETE's. The SPA
/// catch-all answers every method.
#[tokio::test]
async fn the_method_decides_if_none_match_and_if_range() {
    let request = |method: Method, path: &str, headers: &[(&str, &str)]| {
        let mut builder = Request::builder().method(method).uri(path);
        for (name, value) in headers {
            builder = builder.header(*name, *value);
        }
        builder.body(()).expect("a request")
    };
    for (method, want) in [
        (Method::GET, StatusCode::NOT_MODIFIED),
        (Method::HEAD, StatusCode::NOT_MODIFIED),
        (Method::POST, StatusCode::PRECONDITION_FAILED),
        (Method::PUT, StatusCode::PRECONDITION_FAILED),
    ] {
        let served = serve_with(
            &TEST_DIST,
            request(method.clone(), "/favicon.svg", &[("if-none-match", "*")]),
        )
        .await;
        assert_eq!(served.status, want, "{method} with If-None-Match: *");
        assert!(served.body.is_empty(), "{method}: {:?}", served.body);
    }
    let ranged = [("range", "bytes=0-6"), ("if-range", "\"x\"")];
    for method in [Method::POST, Method::DELETE] {
        let served = serve_with(
            &TEST_DIST,
            request(method.clone(), "/assets/index-abc.js", &ranged),
        )
        .await;
        assert_eq!(served.status, StatusCode::PARTIAL_CONTENT, "{method}");
        assert_eq!(served.body, "console", "{method}");
        assert_eq!(served.header("content-range"), "bytes 0-6/14", "{method}");
    }
    let whole = serve_with(
        &TEST_DIST,
        request(Method::GET, "/assets/index-abc.js", &ranged),
    )
    .await;
    assert_eq!(whole.status, StatusCode::OK);
    assert_eq!(whole.header("content-range"), "");
}

/// The build `include_dir!` embeds is `web/dist`, whatever it holds: its `.gitkeep` at least.
#[test]
fn the_embedded_build_is_web_dist() {
    assert!(super::DIST.get_file(".gitkeep").is_some());
}

/// Go's `path.Clean` and `path.Base`.
#[test]
fn clean_and_base_are_gos() {
    for (path, want) in [
        ("", "."),
        ("/", "/"),
        ("//a//b/", "/a/b"),
        ("/a/./b/../c", "/a/c"),
        ("/../a", "/a"),
        ("a/../..", ".."),
    ] {
        assert_eq!(super::clean(path), want, "Clean({path:?})");
    }
    for (path, want) in [("", "."), ("///", "/"), ("/a/b/", "b"), ("x", "x")] {
        assert_eq!(super::base(path), want, "Base({path:?})");
    }
}
