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
//! One authenticated conversation with a registry, as go-containerregistry sets it up per call
//! (`transport.NewWithContext`): the `/v2/` ping over HTTPS, then plain HTTP for a registry
//! named as local (`ping.go`), then Basic credentials (`basic.go`) or a bearer token exchanged at
//! the challenge's realm (`bearer.go`), and `http.Client.Do`'s redirect loop over that chain.

use std::collections::BTreeMap;
use std::pin::pin;
use std::sync::{Mutex, PoisonError};
use std::time::Duration;

use base64::Engine as _;
use base64::engine::general_purpose::STANDARD;
use bytes::Bytes;
use reqwest::header::{AUTHORIZATION, CONTENT_TYPE, LOCATION, REFERER, USER_AGENT};
use serde::Deserialize;

use super::go_json::{self, Shape};
use tokio::sync::oneshot;

use super::challenge::{self, Challenge};
use super::credentials::Credential;
use super::error::Failure;
use super::name::{self, GoUrl, Registry};
use super::wire::{self, Answer, Outgoing, Wire};

/// The `User-Agent` go-containerregistry v0.22.1 sends (`transport.NewUserAgent`).
const USER_AGENT_GGCR: &str = "go-containerregistry/v0.22.1";
/// net/http's own `User-Agent`, which the ping carries: it runs below the user-agent layer.
const USER_AGENT_GO: &str = "Go-http-client/1.1";
/// `client_id` of an OAuth token refresh (`defaultUserAgent`).
const CLIENT_ID: &str = "go-containerregistry";
/// `maxTokenBodySize`.
const MAX_TOKEN_BODY: usize = 64 * 1024;
/// How long the HTTPS ping of a local registry leads before the HTTP one starts (`fallbackDelay`).
const FALLBACK_DELAY: Duration = Duration::from_millis(300);
/// The redirects a default `http.Client` follows before it stops.
const MAX_REDIRECTS: usize = 10;

/// How a client vets a redirect (its `CheckRedirect`).
#[derive(Debug, Clone, Copy)]
pub(super) enum Redirects<'policy> {
    /// `http.Client`'s default: at most ten.
    Default,
    /// The fetcher's `checkRedirectSSRF`: no other host on a private or link-local address,
    /// and no limit.
    Ssrf,
    /// The token client's `realmRedirectCheck`: at most ten, each a valid realm.
    Realm {
        registry: &'policy str,
        insecure: bool,
    },
}

/// The challenge a ping found (`transport.Challenge`).
#[derive(Debug, Clone, Default)]
struct Ping {
    scheme: String,
    parameters: BTreeMap<String, String>,
    insecure: bool,
}

/// A token answer (`transport.Token`).
#[derive(Debug, Default, Deserialize)]
struct Issued {
    #[serde(default)]
    token: Option<String>,
    #[serde(default)]
    access_token: Option<String>,
    #[serde(default)]
    refresh_token: Option<String>,
    #[serde(default)]
    #[expect(
        dead_code,
        reason = "decoded, as Go decodes it, so a mistyped value refuses the token"
    )]
    expires_in: Option<i64>,
}

/// `transport.Token`'s keys.
const ISSUED: Shape = Shape::Object(&[
    ("token", Shape::Leaf),
    ("access_token", Shape::Leaf),
    ("refresh_token", Shape::Leaf),
    ("expires_in", Shape::Leaf),
]);

/// What the requests authenticate with (`authn.AuthConfig` as the transports read it).
#[derive(Debug, Clone, Default)]
enum Login {
    /// No credential matched.
    #[default]
    Anonymous,
    /// A user name and password.
    Basic(Credential),
    /// An OAuth refresh token a token server handed out (`IdentityToken`).
    Identity(String),
}

impl Login {
    /// The `Authorization` `basicTransport` sets: only with both a user name and a password.
    fn basic_header(&self) -> Option<String> {
        let Self::Basic(credential) = self else {
            return None;
        };
        let (user, password) = (credential.username.expose(), credential.password.expose());
        if user.is_empty() || password.is_empty() {
            return None;
        }
        let mut pair = Vec::with_capacity(user.len() + 1 + password.len());
        pair.extend_from_slice(user);
        pair.push(b':');
        pair.extend_from_slice(password);
        Some(format!("Basic {}", STANDARD.encode(pair)))
    }
}

/// A bearer session's mutable state (`bearerTransport`'s `bearer`, `basic` and `scopes`).
#[derive(Debug)]
struct BearerState {
    token: String,
    login: Login,
    scopes: Vec<String>,
}

/// The authentication a registry asked for.
#[derive(Debug)]
enum Auth {
    /// `basicTransport`: the credential on every request to the registry itself.
    Basic(Login),
    /// `bearerTransport`.
    Bearer(Bearer),
}

/// A bearer token source for one registry (`bearerTransport`).
#[derive(Debug)]
struct Bearer {
    registry: Registry,
    realm: String,
    service: String,
    scheme: &'static str,
    state: Mutex<BearerState>,
}

/// An authenticated session with one registry, for one host and class.
#[derive(Debug)]
pub(super) struct Session {
    wire: Wire,
    registry: Registry,
    /// The scheme the ping succeeded on (`schemeTransport`).
    scheme: &'static str,
    auth: Auth,
}

impl Session {
    /// `transport.NewWithContext`: pings `registry`, then sets up the authentication its
    /// challenge asks for, exchanging a token for `scopes` at once when it asks for a bearer.
    pub(super) async fn open(
        wire: Wire,
        registry: Registry,
        credential: Option<&Credential>,
        scopes: Vec<String>,
    ) -> Result<Self, Failure> {
        let login = credential.cloned().map_or(Login::Anonymous, Login::Basic);
        let ping = ping(&wire, &registry).await?;
        let scheme = if ping.insecure { "http" } else { "https" };
        if !ping.scheme.eq_ignore_ascii_case("bearer") {
            return Ok(Self {
                wire,
                registry,
                scheme,
                auth: Auth::Basic(login),
            });
        }
        let bearer = Bearer::from_challenge(&registry, login, &ping, scopes)?;
        let session = Self {
            wire,
            registry,
            scheme,
            auth: Auth::Bearer(bearer),
        };
        if let Auth::Bearer(bearer) = &session.auth {
            bearer.refresh(&session).await?;
        }
        Ok(session)
    }

    /// `http.Client.Do` over the session's transport chain, redirects vetted by `redirects`.
    pub(super) async fn send(
        &self,
        request: Outgoing,
        redirects: Redirects<'_>,
    ) -> Result<Answer, Failure> {
        client_do(request, redirects, |request| self.authenticated(request)).await
    }

    /// The `Wrapper`'s round trip: the authentication, then the scheme, the user agent, the
    /// retry and the throttle.
    async fn authenticated(&self, mut request: Outgoing) -> Result<Answer, Failure> {
        match &self.auth {
            Auth::Basic(login) => {
                if request.url.host == self.registry.as_str()
                    && let Some(header) = login.basic_header()
                {
                    request.set(AUTHORIZATION, &header);
                }
                self.inner(request).await
            }
            Auth::Bearer(bearer) => bearer.round_trip(self, request).await,
        }
    }

    /// `schemeTransport` and `userAgentTransport` over the wire.
    async fn inner(&self, mut request: Outgoing) -> Result<Answer, Failure> {
        if name::matches_host(self.registry.as_str(), &request.url, self.scheme) {
            self.scheme.clone_into(&mut request.url.scheme);
        }
        request.set(USER_AGENT, USER_AGENT_GGCR);
        self.wire.round_trip(&request).await
    }

    /// The token client: `basicTransport` for the realm's host over [`Self::inner`].
    async fn token_request(
        &self,
        request: Outgoing,
        login: &Login,
        redirects: Redirects<'_>,
    ) -> Result<Answer, Failure> {
        let target = request.url.host.clone();
        client_do(request, redirects, |mut request| {
            let target = target.clone();
            async move {
                if request.url.host == target
                    && let Some(header) = login.basic_header()
                {
                    request.set(AUTHORIZATION, &header);
                }
                self.inner(request).await
            }
        })
        .await
    }
}

impl Bearer {
    /// `fromChallenge`: the realm, validated, and the service.
    fn from_challenge(
        registry: &Registry,
        login: Login,
        ping: &Ping,
        scopes: Vec<String>,
    ) -> Result<Self, Failure> {
        let Some(realm) = ping.parameters.get("realm") else {
            return Err(Failure::message(format!(
                "malformed www-authenticate, missing realm: {}",
                challenge_params(&ping.parameters)
            )));
        };
        validate_realm(realm, registry.as_str(), ping.insecure)
            .map_err(|failure| failure.context("invalid realm in www-authenticate"))?;
        Ok(Self {
            registry: registry.clone(),
            realm: realm.clone(),
            service: ping.parameters.get("service").cloned().unwrap_or_default(),
            scheme: if ping.insecure { "http" } else { "https" },
            state: Mutex::new(BearerState {
                token: String::new(),
                login,
                scopes,
            }),
        })
    }

    fn state(&self) -> std::sync::MutexGuard<'_, BearerState> {
        self.state.lock().unwrap_or_else(PoisonError::into_inner)
    }

    /// `bearerTransport.RoundTrip`: the token on a request to the registry; a 401 challenge
    /// from the registry refreshes it with the scopes the challenge names, once.
    async fn round_trip(
        &self,
        session: &Session,
        mut request: Outgoing,
    ) -> Result<Answer, Failure> {
        let for_registry = name::matches_host(self.registry.as_str(), &request.url, self.scheme);
        if for_registry {
            let token = self.state().token.clone();
            request.set(AUTHORIZATION, &format!("Bearer {token}"));
        }
        let answer = session.inner(request.clone()).await?;
        let challenges = challenge::response_challenges(answer.status, &answer.headers);
        if challenges.is_empty() {
            return Ok(answer);
        }
        drop(answer);
        if !for_registry {
            return self.cross_host(session, request, &challenges).await;
        }
        {
            let mut state = self.state();
            let mut scopes: Vec<String> = challenges
                .iter()
                .filter_map(|challenge| challenge.parameters.get("scope"))
                .filter(|scope| !state.scopes.contains(scope))
                .cloned()
                .collect();
            scopes.append(&mut state.scopes);
            state.scopes = scopes;
        }
        self.refresh(session).await?;
        let token = self.state().token.clone();
        request.set(AUTHORIZATION, &format!("Bearer {token}"));
        session.inner(request).await
    }

    /// `handleCrossHostChallenge`: an anonymous token for another host's bearer challenge (a
    /// redirect to storage), or the request resent as it was.
    async fn cross_host(
        &self,
        session: &Session,
        mut request: Outgoing,
        challenges: &[Challenge],
    ) -> Result<Answer, Failure> {
        for challenge in challenges {
            if challenge.scheme != "bearer" || !challenge.parameters.contains_key("realm") {
                continue;
            }
            let ping = Ping {
                scheme: challenge.scheme.clone(),
                parameters: challenge.parameters.clone(),
                insecure: request.url.scheme == "http",
            };
            let scope = challenge
                .parameters
                .get("scope")
                .cloned()
                .unwrap_or_default();
            let Ok(other) = Self::from_challenge(
                &Registry::new(&request.url.host),
                Login::Anonymous,
                &ping,
                vec![scope],
            ) else {
                continue;
            };
            if other.refresh(session).await.is_err() {
                continue;
            }
            let token = other.state().token.clone();
            request.set(AUTHORIZATION, &format!("Bearer {token}"));
            return session.inner(request).await;
        }
        session.inner(request).await
    }

    /// `bearerTransport.refresh`: a new token, and the refresh token the server may hand out
    /// for the next exchange.
    async fn refresh(&self, session: &Session) -> Result<(), Failure> {
        let (login, scopes) = {
            let state = self.state();
            (state.login.clone(), state.scopes.clone())
        };
        let content = match &login {
            Login::Identity(identity) => {
                match self.refresh_oauth(session, identity, &scopes).await {
                    Err(failure) if failure.status() == Some(404) => {
                        self.refresh_basic(session, &login, &scopes).await
                    }
                    other => other,
                }
            }
            Login::Anonymous | Login::Basic(_) => {
                self.refresh_basic(session, &login, &scopes).await
            }
        }?;
        let token: Issued = go_json::unmarshal(&content, ISSUED)
            .map_err(|error| Failure::message(error.to_string()))?;
        let access = token.access_token.filter(|token| !token.is_empty());
        let bearer = access.or(token.token).filter(|token| !token.is_empty());
        let Some(bearer) = bearer else {
            return Err(Failure::message(format!(
                "no token in bearer response:\n{}",
                String::from_utf8_lossy(&content)
            )));
        };
        let mut state = self.state();
        state.token = bearer;
        if let Some(refresh) = token.refresh_token.filter(|token| !token.is_empty()) {
            state.login = Login::Identity(refresh);
        }
        Ok(())
    }

    fn redirects(&self) -> Redirects<'_> {
        Redirects::Realm {
            registry: self.registry.as_str(),
            insecure: self.scheme == "http",
        }
    }

    /// `refreshBasic`: `GET <realm>?scope=…&service=…` with the credential.
    async fn refresh_basic(
        &self,
        session: &Session,
        login: &Login,
        scopes: &[String],
    ) -> Result<Vec<u8>, Failure> {
        let mut url = GoUrl::parse(&self.realm).ok_or_else(|| {
            Failure::message(format!("parse {}: invalid realm", wire_quote(&self.realm)))
        })?;
        let mut values: Vec<(String, Vec<String>)> = name::parse_query(&url.query)
            .into_iter()
            .filter(|(key, _)| key != "scope" && key != "service")
            .collect();
        values.push(("scope".to_owned(), scopes.to_vec()));
        values.push(("service".to_owned(), vec![self.service.clone()]));
        url.query = name::encode_values(values);
        let answer = session
            .token_request(Outgoing::get(url), login, self.redirects())
            .await?;
        read_token(answer).await
    }

    /// `refreshOauth`: a `POST` of the refresh token to the realm.
    async fn refresh_oauth(
        &self,
        session: &Session,
        identity: &str,
        scopes: &[String],
    ) -> Result<Vec<u8>, Failure> {
        let url = GoUrl::parse(&self.realm).ok_or_else(|| {
            Failure::message(format!("parse {}: invalid realm", wire_quote(&self.realm)))
        })?;
        let mut values = vec![("scope".to_owned(), vec![scopes.join(" ")])];
        if !self.service.is_empty() {
            values.push(("service".to_owned(), vec![self.service.clone()]));
        }
        values.push(("client_id".to_owned(), vec![CLIENT_ID.to_owned()]));
        values.push(("grant_type".to_owned(), vec!["refresh_token".to_owned()]));
        values.push(("refresh_token".to_owned(), vec![identity.to_owned()]));
        let mut request = Outgoing::get(url);
        request.method = reqwest::Method::POST;
        request.set(CONTENT_TYPE, "application/x-www-form-urlencoded");
        request.body = Some(Bytes::from(name::encode_values(values)));
        // Go's OAuth client sends through the inner chain alone: no Basic header.
        let answer = session
            .token_request(request, &Login::Anonymous, self.redirects())
            .await?;
        read_token(answer).await
    }
}

/// A token answer's body: 200 only, at most 64 KiB.
async fn read_token(answer: Answer) -> Result<Vec<u8>, Failure> {
    let mut answer = wire::check_error(answer, &[200]).await?;
    answer.body.read_all(MAX_TOKEN_BODY).await
}

/// `strconv.Quote`, for a URL in a text.
fn wire_quote(text: &str) -> String {
    runhold_protocol::go_text::quote(text)
}

/// A challenge's parameters as the header writes them, `key="value"` in key order.
pub(super) fn challenge_params(map: &BTreeMap<String, String>) -> String {
    let pairs: Vec<String> = map
        .iter()
        .map(|(key, value)| format!("{key}={}", wire_quote(value)))
        .collect();
    pairs.join(", ")
}

/// `validateRealmURL`: HTTPS (HTTP only for an insecure registry), and not a private or
/// link-local address unless it is the registry's own host.
fn validate_realm(realm: &str, registry: &str, insecure: bool) -> Result<(), Failure> {
    let url = GoUrl::parse(realm).unwrap_or_else(|| GoUrl::new("", "", realm, ""));
    match url.scheme.as_str() {
        "https" => {}
        "http" if insecure => {}
        "http" => {
            return Err(Failure::message(format!(
                "realm scheme {} not allowed for a secure registry; use https",
                wire_quote(&url.scheme)
            )));
        }
        other => {
            return Err(Failure::message(format!(
                "realm scheme {} not allowed; must be https (or http for insecure registries)",
                wire_quote(other)
            )));
        }
    }
    if !registry.is_empty() && url.host == registry {
        return Ok(());
    }
    let host = url.hostname();
    if name::is_private_or_link_local(host) {
        return Err(Failure::message(format!(
            "realm host {} is a private or link-local address",
            wire_quote(host)
        )));
    }
    Ok(())
}

/// `transport.Ping`: HTTPS, and for a registry named as local HTTP too, started 300 ms later
/// or as soon as HTTPS fails; the first success wins.
async fn ping(wire: &Wire, registry: &Registry) -> Result<Ping, Failure> {
    if registry.scheme() != "http" {
        return ping_single(wire, registry, "https").await;
    }
    let (failed, start_now) = oneshot::channel::<()>();
    let primary = async move {
        let outcome = ping_single(wire, registry, "https").await;
        if outcome.is_err() {
            let _ = failed.send(());
        }
        outcome
    };
    let fallback = async move {
        tokio::select! {
            () = tokio::time::sleep(FALLBACK_DELAY) => {}
            _ = start_now => {}
        }
        ping_single(wire, registry, "http").await
    };
    let mut primary = pin!(primary);
    let mut fallback = pin!(fallback);
    let (mut primary_failure, mut fallback_failure) = (None, None);
    loop {
        tokio::select! {
            outcome = &mut primary, if primary_failure.is_none() => match outcome {
                Ok(ping) => return Ok(ping),
                Err(failure) => primary_failure = Some(failure),
            },
            outcome = &mut fallback, if fallback_failure.is_none() => match outcome {
                Ok(ping) => return Ok(ping),
                Err(failure) => fallback_failure = Some(failure),
            },
        }
        if let (Some(primary), Some(fallback)) = (&primary_failure, &fallback_failure) {
            return Err(Failure::Multi(vec![primary.clone(), fallback.clone()]));
        }
    }
}

/// `pingSingle`: `GET <scheme>://<registry>/v2/` through the retry and the throttle only.
async fn ping_single(wire: &Wire, registry: &Registry, scheme: &str) -> Result<Ping, Failure> {
    let mut request = Outgoing::get(GoUrl::new(scheme, registry.as_str(), "/v2/", ""));
    request.set(USER_AGENT, USER_AGENT_GO);
    let answer = client_do(request, Redirects::Default, |request| async move {
        wire.round_trip(&request).await
    })
    .await?;
    let insecure = answer.request.url.scheme == "http";
    match answer.status {
        200 => Ok(Ping {
            insecure,
            ..Ping::default()
        }),
        401 => {
            let challenges = challenge::response_challenges(answer.status, &answer.headers);
            Ok(challenge::pick(&challenges).map_or_else(
                || Ping {
                    scheme: answer.header("www-authenticate").to_owned(),
                    parameters: BTreeMap::new(),
                    insecure,
                },
                |picked| Ping {
                    scheme: picked.scheme.clone(),
                    parameters: picked.parameters.clone(),
                    insecure,
                },
            ))
        }
        _ => {
            let mut answer = answer;
            let body = answer.body.read_all(wire::MAX_ERROR_BODY).await?;
            Err(wire::status_error(&answer, &body))
        }
    }
}

/// `http.Client.Do`: `transport` per hop, a redirect followed as net/http does (a 301, 302 or
/// 303 as a `GET`, a 307 or 308 as it was), the first request's headers copied to every hop
/// with a `Referer`, and a failure wrapped in Go's `url.Error`.
async fn client_do<F, Fut>(
    first: Outgoing,
    redirects: Redirects<'_>,
    transport: F,
) -> Result<Answer, Failure>
where
    F: Fn(Outgoing) -> Fut,
    Fut: Future<Output = Result<Answer, Failure>>,
{
    let op = url_error_op(first.method.as_str());
    let initial_headers = first.headers.clone();
    let mut via: Vec<GoUrl> = Vec::new();
    let mut request = first;
    loop {
        let url_text = request.url.to_string();
        let answer = transport(request.clone())
            .await
            .map_err(|failure| Failure::Url {
                op: op.clone(),
                url: url_text,
                source: Box::new(failure),
            })?;
        let (method, keep_body) = match answer.status {
            301..=303 => (
                if matches!(request.method, reqwest::Method::GET | reqwest::Method::HEAD) {
                    request.method.clone()
                } else {
                    reqwest::Method::GET
                },
                false,
            ),
            307 | 308 => (request.method.clone(), true),
            _ => return Ok(answer),
        };
        let location = answer.header(LOCATION.as_str()).to_owned();
        if location.is_empty() {
            return Ok(answer);
        }
        let previous = answer.request.url.clone();
        let next = previous
            .to_url()
            .and_then(|base| base.join(&location).ok())
            .map(|joined| GoUrl::from_url(&joined))
            .ok_or_else(|| Failure::Url {
                op: op.clone(),
                url: previous.to_string(),
                source: Box::new(Failure::message(format!(
                    "failed to parse Location header {}",
                    wire_quote(&location)
                ))),
            })?;
        via.push(previous.clone());
        let mut headers = initial_headers.clone();
        if via.first().is_some_and(|first| first.host != next.host) {
            headers.remove(AUTHORIZATION);
        }
        if !(previous.scheme == "https" && next.scheme == "http")
            && let Ok(value) = previous.to_string().parse()
        {
            headers.insert(REFERER, value);
        }
        if !keep_body {
            headers.remove(CONTENT_TYPE);
        }
        if let Err(failure) = check_redirect(redirects, &via, &next) {
            return Err(Failure::Url {
                op,
                url: location,
                source: Box::new(failure),
            });
        }
        request = Outgoing {
            method,
            url: next,
            headers,
            body: if keep_body { request.body } else { None },
        };
    }
}

/// `urlErrorOp`: the method with only its first letter upper case.
fn url_error_op(method: &str) -> String {
    let mut characters = method.chars();
    characters.next().map_or_else(
        || "Get".to_owned(),
        |first| first.to_string() + &characters.as_str().to_ascii_lowercase(),
    )
}

/// A client's `CheckRedirect` for the hop to `next`, `via` the requests before it.
fn check_redirect(redirects: Redirects<'_>, via: &[GoUrl], next: &GoUrl) -> Result<(), Failure> {
    match redirects {
        Redirects::Default => {
            if via.len() >= MAX_REDIRECTS {
                return Err(Failure::message("stopped after 10 redirects"));
            }
            Ok(())
        }
        Redirects::Ssrf => {
            let (Some(first), destination) = (via.first(), next.hostname()) else {
                return Ok(());
            };
            if first.hostname() == destination || !name::is_private_or_link_local(destination) {
                return Ok(());
            }
            Err(Failure::message(format!(
                "SSRF protection: redirect from {} to private/link-local host {} denied",
                wire_quote(first.hostname()),
                wire_quote(destination)
            )))
        }
        Redirects::Realm { registry, insecure } => {
            if via.len() >= MAX_REDIRECTS {
                return Err(Failure::message("stopped after 10 redirects"));
            }
            validate_realm(&next.to_string(), registry, insecure).map_err(|failure| {
                failure.context(format!(
                    "refusing token-server redirect to {}",
                    wire_quote(&next.to_string())
                ))
            })
        }
    }
}
