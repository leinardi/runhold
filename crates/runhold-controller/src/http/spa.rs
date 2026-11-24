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
 * Adapted from bitgauge/src/web.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! The embedded SPA (`internal/server/static.go`): `web/dist` compiled in by `include_dir!`, as
//! Go's `embed.FS` holds it, and served on the router's catch-all.
//!
//! A path naming a file serves that file, `/assets/…` with a year's `immutable` caching. A path
//! under `/assets/` that names no file is a 404 with `no-store`: it is a module request from a
//! page built against other assets, and the SPA's HTML in its place would fail as a MIME error the
//! console cannot recognize as a stale build. Every other path (a client-side route, or a
//! directory, whose listing would only enumerate the build) serves `index.html` with `no-cache`
//! and the page's CSP, so Vue Router can handle it. Any method is answered, as Go's file server
//! answers any.

use http::header::{CACHE_CONTROL, CONTENT_SECURITY_POLICY, LOCATION};
use http::request::Parts;
use http::{HeaderValue, StatusCode};
use include_dir::{Dir, include_dir};

use crate::api::common::Response;

mod files;
#[cfg(test)]
pub(crate) mod tests;

use files::{not_found, serve_content};

/// The whole of `web/dist`, dotfiles included (Go's `all:dist`): on a clean checkout it holds
/// only `.gitkeep`, and the SPA answers 404 until `make web-build` fills it.
static DIST: Dir<'static> = include_dir!("$CARGO_MANIFEST_DIR/../../web/dist");

/// For `/assets/`: Vite names every file there after a hash of its content, so a name never
/// changes meaning and the browser may keep it for good (`assetCacheControl`).
const ASSET_CACHE_CONTROL: &str = "public, max-age=31536000, immutable";
/// For the SPA's HTML, which names the current assets: the browser may keep a copy but must
/// revalidate it, or an upgrade would leave it loading assets that are gone (`indexCacheControl`).
const INDEX_CACHE_CONTROL: &str = "no-cache";
/// For a miss under `/assets/`, usually a tab still running the previous build after an upgrade:
/// caching the answer would outlive the deployment that caused it (`missingAssetCacheControl`).
const MISSING_ASSET_CACHE_CONTROL: &str = "no-store";

const ASSETS_PREFIX: &str = "assets/";
const INDEX_FILE: &str = "index.html";

/// Sent with the SPA's HTML (`contentSecurityPolicy`). The bundle has no inline script, so
/// `script-src` is `'self'` alone; `style-src` allows inline styles because Vue's style bindings
/// and `xterm.js` both write style attributes; `connect-src 'self'` covers the same-origin
/// sockets.
pub const CONTENT_SECURITY_POLICY_VALUE: &str = "default-src 'self'; script-src 'self'; \
     style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; \
     frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'";

/// The SPA a router serves: the embedded build, or a test's tree.
#[derive(Debug, Clone, Copy)]
pub struct Spa {
    dist: &'static Dir<'static>,
}

impl Spa {
    /// The build embedded in the binary (`spaHandler`).
    #[must_use]
    pub fn embedded() -> Self {
        Self::new(&DIST)
    }

    /// The SPA of `dist` (`spaHandlerFS`).
    #[must_use]
    pub const fn new(dist: &'static Dir<'static>) -> Self {
        Self { dist }
    }

    /// The answer to `request`.
    #[must_use]
    pub fn serve(&self, request: &Parts) -> Response {
        let path = unescape_path(request.uri.path());
        let cleaned = clean(&format!("/{path}"));
        let name = cleaned.strip_prefix('/').unwrap_or(&cleaned);
        let asset = name.starts_with(ASSETS_PREFIX);
        if asset && !self.is_file(name) {
            let mut response = not_found();
            set(&mut response, CACHE_CONTROL, MISSING_ASSET_CACHE_CONTROL);
            return response;
        }
        if name.is_empty() || name == INDEX_FILE || !self.is_file(name) {
            return self.index(request);
        }
        let cache = asset.then_some(ASSET_CACHE_CONTROL);
        // The file server's redirect: a file asked for as a directory moves to its own name.
        if path.ends_with('/') {
            return redirect(request, &format!("../{}", base(&path)), cache);
        }
        let Some(file) = self.dist.get_file(name) else {
            return not_found();
        };
        let mut response = serve_content(
            &request.method,
            &request.headers,
            base(name),
            file.contents(),
        );
        if let Some(cache) = cache
            && response.status() != StatusCode::RANGE_NOT_SATISFIABLE
        {
            set(&mut response, CACHE_CONTROL, cache);
        }
        response
    }

    fn is_file(self, name: &str) -> bool {
        self.dist.get_file(name).is_some()
    }

    /// `index.html` itself (`serveIndex`), never a directory listing; 404 when the build has
    /// none.
    fn index(self, request: &Parts) -> Response {
        let Some(page) = self.dist.get_file(INDEX_FILE) else {
            return not_found();
        };
        let mut response = serve_content(
            &request.method,
            &request.headers,
            INDEX_FILE,
            page.contents(),
        );
        let range_error = response.status() == StatusCode::RANGE_NOT_SATISFIABLE;
        if !range_error {
            set(&mut response, CACHE_CONTROL, INDEX_CACHE_CONTROL);
        }
        set(
            &mut response,
            CONTENT_SECURITY_POLICY,
            CONTENT_SECURITY_POLICY_VALUE,
        );
        response
    }
}

fn set(response: &mut Response, name: http::HeaderName, value: &'static str) {
    response
        .headers_mut()
        .insert(name, HeaderValue::from_static(value));
}

/// `localRedirect`: 301 to `target`, the query kept, and the caching the handler set before.
fn redirect(request: &Parts, target: &str, cache: Option<&'static str>) -> Response {
    let location = request
        .uri
        .query()
        .filter(|query| !query.is_empty())
        .map_or_else(|| target.to_owned(), |query| format!("{target}?{query}"));
    let mut response = Response::new(axum::body::Body::empty());
    *response.status_mut() = StatusCode::MOVED_PERMANENTLY;
    if let Ok(value) = HeaderValue::try_from(location) {
        response.headers_mut().insert(LOCATION, value);
    }
    if let Some(cache) = cache {
        set(&mut response, CACHE_CONTROL, cache);
    }
    response
}

/// The request path as Go's `URL.Path` holds it: each `%XX` escape decoded (a malformed one is
/// left as written: Go's server refuses such a request before any handler), lossily as text.
fn unescape_path(raw: &str) -> String {
    let bytes = raw.as_bytes();
    let mut decoded = Vec::with_capacity(bytes.len());
    let mut index = 0;
    while let Some(&byte) = bytes.get(index) {
        if byte == b'%'
            && let (Some(high), Some(low)) = (
                bytes.get(index + 1).and_then(|digit| hex(*digit)),
                bytes.get(index + 2).and_then(|digit| hex(*digit)),
            )
        {
            decoded.push(high << 4 | low);
            index += 3;
        } else {
            decoded.push(byte);
            index += 1;
        }
    }
    String::from_utf8_lossy(&decoded).into_owned()
}

fn hex(digit: u8) -> Option<u8> {
    char::from(digit)
        .to_digit(16)
        .and_then(|value| u8::try_from(value).ok())
}

/// Go's `path.Base`: the last element, trailing slashes dropped; `/` for only slashes, `.` for
/// nothing.
fn base(path: &str) -> &str {
    if path.is_empty() {
        return ".";
    }
    let trimmed = path.trim_end_matches('/');
    if trimmed.is_empty() {
        return "/";
    }
    trimmed.rsplit('/').next().unwrap_or(trimmed)
}

/// Go's `path.Clean`: one slash between elements, no `.` element, each inner `..` removed with
/// the element before it, a `..` at the start of a rooted path dropped, and `.` for nothing.
fn clean(path: &str) -> String {
    let rooted = path.starts_with('/');
    let mut elements: Vec<&str> = Vec::new();
    for element in path.split('/') {
        match element {
            "" | "." => {}
            ".." => {
                if elements.last().is_some_and(|last| *last != "..") {
                    elements.pop();
                } else if !rooted {
                    elements.push("..");
                }
            }
            other => elements.push(other),
        }
    }
    let joined = elements.join("/");
    if rooted {
        format!("/{joined}")
    } else if joined.is_empty() {
        ".".to_owned()
    } else {
        joined
    }
}
