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

//! The read-only Compose invocations the preflight runs (Go's `cli.go`): `config --services`,
//! `--networks`, `--volumes` and `--hash <service>`, and the argv prefix every invocation shares.
//!
//! All four emit bare name lists or one hash, measured against the pinned plugin. A full `config`
//! or `config --format json` renders the project, resolving every environment value and
//! file-backed secret it references, and none of that is Runhold's to read.

use runhold_docker::CallContext;

use super::preflight::Options;
use super::refusal::{Error, Reason, quoted, refuse};
use crate::compose::decl::{MAX_NAME_BYTES, MAX_NETWORK_KEYS, MAX_SERVICES, MAX_VOLUME_KEYS};
use crate::compose::probe::ProbeError;
use crate::compose::probe::go_bytes::{fields, text, trim_space};
use crate::compose::scan::gofs;
use crate::config::ComposeProject;

/// The name lists the preflight asks Compose for.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub(super) enum NameList {
    Services,
    Networks,
    Volumes,
}

impl NameList {
    /// The `config` flag that lists it.
    const fn flag(self) -> &'static str {
        match self {
            Self::Services => "--services",
            Self::Networks => "--networks",
            Self::Volumes => "--volumes",
        }
    }

    /// How many entries one list may hold (`nameLimit`): the declaration contract's own bound per
    /// kind, because these are the lists the declaration publisher transports, and a preflight
    /// that accepted a project the publisher refuses would offer a refresh for a project the rest
    /// of Runhold cannot describe.
    const fn limit(self) -> usize {
        match self {
            Self::Services => MAX_SERVICES,
            Self::Volumes => MAX_VOLUME_KEYS,
            Self::Networks => MAX_NETWORK_KEYS,
        }
    }
}

/// The argv prefix every invocation shares (`projectArgs`), followed by `tail`.
///
/// Every file path is made absolute. The configuration stores them relative to `working_dir`, but
/// Compose resolves `--file` and `--env-file` against the process's working directory
/// (`--project-directory` only rebases the paths inside the model), and the agent's own is not the
/// project's: a relative `--file compose.yaml` would read `/compose.yaml`.
///
/// The configured profiles are used, unlike the declaration publisher's all-profiles enumeration:
/// this answers "what will `up` see when it runs", and `up` runs with exactly these profiles.
pub(super) fn project_args(project: &ComposeProject, tail: &[&str]) -> Vec<String> {
    let working_dir = working_dir(project);
    let mut argv = vec![
        "--project-name".to_owned(),
        project.project_name.clone(),
        "--project-directory".to_owned(),
        working_dir.clone(),
    ];
    for file in &project.config_files {
        argv.push("--file".to_owned());
        argv.push(gofs::join(&working_dir, file));
    }
    for env_file in &project.env_files {
        argv.push("--env-file".to_owned());
        argv.push(gofs::join(&working_dir, env_file));
    }
    for profile in &project.profiles {
        argv.push("--profile".to_owned());
        argv.push(profile.clone());
    }
    argv.extend(tail.iter().map(|word| (*word).to_owned()));
    argv
}

/// The project's working directory as the text Go holds; the configuration is read as UTF-8, so
/// nothing is lost.
pub(super) fn working_dir(project: &ComposeProject) -> String {
    project.working_dir.to_string_lossy().into_owned()
}

/// Whether a failed invocation says something about the caller rather than about Compose
/// (`interrupted`).
///
/// A [`Reason`] is permanent, so an agent shutting down or an operation whose deadline expired
/// must not be recorded as a verdict on the project. The context is consulted as well as the
/// error, because a child killed by cancellation reports an exit status rather than a context
/// error of its own.
fn interrupted(cx: &CallContext, error: &ProbeError) -> bool {
    cx.err().is_some() || error.context_error().is_some()
}

/// Runs one invocation through the options' runner.
async fn run(
    cx: &CallContext,
    opts: &Options,
    plugin: &str,
    tail: &[&str],
) -> Result<Vec<u8>, ProbeError> {
    let words = project_args(&opts.project, tail);
    let words: Vec<&str> = words.iter().map(String::as_str).collect();
    opts.runner.run(cx, plugin, &words).await
}

/// Runs one name-list subcommand and returns what it listed, sorted and unique (`listNames`).
///
/// A failure is never an empty list. An empty list is a real answer ("this project declares no
/// volumes"), and standing in for "the invocation did not answer" would turn a lost process into
/// a gate that passes because it found nothing to check.
pub(super) async fn list_names(
    cx: &CallContext,
    opts: &Options,
    plugin: &str,
    list: NameList,
) -> Result<Vec<String>, Error> {
    let flag = list.flag();
    let out = match run(cx, opts, plugin, &["config", flag]).await {
        Ok(out) => out,
        Err(error) if interrupted(cx, &error) => {
            return Err(Error::Failed(format!("compose config {flag}: {error}")));
        }
        Err(_) => {
            return Err(refuse(
                Reason::CliFailed,
                format!(
                    "`compose config {flag}` did not answer for project {}",
                    quoted(&opts.project.project_name)
                ),
            )
            .into());
        }
    };
    let limit = list.limit();
    let mut names = Vec::new();
    for line in out.split(|&byte| byte == b'\n') {
        let name = trim_space(line);
        if name.is_empty() {
            continue;
        }
        if name.len() > MAX_NAME_BYTES {
            return Err(refuse(
                Reason::CliFailed,
                format!(
                    "`compose config {flag}` listed a name past the length this contract allows"
                ),
            )
            .into());
        }
        names.push(text(name));
        if names.len() > limit {
            return Err(refuse(
                Reason::CliFailed,
                format!("`compose config {flag}` listed more than {limit} entries"),
            )
            .into());
        }
    }
    Ok(sorted_unique(names))
}

/// Whether `value` looks like a Compose service hash: a bare sha256 in lowercase hex
/// (`configHashPattern`).
///
/// Validated rather than trusted, because this value crosses out of the CLI's output into
/// comparisons, logs and an audit record. Anything else is no answer at all, never compared
/// against a container label and reported as drift.
fn is_config_hash(value: &[u8]) -> bool {
    value.len() == 64
        && value
            .iter()
            .all(|byte| byte.is_ascii_digit() || (b'a'..=b'f').contains(byte))
}

/// Runs `config --hash <service>` and returns the hash it reported (`configHash`).
///
/// The output is `<service> <hash>`, one line per service, and the service is named explicitly so
/// there is exactly one. Anything else is no answer, not a mismatch: reporting it as drift would
/// blame the operator's file for the CLI's behavior.
pub(super) async fn config_hash(
    cx: &CallContext,
    opts: &Options,
    plugin: &str,
    service: &str,
) -> Result<String, Error> {
    let out = match run(cx, opts, plugin, &["config", "--hash", service]).await {
        Ok(out) => out,
        Err(error) if interrupted(cx, &error) => {
            return Err(Error::Failed(format!("compose config --hash: {error}")));
        }
        Err(_) => {
            return Err(refuse(
                Reason::CliFailed,
                format!(
                    "`compose config --hash` did not answer for service {}",
                    quoted(service)
                ),
            )
            .into());
        }
    };
    let lines: Vec<&[u8]> = out
        .split(|&byte| byte == b'\n')
        .map(trim_space)
        .filter(|line| !line.is_empty())
        .collect();
    let [line] = lines.as_slice() else {
        return Err(refuse(
            Reason::CliFailed,
            format!(
                "`compose config --hash` did not report exactly one hash for service {}",
                quoted(service)
            ),
        )
        .into());
    };
    let words = fields(line);
    let [name, hash] = words.as_slice() else {
        return Err(no_hash_for(service));
    };
    if *name != service.as_bytes() {
        return Err(no_hash_for(service));
    }
    if !is_config_hash(hash) {
        return Err(refuse(
            Reason::CliFailed,
            format!(
                "`compose config --hash` reported a value for {} that is not a config hash",
                quoted(service)
            ),
        )
        .into());
    }
    Ok(text(hash))
}

fn no_hash_for(service: &str) -> Error {
    refuse(
        Reason::CliFailed,
        format!(
            "`compose config --hash` did not report a hash for service {}",
            quoted(service)
        ),
    )
    .into()
}

/// The shape every derived name list leaves in (`sortedUnique`): trimmed, without blanks or
/// duplicates, sorted by bytes.
pub(super) fn sorted_unique(values: Vec<String>) -> Vec<String> {
    let mut result: Vec<String> = values
        .into_iter()
        .filter_map(|value| {
            let trimmed = value.trim();
            (!trimmed.is_empty()).then(|| trimmed.to_owned())
        })
        .collect();
    result.sort_unstable();
    result.dedup();
    result
}
