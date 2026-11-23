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
//! One registry round trip as go-containerregistry makes it: the request sent with reqwest (no
//! redirects: the client follows them itself, so the throttle sees every hop as Go's transport
//! chain does), the throttle around it (`throttleTransport`), the retry around that
//! (`transport.NewRetry` with `remote`'s defaults), and `transport.CheckError`.

use std::collections::VecDeque;
use std::error::Error as _;
use std::time::Duration;

use bytes::Bytes;
use reqwest::header::{HeaderMap, HeaderName, HeaderValue};
use serde_json::Value;

use super::error::{Diagnostic, Failure, StatusError};
use super::name::GoUrl;
use super::throttle::Throttle;

/// `maxErrorBodySize`: the most of an error body read.
pub(super) const MAX_ERROR_BODY: usize = 64 * 1024;
/// The statuses retried (`defaultRetryStatusCodes`): 408, 429, the 5xx gateway family, nginx's
/// 499 and Cloudflare's 522.
const RETRY_STATUSES: [u16; 8] = [408, 429, 500, 502, 503, 504, 499, 522];
/// `defaultRetryBackoff`: three attempts, 1 s then 3 s apart, each wait up to 10 % longer.
const RETRY_WAITS: [Duration; 2] = [Duration::from_secs(1), Duration::from_secs(3)];

/// The body of an answer: what was already read, then the rest of the stream.
#[derive(Debug, Default)]
pub(super) struct Body {
    read: VecDeque<Bytes>,
    live: Option<reqwest::Response>,
}

impl Body {
    fn live(response: reqwest::Response) -> Self {
        Self {
            read: VecDeque::new(),
            live: Some(response),
        }
    }

    async fn chunk(&mut self) -> Result<Option<Bytes>, Failure> {
        if let Some(chunk) = self.read.pop_front() {
            return Ok(Some(chunk));
        }
        let Some(live) = self.live.as_mut() else {
            return Ok(None);
        };
        live.chunk().await.map_err(|error| network(&error))
    }

    /// Up to `max + 1` bytes, so a caller can tell a body over `max` (`io.LimitReader(r,
    /// max+1)`); what is beyond them stays unread.
    pub(super) async fn read_up_to(&mut self, max: usize) -> Result<Vec<u8>, Failure> {
        let mut out = Vec::new();
        while out.len() <= max {
            let Some(chunk) = self.chunk().await? else {
                break;
            };
            let room = max + 1 - out.len();
            if chunk.len() > room {
                out.extend_from_slice(&chunk[..room]);
                self.read.push_front(chunk.slice(room..));
                break;
            }
            out.extend_from_slice(&chunk);
        }
        Ok(out)
    }

    /// `limit.ReadAll`: the whole body, refused past `max`.
    pub(super) async fn read_all(&mut self, max: usize) -> Result<Vec<u8>, Failure> {
        let bytes = self.read_up_to(max).await?;
        if bytes.len() > max {
            return Err(Failure::message(format!("body exceeds {max} byte limit")));
        }
        Ok(bytes)
    }
}

/// A request as the client sends it: Go's `*http.Request` with the fields the chain reads.
#[derive(Debug, Clone)]
pub(super) struct Outgoing {
    pub(super) method: reqwest::Method,
    pub(super) url: GoUrl,
    pub(super) headers: HeaderMap,
    pub(super) body: Option<Bytes>,
}

impl Outgoing {
    pub(super) fn get(url: GoUrl) -> Self {
        Self {
            method: reqwest::Method::GET,
            url,
            headers: HeaderMap::new(),
            body: None,
        }
    }

    /// `Header.Set`; a value no header can carry is dropped, as it cannot be sent.
    pub(super) fn set(&mut self, name: HeaderName, value: &str) {
        if let Ok(value) = HeaderValue::from_str(value) {
            self.headers.insert(name, value);
        }
    }
}

/// An answer: its status, headers, body, and the request it answers (`Response.Request`).
#[derive(Debug)]
pub(super) struct Answer {
    pub(super) status: u16,
    pub(super) headers: HeaderMap,
    pub(super) request: Outgoing,
    pub(super) body: Body,
}

impl Answer {
    /// `Header.Get`.
    pub(super) fn header(&self, name: &str) -> &str {
        self.headers
            .get(name)
            .and_then(|value| value.to_str().ok())
            .unwrap_or_default()
    }
}

/// The base of the chain for one host and class: reqwest under the throttle and the retry.
#[derive(Debug, Clone)]
pub(super) struct Wire {
    pub(super) http: reqwest::Client,
    pub(super) throttle: Throttle,
}

impl Wire {
    /// One round trip with `remote`'s retry around the throttle: a retried status's body is
    /// kept for the answer, and the last attempt's outcome is returned as it is.
    pub(super) async fn round_trip(&self, request: &Outgoing) -> Result<Answer, Failure> {
        let mut waits = RETRY_WAITS.iter();
        loop {
            let outcome = self.throttled(request).await;
            let temporary = match &outcome {
                Ok(answer) => RETRY_STATUSES.contains(&answer.status),
                Err(failure) => failure.is_temporary(),
            };
            let outcome = match outcome {
                Ok(mut answer) if temporary => {
                    // retryError: the body is read to decide, and kept for the caller; one too
                    // large to read ends the retries with what is left of it.
                    match answer.body.read_up_to(MAX_ERROR_BODY).await {
                        Ok(bytes) if bytes.len() <= MAX_ERROR_BODY => {
                            answer.body = Body {
                                read: VecDeque::from([Bytes::from(bytes)]),
                                live: None,
                            };
                            Ok(answer)
                        }
                        _ => return Ok(answer),
                    }
                }
                other => other,
            };
            let Some(wait) = waits.next().filter(|_| temporary) else {
                return outcome;
            };
            tokio::time::sleep(jitter(*wait)).await;
        }
    }

    /// `throttleTransport.RoundTrip`: refused while the host is backed off, and every answer
    /// taught to the backoff.
    async fn throttled(&self, request: &Outgoing) -> Result<Answer, Failure> {
        let started = self.throttle.admit().await?;
        let answer = self.send(request).await?;
        let retry_after = answer.header("retry-after").to_owned();
        self.throttle
            .observe(started, answer.status, &request.url.path, &retry_after)
            .await;
        Ok(answer)
    }

    /// The request on the network.
    async fn send(&self, request: &Outgoing) -> Result<Answer, Failure> {
        let url = request
            .url
            .to_url()
            .ok_or_else(|| Failure::message(format!("parse {}: invalid URL", request.url)))?;
        let mut builder = self
            .http
            .request(request.method.clone(), url)
            .headers(request.headers.clone());
        if let Some(body) = &request.body {
            builder = builder.body(body.clone());
        }
        let response = builder.send().await.map_err(|error| network(&error))?;
        Ok(Answer {
            status: response.status().as_u16(),
            headers: response.headers().clone(),
            request: request.clone(),
            body: Body::live(response),
        })
    }
}

/// `wait.Jitter(duration, 0.1)`.
fn jitter(wait: Duration) -> Duration {
    let fraction = getrandom::u64().map_or(0.0, |random| {
        // 53 random bits as a fraction in [0, 1).
        #[expect(clippy::cast_precision_loss, reason = "53 bits fit an f64 exactly")]
        let numerator = (random >> 11) as f64;
        numerator / 9_007_199_254_740_992.0
    });
    wait + wait.mul_f64(fraction * 0.1)
}

/// A reqwest failure as the network failure Go's transport would have reported, in reqwest's
/// words (finding 164): whether its certificate was untrusted, and whether go-containerregistry
/// would retry it.
pub(super) fn network(error: &reqwest::Error) -> Failure {
    let mut texts: Vec<String> = Vec::new();
    let mut untrusted_certificate = false;
    let mut temporary = error.is_timeout();
    let mut source = error.source();
    while let Some(cause) = source {
        let text = cause.to_string();
        if texts.last() != Some(&text) {
            texts.push(text);
        }
        if let Some(rustls) = cause.downcast_ref::<rustls::Error>() {
            untrusted_certificate |= untrusted(rustls);
        }
        if let Some(io) = cause.downcast_ref::<std::io::Error>() {
            if let Some(rustls) = rustls_in(io) {
                untrusted_certificate |= untrusted(rustls);
            }
            temporary |= matches!(
                io.kind(),
                std::io::ErrorKind::ConnectionReset
                    | std::io::ErrorKind::ConnectionAborted
                    | std::io::ErrorKind::BrokenPipe
                    | std::io::ErrorKind::UnexpectedEof
                    | std::io::ErrorKind::TimedOut
                    | std::io::ErrorKind::Interrupted
            );
        }
        if let Some(hyper) = cause.downcast_ref::<hyper::Error>() {
            temporary |= hyper.is_incomplete_message() || hyper.is_closed();
        }
        source = cause.source();
    }
    let text = if texts.is_empty() {
        error.to_string()
    } else {
        texts.join(": ")
    };
    Failure::Network {
        text,
        untrusted_certificate,
        temporary,
    }
}

/// The rustls error an `io::Error` carries, however deep: `source()` skips an `io::Error`'s own
/// payload, and hyper-util wraps rustls's `io::Error` in another.
fn rustls_in(io: &std::io::Error) -> Option<&rustls::Error> {
    let inner = io.get_ref()?;
    inner
        .downcast_ref::<rustls::Error>()
        .or_else(|| inner.downcast_ref::<std::io::Error>().and_then(rustls_in))
}

/// Go's `isTLSError`: an unknown authority or an invalid certificate, but not a host name the
/// certificate does not cover (`x509.HostnameError`).
fn untrusted(error: &rustls::Error) -> bool {
    if let rustls::Error::InvalidCertificate(certificate) = error {
        !matches!(
            certificate,
            rustls::CertificateError::NotValidForName
                | rustls::CertificateError::NotValidForNameContext { .. }
                | rustls::CertificateError::BadEncoding
        )
    } else {
        false
    }
}

/// `transport.CheckError`: the answer when its status is one of `accepted`, else the
/// registry's error, its body read up to 64 KiB.
pub(super) async fn check_error(mut answer: Answer, accepted: &[u16]) -> Result<Answer, Failure> {
    if accepted.contains(&answer.status) {
        return Ok(answer);
    }
    let body = answer.body.read_all(MAX_ERROR_BODY).await?;
    Err(status_error(&answer, &body))
}

/// `makeError`: the registry's diagnostics when the body holds them, and the body as text.
pub(super) fn status_error(answer: &Answer, body: &[u8]) -> Failure {
    Failure::Status(StatusError {
        method: answer.request.method.to_string(),
        url: answer.request.url.redacted(),
        status: answer.status,
        diagnostics: diagnostics(body),
        raw_body: String::from_utf8_lossy(body).into_owned(),
    })
}

/// The `errors` of a registry's error body, read as leniently as Go's `json.Unmarshal`, which
/// keeps what decoded and ignores the error.
fn diagnostics(body: &[u8]) -> Vec<Diagnostic> {
    let Ok(Value::Object(top)) = serde_json::from_slice::<Value>(body) else {
        return Vec::new();
    };
    let Some(Value::Array(errors)) = field(&top, "errors") else {
        return Vec::new();
    };
    errors
        .iter()
        .map(|entry| {
            let text = |name: &str| match entry.as_object().and_then(|object| field(object, name)) {
                Some(Value::String(text)) => text.clone(),
                _ => String::new(),
            };
            let detail = entry
                .as_object()
                .and_then(|object| field(object, "detail"))
                .filter(|detail| !detail.is_null())
                .map(go_value);
            Diagnostic {
                code: text("code"),
                message: text("message"),
                detail,
            }
        })
        .collect()
}

/// A field as `encoding/json` finds it: the exact key, else one equal ignoring ASCII case.
pub(super) fn field<'object>(
    object: &'object serde_json::Map<String, Value>,
    name: &str,
) -> Option<&'object Value> {
    object.get(name).or_else(|| {
        object
            .iter()
            .find(|(key, _)| key.eq_ignore_ascii_case(name))
            .map(|(_, value)| value)
    })
}

/// A decoded JSON value as Go's `%v` prints an `any`: `map[k:v]` in key order, `[a b]`,
/// numbers as `%g` would.
fn go_value(value: &Value) -> String {
    match value {
        Value::Null => "<nil>".to_owned(),
        Value::Bool(flag) => flag.to_string(),
        Value::Number(number) => number.as_f64().map_or_else(|| number.to_string(), go_float),
        Value::String(text) => text.clone(),
        Value::Array(items) => {
            let items: Vec<String> = items.iter().map(go_value).collect();
            format!("[{}]", items.join(" "))
        }
        Value::Object(object) => {
            let mut keys: Vec<&String> = object.keys().collect();
            keys.sort();
            let pairs: Vec<String> = keys
                .into_iter()
                .map(|key| format!("{key}:{}", go_value(&object[key])))
                .collect();
            format!("map[{}]", pairs.join(" "))
        }
    }
}

/// `%v` of a `float64` (`strconv.FormatFloat(value, 'g', -1, 64)`): the shortest digits, in
/// exponent form below `1e-4` and from `1e6`.
fn go_float(value: f64) -> String {
    if value.is_nan() {
        return "NaN".to_owned();
    }
    if value.is_infinite() {
        return if value > 0.0 { "+Inf" } else { "-Inf" }.to_owned();
    }
    if value == 0.0 {
        return if value.is_sign_negative() { "-0" } else { "0" }.to_owned();
    }
    let scientific = format!("{value:e}");
    let (mantissa, exponent) = scientific.split_once('e').unwrap_or((&scientific, "0"));
    let exponent: i32 = exponent.parse().unwrap_or(0);
    if (-4..6).contains(&exponent) {
        return format!("{value}");
    }
    let sign = if exponent < 0 { '-' } else { '+' };
    format!("{mantissa}e{sign}{:02}", exponent.abs())
}
