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
//! Tag listing (`tags.go` and go-containerregistry's `remote.Lister`): page by page, so the hard
//! limit bounds memory and not only what is kept, each page under its own gate slot, each body
//! capped. The list is complete or an error: a truncated one would read as a repository that
//! really has that few tags.

use serde::Deserialize;

use super::go_json::{self, Shape};

use super::error::{Error, Failure};
use super::name::{GoUrl, Repository};
use super::session::{Redirects, Session};
use super::wire::{self, Outgoing};

/// The tag count past which a repository is reported as failed rather than listed: a memory
/// bound, not a preference.
pub const DEFAULT_TAG_HARD_LIMIT: usize = 50_000;
/// The page size asked for, which is what makes an early stop possible.
const PAGE_SIZE: usize = 1000;
/// The cap on one tag-list body, so a registry ignoring the page size cannot exhaust memory in
/// one reply.
const MAX_PAGE_BYTES: usize = 8 << 20;
/// The cap on the pages: a registry that keeps advertising pages of tags already seen would
/// never trip the tag limit.
pub(super) const MAX_PAGES: usize = 1000;
/// `ErrTagListTooLarge`'s text.
const TOO_LARGE: &str = "registry transport error: tag list exceeds the configured hard limit";

/// One page (`remote.Tags`).
#[derive(Debug, Default, Deserialize)]
#[serde(default)]
struct Page {
    name: String,
    tags: Option<Vec<String>>,
    /// Decoded, never read: Go's field refuses a `next` that is not a string.
    next: String,
}

/// `remote.Tags`'s keys.
const PAGE: Shape = Shape::Object(&[
    ("name", Shape::Leaf),
    ("tags", Shape::Leaf),
    ("next", Shape::Leaf),
]);

/// What a page holds and where the next one is.
#[derive(Debug, Default)]
pub(super) struct Listed {
    pub(super) tags: Vec<String>,
    pub(super) next: Option<GoUrl>,
}

/// The first page's URL (`listPage` with no `next`).
pub(super) fn first_page(repository: &Repository) -> GoUrl {
    GoUrl::new(
        repository.registry.scheme(),
        repository.registry.as_str(),
        &format!("/v2/{}/tags/list", repository.path),
        &format!("n={PAGE_SIZE}"),
    )
}

/// `fetcher.listPage`: one page and the `Link` to the next.
pub(super) async fn list_page(
    session: &Session,
    repository: &Repository,
    url: GoUrl,
) -> Result<Listed, Failure> {
    let answer = session.send(Outgoing::get(url), Redirects::Ssrf).await?;
    let mut answer = wire::check_error(answer, &[200]).await?;
    let bytes = answer.body.read_up_to(MAX_PAGE_BYTES).await?;
    let over = bytes.len() > MAX_PAGE_BYTES;
    // Go's decoder reads only as far as the first value; it hits the cap only when that value
    // runs past it.
    let readable = &bytes[..bytes.len().min(MAX_PAGE_BYTES)];
    let page = match go_json::decode_first::<Page>(readable, PAGE) {
        Some(Ok(page)) => page,
        Some(Err(error)) if over && error.is_eof() => return Err(Failure::BodyTooLarge),
        Some(Err(error)) => return Err(Failure::message(error.to_string())),
        None => return Err(Failure::message("EOF")),
    };
    let next = next_page(&answer, repository)?;
    Ok(Listed {
        tags: page.tags.unwrap_or_default(),
        next,
    })
}

/// `getNextPageURL`: the first `Link`'s target, resolved against the request and held to the
/// registry's scheme and host.
fn next_page(answer: &wire::Answer, repository: &Repository) -> Result<Option<GoUrl>, Failure> {
    let link = answer.header("link");
    if link.is_empty() {
        return Ok(None);
    }
    if !link.starts_with('<') {
        return Err(Failure::message(format!(
            "failed to parse link header: missing '<' in: {link}"
        )));
    }
    let Some(end) = link.find('>') else {
        return Err(Failure::message(format!(
            "failed to parse link header: missing '>' in: {link}"
        )));
    };
    let target = &link[1..end];
    if target.is_empty() {
        return Ok(None);
    }
    let Some(resolved) = answer
        .request
        .url
        .to_url()
        .and_then(|base| base.join(target).ok())
        .map(|joined| GoUrl::from_url(&joined))
    else {
        return Err(Failure::message(format!(
            "parse {}: invalid URL",
            runhold_protocol::go_text::quote(target)
        )));
    };
    let scheme = repository.registry.scheme();
    if resolved.scheme != scheme {
        return Err(Failure::message(format!(
            "pagination URL scheme {} does not match registry scheme {}",
            runhold_protocol::go_text::quote(&resolved.scheme),
            runhold_protocol::go_text::quote(scheme)
        )));
    }
    if resolved.host != repository.registry.as_str() {
        return Err(Failure::message(
            "pagination URL host does not match registry host: potential SSRF attack",
        ));
    }
    Ok(Some(resolved))
}

/// `ErrTagListTooLarge`, `what` saying how.
pub(super) fn too_large(what: &str) -> Error {
    Error::tag_list_too_large(format!("{TOO_LARGE}: {what}"))
}
