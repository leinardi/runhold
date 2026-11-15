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

//! The labels Runhold reads: its own `runhold.*` policy labels (`internal/labels`, the catalog
//! in `docs/features/labels.md`), and the names Docker's stack deploy and Compose stamp
//! (`internal/stacklabels`, `internal/composelabels`).
//!
//! Go's `labels.Read` also logs an unrecognized `runhold.release-check` value once per value; a
//! crate without a logger cannot, so [`read`] resolves the policy and [`WarnOnce`] keeps the
//! warn-once rule, for the caller that logs.

use std::collections::{BTreeMap, BTreeSet};
use std::sync::Mutex;

use crate::go_enum::go_string_enum;

/// Opts a resource into Runhold tracking.
pub const KEY_MANAGED: &str = "runhold.managed";
/// The update policy.
pub const KEY_UPDATE: &str = "runhold.update";
/// A named maintenance scope.
pub const KEY_SCOPE: &str = "runhold.scope";
/// Overrides the image reference used for digest comparison.
pub const KEY_DECLARED_IMAGE: &str = "runhold.declared-image";
/// The release-detection strategy.
pub const KEY_RELEASE_CHECK: &str = "runhold.release-check";
/// A logical group for display; Runhold shows and filters by it and never assigns it.
pub const KEY_GROUP: &str = "runhold.group";
/// Blocks prune and remove actions on the resource.
pub const KEY_PRUNE_PROTECT: &str = "runhold.prune.protect";
/// A description, shown verbatim.
pub const KEY_DESCRIPTION: &str = "runhold.description";

/// The canonical true of a boolean label; any other text is false.
const LABEL_TRUE: &str = "true";

/// The `com.docker.stack.*` labels `docker stack deploy` stamps (`internal/stacklabels`).
pub mod stack {
    /// The stack a resource belongs to.
    pub const NAMESPACE: &str = "com.docker.stack.namespace";
    /// The image reference as the stack file wrote it, before the tag was pinned to a digest.
    pub const IMAGE: &str = "com.docker.stack.image";
}

/// The `com.docker.compose.*` labels Docker Compose stamps (`internal/composelabels`).
pub mod compose {
    /// The Compose project.
    pub const PROJECT: &str = "com.docker.compose.project";
    /// The Compose service a container runs.
    pub const SERVICE: &str = "com.docker.compose.service";
    /// A container started by `compose run`.
    pub const ONE_OFF: &str = "com.docker.compose.oneoff";
    /// The hash of the service configuration a container was created from.
    pub const CONFIG_HASH: &str = "com.docker.compose.config-hash";
    /// A container's replica number within its service.
    pub const CONTAINER_NUMBER: &str = "com.docker.compose.container-number";
    /// A network's name within its project.
    pub const NETWORK: &str = "com.docker.compose.network";
    /// A volume's name within its project.
    pub const VOLUME: &str = "com.docker.compose.volume";
}

go_string_enum! {
    /// The values of `runhold.update` (`labels.UpdatePolicy`).
    UpdatePolicy {
        /// Same-reference image digest refresh is allowed.
        DigestRefresh => "digest-refresh",
        /// Status is shown, updates never triggered.
        MonitorOnly => "monitor-only",
        /// Excluded from update and image checks.
        Disabled => "disabled",
        /// No update label; the policy is inferred.
        Unspecified => "",
    }
}

go_string_enum! {
    /// The values of `runhold.release-check` (`labels.ReleaseCheckPolicy`).
    ReleaseCheckPolicy {
        /// Newer releases are found by comparing the repository's tags as semantic versions.
        Semver => "semver",
        /// No release detection; digest checks are unaffected.
        Off => "off",
    }
}

go_string_enum! {
    /// Where a resolved policy came from (`labels.PolicySource`).
    PolicySource {
        /// A `runhold.*` label.
        Label => "label",
        /// The image reference's shape.
        Inferred => "inferred",
        /// A controller-wide config default.
        Config => "config",
        /// The built-in default.
        Default => "default",
    }
}

/// The controller-wide fallbacks when no label is present (`labels.Defaults`); empty values mean
/// the built-in defaults.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Defaults {
    /// The default update policy.
    pub update: UpdatePolicy,
    /// The default release-detection policy; empty is [`ReleaseCheckPolicy::Semver`].
    pub release_check: ReleaseCheckPolicy,
}

/// The resolved label policy of one resource (`labels.Policy`).
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Policy {
    /// `runhold.managed` is exactly `true`.
    pub managed: bool,
    /// The update policy.
    pub update: UpdatePolicy,
    /// Where it came from.
    pub update_source: PolicySource,
    /// The release-detection policy.
    pub release_check: ReleaseCheckPolicy,
    /// Where it came from.
    pub release_check_source: PolicySource,
    /// `runhold.scope`, or empty.
    pub scope: String,
    /// `runhold.declared-image`, or empty.
    pub declared_image: String,
    /// `runhold.prune.protect` is exactly `true`.
    pub prune_protected: bool,
    /// `runhold.group`, verbatim, or empty.
    pub group: String,
    /// `runhold.description`, verbatim, or empty.
    pub description: String,
}

fn label<'labels>(labels: &'labels BTreeMap<String, String>, key: &str) -> &'labels str {
    labels.get(key).map_or("", String::as_str)
}

/// The policy `labels` declare, with `defaults` where they declare none (`labels.Read`).
/// Precedence: explicit label, then config default, then built-in default.
#[must_use]
pub fn read(labels: &BTreeMap<String, String>, defaults: &Defaults) -> Policy {
    let (update, update_source) = match labels.get(KEY_UPDATE) {
        Some(raw) => (UpdatePolicy::from_text(raw), PolicySource::Label),
        None if !defaults.update.is_empty() => (defaults.update.clone(), PolicySource::Config),
        None => (UpdatePolicy::Unspecified, PolicySource::Default),
    };
    let (release_check, release_check_source) = read_release_check(labels, defaults);
    Policy {
        managed: label(labels, KEY_MANAGED) == LABEL_TRUE,
        update,
        update_source,
        release_check,
        release_check_source,
        scope: label(labels, KEY_SCOPE).to_owned(),
        declared_image: label(labels, KEY_DECLARED_IMAGE).to_owned(),
        prune_protected: is_protected(labels),
        group: label(labels, KEY_GROUP).to_owned(),
        description: label(labels, KEY_DESCRIPTION).to_owned(),
    }
}

/// An unrecognized label value falls back to semver, still from the label: the operator asked
/// for release detection and misspelled how, and off would hide releases.
fn read_release_check(
    labels: &BTreeMap<String, String>,
    defaults: &Defaults,
) -> (ReleaseCheckPolicy, PolicySource) {
    if let Some(raw) = labels.get(KEY_RELEASE_CHECK) {
        let policy = match ReleaseCheckPolicy::from_text(raw) {
            known @ (ReleaseCheckPolicy::Semver | ReleaseCheckPolicy::Off) => known,
            ReleaseCheckPolicy::Unknown(_) => ReleaseCheckPolicy::Semver,
        };
        return (policy, PolicySource::Label);
    }
    if !defaults.release_check.is_empty() {
        return (defaults.release_check.clone(), PolicySource::Config);
    }
    (ReleaseCheckPolicy::Semver, PolicySource::Default)
}

/// The `runhold.release-check` value [`read`] did not recognize and read as semver, which the
/// caller warns about (`warnUnknownReleaseCheck`).
#[must_use]
pub fn unrecognized_release_check(labels: &BTreeMap<String, String>) -> Option<&str> {
    labels
        .get(KEY_RELEASE_CHECK)
        .map(String::as_str)
        .filter(|raw| {
            matches!(
                ReleaseCheckPolicy::from_text(raw),
                ReleaseCheckPolicy::Unknown(_)
            )
        })
}

/// How many distinct values [`WarnOnce`] remembers. Label values come from the cluster, so the
/// set is bounded; past the bound it stops warning rather than stops working.
pub const MAX_WARNED_VALUES: usize = 64;

/// The warn-once rule of Go's `warnUnknownReleaseCheck`: each distinct value warns once, up to
/// [`MAX_WARNED_VALUES`] values.
#[derive(Debug, Default)]
pub struct WarnOnce {
    values: Mutex<BTreeSet<String>>,
}

impl WarnOnce {
    /// An empty set.
    #[must_use]
    pub fn new() -> Self {
        Self::default()
    }

    /// Whether `value` should be warned about now: the first time it is seen, while the set has
    /// room.
    pub fn first_sighting(&self, value: &str) -> bool {
        // A poisoned lock means a panic while inserting into a set; the set is still a set.
        let mut values = self
            .values
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner);
        if values.contains(value) || values.len() >= MAX_WARNED_VALUES {
            return false;
        }
        values.insert(value.to_owned());
        true
    }
}

/// Whether the labels mark the resource prune-protected (`labels.IsProtected`).
#[must_use]
pub fn is_protected(labels: &BTreeMap<String, String>) -> bool {
    label(labels, KEY_PRUNE_PROTECT) == LABEL_TRUE
}

/// A stored label blob, a JSON object of string values (`labels.DecodeJSON`). Empty input is
/// `None`; a blob that does not decode cleanly yields what Go's `json.Unmarshal` fills before it
/// gives up: `None` for malformed JSON, every key of an object, a value that is not text read as
/// empty.
#[must_use]
pub fn decode_json(raw: &str) -> Option<BTreeMap<String, String>> {
    decode(raw, Strictness::Loose)
}

/// [`decode_json`] for a nullable column: `NULL` is `None` (`labels.DecodeNullJSON`).
#[must_use]
pub fn decode_null_json(raw: Option<&str>) -> Option<BTreeMap<String, String>> {
    raw.and_then(decode_json)
}

/// [`decode_json`], except that any decode error yields `None` rather than a partial set
/// (`labels.DecodeJSONStrict`).
#[must_use]
pub fn decode_json_strict(raw: &str) -> Option<BTreeMap<String, String>> {
    decode(raw, Strictness::Strict)
}

/// [`decode_json_strict`] for a nullable column (`labels.DecodeNullJSONStrict`).
#[must_use]
pub fn decode_null_json_strict(raw: Option<&str>) -> Option<BTreeMap<String, String>> {
    raw.and_then(decode_json_strict)
}

/// Whether a stored blob marks the resource prune-protected; a blob that does not decode in full
/// carries no protection (`labels.IsProtectedJSON`).
#[must_use]
pub fn is_protected_json(raw: &str) -> bool {
    decode_json_strict(raw).is_some_and(|labels| is_protected(&labels))
}

/// [`is_protected_json`] for a nullable column: `NULL` is unprotected (`labels.IsProtectedNullJSON`).
#[must_use]
pub fn is_protected_null_json(raw: Option<&str>) -> bool {
    raw.is_some_and(is_protected_json)
}

#[derive(Clone, Copy)]
enum Strictness {
    Loose,
    Strict,
}

fn decode(raw: &str, strictness: Strictness) -> Option<BTreeMap<String, String>> {
    if raw.is_empty() {
        return None;
    }
    // Go validates the whole input first, so malformed JSON decodes nothing.
    let decoded: Decoded = serde_json::from_str(raw).ok()?;
    match (decoded, strictness) {
        (Decoded::Labels { labels, .. }, Strictness::Loose)
        | (
            Decoded::Labels {
                labels,
                type_error: false,
            },
            Strictness::Strict,
        ) => Some(labels),
        (Decoded::Labels { .. }, Strictness::Strict) | (Decoded::Nil, _) => None,
    }
}

/// What Go's `json.Unmarshal` into a `map[string]string` leaves.
enum Decoded {
    /// Every key, in input order, the last value winning; a value that is not text reads as
    /// empty and sets `type_error`, which Go returns even when a later duplicate is text.
    Labels {
        labels: BTreeMap<String, String>,
        type_error: bool,
    },
    /// `null`, or any top-level value that is not an object: the map stays nil.
    Nil,
}

impl<'de> serde::Deserialize<'de> for Decoded {
    fn deserialize<D: serde::Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        struct DecodedVisitor;

        impl<'de> serde::de::Visitor<'de> for DecodedVisitor {
            type Value = Decoded;

            fn expecting(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
                formatter.write_str("a JSON value")
            }

            fn visit_map<A: serde::de::MapAccess<'de>>(
                self,
                mut map: A,
            ) -> Result<Decoded, A::Error> {
                let mut labels = BTreeMap::new();
                let mut type_error = false;
                while let Some((key, value)) = map.next_entry::<String, serde_json::Value>()? {
                    let text = match value {
                        serde_json::Value::String(text) => text,
                        // Go ignores a null for a string: the entry is empty, with no error.
                        serde_json::Value::Null => String::new(),
                        serde_json::Value::Bool(_)
                        | serde_json::Value::Number(_)
                        | serde_json::Value::Array(_)
                        | serde_json::Value::Object(_) => {
                            type_error = true;
                            String::new()
                        }
                    };
                    labels.insert(key, text);
                }
                Ok(Decoded::Labels { labels, type_error })
            }

            fn visit_seq<A: serde::de::SeqAccess<'de>>(
                self,
                mut seq: A,
            ) -> Result<Decoded, A::Error> {
                while seq.next_element::<serde::de::IgnoredAny>()?.is_some() {}
                Ok(Decoded::Nil)
            }

            fn visit_unit<E: serde::de::Error>(self) -> Result<Decoded, E> {
                Ok(Decoded::Nil)
            }

            fn visit_bool<E: serde::de::Error>(self, _: bool) -> Result<Decoded, E> {
                Ok(Decoded::Nil)
            }

            fn visit_str<E: serde::de::Error>(self, _: &str) -> Result<Decoded, E> {
                Ok(Decoded::Nil)
            }

            fn visit_i64<E: serde::de::Error>(self, _: i64) -> Result<Decoded, E> {
                Ok(Decoded::Nil)
            }

            fn visit_u64<E: serde::de::Error>(self, _: u64) -> Result<Decoded, E> {
                Ok(Decoded::Nil)
            }

            fn visit_f64<E: serde::de::Error>(self, _: f64) -> Result<Decoded, E> {
                Ok(Decoded::Nil)
            }
        }

        deserializer.deserialize_any(DecodedVisitor)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn labels(pairs: &[(&str, &str)]) -> BTreeMap<String, String> {
        pairs
            .iter()
            .map(|(key, value)| ((*key).to_owned(), (*value).to_owned()))
            .collect()
    }

    /// Go: `TestRead_UpdatePolicy`
    #[test]
    fn read_update_policy() {
        struct Case {
            name: &'static str,
            labels: BTreeMap<String, String>,
            defaults: Defaults,
            update: UpdatePolicy,
            source: PolicySource,
            managed: bool,
            protect: bool,
        }
        let case = |name, labels, defaults, update, source| Case {
            name,
            labels,
            defaults,
            update,
            source,
            managed: false,
            protect: false,
        };
        let digest_default = Defaults {
            update: UpdatePolicy::DigestRefresh,
            ..Defaults::default()
        };
        let cases = [
            Case {
                managed: true,
                ..case(
                    "explicit digest-refresh label",
                    labels(&[(KEY_MANAGED, "true"), (KEY_UPDATE, "digest-refresh")]),
                    Defaults::default(),
                    UpdatePolicy::DigestRefresh,
                    PolicySource::Label,
                )
            },
            case(
                "explicit monitor-only label",
                labels(&[(KEY_UPDATE, "monitor-only")]),
                Defaults::default(),
                UpdatePolicy::MonitorOnly,
                PolicySource::Label,
            ),
            case(
                "explicit disabled label",
                labels(&[(KEY_UPDATE, "disabled")]),
                Defaults::default(),
                UpdatePolicy::Disabled,
                PolicySource::Label,
            ),
            case(
                "no label, config default digest-refresh",
                labels(&[]),
                digest_default.clone(),
                UpdatePolicy::DigestRefresh,
                PolicySource::Config,
            ),
            case(
                "no label, no config default",
                labels(&[]),
                Defaults::default(),
                UpdatePolicy::Unspecified,
                PolicySource::Default,
            ),
            Case {
                protect: true,
                ..case(
                    "prune-protect label",
                    labels(&[(KEY_PRUNE_PROTECT, "true"), (KEY_UPDATE, "monitor-only")]),
                    Defaults::default(),
                    UpdatePolicy::MonitorOnly,
                    PolicySource::Label,
                )
            },
            case(
                "label beats config default",
                labels(&[(KEY_UPDATE, "monitor-only")]),
                digest_default,
                UpdatePolicy::MonitorOnly,
                PolicySource::Label,
            ),
        ];
        for case in cases {
            let policy = read(&case.labels, &case.defaults);
            assert_eq!(policy.update, case.update, "{}", case.name);
            assert_eq!(policy.update_source, case.source, "{}", case.name);
            assert_eq!(policy.managed, case.managed, "{}", case.name);
            assert_eq!(policy.prune_protected, case.protect, "{}", case.name);
        }
    }

    /// Go: `TestRead_OptionalFields`
    #[test]
    fn read_optional_fields() {
        let policy = read(
            &labels(&[
                (KEY_SCOPE, "core"),
                (KEY_DECLARED_IMAGE, "ghcr.io/myorg/app:3"),
                (KEY_UPDATE, "digest-refresh"),
                (KEY_GROUP, "edge"),
                (KEY_DESCRIPTION, "Internal reverse proxy"),
            ]),
            &Defaults::default(),
        );
        assert_eq!(policy.scope, "core");
        assert_eq!(policy.declared_image, "ghcr.io/myorg/app:3");
        assert_eq!(policy.group, "edge");
        assert_eq!(policy.description, "Internal reverse proxy");
    }

    /// Go: `TestRead_GroupAndDescriptionAreVerbatim`
    #[test]
    fn read_group_and_description_are_verbatim() {
        let policy = read(
            &labels(&[
                (KEY_GROUP, "  Edge / DMZ  "),
                (KEY_DESCRIPTION, "multi\nline"),
            ]),
            &Defaults::default(),
        );
        assert_eq!(policy.group, "  Edge / DMZ  ");
        assert_eq!(policy.description, "multi\nline");
        let absent = read(&labels(&[]), &Defaults::default());
        assert!(absent.group.is_empty());
        assert!(absent.description.is_empty());
    }

    /// Go: `TestIsProtected`
    #[test]
    fn is_protected_reads_only_true() {
        assert!(is_protected(&labels(&[(KEY_PRUNE_PROTECT, "true")])));
        assert!(!is_protected(&labels(&[(KEY_PRUNE_PROTECT, "false")])));
        assert!(!is_protected(&labels(&[])));
    }

    /// Go: `TestRead_ReleaseCheckPolicy`
    #[test]
    fn read_release_check_policy() {
        let off = Defaults {
            release_check: ReleaseCheckPolicy::Off,
            ..Defaults::default()
        };
        let cases = [
            (
                "built-in default",
                labels(&[]),
                Defaults::default(),
                ReleaseCheckPolicy::Semver,
                PolicySource::Default,
            ),
            (
                "config default",
                labels(&[]),
                off.clone(),
                ReleaseCheckPolicy::Off,
                PolicySource::Config,
            ),
            (
                "label wins",
                labels(&[(KEY_RELEASE_CHECK, "semver")]),
                off.clone(),
                ReleaseCheckPolicy::Semver,
                PolicySource::Label,
            ),
            (
                "off via label",
                labels(&[(KEY_RELEASE_CHECK, "off")]),
                Defaults::default(),
                ReleaseCheckPolicy::Off,
                PolicySource::Label,
            ),
            (
                "unrecognized falls back to semver",
                labels(&[(KEY_RELEASE_CHECK, "latest-tag")]),
                off,
                ReleaseCheckPolicy::Semver,
                PolicySource::Label,
            ),
            (
                "empty value is unrecognized",
                labels(&[(KEY_RELEASE_CHECK, "")]),
                Defaults::default(),
                ReleaseCheckPolicy::Semver,
                PolicySource::Label,
            ),
        ];
        for (name, labels, defaults, want, source) in cases {
            let policy = read(&labels, &defaults);
            assert_eq!(policy.release_check, want, "{name}");
            assert_eq!(policy.release_check_source, source, "{name}");
        }
    }

    /// Go: `TestRead_ReleaseCheckIsIndependentOfUpdate`
    #[test]
    fn read_release_check_is_independent_of_update() {
        let policy = read(&labels(&[(KEY_UPDATE, "disabled")]), &Defaults::default());
        assert_eq!(policy.update, UpdatePolicy::Disabled);
        assert_eq!(policy.release_check, ReleaseCheckPolicy::Semver);
        assert_eq!(policy.release_check_source, PolicySource::Default);
        let monitor = read(
            &labels(&[(KEY_UPDATE, "monitor-only")]),
            &Defaults::default(),
        );
        assert_eq!(monitor.release_check, ReleaseCheckPolicy::Semver);
    }

    /// Go: `TestRead_UnknownReleaseCheckWarnsOnce`. The warning itself is the caller's; what
    /// moves here is which values it is due for.
    #[test]
    fn read_unknown_release_check_warns_once() {
        let warned = WarnOnce::new();
        let typo = labels(&[(KEY_RELEASE_CHECK, "warn-once-probe-a")]);
        let value = unrecognized_release_check(&typo).unwrap();
        assert!(warned.first_sighting(value), "the first sighting warns");
        assert!(
            !warned.first_sighting(value),
            "the same bad value warns once"
        );
        let second = labels(&[(KEY_RELEASE_CHECK, "warn-once-probe-b")]);
        assert!(warned.first_sighting(unrecognized_release_check(&second).unwrap()));
        assert_eq!(
            unrecognized_release_check(&labels(&[(KEY_RELEASE_CHECK, "off")])),
            None,
            "a recognized value never warns"
        );
        for index in 0..MAX_WARNED_VALUES {
            let _ = warned.first_sighting(&format!("filler-{index}"));
        }
        assert!(
            !warned.first_sighting("past-the-bound"),
            "past the bound nothing warns"
        );
    }

    /// A name, an input, and what the lenient and the strict decoder read from it.
    type Case<'case> = (
        &'case str,
        &'case str,
        Option<BTreeMap<String, String>>,
        Option<BTreeMap<String, String>>,
    );

    /// Go: `TestDecodeJSON`
    #[test]
    fn decode_json_cases() {
        let cases: [Case<'_>; 6] = [
            ("empty", "", None, None),
            ("null", "null", None, None),
            ("empty object", "{}", Some(labels(&[])), Some(labels(&[]))),
            (
                "object",
                r#"{"a":"1"}"#,
                Some(labels(&[("a", "1")])),
                Some(labels(&[("a", "1")])),
            ),
            ("malformed", r#"{"a":"#, None, None),
            (
                "non-string value",
                r#"{"a":1,"b":"2"}"#,
                Some(labels(&[("a", ""), ("b", "2")])),
                None,
            ),
        ];
        for (name, raw, loose, strict) in cases {
            assert_eq!(decode_json(raw), loose, "{name}");
            assert_eq!(decode_json_strict(raw), strict, "{name}");
            assert_eq!(decode_null_json(Some(raw)), loose, "{name}");
            assert_eq!(decode_null_json_strict(Some(raw)), strict, "{name}");
        }
    }

    /// Go: `TestDecodeNullJSON_NullYieldsNil`
    #[test]
    fn decode_null_json_null_yields_nil() {
        assert_eq!(decode_null_json(None), None);
        assert_eq!(decode_null_json_strict(None), None);
    }

    /// Go: `TestIsProtectedJSON`
    #[test]
    fn is_protected_json_cases() {
        let cases = [
            ("empty", "", false),
            ("null", "null", false),
            ("no labels", "{}", false),
            ("other labels", r#"{"com.example":"1"}"#, false),
            ("protected", r#"{"runhold.prune.protect":"true"}"#, true),
            (
                "explicitly not protected",
                r#"{"runhold.prune.protect":"false"}"#,
                false,
            ),
            (
                "not the canonical true",
                r#"{"runhold.prune.protect":"True"}"#,
                false,
            ),
            ("malformed", r#"{"runhold.prune.protect":"true""#, false),
            (
                "alongside a non-string value",
                r#"{"runhold.prune.protect":"true","replicas":3}"#,
                false,
            ),
        ];
        for (name, raw, want) in cases {
            assert_eq!(is_protected_json(raw), want, "{name}");
            assert_eq!(is_protected_null_json(Some(raw)), want, "{name}");
        }
    }

    /// Go: `TestIsProtectedNullJSON_NullIsUnprotected`
    #[test]
    fn is_protected_null_json_null_is_unprotected() {
        assert!(!is_protected_null_json(None));
    }
}
