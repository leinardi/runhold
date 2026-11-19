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

//! The checks in front of a route group (`buildAuthMiddleware`, `csrf.go`, `ticket_auth.go`,
//! `rbac`): the configured mode's credential check, the CSRF header rule for ambient
//! credentials, the WebSocket ticket, and the role, each refusal written as Go writes it.

use std::sync::Arc;

use http::header::{CONNECTION, UPGRADE, WWW_AUTHENTICATE};
use http::{HeaderMap, HeaderValue, Method, StatusCode};

use crate::api::common::{self, Response};
use crate::auth::admission::{Gate, Refusal};
use crate::auth::api_token::{ApiTokens, TokenConfig};
use crate::auth::identity::{Identity, Role, Source};
use crate::auth::local_admin::LocalAdmin;
use crate::auth::rbac::{self, RoleDenial};
use crate::auth::reverse_proxy::ReverseProxy;
use crate::auth::{Denial, Request};
use crate::clientip::Resolver;
use crate::config::{Auth, AuthMode};
use crate::http::Rejection;
use crate::ratelimit::failed_auth::FailedAuthLimiter;
use crate::wsticket::{self, Route, Target};

#[cfg(test)]
mod tests;

/// The header every unsafe request authenticated by an ambient credential must carry
/// (`CSRFHeader`, in Go's canonical spelling; header names are case-insensitive).
pub const CSRF_HEADER: &str = "X-Runhold-Csrf";

/// The only accepted value of [`CSRF_HEADER`].
pub const CSRF_HEADER_VALUE: &str = "1";

/// The identity of `auth.mode: none`: an anonymous admin.
const ANONYMOUS: &str = "anon";

/// The configured mode's credential check.
#[derive(Debug)]
pub enum Authenticator {
    /// `none`: every request is the anonymous admin. Development only.
    None,
    /// `reverse_proxy`: the user header from a trusted proxy.
    ReverseProxy(ReverseProxy),
    /// `local_admin`: HTTP Basic, behind the failed-authentication limiter.
    LocalAdmin(LocalAdmin),
    /// `api_tokens`: Bearer tokens, behind the failed-authentication limiter.
    ApiTokens(ApiTokens),
    /// An empty or unknown mode: every request is refused 401. The loader refuses both, so this
    /// is reached only by a construction path that skipped it; it fails closed rather than
    /// guessing.
    Closed,
}

impl Authenticator {
    /// The check of `mode`, `None` standing for an empty or unknown one. `clients` decides which
    /// peers are trusted proxies and who the client is, for the proxy header and the limiter.
    #[must_use]
    pub fn new(mode: Option<AuthMode>, auth: &Auth, clients: &Resolver) -> Self {
        match mode {
            Some(AuthMode::None) => Self::None,
            Some(AuthMode::ReverseProxy) => Self::ReverseProxy(ReverseProxy::new(
                &auth.reverse_proxy.trusted_header_user,
                auth.reverse_proxy.role_map.clone(),
                clients.clone(),
            )),
            Some(AuthMode::LocalAdmin) => Self::LocalAdmin(LocalAdmin::new(
                &auth.local_admin.password_file,
                limiter(clients),
            )),
            Some(AuthMode::ApiTokens) => {
                // The loader has checked every role; one that is not a role grants nothing.
                let tokens: Vec<TokenConfig> = auth
                    .api_tokens
                    .iter()
                    .filter_map(|token| {
                        Some(TokenConfig {
                            name: token.name.clone(),
                            role: Role::parse(&token.role)?,
                            token_file: token.token_file.clone(),
                        })
                    })
                    .collect();
                Self::ApiTokens(ApiTokens::new(&tokens, limiter(clients)))
            }
            None => Self::Closed,
        }
    }

    /// Who the request is, or the answer that refuses it.
    ///
    /// # Errors
    ///
    /// The 401 (with the mode's challenge) or 429 (with `Retry-After`) to send.
    pub async fn authenticate(&self, request: &Request<'_>) -> Result<Identity, Rejection> {
        let checked = match self {
            Self::None => Ok(Identity {
                actor: ANONYMOUS.to_owned(),
                role: Role::Admin,
                source: Source::None,
            }),
            Self::ReverseProxy(check) => check.authenticate(request),
            Self::LocalAdmin(check) => check.authenticate(request).await,
            Self::ApiTokens(check) => check.authenticate(request),
            Self::Closed => Err(Denial::Unauthenticated { challenge: None }),
        };
        checked.map_err(|denial| refusal(&denial).into())
    }
}

/// The failed-authentication gate a comparing check sits behind (`newFailedAuthLimiter`).
fn limiter(clients: &Resolver) -> Arc<dyn Gate> {
    Arc::new(FailedAuthLimiter::new(clients.clone()))
}

/// A denial as Go's middleware writes it: 401 `unauthenticated` with the mode's challenge, or
/// 429 `rate_limited` with `Retry-After` (`admission.WriteRefusal`).
#[must_use]
pub fn refusal(denial: &Denial) -> Response {
    match *denial {
        Denial::Unauthenticated { challenge } => {
            let mut response = common::unauthenticated();
            if let Some(challenge) = challenge {
                response
                    .headers_mut()
                    .insert(WWW_AUTHENTICATE, HeaderValue::from_static(challenge));
            }
            response
        }
        Denial::Refused(refused) => rate_limited(refused),
    }
}

fn rate_limited(refused: Refusal) -> Response {
    let mut response = common::error(
        StatusCode::TOO_MANY_REQUESTS,
        "rate_limited",
        "too many authentication attempts; retry later",
    );
    response.headers_mut().insert(
        http::header::RETRY_AFTER,
        HeaderValue::from(retry_after_seconds(refused.retry_after)),
    );
    response
}

/// `retryafter.Seconds`: whole seconds, rounded up, at least one.
#[must_use]
pub fn retry_after_seconds(delay: std::time::Duration) -> u64 {
    let whole = delay.as_secs() + u64::from(delay.subsec_nanos() > 0);
    whole.max(1)
}

/// The CSRF rule (`requireCSRFHeader`): an unsafe request whose identity comes from an ambient
/// credential (Basic, a proxy's session) must carry [`CSRF_HEADER`]`: 1`; a cross-site form
/// cannot add a custom header without a preflight the controller never grants.
///
/// # Errors
///
/// 403 `csrf_header_required`.
pub fn require_csrf_header(
    method: &Method,
    headers: &HeaderMap,
    identity: &Identity,
) -> Result<(), Rejection> {
    let carries = headers
        .get(CSRF_HEADER)
        .is_some_and(|value| value.as_bytes() == CSRF_HEADER_VALUE.as_bytes());
    if is_safe_method(method) || carries || !is_ambient(identity.source) {
        return Ok(());
    }
    Err(common::error(
        StatusCode::FORBIDDEN,
        "csrf_header_required",
        &format!("state-changing requests must carry the {CSRF_HEADER} header"),
    )
    .into())
}

/// The methods RFC 9110 defines as safe.
fn is_safe_method(method: &Method) -> bool {
    [Method::GET, Method::HEAD, Method::OPTIONS, Method::TRACE].contains(method)
}

/// The identity sources whose credential the browser sends by itself
/// (`ambientIdentitySources`).
const fn is_ambient(source: Source) -> bool {
    match source {
        Source::LocalAdmin | Source::ReverseProxy => true,
        Source::None | Source::ApiToken | Source::Scheduler => false,
    }
}

/// The role check of a group (`rbac.RequireRole`).
///
/// # Errors
///
/// 401 without an identity, 403 `forbidden` with one whose role falls short.
pub fn require_role(identity: Option<&Identity>, role: Role) -> Result<(), Rejection> {
    rbac::require_role(identity, role).map_err(|denial| match denial {
        RoleDenial::Unauthenticated => common::unauthenticated().into(),
        RoleDenial::Forbidden => common::forbidden().into(),
    })
}

/// The first value of a header, as Go's `Header.Get` reads it; empty when there is none.
fn first<'headers>(headers: &'headers HeaderMap, name: &http::HeaderName) -> &'headers [u8] {
    headers.get(name).map_or(&[], HeaderValue::as_bytes)
}

/// Whether the request is a WebSocket opening handshake (`isWebSocketUpgrade`): a `GET` whose
/// first `Upgrade` is `websocket` and whose `Connection` lists `upgrade`, case-insensitively.
#[must_use]
pub fn is_websocket_upgrade(method: &Method, headers: &HeaderMap) -> bool {
    *method == Method::GET
        && first(headers, &UPGRADE).eq_ignore_ascii_case(b"websocket")
        && headers.get_all(CONNECTION).iter().any(|value| {
            value
                .as_bytes()
                .split(|byte| *byte == b',')
                .any(|token| crate::auth::trim_space(token).eq_ignore_ascii_case(b"upgrade"))
        })
}

/// The ticket check of a WebSocket route (`ticketAuth`), before the role: a request that is not
/// an upgrade is 426, so a plain `GET` cannot burn a ticket; then the `ticket` query parameter is
/// spent against `target`, and anything but a ticket issued for it is 401.
///
/// # Errors
///
/// 426 `websocket_upgrade_required`, or 401.
pub fn redeem_ticket(
    method: &Method,
    headers: &HeaderMap,
    query: Option<&str>,
    target: &Target,
    store: &wsticket::Store,
) -> Result<Identity, Rejection> {
    if !is_websocket_upgrade(method, headers) {
        return Err(common::error(
            StatusCode::UPGRADE_REQUIRED,
            "websocket_upgrade_required",
            "this endpoint only accepts a WebSocket upgrade",
        )
        .into());
    }
    let ticket = common::query_value(query, TICKET_QUERY_PARAM).unwrap_or_default();
    store
        .consume(&ticket, target)
        .map_err(|_invalid| common::unauthenticated().into())
}

/// The query parameter a ticket travels in (`ticketQueryParam`).
pub const TICKET_QUERY_PARAM: &str = "ticket";

/// What an upgrade to the route of `pattern` asks to open, in a ticket's terms (`ticketTarget`):
/// the terminal follows its handler's precedence, a `sessionId` meaning attach whatever else is
/// set, so the ticket is checked against what will actually run.
#[must_use]
pub fn ticket_target(pattern: &str, query: Option<&str>) -> Target {
    if pattern != TERMINAL_PATTERN {
        return Target::events();
    }
    let session_id = common::query_value(query, "sessionId").unwrap_or_default();
    let container_id = if session_id.is_empty() {
        common::query_value(query, "containerId").unwrap_or_default()
    } else {
        String::new()
    };
    Target {
        route: Route::Terminal,
        container_id,
        session_id,
    }
}

/// The terminal's ticket route.
const TERMINAL_PATTERN: &str = "/api/stream/terminal";
