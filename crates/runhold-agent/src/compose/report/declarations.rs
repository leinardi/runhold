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

//! What every configured project declares (`Declarations`): its services, network keys and
//! volume keys, as one whole set, enumerated through the Compose CLI's name lists and reused while
//! the files they depend on are unchanged.

use std::collections::HashSet;

use jiff::{SignedDuration, Timestamp};
use runhold_docker::CallContext;
use runhold_protocol::go_json::GoTime;
use runhold_protocol::go_text::quote;
use runhold_protocol::wire::{
    COMPOSE_PROJECTS_SNAPSHOT_VERSION, ComposeProjectDeclarations, ComposeProjectsSnapshot,
};

use super::stamp::{FileStamp, stamp_of};
use super::{Builder, bounded_names, locked, scan_blocking, working_dir};
use crate::compose::decl::{
    MAX_ENCODED_BYTES, MAX_NAME_BYTES, MAX_NETWORK_KEYS, MAX_PROJECTS, MAX_SERVICES,
    MAX_VOLUME_KEYS, fits_wire,
};
use crate::compose::probe::go_bytes::{text, trim_space};
use crate::compose::probe::require_plugin;
use crate::compose::scan::gofs::join;
use crate::config::ComposeProject;

/// The declared subcommands, and only their name-list forms. Full `config` renders the project,
/// which resolves every environment value and every file-backed secret it references, and none
/// of that is Runhold's to read. The name lists were measured against the pinned plugin build and
/// emit bare names with no environment rendered.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Subcommand {
    Services,
    Networks,
    Volumes,
}

impl Subcommand {
    /// In the order they are run (`declarationSubcommands`).
    const ALL: [Self; 3] = [Self::Services, Self::Networks, Self::Volumes];

    const fn flag(self) -> &'static str {
        match self {
            Self::Services => "--services",
            Self::Networks => "--networks",
            Self::Volumes => "--volumes",
        }
    }

    /// How many entries one subcommand may list before the project is refused rather than
    /// reported short (`limitFor`): a truncated list would read as a project declaring fewer
    /// resources than it does, the direction that ends with something called safe to remove.
    const fn limit(self) -> usize {
        match self {
            Self::Services => MAX_SERVICES,
            Self::Networks => MAX_NETWORK_KEYS,
            Self::Volumes => MAX_VOLUME_KEYS,
        }
    }
}

/// How long a project's declared sets are reused even while every input's stamp holds
/// (`declarationsCeiling`), for the reason the CLI version has a ceiling: a stamp is metadata.
const DECLARATIONS_CEILING: SignedDuration = SignedDuration::from_secs(3600);

/// Every profile the project defines, whether or not the agent's configuration lists it
/// (`allProfiles`).
///
/// A service behind a profile is absent from the project without it, and an operator who ran
/// `docker compose --profile gpu up` against a project whose agent entry names no profiles would
/// leave that service running and undeclared: its network and volume would read as unused, and
/// its containers as leftovers safe to delete. Enumerating every profile can only over-report,
/// the direction this model is allowed to be wrong in. The configured profiles still decide the
/// refresh argv, where they mean which services `up` may touch.
const ALL_PROFILES: &str = "*";

/// The suffix that says more than one reason made a snapshot incomplete.
const AND_MORE: &str = " (and more)";

/// One input file's stamp (`pathStamp`).
#[derive(Debug, Clone, PartialEq, Eq)]
struct PathStamp {
    path: String,
    stamp: FileStamp,
}

/// One project's last successful enumeration and the inputs it was taken from (`declEntry`).
pub(super) struct DeclEntry {
    plugin: String,
    inputs: Vec<PathStamp>,
    declared: ComposeProjectDeclarations,
    stored_at: Timestamp,
}

/// A project put in the snapshot, with the input stamps it was enumerated against
/// (`placedProject`); `None` when they could not be stamped, and such a project cannot be
/// re-validated.
struct Placed {
    key: String,
    name: String,
    inputs: Option<Vec<PathStamp>>,
}

/// What enumerating every project gave: why the set is incomplete, which projects could not be
/// enumerated, and what was placed.
struct Enumerated {
    incomplete: Vec<String>,
    unenumerated: Vec<String>,
    placed: Vec<Placed>,
}

impl Builder {
    /// Enumerates what every configured project declares, as one whole set (`Declarations`).
    ///
    /// One snapshot for all projects, because only a whole set can express disappearance: a
    /// project removed from the configuration stops being enumerated, and no per-project message
    /// could retract what it last said.
    ///
    /// Each project's lists are reused while its inputs are unchanged, and re-enumerated when a
    /// config file, an env file, the implicit `.env` or the resolved plugin changes, and at least
    /// hourly. After the set is assembled `collected_at` is taken, and only then is every
    /// project's input re-stamped: one whose inputs moved is dropped and the snapshot marked
    /// incomplete. Every project that remains was therefore observed unchanged at or after
    /// `collected_at`, the collector's own rule of timestamp before observation.
    ///
    /// `generation` is the caller's, which owns the session it counts within.
    pub async fn declared(&self, cx: &CallContext, generation: i64) -> ComposeProjectsSnapshot {
        let mut snapshot = ComposeProjectsSnapshot {
            version: COMPOSE_PROJECTS_SNAPSHOT_VERSION,
            generation,
            complete: true,
            ..ComposeProjectsSnapshot::default()
        };

        // An agent with no projects declares nothing, a complete answer, checked before the CLI:
        // the default image ships no plugin, and calling that incomplete would turn every network
        // and volume on every Swarm-only node unknown over a question nobody asked.
        if self.options.projects.is_empty() {
            snapshot.collected_at = GoTime::utc(self.now());
            return snapshot;
        }

        let Ok(plugin) = require_plugin(self.plugin_path()) else {
            // What the projects declare is unknown, not empty: an empty set read as authoritative
            // would report every resource they use as unused.
            snapshot.collected_at = GoTime::utc(self.now());
            mark_incomplete(
                &mut snapshot,
                "the Compose CLI could not be resolved, so no project could be enumerated",
            );
            return snapshot;
        };

        let Enumerated {
            mut incomplete,
            mut unenumerated,
            placed,
        } = self.enumerate_projects(cx, &plugin, &mut snapshot).await;

        // Taken after every enumeration and before the re-validation: a project kept below was
        // seen unchanged by a stamp taken after this instant.
        snapshot.collected_at = GoTime::utc(self.now());

        unenumerated.extend(self.drop_changed(&mut snapshot, &plugin, &placed));
        if !unenumerated.is_empty() {
            incomplete.push(format!(
                "these projects could not be enumerated: {}",
                bounded_names(unenumerated).join(", ")
            ));
        }
        for reason in &incomplete {
            mark_incomplete(&mut snapshot, reason);
        }
        enforce_wire_budget(&mut snapshot);
        snapshot
    }

    /// Fills the snapshot's projects (`enumerateProjects`).
    async fn enumerate_projects(
        &self,
        cx: &CallContext,
        plugin: &str,
        snapshot: &mut ComposeProjectsSnapshot,
    ) -> Enumerated {
        let mut enumerated = Enumerated {
            incomplete: Vec::new(),
            unenumerated: Vec::new(),
            placed: Vec::new(),
        };
        for (key, project) in &self.options.projects {
            if snapshot.projects.len() >= MAX_PROJECTS {
                enumerated.incomplete.push(format!(
                    "more than {MAX_PROJECTS} Compose projects are configured; the rest were not \
                     enumerated"
                ));
                break;
            }
            // Named, not counted: a project that consistently fails is missing from every
            // snapshot, and an operator who is never told which one has nothing to act on.
            let Ok((declared, inputs)) = self.declared_sets(cx, key, plugin, project).await else {
                enumerated.unenumerated.push(project.project_name.clone());
                continue;
            };
            snapshot.projects.push(declared);
            enumerated.placed.push(Placed {
                key: key.clone(),
                name: project.project_name.clone(),
                inputs,
            });
        }
        enumerated
    }

    /// One project's declared sets, reused or enumerated, and the input stamps they were taken
    /// against (`declaredSets`).
    ///
    /// The scan is the gate and runs every cycle, never cached: it refuses the shapes that would
    /// make the input list incomplete (`include`, `extends`, interpolated, absolute and
    /// home-relative paths), and a dependency that is missing or escapes `working_dir`, so a
    /// deleted file ends reuse at once. A project it refuses is enumerated as always and never
    /// cached.
    async fn declared_sets(
        &self,
        cx: &CallContext,
        key: &str,
        plugin: &str,
        project: &ComposeProject,
    ) -> Result<(ComposeProjectDeclarations, Option<Vec<PathStamp>>), String> {
        let scanned = scan_blocking(cx, project, self.options.limits)
            .await
            .is_ok();
        let (before, before_at) = self.declaration_inputs(project, plugin);
        if scanned
            && let Some(before) = &before
            && let Some(cached) = self.cached_declarations(key, plugin, before)
        {
            return Ok((cached, Some(before.clone())));
        }

        let declared = match self.declare(cx, plugin, project).await {
            Ok(declared) => declared,
            Err(error) => {
                self.forget_declarations(key);
                return Err(error);
            }
        };

        let (after, after_at) = self.declaration_inputs(project, plugin);
        match (&before, after) {
            (Some(before), Some(after))
                if scanned
                    && *before == after
                    && !racy_inputs(before, before_at)
                    && !racy_inputs(&after, after_at) =>
            {
                locked(&self.declarations).insert(
                    key.to_owned(),
                    DeclEntry {
                        plugin: plugin.to_owned(),
                        inputs: after,
                        declared: declared.clone(),
                        stored_at: after_at,
                    },
                );
            }
            _ => self.forget_declarations(key),
        }
        Ok((declared, before))
    }

    /// Stamps every file the three name lists depend on, as [`project_args`] names them
    /// (`declarationInputs`): the resolved plugin, the configured config and env files, and
    /// `<working_dir>/.env` when no env file is configured (Compose loads it only then, and its
    /// absence is a valid stamp, so its appearance is a change). The child's environment is the
    /// probe's constant one, and with explicit `--file` flags Compose loads no override file, so
    /// nothing else can change the answer. `None` when any input could not be stamped.
    fn declaration_inputs(
        &self,
        project: &ComposeProject,
        plugin: &str,
    ) -> (Option<Vec<PathStamp>>, Timestamp) {
        let directory = working_dir(project);
        let mut paths = vec![plugin.to_owned()];
        paths.extend(
            project
                .config_files
                .iter()
                .map(|file| join(&directory, file)),
        );
        paths.extend(project.env_files.iter().map(|file| join(&directory, file)));
        if project.env_files.is_empty() {
            paths.push(join(&directory, ".env"));
        }
        let taken_at = self.now();
        let inputs = paths
            .into_iter()
            .map(|path| stamp_of(&path).map(|stamp| PathStamp { path, stamp }))
            .collect();
        (inputs, taken_at)
    }

    fn cached_declarations(
        &self,
        key: &str,
        plugin: &str,
        inputs: &[PathStamp],
    ) -> Option<ComposeProjectDeclarations> {
        let cached = locked(&self.declarations);
        let entry = cached
            .get(key)
            .filter(|entry| entry.plugin == plugin && entry.inputs == inputs)?;
        if self.now().duration_since(entry.stored_at) >= DECLARATIONS_CEILING {
            return None;
        }
        Some(entry.declared.clone())
    }

    fn forget_declarations(&self, key: &str) {
        locked(&self.declarations).remove(key);
    }

    /// Re-stamps every placed project, cached or fresh, and drops from the snapshot any whose
    /// inputs moved since it was enumerated, forgetting its cache entry (`dropChanged`). The
    /// dropped names make the snapshot incomplete, and the retry re-enumerates them. A project
    /// whose inputs could not be stamped is kept, as every project was before there were stamps.
    fn drop_changed(
        &self,
        snapshot: &mut ComposeProjectsSnapshot,
        plugin: &str,
        placed: &[Placed],
    ) -> Vec<String> {
        let mut dropped = Vec::new();
        let projects = std::mem::take(&mut snapshot.projects);
        for (declared, place) in projects.into_iter().zip(placed) {
            if let Some(inputs) = &place.inputs
                && let Some(project) = self.options.projects.get(&place.key)
            {
                let (now, _) = self.declaration_inputs(project, plugin);
                if now.as_ref() != Some(inputs) {
                    self.forget_declarations(&place.key);
                    dropped.push(place.name.clone());
                    continue;
                }
            }
            snapshot.projects.push(declared);
        }
        dropped
    }

    /// Enumerates one project's services, networks and volumes (`declare`).
    ///
    /// Every failure is a refusal to report the project rather than a guess about it: an empty
    /// list is a real answer ("this project declares no volumes") and must never stand in for
    /// "the CLI did not answer", which would turn a lost invocation into a volume reported as
    /// unused.
    async fn declare(
        &self,
        cx: &CallContext,
        plugin: &str,
        project: &ComposeProject,
    ) -> Result<ComposeProjectDeclarations, String> {
        let mut declared = ComposeProjectDeclarations {
            project: project.project_name.clone(),
            ..ComposeProjectDeclarations::default()
        };
        for subcommand in Subcommand::ALL {
            let names = self.names(cx, plugin, project, subcommand).await?;
            match subcommand {
                Subcommand::Services => declared.services = names,
                Subcommand::Networks => declared.network_keys = names,
                Subcommand::Volumes => declared.volume_keys = names,
            }
        }
        Ok(declared)
    }

    /// Runs one name-list subcommand and returns what it listed (`names`): one name per line,
    /// trimmed, blank lines and repeats skipped.
    async fn names(
        &self,
        cx: &CallContext,
        plugin: &str,
        project: &ComposeProject,
        subcommand: Subcommand,
    ) -> Result<Vec<String>, String> {
        let args = project_args(project, subcommand);
        let args: Vec<&str> = args.iter().map(String::as_str).collect();
        let out = self
            .options
            .runner
            .run(cx, plugin, &args)
            .await
            .map_err(|error| {
                format!(
                    "compose config {} for {}: {error}",
                    subcommand.flag(),
                    quote(&project.project_name)
                )
            })?;
        let limit = subcommand.limit();
        let mut names = Vec::new();
        // Go compares the raw bytes, which need not be UTF-8; they become text only when kept.
        let mut seen: HashSet<&[u8]> = HashSet::new();
        for line in out.split(|byte| *byte == b'\n') {
            let name = trim_space(line);
            if name.is_empty() || seen.contains(name) {
                continue;
            }
            if name.len() > MAX_NAME_BYTES {
                return Err(format!(
                    "compose config {} for {} listed a name of {} bytes",
                    subcommand.flag(),
                    quote(&project.project_name),
                    name.len()
                ));
            }
            if names.len() >= limit {
                return Err(format!(
                    "compose config {} for {} listed more than {limit} entries",
                    subcommand.flag(),
                    quote(&project.project_name)
                ));
            }
            seen.insert(name);
            names.push(text(name));
        }
        Ok(names)
    }
}

fn racy_inputs(inputs: &[PathStamp], taken_at: Timestamp) -> bool {
    inputs.iter().any(|input| input.stamp.racy(taken_at))
}

/// The argv every enumeration shares (`projectArgs`): the project's own identity and files, from
/// structured configuration and never from free text.
///
/// Every file path is made absolute. The configuration stores them relative to `working_dir`, but
/// Compose resolves `--file` and `--env-file` against the process's working directory
/// (`--project-directory` only rebases the paths inside the model), which for the documented
/// container deployment is `/`; a relative `--file compose.yaml` would read `/compose.yaml`.
fn project_args(project: &ComposeProject, subcommand: Subcommand) -> Vec<String> {
    let directory = working_dir(project);
    let mut args = vec![
        "--project-name".to_owned(),
        project.project_name.clone(),
        "--project-directory".to_owned(),
        directory.clone(),
    ];
    for file in &project.config_files {
        args.extend(["--file".to_owned(), join(&directory, file)]);
    }
    for file in &project.env_files {
        args.extend(["--env-file".to_owned(), join(&directory, file)]);
    }
    args.extend(["--profile", ALL_PROFILES, "config", subcommand.flag()].map(str::to_owned));
    args
}

/// Refuses to send a set that does not fit the wire (`enforceWireBudget`).
///
/// Both ends of the WebSocket read-limit, so an oversized envelope does not arrive truncated: it
/// drops the connection, and a snapshot that is always oversized becomes a permanent reconnect
/// loop. One that will not fit is emptied and marked incomplete, which reads as "coverage
/// unknown" and changes nothing about what is already stored.
fn enforce_wire_budget(snapshot: &mut ComposeProjectsSnapshot) {
    let fit = fits_wire(snapshot);
    if fit.fits {
        return;
    }
    snapshot.projects.clear();
    mark_incomplete(
        snapshot,
        &format!(
            "the declared project set encodes to {} bytes, over the {MAX_ENCODED_BYTES}-byte \
             limit for one snapshot",
            fit.encoded_bytes
        ),
    );
}

/// Records that this snapshot is not the whole truth, keeping the first reason and noting that
/// others followed (`markIncomplete`).
fn mark_incomplete(snapshot: &mut ComposeProjectsSnapshot, reason: &str) {
    snapshot.complete = false;
    if snapshot.incomplete_reason.is_empty() {
        reason.clone_into(&mut snapshot.incomplete_reason);
    } else if !snapshot.incomplete_reason.ends_with(AND_MORE) {
        snapshot.incomplete_reason.push_str(AND_MORE);
    }
}
