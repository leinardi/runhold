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
//! The outcome union (`internal/audit/outcome.go`): what an operation actually did, structured so
//! the console can phrase it, stored in `audit_events.outcome` as `{"kind":…,"<kind>":{…}}`.
//!
//! Part of what is stored comes from an agent's answer, so the union holds no free text: every
//! text is a closed vocabulary ([`vocabulary`]) or a validated shape (a digest, a host). Exactly
//! one arm, the one `kind` names, is structural here, where Go checked it; the shapes Rust's types
//! cannot hold are checked by [`Outcome::is_valid`], and an outcome that fails is stored and
//! published as none.
//!
//! [`parse_outcome`] reads keys exactly as written, where Go's `encoding/json` also matched them in
//! any case and let a repeated key's last value win; only the controller writes the column, always
//! in this form (finding 133).

use runhold_protocol::{go_json, image, wire};
use serde::de::{self, DeserializeOwned};
use serde::ser::SerializeMap as _;
use serde::{Deserialize, Deserializer, Serialize, Serializer};

use super::TargetType;

mod vocabulary;

#[cfg(test)]
mod tests;

pub use vocabulary::{
    DigestChange, EndReason, ErrorCode, LifecycleMode, LifecycleOp, PriorState, ProcessOutcome,
    ReasonPhase, ReasonSlug, TerminalEvent,
};

/// What an operation did (`audit.Outcome`), one arm per kind.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Outcome {
    /// A restart, stop or removal.
    Lifecycle(LifecycleOutcome),
    /// A digest refresh.
    Digest(DigestOutcome),
    /// A prune.
    Prune(PruneOutcome),
    /// A maintenance run.
    Run(RunOutcome),
    /// A refusal, a skip or a policy decision.
    Reason(ReasonOutcome),
    /// A terminal session's event.
    Terminal(TerminalOutcome),
    /// A failure.
    Error(ErrorOutcome),
}

/// A lifecycle operation (`audit.LifecycleOutcome`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", deny_unknown_fields)]
pub struct LifecycleOutcome {
    /// What was done.
    pub op: LifecycleOp,
    /// To what kind of object.
    pub object_kind: TargetType,
    /// The container's state before.
    #[serde(
        default,
        skip_serializing_if = "Option::is_none",
        deserialize_with = "optional_text"
    )]
    pub prior_state: Option<PriorState>,
    /// How a service restart rolled.
    #[serde(
        default,
        skip_serializing_if = "Option::is_none",
        deserialize_with = "optional_text"
    )]
    pub mode: Option<LifecycleMode>,
}

/// A digest refresh (`audit.DigestOutcome`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct DigestOutcome {
    /// What changed.
    pub change: DigestChange,
    /// The bare digest before; empty when unknown.
    #[serde(
        default,
        skip_serializing_if = "String::is_empty",
        deserialize_with = "or_zero"
    )]
    pub from: String,
    /// The bare digest after; empty when unknown.
    #[serde(
        default,
        skip_serializing_if = "String::is_empty",
        deserialize_with = "or_zero"
    )]
    pub to: String,
    /// A Compose refresh's instance counts.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub instances: Option<DigestInstances>,
}

/// A Compose refresh's instance counts (`audit.DigestInstances`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct DigestInstances {
    /// Instances in all.
    #[serde(default, deserialize_with = "or_zero")]
    pub total: i64,
    /// Instances whose digest moved.
    #[serde(default, deserialize_with = "or_zero")]
    pub refreshed: i64,
    /// Instances that came back healthy.
    #[serde(default, deserialize_with = "or_zero")]
    pub settled: i64,
}

/// A prune (`audit.PruneOutcome`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", deny_unknown_fields)]
pub struct PruneOutcome {
    /// A preview that removed nothing.
    #[serde(
        default,
        skip_serializing_if = "is_false",
        deserialize_with = "or_zero"
    )]
    pub dry_run: bool,
    /// Bytes reclaimed.
    #[serde(default, deserialize_with = "or_zero")]
    pub reclaimed_bytes: i64,
    /// Objects removed.
    #[serde(default, deserialize_with = "or_zero")]
    pub removed: i64,
    /// Containers removed.
    #[serde(default, skip_serializing_if = "is_zero", deserialize_with = "or_zero")]
    pub containers: i64,
    /// Networks removed.
    #[serde(default, skip_serializing_if = "is_zero", deserialize_with = "or_zero")]
    pub networks: i64,
    /// Images removed.
    #[serde(default, skip_serializing_if = "is_zero", deserialize_with = "or_zero")]
    pub images: i64,
    /// Build cache entries removed.
    #[serde(default, skip_serializing_if = "is_zero", deserialize_with = "or_zero")]
    pub build_cache: i64,
    /// Volumes removed.
    #[serde(default, skip_serializing_if = "is_zero", deserialize_with = "or_zero")]
    pub volumes: i64,
    /// Objects skipped as protected.
    #[serde(default, skip_serializing_if = "is_zero", deserialize_with = "or_zero")]
    pub protected_skipped: i64,
}

/// A maintenance run (`audit.RunOutcome`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", deny_unknown_fields)]
pub struct RunOutcome {
    /// A preview that changed nothing.
    #[serde(
        default,
        skip_serializing_if = "is_false",
        deserialize_with = "or_zero"
    )]
    pub dry_run: bool,
    /// Targets scanned.
    #[serde(default, deserialize_with = "or_zero")]
    pub scanned: i64,
    /// Targets updated.
    #[serde(default, deserialize_with = "or_zero")]
    pub updated: i64,
    /// Targets skipped.
    #[serde(default, deserialize_with = "or_zero")]
    pub skipped: i64,
    /// Targets that failed.
    #[serde(default, deserialize_with = "or_zero")]
    pub failed: i64,
}

/// A refusal, a skip or a policy decision (`audit.ReasonOutcome`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", deny_unknown_fields)]
pub struct ReasonOutcome {
    /// Where it was decided.
    pub phase: ReasonPhase,
    /// Why.
    pub reason: ReasonSlug,
    /// The registry it concerns, a host with an optional port.
    #[serde(
        default,
        skip_serializing_if = "String::is_empty",
        deserialize_with = "or_zero"
    )]
    pub registry_host: String,
}

/// A terminal session's event (`audit.TerminalOutcome`). It never holds the command.
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase", deny_unknown_fields)]
pub struct TerminalOutcome {
    /// Which event.
    pub event: TerminalEvent,
    /// The node, a host name.
    #[serde(
        default,
        skip_serializing_if = "String::is_empty",
        deserialize_with = "or_zero"
    )]
    pub node: String,
    /// The operator chose the shell.
    #[serde(
        default,
        skip_serializing_if = "is_false",
        deserialize_with = "or_zero"
    )]
    pub custom: bool,
    /// The viewer took the session over.
    #[serde(
        default,
        skip_serializing_if = "is_false",
        deserialize_with = "or_zero"
    )]
    pub takeover: bool,
    /// How long the session lasted.
    #[serde(default, skip_serializing_if = "is_zero", deserialize_with = "or_zero")]
    pub duration_ms: i64,
    /// The process's exit status; -1 when it never ran. Any integer.
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub exit_code: Option<i64>,
    /// Why it ended.
    #[serde(
        default,
        skip_serializing_if = "Option::is_none",
        deserialize_with = "optional_text"
    )]
    pub end_reason: Option<EndReason>,
    /// What became of the process.
    #[serde(
        default,
        skip_serializing_if = "Option::is_none",
        deserialize_with = "optional_text"
    )]
    pub process_outcome: Option<ProcessOutcome>,
}

/// A failure (`audit.ErrorOutcome`).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(deny_unknown_fields)]
pub struct ErrorOutcome {
    /// The classification.
    pub code: ErrorCode,
    /// The HTTP status a registry or the engine answered.
    #[serde(default, skip_serializing_if = "is_zero", deserialize_with = "or_zero")]
    pub status: i64,
    /// A reason, when the code has one.
    #[serde(
        default,
        skip_serializing_if = "Option::is_none",
        deserialize_with = "optional_text"
    )]
    pub reason: Option<ReasonSlug>,
}

impl Outcome {
    /// The `kind` the arm is stored under.
    #[must_use]
    pub const fn kind(&self) -> &'static str {
        match self {
            Self::Lifecycle(_) => "lifecycle",
            Self::Digest(_) => "digest",
            Self::Prune(_) => "prune",
            Self::Run(_) => "run",
            Self::Reason(_) => "reason",
            Self::Terminal(_) => "terminal",
            Self::Error(_) => "error",
        }
    }

    /// A lifecycle outcome (`audit.Lifecycle`).
    #[must_use]
    pub const fn lifecycle(
        op: LifecycleOp,
        object_kind: TargetType,
        prior_state: Option<PriorState>,
        mode: Option<LifecycleMode>,
    ) -> Self {
        Self::Lifecycle(LifecycleOutcome {
            op,
            object_kind,
            prior_state,
            mode,
        })
    }

    /// A digest refresh's outcome (`audit.DigestRefresh`). `before` and `after` may be bare
    /// digests or repo digests (`repo@sha256:…`); each is stored bare, or left out when it is no
    /// digest at all, so a value an agent reported can never take the outcome down to none.
    #[must_use]
    pub fn digest_refresh(
        change: DigestChange,
        before: &str,
        after: &str,
        instances: Option<DigestInstances>,
    ) -> Self {
        Self::Digest(DigestOutcome {
            change,
            from: storable_digest(before),
            to: storable_digest(after),
            instances,
        })
    }

    /// A failure with `code` and nothing else (`errorOutcome`).
    #[must_use]
    pub const fn error(code: ErrorCode) -> Self {
        Self::Error(ErrorOutcome {
            code,
            status: 0,
            reason: None,
        })
    }

    /// Whether every shape the types leave open holds (`Outcome.Valid`): digests, hosts and
    /// non-negative counts. An outcome that does not is stored and published as none.
    #[must_use]
    pub fn is_valid(&self) -> bool {
        match self {
            Self::Lifecycle(_) => true,
            Self::Digest(arm) => {
                optional_digest(&arm.from)
                    && optional_digest(&arm.to)
                    && arm.instances.is_none_or(|counts| {
                        non_negative(&[counts.total, counts.refreshed, counts.settled])
                    })
            }
            Self::Prune(arm) => non_negative(&[
                arm.reclaimed_bytes,
                arm.removed,
                arm.containers,
                arm.networks,
                arm.images,
                arm.build_cache,
                arm.volumes,
                arm.protected_skipped,
            ]),
            Self::Run(arm) => non_negative(&[arm.scanned, arm.updated, arm.skipped, arm.failed]),
            Self::Reason(arm) => valid_host(&arm.registry_host),
            // The exit code is any integer: the wire carries -1 for a process that never ran.
            Self::Terminal(arm) => arm.duration_ms >= 0 && valid_host(&arm.node),
            Self::Error(arm) => arm.status >= 0,
        }
    }
}

impl ErrorCode {
    /// The audit code an agent's wire code names (Go's `audit.ErrorCode(code)`), or `None` for
    /// one the audit log does not name (`service_logs_unsupported`, an unknown text), whose
    /// outcome Go dropped as invalid.
    #[must_use]
    pub fn from_wire(code: &wire::ErrorCode) -> Option<Self> {
        code.as_str().parse().ok()
    }
}

/// The outcome as it is stored (`audit.MarshalOutcome`); `None`, stored as `NULL`, for no outcome
/// or one that does not validate.
#[must_use]
pub fn marshal_outcome(outcome: Option<&Outcome>) -> Option<String> {
    outcome
        .filter(|outcome| outcome.is_valid())
        .and_then(|outcome| go_json::to_string(outcome).ok())
}

/// A stored outcome, when it is one (`audit.ParseOutcome`): one JSON value of the stored form
/// with no unknown field and nothing after it, whose arm validates.
#[must_use]
pub fn parse_outcome(data: &[u8]) -> Option<Outcome> {
    if data.is_empty() {
        return None;
    }
    serde_json::from_slice::<Outcome>(data)
        .ok()
        .filter(Outcome::is_valid)
}

/// The container status word as a prior state (`audit.PriorStateOf`); a word outside the
/// vocabulary is `unknown`, never passed through.
#[must_use]
pub fn prior_state_of(status: &str) -> PriorState {
    status.parse().unwrap_or(PriorState::Unknown)
}

/// The end cause as an end reason (`audit.EndReasonOf`); `None` for any other text, which a
/// caller can supply.
#[must_use]
pub fn end_reason_of(reason: &str) -> Option<EndReason> {
    reason.parse().ok()
}

/// The reported process outcome (`audit.ProcessOutcomeOf`); anything not named is `unknown`,
/// never a claim about the process.
#[must_use]
pub fn process_outcome_of(outcome: &str) -> ProcessOutcome {
    outcome.parse().unwrap_or(ProcessOutcome::Unknown)
}

/// `name` when it is a host, else empty (`audit.HostOrEmpty`): an inventory host name is not
/// guaranteed to look like one.
#[must_use]
pub fn host_or_empty(name: &str) -> &str {
    if valid_host(name) { name } else { "" }
}

impl Serialize for Outcome {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        let mut map = serializer.serialize_map(Some(2))?;
        map.serialize_entry("kind", self.kind())?;
        match self {
            Self::Lifecycle(arm) => map.serialize_entry("lifecycle", arm)?,
            Self::Digest(arm) => map.serialize_entry("digest", arm)?,
            Self::Prune(arm) => map.serialize_entry("prune", arm)?,
            Self::Run(arm) => map.serialize_entry("run", arm)?,
            Self::Reason(arm) => map.serialize_entry("reason", arm)?,
            Self::Terminal(arm) => map.serialize_entry("terminal", arm)?,
            Self::Error(arm) => map.serialize_entry("error", arm)?,
        }
        map.end()
    }
}

/// The stored form, before the one-arm rule is applied.
#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct Stored {
    #[serde(default, deserialize_with = "or_zero")]
    kind: String,
    #[serde(default)]
    lifecycle: Option<LifecycleOutcome>,
    #[serde(default)]
    digest: Option<DigestOutcome>,
    #[serde(default)]
    prune: Option<PruneOutcome>,
    #[serde(default)]
    run: Option<RunOutcome>,
    #[serde(default)]
    reason: Option<ReasonOutcome>,
    #[serde(default)]
    terminal: Option<TerminalOutcome>,
    #[serde(default)]
    error: Option<ErrorOutcome>,
}

impl<'de> Deserialize<'de> for Outcome {
    /// Exactly one arm, and it is the one `kind` names (`validOutcome`'s `armsPresent`).
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        let stored = Stored::deserialize(deserializer)?;
        let arms = [
            stored.lifecycle.map(Self::Lifecycle),
            stored.digest.map(Self::Digest),
            stored.prune.map(Self::Prune),
            stored.run.map(Self::Run),
            stored.reason.map(Self::Reason),
            stored.terminal.map(Self::Terminal),
            stored.error.map(Self::Error),
        ];
        let mut present = arms.into_iter().flatten();
        match (present.next(), present.next()) {
            (Some(arm), None) if arm.kind() == stored.kind => Ok(arm),
            (Some(_), None) => Err(de::Error::custom("the arm is not the one kind names")),
            (None, _) => Err(de::Error::custom("no arm")),
            (Some(_), Some(_)) => Err(de::Error::custom("more than one arm")),
        }
    }
}

/// Go's decode of a value into a field: `null` leaves the zero value.
fn or_zero<'de, D, T>(deserializer: D) -> Result<T, D::Error>
where
    D: Deserializer<'de>,
    T: DeserializeOwned + Default,
{
    Ok(Option::<T>::deserialize(deserializer)?.unwrap_or_default())
}

/// An optional vocabulary field: absent, `null` and `""` are Go's zero value, the field unset.
fn optional_text<'de, D, T>(deserializer: D) -> Result<Option<T>, D::Error>
where
    D: Deserializer<'de>,
    T: std::str::FromStr,
    T::Err: std::fmt::Display,
{
    match Option::<String>::deserialize(deserializer)? {
        None => Ok(None),
        Some(text) if text.is_empty() => Ok(None),
        Some(text) => text.parse().map(Some).map_err(de::Error::custom),
    }
}

#[expect(
    clippy::trivially_copy_pass_by_ref,
    reason = "serde's skip_serializing_if passes the field by reference"
)]
const fn is_false(value: &bool) -> bool {
    !*value
}

#[expect(
    clippy::trivially_copy_pass_by_ref,
    reason = "serde's skip_serializing_if passes the field by reference"
)]
const fn is_zero(value: &i64) -> bool {
    *value == 0
}

fn non_negative(values: &[i64]) -> bool {
    values.iter().all(|value| *value >= 0)
}

/// The bare digest `value` names, or empty when it names none (`storableDigest`).
fn storable_digest(value: &str) -> String {
    let bare = image::digest_of(value);
    if is_digest(bare) {
        bare.to_owned()
    } else {
        String::new()
    }
}

/// `^sha256:[0-9a-f]{64}$`.
fn is_digest(value: &str) -> bool {
    value.strip_prefix("sha256:").is_some_and(|hex| {
        hex.len() == 64
            && hex
                .bytes()
                .all(|byte| byte.is_ascii_digit() || (b'a'..=b'f').contains(&byte))
    })
}

fn optional_digest(value: &str) -> bool {
    value.is_empty() || is_digest(value)
}

/// Empty, or Go's `hostPattern`: dot-separated labels of letters, digits and inner hyphens, or a
/// bracketed IPv6 literal, then an optional port of one to five digits. No scheme, path or
/// userinfo, so a credential can never hide in it.
fn valid_host(value: &str) -> bool {
    if value.is_empty() {
        return true;
    }
    let (host, port) = if let Some(rest) = value.strip_prefix('[') {
        let Some((literal, after)) = rest.split_once(']') else {
            return false;
        };
        let literal_ok = !literal.is_empty()
            && literal
                .bytes()
                .all(|byte| byte.is_ascii_hexdigit() || byte == b':' || byte == b'.');
        if !literal_ok {
            return false;
        }
        (None, after)
    } else {
        match value.find(':') {
            Some(colon) => (Some(&value[..colon]), &value[colon..]),
            None => (Some(value), ""),
        }
    };
    let port_ok = port.is_empty()
        || port.strip_prefix(':').is_some_and(|digits| {
            (1..=5).contains(&digits.len()) && digits.bytes().all(|byte| byte.is_ascii_digit())
        });
    port_ok && host.is_none_or(|name| name.split('.').all(valid_label))
}

/// `[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?`.
fn valid_label(label: &str) -> bool {
    let bytes = label.as_bytes();
    match (bytes.first(), bytes.last()) {
        (Some(first), Some(last)) => {
            first.is_ascii_alphanumeric()
                && last.is_ascii_alphanumeric()
                && bytes
                    .iter()
                    .all(|byte| byte.is_ascii_alphanumeric() || *byte == b'-')
        }
        _ => false,
    }
}
