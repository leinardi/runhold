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

//! The connection to the engine (`internal/dockerclient/client.go`): the client built from the
//! environment as moby's `client.FromEnv` builds it, the API version range Go's `newChecked`
//! enforces, the version negotiated with the engine as moby's client negotiates it, and the reads
//! every other module sends through it.

use std::num::NonZeroUsize;
use std::sync::Arc;

use clock::Clock;
use docker_client::{Config, Limits, raw_get, raw_request, raw_spec};
use serde::de::DeserializeOwned;
use tokio::sync::Mutex;

use crate::context::CallContext;
use crate::error::{Error, ErrorKind};

/// moby's `client.MinAPIVersion`: the oldest API the client speaks (Docker Engine 19.03).
pub const MIN_API_VERSION: &str = "1.40";
/// moby's `client.MaxAPIVersion`: the newest API the client speaks.
pub const MAX_API_VERSION: &str = "1.56";

/// The socket moby's client uses when `DOCKER_HOST` is unset.
const DEFAULT_DOCKER_HOST: &str = "unix:///var/run/docker.sock";

/// The most of one whole body docker-client reads for runhold, which reads everything through it
/// (`raw_get`, `raw_request`, `raw_spec`): `/tasks` with task history, `/services?status=true`,
/// `/containers/json?all=1`, verbose `/system/df` and `/images/json`. `/tasks` keeps up to five
/// history tasks per slot at 2-4 KiB each, so 64 MiB is reached at roughly 3-4k slots; an
/// oversized answer fails the baseline and the periodic snapshot, so the bound is generous.
const RESPONSE_BODY: NonZeroUsize = NonZeroUsize::new(256 * 1024 * 1024).unwrap();
/// The most of one `/events` record, every byte before its newline counted.
const EVENT_RECORD: NonZeroUsize = NonZeroUsize::new(1024 * 1024).unwrap();
/// The most of one frame of container and service logs.
const OUTPUT_FRAME: NonZeroUsize = NonZeroUsize::new(16 * 1024 * 1024).unwrap();

/// What docker-client's own calls may buffer from the engine, for every client of runhold.
pub(crate) const LIMITS: Limits = Limits {
    response_body: RESPONSE_BODY,
    event_record: EVENT_RECORD,
    output_frame: OUTPUT_FRAME,
};

/// The Docker client every `runhold-docker` call goes through (`dockerclient.Client`).
pub struct Client {
    /// The configuration as built from the environment.
    config: Config,
    /// `DOCKER_HOST`, or moby's default.
    daemon_host: String,
    /// The version `DOCKER_API_VERSION` fixed, which is then never negotiated.
    pinned: Option<String>,
    /// The configuration at the negotiated version, settled by the first ping that succeeds; a
    /// failed one is retried by the next call, as moby's latch stays open after a failed ping.
    negotiated: Mutex<Option<Settled>>,
    /// The wall clock of the `CollectedAt` stamps.
    clock: Arc<dyn Clock>,
}

impl std::fmt::Debug for Client {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Client")
            .field("daemon_host", &self.daemon_host)
            .finish_non_exhaustive()
    }
}

impl Client {
    /// The client for the engine the environment names (`dockerclient.New`): `DOCKER_HOST`,
    /// `DOCKER_API_VERSION`, `DOCKER_TLS_VERIFY` and `DOCKER_CERT_PATH`, read through `getenv`.
    /// Nothing is sent until the first call.
    ///
    /// # Errors
    ///
    /// A `DOCKER_API_VERSION` that is not `<major>.<minor>` or lies outside [`MIN_API_VERSION`] to
    /// [`MAX_API_VERSION`], with Go's texts; an environment docker-client refuses, or a client it
    /// cannot build (`create docker client: …`, in docker-client's words).
    pub fn from_env(
        getenv: impl Fn(&str) -> Option<String>,
        clock: Arc<dyn Clock>,
    ) -> Result<Self, Error> {
        let pinned = match getenv("DOCKER_API_VERSION") {
            Some(raw) => api_version_from_env(&raw)?,
            None => None,
        };
        let config = Config::from_env(
            |name| {
                if name == "DOCKER_API_VERSION" {
                    pinned.clone()
                } else {
                    getenv(name)
                }
            },
            LIMITS,
        )
        .map_err(|error| create_error(&error))?
        .user_agent(user_agent());
        if let Some(host) = getenv("DOCKER_HOST")
            && has_base_path(&host)
        {
            return Err(Error::new(
                ErrorKind::Other,
                format!(
                    "create docker client: DOCKER_HOST {} has a path, which this agent does not \
                     support yet",
                    runhold_protocol::go_text::quote(&host)
                ),
            ));
        }
        // moby's ClientVersion is MaxAPIVersion until negotiation lowers it, so an unpinned client
        // always passes newChecked's range.
        if let Some(version) = &pinned
            && (less_than(version, MIN_API_VERSION) || less_than(MAX_API_VERSION, version))
        {
            return Err(Error::new(
                ErrorKind::Other,
                format!(
                    "docker API version not supported: API version {version} is outside \
                     {MIN_API_VERSION} to {MAX_API_VERSION} (Docker Engine 19.03 or newer); \
                     unset DOCKER_API_VERSION to negotiate one with the daemon"
                ),
            ));
        }
        match docker_client::connect(config.clone()) {
            // A socket that cannot be dialled yet is each call's failure, as in moby, whose
            // client dials lazily.
            Ok(_) | Err(docker_client::ConnectError::Dial { .. }) => {}
            Err(error) => return Err(create_error(&error)),
        }
        let daemon_host = getenv("DOCKER_HOST")
            .filter(|host| !host.is_empty())
            .unwrap_or_else(|| DEFAULT_DOCKER_HOST.to_owned());
        Ok(Self {
            config,
            daemon_host,
            pinned,
            negotiated: Mutex::new(None),
            clock,
        })
    }

    /// The engine's address as configured (`DaemonHost`): `DOCKER_HOST`, or moby's default socket.
    #[must_use]
    pub fn daemon_host(&self) -> &str {
        &self.daemon_host
    }

    /// The current time, for a `CollectedAt` stamp.
    pub(crate) fn now(&self) -> jiff::Timestamp {
        self.clock.now()
    }

    /// The configuration calls go out under, and its version: a pinned one as it is; otherwise
    /// the one moby's ping settles (`Ping` with `NegotiateAPIVersion`), the engine's lowered to
    /// [`MAX_API_VERSION`], and [`MAX_API_VERSION`] when the engine names none.
    ///
    /// A ping that fails, or offers a version below [`MIN_API_VERSION`], settles nothing. moby's
    /// own calls discard that error and go out at [`MAX_API_VERSION`] (`getAPIPath`), and so does
    /// [`Negotiation::Lenient`]; Go's raw service list refuses to list at a version nobody agreed
    /// on, and so does [`Negotiation::Strict`] (`negotiate API version: …`).
    pub(crate) async fn settled(
        &self,
        cx: &CallContext,
        negotiation: Negotiation,
    ) -> Result<Settled, Error> {
        if let Some(version) = &self.pinned {
            return Ok(Settled {
                config: self.config.clone(),
                version: version.clone(),
            });
        }
        // Held across the ping, as moby's negotiateLock is.
        let mut negotiated = self.negotiated.lock().await;
        if let Some(settled) = negotiated.as_ref() {
            return Ok(settled.clone());
        }
        match self.negotiate(cx).await {
            Ok(version) => {
                let settled = self.at(version)?;
                *negotiated = Some(settled.clone());
                Ok(settled)
            }
            Err(error) => match negotiation {
                Negotiation::Strict => Err(error.wrap("negotiate API version")),
                Negotiation::Lenient => self.at(MAX_API_VERSION.to_owned()),
            },
        }
    }

    /// The configuration at `version`.
    fn at(&self, version: String) -> Result<Settled, Error> {
        let config = self
            .config
            .clone()
            .api_version(&version)
            .map_err(|error| create_error(&error))?;
        Ok(Settled { config, version })
    }

    /// moby's ping and `negotiateAPIVersion`: the version this client and the engine share.
    async fn negotiate(&self, cx: &CallContext) -> Result<String, Error> {
        let ping = raw_get::ping(&self.config, cx.remaining(), &cx.cancellation())
            .await
            .map_err(|error| Error::bare(self.daemon_host(), error))?;
        if ping.api_version.is_empty() {
            return Ok(MAX_API_VERSION.to_owned());
        }
        let engine = parse_api_version(&ping.api_version)
            .map_err(|message| Error::new(ErrorKind::Other, message))?;
        if less_than(&engine, MIN_API_VERSION) {
            return Err(Error::new(
                ErrorKind::Other,
                format!(
                    "API version {engine} is not supported by this client: the minimum \
                     supported API version is {MIN_API_VERSION}"
                ),
            ));
        }
        Ok(if less_than(&engine, MAX_API_VERSION) {
            engine
        } else {
            MAX_API_VERSION.to_owned()
        })
    }

    /// `GET path?query`, decoded as Go's client decodes the answer (its first JSON value), every
    /// failure prefixed `context`.
    pub(crate) async fn get<T: DeserializeOwned>(
        &self,
        cx: &CallContext,
        context: &str,
        path: &str,
        query: &str,
    ) -> Result<T, Error> {
        let body = self.get_raw(cx, context, path, query).await?;
        first_value(&body).map_err(|error| Error::decode(context, &error))
    }

    /// `GET path?query`, the answer's bytes, sent as moby's own calls are.
    pub(crate) async fn get_raw(
        &self,
        cx: &CallContext,
        context: &str,
        path: &str,
        query: &str,
    ) -> Result<Vec<u8>, Error> {
        let settled = self.settled(cx, Negotiation::Lenient).await?;
        self.send(cx, context, &settled, path, query).await
    }

    /// `GET path?query` under `settled`, the answer's bytes.
    pub(crate) async fn send(
        &self,
        cx: &CallContext,
        context: &str,
        settled: &Settled,
        path: &str,
        query: &str,
    ) -> Result<Vec<u8>, Error> {
        raw_get::get(
            &settled.config,
            path,
            query,
            cx.remaining(),
            &cx.cancellation(),
        )
        .await
        .map_err(|error| Error::call(self.daemon_host(), context, error))
    }

    /// The configuration a call goes out under, a failed negotiation sending it at
    /// [`MAX_API_VERSION`] as moby's own calls do.
    pub(crate) async fn config(&self, cx: &CallContext) -> Result<Config, Error> {
        Ok(self.settled(cx, Negotiation::Lenient).await?.config)
    }

    /// `POST path?query` with no body, sent as moby's `post` sends it, the answer's bytes. Only
    /// the reviewed mutations call it (`meta/tests/docker_boundary.rs`).
    #[expect(
        clippy::disallowed_methods,
        reason = "the one call site of docker-client's raw POST; its callers are the reviewed changes"
    )]
    pub(crate) async fn post(
        &self,
        cx: &CallContext,
        context: &str,
        path: &str,
        query: &str,
    ) -> Result<Vec<u8>, Error> {
        let config = self.config(cx).await?;
        raw_request::post(&config, path, query, cx.remaining(), &cx.cancellation())
            .await
            .map_err(|error| Error::call(self.daemon_host(), context, error))
    }

    /// `DELETE path?query`, as [`Client::post`].
    #[expect(
        clippy::disallowed_methods,
        reason = "the one call site of docker-client's raw DELETE; its callers are the reviewed changes"
    )]
    pub(crate) async fn delete(
        &self,
        cx: &CallContext,
        context: &str,
        path: &str,
        query: &str,
    ) -> Result<Vec<u8>, Error> {
        let config = self.config(cx).await?;
        raw_request::delete(&config, path, query, cx.remaining(), &cx.cancellation())
            .await
            .map_err(|error| Error::call(self.daemon_host(), context, error))
    }

    /// `GET /services/{id}` kept whole (moby's `ServiceInspect` without `InsertDefaults`).
    pub(crate) async fn inspect_service_raw(
        &self,
        cx: &CallContext,
        context: &str,
        id: &str,
    ) -> Result<raw_spec::RawService, Error> {
        let config = self.config(cx).await?;
        raw_spec::inspect_service_raw(&config, id, cx.remaining(), &cx.cancellation())
            .await
            .map_err(|error| Error::call(self.daemon_host(), context, error))
    }

    /// `POST /services/{id}/update?version=<version>` with `spec`, the one service update the
    /// IaC-safety invariant allows: the inspected spec with only `ForceUpdate` or the image's
    /// digest changed (`ops.rs`).
    #[expect(
        clippy::disallowed_methods,
        reason = "the one call site of the raw service update; its callers are the reviewed changes"
    )]
    pub(crate) async fn update_service_raw(
        &self,
        cx: &CallContext,
        context: &str,
        id: &str,
        version: u64,
        spec: &serde_json::Value,
    ) -> Result<Vec<String>, Error> {
        let config = self.config(cx).await?;
        raw_spec::update_service_raw(
            &config,
            id,
            version,
            spec,
            cx.remaining(),
            &cx.cancellation(),
        )
        .await
        .map_err(|error| Error::update_call(self.daemon_host(), context, error))
    }
}

/// What a failed negotiation does to the call that needed it.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(crate) enum Negotiation {
    /// The call goes out at [`MAX_API_VERSION`], as moby's own calls do.
    Lenient,
    /// The call fails, as Go's raw service list does.
    Strict,
}

/// A configuration at the version its calls go out under.
#[derive(Clone, Debug)]
pub(crate) struct Settled {
    pub(crate) config: Config,
    pub(crate) version: String,
}

/// The first JSON value of `body`, anything after it ignored, decoded as Go's `json.Decoder`
/// decodes it into moby's types: a `null` member leaves its field at the zero value (every field
/// here is `#[serde(default)]`), where serde would refuse a `null` for a string or a number.
pub(crate) fn first_value<T: DeserializeOwned>(body: &[u8]) -> Result<T, serde_json::Error> {
    let mut value = serde_json::Deserializer::from_slice(body)
        .into_iter::<serde_json::Value>()
        .next()
        .unwrap_or_else(|| Err(serde::de::Error::custom("EOF")))?;
    drop_null_members(&mut value);
    serde_json::from_value(value)
}

/// Removes every object member whose value is `null`, at any depth.
pub(crate) fn drop_null_members(value: &mut serde_json::Value) {
    match value {
        serde_json::Value::Object(map) => {
            map.retain(|_, member| !member.is_null());
            map.values_mut().for_each(drop_null_members);
        }
        serde_json::Value::Array(items) => items.iter_mut().for_each(drop_null_members),
        serde_json::Value::Null
        | serde_json::Value::Bool(_)
        | serde_json::Value::Number(_)
        | serde_json::Value::String(_) => {}
    }
}

fn create_error(error: &docker_client::ConnectError) -> Error {
    Error::new(ErrorKind::Other, format!("create docker client: {error}"))
}

/// The moby client release whose `User-Agent` the requests carry (Go's `go.mod` pin).
const MOBY_CLIENT_VERSION: &str = "v0.6.2";

/// moby's default `User-Agent`, `moby-client/<module version> <GOOS>/<GOARCH>`.
fn user_agent() -> String {
    let arch = match std::env::consts::ARCH {
        "x86_64" => "amd64",
        "aarch64" => "arm64",
        "x86" => "386",
        "powerpc64" if cfg!(target_endian = "little") => "ppc64le",
        "powerpc64" => "ppc64",
        other => other,
    };
    format!(
        "moby-client/{MOBY_CLIENT_VERSION} {}/{arch}",
        std::env::consts::OS
    )
}

/// Whether a TCP `DOCKER_HOST` names a path after its address (`tcp://host:2375/prefix`), which
/// moby puts in front of every request and docker-client would read as part of the address.
fn has_base_path(host: &str) -> bool {
    ["tcp://", "http://", "https://"]
        .iter()
        .find_map(|scheme| host.strip_prefix(scheme))
        .is_some_and(|address| address.contains('/'))
}

/// moby's `WithAPIVersionFromEnv`: surrounding space trimmed, one leading `v` dropped, then
/// `parseAPIVersion`; an empty value leaves the version unset.
fn api_version_from_env(raw: &str) -> Result<Option<String>, Error> {
    let trimmed = raw.trim();
    let value = trimmed.strip_prefix('v').unwrap_or(trimmed);
    if value.is_empty() {
        return Ok(None);
    }
    parse_api_version(value).map(Some).map_err(|message| {
        Error::new(
            ErrorKind::Other,
            format!("create docker client: invalid API version ({trimmed}): {message}"),
        )
    })
}

/// moby's `parseAPIVersion`: `<major>.<minor>` as two Go integers, written back as `%d.%d`.
fn parse_api_version(version: &str) -> Result<String, &'static str> {
    if version
        .trim()
        .strip_prefix('v')
        .unwrap_or(version.trim())
        .is_empty()
    {
        return Err("value is empty");
    }
    if version.starts_with('v') {
        return Err("must be formatted <major>.<minor>");
    }
    if version.trim().is_empty() {
        return Err("value is empty");
    }
    let Some((major, minor)) = version.split_once('.') else {
        return Err("must be formatted <major>.<minor>");
    };
    let major = go_atoi(major).ok_or("invalid major version: must be formatted <major>.<minor>")?;
    let minor = go_atoi(minor).ok_or("invalid minor version: must be formatted <major>.<minor>")?;
    Ok(format!("{major}.{minor}"))
}

/// Go's `strconv.Atoi` on a 64-bit platform: an optional sign and decimal digits.
fn go_atoi(text: &str) -> Option<i64> {
    let digits = text.strip_prefix(['+', '-']).unwrap_or(text);
    if digits.is_empty() || !digits.bytes().all(|byte| byte.is_ascii_digit()) {
        return None;
    }
    text.strip_prefix('+').unwrap_or(text).parse().ok()
}

/// moby's `versions.LessThan`: the dot-separated parts compared as integers, a missing or
/// unparsable part counting as 0.
pub(crate) fn less_than(left: &str, right: &str) -> bool {
    if left == right {
        return false;
    }
    let left_parts: Vec<&str> = left.split('.').collect();
    let right_parts: Vec<&str> = right.split('.').collect();
    let part =
        |parts: &[&str], index: usize| parts.get(index).and_then(|text| go_atoi(text)).unwrap_or(0);
    for index in 0..left_parts.len().max(right_parts.len()) {
        let (mine, theirs) = (part(&left_parts, index), part(&right_parts, index));
        if mine != theirs {
            return mine < theirs;
        }
    }
    false
}

/// `id` as moby's client puts it into a path (`trimID`, then `url.URL.EscapedPath`): surrounding
/// white space trimmed and the rest escaped; an empty one is refused before sending.
pub(crate) fn path_id(context: &str, kind: &str, id: &str) -> Result<String, Error> {
    let trimmed = id.trim();
    if trimmed.is_empty() {
        return Err(Error::new(
            ErrorKind::Other,
            format!("{context}: invalid {kind} name or ID: value is empty"),
        ));
    }
    Ok(raw_get::escape_id(trimmed))
}

/// `at` as Go's `Format(time.RFC3339)` writes a UTC time: whole seconds and `Z`.
pub(crate) fn rfc3339(at: jiff::Timestamp) -> String {
    at.strftime("%Y-%m-%dT%H:%M:%SZ").to_string()
}

/// A Swarm object's `time.Time` as `UTC().Format(time.RFC3339)` writes it: the zero time is
/// `0001-01-01T00:00:00Z`.
pub(crate) fn swarm_time(time: &runhold_protocol::go_json::GoTime) -> String {
    time.timestamp().map(rfc3339).unwrap_or_default()
}

/// A Swarm object's `Version`.
#[derive(Debug, Default, serde::Deserialize)]
#[serde(default, rename_all = "PascalCase")]
pub(crate) struct ObjectVersion {
    /// The raft index; Go converts it to `int64`, wrapping above `i64::MAX`.
    pub(crate) index: u64,
}

impl ObjectVersion {
    /// `int64(Version.Index)`.
    pub(crate) const fn as_i64(&self) -> i64 {
        self.index.cast_signed()
    }
}

#[cfg(test)]
mod tests {
    use docker_client::test_util::Reply;

    use crate::test_support::{Engine, PINNED_API_VERSION};

    /// Go: `TestNew_APIVersionRange`. Go sends a pinned restart; the read side has no mutation yet,
    /// so a `GET /info` carries the version instead.
    #[tokio::test]
    async fn new_api_version_range() {
        let cases = [
            (
                "unset negotiates with the daemon",
                None,
                Some(PINNED_API_VERSION),
            ),
            ("below the minimum", Some("1.39"), None),
            ("the minimum", Some("1.40"), Some("1.40")),
            ("the maximum", Some("1.56"), Some("1.56")),
            ("above the maximum", Some("1.57"), None),
            ("with a v prefix", Some("v1.44"), Some("1.44")),
        ];
        for (name, env, sent) in cases {
            let env: Vec<(&str, &str)> = env
                .map(|value| ("DOCKER_API_VERSION", value))
                .into_iter()
                .collect();
            let started = Engine::try_start_with_env(&[("/info", Reply::ok("{}"))], &env);
            let Some(sent) = sent else {
                let error = started
                    .err()
                    .unwrap_or_else(|| panic!("{name}: want refused"));
                assert!(
                    error
                        .to_string()
                        .starts_with("docker API version not supported: "),
                    "{name}: {error}"
                );
                continue;
            };
            let engine = started.unwrap_or_else(|error| panic!("{name}: {error}"));
            engine.client().info(&engine.cx()).await.unwrap();
            assert_eq!(engine.sent(), [format!("GET /v{sent}/info")], "{name}");
        }
    }
}

#[cfg(test)]
mod negotiation_tests {
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::sync::{Arc, Mutex};

    use tokio::io::{AsyncReadExt as _, AsyncWriteExt as _};
    use tokio::net::UnixListener;

    use super::Client;
    use crate::test_support::NOW;

    /// An engine whose first `failing` pings fail, then answer as Docker 27; every other
    /// request gets an empty list. It records each request line.
    struct FlakyEngine {
        socket: std::path::PathBuf,
        seen: Arc<Mutex<Vec<String>>>,
    }

    impl FlakyEngine {
        fn start(failing: usize) -> Self {
            static NEXT: AtomicUsize = AtomicUsize::new(0);
            let socket = std::env::temp_dir().join(format!(
                "runhold-docker-flaky-{}-{}.sock",
                std::process::id(),
                NEXT.fetch_add(1, Ordering::Relaxed)
            ));
            let listener = UnixListener::bind(&socket).unwrap();
            let seen = Arc::new(Mutex::new(Vec::new()));
            let log = Arc::clone(&seen);
            tokio::spawn(async move {
                let mut pings = 0;
                while let Ok((mut stream, _)) = listener.accept().await {
                    let mut head = Vec::new();
                    let mut byte = [0_u8; 1];
                    while !head.ends_with(b"\r\n\r\n")
                        && stream.read(&mut byte).await.unwrap_or(0) == 1
                    {
                        head.push(byte[0]);
                    }
                    let head = String::from_utf8_lossy(&head);
                    let line = head.lines().next().unwrap_or_default();
                    let target = line.rsplit_once(' ').map_or(line, |(start, _)| start);
                    log.lock().unwrap().push(target.to_owned());
                    let reply = if target.ends_with(" /_ping") {
                        pings += 1;
                        if pings <= failing {
                            let body = r#"{"message":"ping refused"}"#;
                            format!(
                                "HTTP/1.1 500 Internal Server Error\r\nContent-Type: \
                                 application/json\r\nConnection: close\r\n\
                                 Content-Length: {}\r\n\r\n{body}",
                                body.len()
                            )
                        } else {
                            "HTTP/1.1 200 OK\r\nApi-Version: 1.47\r\nConnection: close\r\n\
                             Content-Length: 2\r\n\r\nOK"
                                .to_owned()
                        }
                    } else {
                        let body = if target.contains("/volumes") {
                            r#"{"Volumes":[]}"#
                        } else {
                            "[]"
                        };
                        format!(
                            "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\n\
                             Connection: close\r\nContent-Length: {}\r\n\r\n{body}",
                            body.len()
                        )
                    };
                    let _ = stream.write_all(reply.as_bytes()).await;
                }
            });
            Self { socket, seen }
        }

        fn client(&self) -> Client {
            let host = format!("unix://{}", self.socket.display());
            Client::from_env(
                |name| (name == "DOCKER_HOST").then(|| host.clone()),
                Arc::new(|| NOW.parse::<jiff::Timestamp>().unwrap()),
            )
            .unwrap()
        }

        fn seen(&self) -> Vec<String> {
            self.seen.lock().unwrap().clone()
        }
    }

    /// Go: `TestListServices_FailedNegotiationIsRetried`
    #[tokio::test]
    async fn list_services_failed_negotiation_is_retried() {
        // moby's HEAD ping and its GET fallback both fail on the first call.
        let engine = FlakyEngine::start(2);
        let client = engine.client();
        let cx = crate::CallContext::new();
        let error = client.list_services(&cx).await.unwrap_err();
        assert_eq!(
            error.to_string(),
            "negotiate API version: Error response from daemon: ping refused"
        );
        assert_eq!(
            engine.seen(),
            ["HEAD /_ping", "GET /_ping"],
            "listed unnegotiated"
        );
        for _ in 0..2 {
            client.list_services(&cx).await.unwrap();
        }
        assert_eq!(
            engine.seen(),
            [
                "HEAD /_ping",
                "GET /_ping",
                "HEAD /_ping",
                "GET /v1.47/services?status=true",
                "GET /v1.47/services?status=true",
            ]
        );
    }

    /// moby's own calls discard a failed negotiation and go out at the newest version it speaks,
    /// leaving the version unsettled for the next call (Go's run: `HEAD /_ping`, `GET /_ping`,
    /// `GET /v1.56/volumes`).
    #[tokio::test]
    async fn a_failed_negotiation_sends_moby_s_own_calls_at_the_newest_version() {
        let engine = FlakyEngine::start(2);
        let client = engine.client();
        let cx = crate::CallContext::new();
        client.list_volumes(&cx).await.unwrap();
        client.list_volumes(&cx).await.unwrap();
        assert_eq!(
            engine.seen(),
            [
                "HEAD /_ping",
                "GET /_ping",
                "GET /v1.56/volumes",
                "HEAD /_ping",
                "GET /v1.47/volumes",
            ]
        );
    }

    /// Finding 6, difference 15: for a `tcp://` host the client never asks for the proxy
    /// variables and dials the engine itself, so a proxy they name sees nothing.
    #[tokio::test]
    async fn the_proxy_variables_are_not_read() {
        let engine = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let proxy = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let engine_addr = engine.local_addr().unwrap();
        let proxy_url = format!("http://{}", proxy.local_addr().unwrap());
        let proxied = Arc::new(AtomicUsize::new(0));
        let proxy_seen = Arc::clone(&proxied);
        tokio::spawn(async move {
            while proxy.accept().await.is_ok() {
                proxy_seen.fetch_add(1, Ordering::SeqCst);
            }
        });
        let served = Arc::new(Mutex::new(Vec::new()));
        let log = Arc::clone(&served);
        tokio::spawn(async move {
            while let Ok((mut stream, _)) = engine.accept().await {
                let mut head = Vec::new();
                let mut byte = [0_u8; 1];
                while !head.ends_with(b"\r\n\r\n") && stream.read(&mut byte).await.unwrap_or(0) == 1
                {
                    head.push(byte[0]);
                }
                let line = String::from_utf8_lossy(&head)
                    .lines()
                    .next()
                    .unwrap_or_default()
                    .to_owned();
                let ping = line.contains(" /_ping ");
                log.lock().unwrap().push(line);
                let (headers, body) = if ping {
                    ("Api-Version: 1.47\r\n", "OK")
                } else {
                    ("Content-Type: application/json\r\n", r#"{"Volumes":[]}"#)
                };
                let reply = format!(
                    "HTTP/1.1 200 OK\r\n{headers}Connection: close\r\nContent-Length: {}\r\n\r\n{body}",
                    body.len()
                );
                let _ = stream.write_all(reply.as_bytes()).await;
            }
        });
        let asked = Arc::new(Mutex::new(Vec::<String>::new()));
        let env = [
            ("DOCKER_HOST", format!("tcp://{engine_addr}")),
            ("HTTP_PROXY", proxy_url.clone()),
            ("HTTPS_PROXY", proxy_url.clone()),
            ("http_proxy", proxy_url.clone()),
            ("https_proxy", proxy_url),
        ];
        let questions = Arc::clone(&asked);
        let client = Client::from_env(
            move |name| {
                questions.lock().unwrap().push(name.to_owned());
                env.iter()
                    .find(|(key, _)| *key == name)
                    .map(|(_, value)| value.clone())
            },
            Arc::new(|| NOW.parse::<jiff::Timestamp>().unwrap()),
        )
        .unwrap();
        client
            .list_volumes(&crate::CallContext::new())
            .await
            .unwrap();
        assert_eq!(
            *served.lock().unwrap(),
            ["HEAD /_ping HTTP/1.1", "GET /v1.47/volumes HTTP/1.1"]
        );
        assert_eq!(
            proxied.load(Ordering::SeqCst),
            0,
            "a request went to the proxy"
        );
        let asked = asked.lock().unwrap();
        for variable in [
            "HTTP_PROXY",
            "HTTPS_PROXY",
            "NO_PROXY",
            "http_proxy",
            "https_proxy",
            "no_proxy",
        ] {
            assert!(
                !asked.iter().any(|name| name == variable),
                "{variable} was read: {asked:?}"
            );
        }
    }

    /// Go: `TestListServices_PrefixedHost`, refused: docker-client has no base path to put in
    /// front of the version (finding 52).
    #[test]
    fn list_services_prefixed_host() {
        for host in ["tcp://127.0.0.1:2375/prefix", "http://127.0.0.1:2375/"] {
            let error = Client::from_env(
                |name| (name == "DOCKER_HOST").then(|| host.to_owned()),
                Arc::new(|| NOW.parse::<jiff::Timestamp>().unwrap()),
            )
            .unwrap_err();
            assert_eq!(
                error.to_string(),
                format!(
                    "create docker client: DOCKER_HOST \"{host}\" has a path, which this agent \
                     does not support yet"
                )
            );
        }
        assert!(super::has_base_path("tcp://h:2375/x"));
        assert!(!super::has_base_path("tcp://h:2375"));
        assert!(!super::has_base_path("unix:///var/run/docker.sock"));
    }
}

/// moby's wording for a connection that could not be made (finding 86); every text is from a Go
/// run of moby client v0.6.2's `Info` against the same hosts.
#[cfg(test)]
mod dial_failure_tests {
    use std::os::unix::fs::PermissionsExt as _;
    use std::sync::Arc;

    use super::Client;
    use crate::{CallContext, ErrorKind};

    async fn info_error(host: &str) -> crate::Error {
        let host = host.to_owned();
        let client = Client::from_env(
            move |name| (name == "DOCKER_HOST").then(|| host.clone()),
            Arc::new(|| "2026-01-02T03:04:05Z".parse::<jiff::Timestamp>().unwrap()),
        )
        .unwrap();
        client.info(&CallContext::new()).await.unwrap_err()
    }

    #[tokio::test]
    async fn a_refused_tcp_dial_reads_as_moby_words_it() {
        let error = info_error("tcp://127.0.0.1:1").await;
        assert_eq!(
            error.to_string(),
            "docker info: Cannot connect to the Docker daemon at tcp://127.0.0.1:1. Is the docker \
             daemon running?"
        );
        assert_eq!(error.kind(), ErrorKind::Unavailable);
    }

    #[tokio::test]
    async fn a_missing_socket_reads_as_moby_words_it() {
        let error = info_error("unix:///nonexistent/docker.sock").await;
        assert_eq!(
            error.to_string(),
            "docker info: failed to connect to the docker API at unix:///nonexistent/docker.sock; \
             check if the path is correct and if the daemon is running: dial unix \
             /nonexistent/docker.sock: connect: no such file or directory"
        );
    }

    #[tokio::test]
    async fn a_socket_nobody_listens_on_reads_as_moby_words_it() {
        let dir = tempfile::Builder::new()
            .prefix("rh-dial")
            .tempdir_in("/tmp")
            .unwrap();
        let path = dir.path().join("plain.sock");
        drop(std::os::unix::net::UnixListener::bind(&path).unwrap());
        let host = format!("unix://{}", path.display());
        let error = info_error(&host).await;
        assert_eq!(
            error.to_string(),
            format!(
                "docker info: Cannot connect to the Docker daemon at {host}. Is the docker daemon \
                 running?"
            )
        );
    }

    #[expect(
        clippy::disallowed_methods,
        reason = "the test makes the closed directory the socket sits behind"
    )]
    #[tokio::test]
    async fn a_socket_behind_a_closed_directory_reads_as_moby_words_it() {
        let dir = tempfile::Builder::new()
            .prefix("rh-dial")
            .tempdir_in("/tmp")
            .unwrap();
        let locked = dir.path().join("locked");
        std::fs::create_dir(&locked).unwrap();
        std::fs::set_permissions(&locked, std::fs::Permissions::from_mode(0o000)).unwrap();
        // Root reads through any mode, so the case only exists for another user.
        if std::fs::read_dir(&locked).is_ok() {
            return;
        }
        let host = format!("unix://{}", locked.join("x.sock").display());
        let error = info_error(&host).await;
        std::fs::set_permissions(&locked, std::fs::Permissions::from_mode(0o700)).unwrap();
        assert_eq!(
            error.to_string(),
            format!(
                "docker info: permission denied while trying to connect to the docker API at \
                 {host}"
            )
        );
    }
}
