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

//! What the agent may hand the Compose CLI when `--pull always` needs a registry credential, and
//! whether it holds one for a given registry (`internal/composeauth`).
//!
//! The credential is the operator's and stays where the operator put it: the controller's
//! registry credentials never cross the wire, and nothing here copies a secret to a second file.
//! The operator's `DOCKER_CONFIG` directory is validated, then handed to the child as it is.
//!
//! That is safe only because the file is read as data first. The Docker CLI treats a mounted
//! `config.json` as instructions: `cliPluginsExtraDirs` redirects plugin resolution,
//! `credHelpers` and `credsStore` name executables, and `proxies` injects environment into
//! recreated containers, a spec change wearing a digest refresh's clothes. So this allowlists: a
//! top-level `auths` map whose entries carry only inline-auth fields. Any other key refuses the
//! whole config, and with it every project on the agent, since the same file serves every
//! invocation. Credential helpers are not supported: a registry that needs one is reported as
//! having no credential rather than anything being run.
//!
//! No credential value is kept, logged or quoted: an entry's material fields are looked at only
//! to see whether they hold a non-empty string, and a refusal names keys, never values or the
//! JSON parser's view of the offending byte.

mod json;

use std::collections::BTreeSet;
use std::fs;
use std::io::ErrorKind;

use runhold_protocol::go_text;
use runhold_protocol::registry::hostnorm;

use self::json::Members;

/// The file the Docker CLI reads inside a `DOCKER_CONFIG` directory.
pub const CONFIG_FILE_NAME: &str = "config.json";

/// The bound on the advertised host set, mirroring the controller's own cap. The set the agent
/// decides with is not capped: a truncation is about what fits in a report.
pub const MAX_HOSTS: usize = 64;

/// The bound on an operator-controlled key quoted back in a refusal, which travels into a
/// capability report, the database and the API.
const MAX_NAMED_BYTES: usize = 64;

/// How many unexpected keys a refusal names before it counts the rest.
const MAX_NAMED: usize = 8;

/// The only key a config may carry: everything else in a Docker config is behavior-bearing or
/// unclassified.
const ALLOWED_TOP_LEVEL_KEY: &str = "auths";

/// The fields Docker itself writes into an `auths` entry; restricting entries too keeps an
/// unrecognized field from riding along in the one place operator input is accepted.
const ALLOWED_ENTRY_FIELDS: [&str; 7] = [
    "auth",
    "username",
    "password",
    "email",
    "serveraddress",
    "identitytoken",
    "registrytoken",
];

/// The fields that make an entry an actual credential, in the order Go checks them. An entry
/// with only an email or a server address is a placeholder, typically for a helper's secret.
const MATERIAL_FIELDS: [&str; 5] = [
    "auth",
    "username",
    "password",
    "identitytoken",
    "registrytoken",
];

/// A Docker config this agent will not hand to the Compose CLI (Go's `ErrRefused`).
///
/// A decision, not a transient failure: it says the same thing until the operator changes the
/// file.
#[derive(Clone, Debug, PartialEq, Eq, thiserror::Error)]
#[error("docker config refused: {reason}")]
pub struct Refusal {
    reason: String,
}

impl Refusal {
    fn new(reason: impl Into<String>) -> Self {
        Self {
            reason: reason.into(),
        }
    }

    /// Why, without the `docker config refused: ` prefix.
    #[must_use]
    pub fn reason(&self) -> &str {
        &self.reason
    }
}

/// Why [`Config::permit`] refused a pull.
#[derive(Clone, Debug, PartialEq, Eq, thiserror::Error)]
pub enum PermitError {
    /// The registry host cannot be matched to a credential at all (Go's `ErrRefused`).
    #[error(transparent)]
    Refused(#[from] Refusal),
    /// The agent holds no usable inline credential for this normalized registry host (Go's
    /// `ErrNoCredential`): a fact about one image's registry, so it belongs to a workload, never
    /// to a project's capability.
    #[error("no registry credential: the agent holds no registry credential for {0}")]
    NoCredential(String),
}

/// What the controller found when it last resolved an image, which [`Config::permit`] trusts
/// rather than re-deriving.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Resolution {
    /// A controller-side registry check resolved the image without credentials: requiring one
    /// anyway would block Compose refresh for every public image.
    Anonymous,
    /// No anonymous resolution is on record, so the pull needs a credential.
    NotAnonymous,
}

impl Resolution {
    /// The resolution a wire binding's `anonymously_resolved` flag records.
    #[must_use]
    pub const fn from_anonymously_resolved(anonymously_resolved: bool) -> Self {
        if anonymously_resolved {
            Self::Anonymous
        } else {
            Self::NotAnonymous
        }
    }
}

/// A validated Docker config directory: where it is and which registries it authenticates to.
///
/// It holds no secret material by construction: entries are inspected for the presence of inline
/// material, and no value is ever copied out of the file's bytes.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Config {
    dir: String,
    hosts: Vec<String>,
    incomplete: Option<String>,
    /// The uncapped set the agent decides with: a report cap must not refuse a pull.
    held: BTreeSet<String>,
}

impl Config {
    /// Validates the operator's Docker config directory and reports what it authenticates to
    /// (`composeauth.Load`). An empty `dir` means no config, a complete answer with no
    /// credentials, as does a directory without a `config.json`.
    ///
    /// The file is read synchronously, as Go does; it is one small file per report.
    ///
    /// # Errors
    ///
    /// A [`Refusal`] when `config.json` exists and cannot be read, is not JSON `encoding/json`
    /// accepts, or carries anything but inline `auths` entries: the same file would be handed to
    /// every Compose invocation this agent makes.
    pub fn load(dir: &str) -> Result<Self, Refusal> {
        let mut config = Self {
            dir: dir.to_owned(),
            hosts: Vec::new(),
            incomplete: None,
            held: BTreeSet::new(),
        };
        if dir.is_empty() {
            return Ok(config);
        }
        // filepath.Join cleans, and the cleaned path is both what is read and what a refusal names.
        let path = clean(&format!("{dir}/{CONFIG_FILE_NAME}"));
        let data = match fs::read(&path) {
            Ok(data) => data,
            Err(error) if error.kind() == ErrorKind::NotFound => return Ok(config),
            Err(_) => return Err(Refusal::new(format!("{path} could not be read"))),
        };
        let entries = parse_auths(&data, &path)?;
        config.collect(&entries, &path)?;
        Ok(config)
    }

    /// The directory to hand the child as `DOCKER_CONFIG`; empty when the agent has none.
    #[must_use]
    pub fn dir(&self) -> &str {
        &self.dir
    }

    /// The normalized registry hosts the agent holds an inline credential for, sorted and capped
    /// at [`MAX_HOSTS`] for reporting.
    #[must_use]
    pub fn hosts(&self) -> &[String] {
        &self.hosts
    }

    /// Whether [`Config::hosts`] enumerates everything the agent holds. An incomplete set can
    /// only understate: it may prove a credential present, never absent.
    #[must_use]
    pub fn is_complete(&self) -> bool {
        self.incomplete.is_none()
    }

    /// Why the set is incomplete; `None` when it is complete.
    #[must_use]
    pub fn incomplete_reason(&self) -> Option<&str> {
        self.incomplete.as_deref()
    }

    /// Whether a pull for one image may proceed with what this agent holds (`Config.Permit`).
    ///
    /// # Errors
    ///
    /// [`PermitError::Refused`] when the host is blank (it would normalize to Docker Hub, a
    /// registry the caller never asked about) or is not a registry host;
    /// [`PermitError::NoCredential`] when the agent holds nothing for it.
    pub fn permit(&self, registry_host: &str, resolution: Resolution) -> Result<(), PermitError> {
        match resolution {
            Resolution::Anonymous => return Ok(()),
            Resolution::NotAnonymous => {}
        }
        if registry_host.trim().is_empty() {
            return Err(Refusal::new(
                "the image's registry host is blank, so no credential can be matched to it",
            )
            .into());
        }
        let normalized = hostnorm::normalize(registry_host).map_err(|_| {
            Refusal::new(format!(
                "{} is not a registry host",
                go_text::quote(&safe_name(registry_host))
            ))
        })?;
        if self.held.contains(&normalized) {
            return Ok(());
        }
        Err(PermitError::NoCredential(normalized))
    }

    /// Whether the agent holds an inline credential for a registry, decided against the uncapped
    /// set rather than the reported one (`Config.Holds`).
    #[must_use]
    pub fn holds(&self, registry_host: &str) -> bool {
        if registry_host.trim().is_empty() {
            return false;
        }
        hostnorm::normalize(registry_host).is_ok_and(|normalized| self.held.contains(&normalized))
    }

    /// Validates every entry and records the registries the agent can authenticate to.
    fn collect(&mut self, entries: &Members<'_>, path: &str) -> Result<(), Refusal> {
        let mut hosts = Vec::with_capacity(entries.len());
        let mut normalizable = true;
        // Members are sorted by key, as Go's sortedKeys orders them.
        for (host, raw) in entries {
            let entry = json::object(raw).unwrap_or_default();
            if !usable_entry(&entry, host, path)? {
                continue;
            }
            // Folded before the cap, so three spellings of Docker Hub take one slot. A blank key
            // normalizes to Docker Hub, which is wrong for an advertised credential: it would
            // claim a Hub credential nobody configured.
            let normalized = match hostnorm::normalize(host) {
                Ok(normalized) if !host.trim().is_empty() => normalized,
                Ok(_) | Err(_) => {
                    normalizable = false;
                    continue;
                }
            };
            if self.held.insert(normalized.clone()) {
                hosts.push(normalized);
            }
        }
        hosts.sort();
        if !normalizable {
            self.mark_incomplete("the agent's Docker config names a registry that is not a host");
        }
        if hosts.len() > MAX_HOSTS {
            hosts.truncate(MAX_HOSTS);
            self.mark_incomplete(&format!(
                "the agent holds credentials for more than {MAX_HOSTS} registries"
            ));
        }
        self.hosts = hosts;
        Ok(())
    }

    /// Keeps the first reason and notes that others followed, rather than one string per problem.
    fn mark_incomplete(&mut self, reason: &str) {
        const MORE: &str = " (and more)";
        match &mut self.incomplete {
            None => self.incomplete = Some(reason.to_owned()),
            Some(existing) if existing.ends_with(MORE) => {}
            Some(existing) => existing.push_str(MORE),
        }
    }
}

/// Validates the file's shape and returns its `auths` entries, each still raw.
///
/// A parse failure is never quoted back: a JSON error names the offending byte, and that byte is
/// part of a file that holds credentials.
fn parse_auths<'data>(data: &'data [u8], path: &str) -> Result<Members<'data>, Refusal> {
    let not_an_object = || Refusal::new(format!("{path} is not a JSON object"));
    if !json::valid(data) {
        return Err(not_an_object());
    }
    let top = json::object(data).ok_or_else(not_an_object)?;
    let mut rejected: Vec<String> = top
        .keys()
        .filter(|key| *key != ALLOWED_TOP_LEVEL_KEY)
        .map(|key| safe_name(key))
        .collect();
    if !rejected.is_empty() {
        rejected.sort();
        return Err(Refusal::new(format!(
            "{path} carries {}, and only {} is accepted: Runhold hands this file to the Compose \
             CLI unchanged, and every other key is either behavior-bearing or unclassified",
            bounded_names(rejected).join(", "),
            go_text::quote(ALLOWED_TOP_LEVEL_KEY),
        )));
    }
    let Some(raw) = top.get(ALLOWED_TOP_LEVEL_KEY) else {
        // A config that declares no credentials at all: accepted, and the agent holds none.
        return Ok(Members::new());
    };
    json::object_of_objects(raw).ok_or_else(|| {
        Refusal::new(format!(
            "{path} does not map {} to registry entries",
            go_text::quote(ALLOWED_TOP_LEVEL_KEY)
        ))
    })
}

/// Validates one `auths` entry and reports whether it carries inline material.
fn usable_entry(entry: &Members<'_>, host: &str, path: &str) -> Result<bool, Refusal> {
    let mut rejected: Vec<String> = entry
        .keys()
        .filter(|field| !ALLOWED_ENTRY_FIELDS.contains(&field.as_str()))
        .map(|field| safe_name(field))
        .collect();
    if !rejected.is_empty() {
        rejected.sort();
        return Err(Refusal::new(format!(
            "the {} entry in {path} carries {}, which is not an inline-auth field",
            go_text::quote(&safe_name(host)),
            bounded_names(rejected).join(", "),
        )));
    }
    for field in MATERIAL_FIELDS {
        let Some(raw) = entry.get(field) else {
            continue;
        };
        match json::non_empty_string(raw) {
            Some(true) => return Ok(true),
            Some(false) => {}
            None => {
                return Err(Refusal::new(format!(
                    "the {} entry in {path} has a {} that is not a string",
                    go_text::quote(&safe_name(host)),
                    go_text::quote(field),
                )));
            }
        }
    }
    Ok(false)
}

/// Keeps a refusal readable when a config carries many unexpected keys at once.
fn bounded_names(mut names: Vec<String>) -> Vec<String> {
    if names.len() > MAX_NAMED {
        let more = names.len() - MAX_NAMED;
        names.truncate(MAX_NAMED);
        names.push(format!("and {more} more"));
    }
    names
}

/// An operator-controlled key quoted back with no control character and no unbounded length:
/// every character `unicode.IsPrint` refuses becomes `?`, and past [`MAX_NAMED_BYTES`] it is cut
/// at a character boundary and ends in `…`.
fn safe_name(name: &str) -> String {
    let cleaned: String = name
        .chars()
        .map(|character| {
            if go_text::is_print(character) {
                character
            } else {
                '?'
            }
        })
        .collect();
    if cleaned.len() <= MAX_NAMED_BYTES {
        return cleaned;
    }
    let mut cut = MAX_NAMED_BYTES;
    while cut > 0 && !cleaned.is_char_boundary(cut) {
        cut -= 1;
    }
    format!("{}…", cleaned.get(..cut).unwrap_or_default())
}

/// Go's `filepath.Clean` on Unix: the shortest lexically equivalent path, `.` and `..` elements
/// resolved and repeated slashes folded, never touching the file system.
fn clean(path: &str) -> String {
    if path.is_empty() {
        return ".".to_owned();
    }
    let rooted = path.starts_with('/');
    let bytes = path.as_bytes();
    let mut out: Vec<u8> = Vec::with_capacity(bytes.len());
    let mut read = 0;
    // Where a `..` can no longer backtrack.
    let mut dotdot = 0;
    if rooted {
        out.push(b'/');
        read = 1;
        dotdot = 1;
    }
    let ends_element = |at: usize| bytes.get(at).is_none_or(|&byte| byte == b'/');
    while let Some(&byte) = bytes.get(read) {
        // An empty element or a `.` element.
        if byte == b'/' || (byte == b'.' && ends_element(read + 1)) {
            read += 1;
        } else if byte == b'.' && bytes.get(read + 1) == Some(&b'.') && ends_element(read + 2) {
            read += 2;
            if out.len() > dotdot {
                let mut write = out.len() - 1;
                while write > dotdot && out.get(write) != Some(&b'/') {
                    write -= 1;
                }
                out.truncate(write);
            } else if !rooted {
                if !out.is_empty() {
                    out.push(b'/');
                }
                out.extend_from_slice(b"..");
                dotdot = out.len();
            }
        } else {
            if (rooted && out.len() != 1) || (!rooted && !out.is_empty()) {
                out.push(b'/');
            }
            while let Some(&element_byte) = bytes.get(read).filter(|&&next| next != b'/') {
                out.push(element_byte);
                read += 1;
            }
        }
    }
    if out.is_empty() {
        return ".".to_owned();
    }
    // Only whole elements between ASCII slashes were copied, so the bytes are still UTF-8.
    String::from_utf8(out).unwrap_or_default()
}

#[cfg(test)]
mod tests;
