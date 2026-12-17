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
//! Whether a refreshed service's rollout is over, and whose it was (maintenance.md §10.3): a
//! refresh holds its run's slot until its rollout is terminal, and a terminal state is this
//! refresh's only on evidence. Pure: the runner observes the service row, this reads it.

#[cfg(test)]
mod tests;
mod wait;

#[cfg(test)]
pub(in crate::maintenance::runner) use wait::Waited;
pub(super) use wait::{ROLLOUT_POLL, resume_work};

use std::time::Duration;

use runhold_protocol::image;

use crate::db::repo::services::Service;
use crate::maintenance::report::{RESULT_FAILED, RESULT_UPDATED};

/// Swarm's update states (`UpdateStatus.State`).
const STATE_UPDATING: &str = "updating";
const STATE_PAUSED: &str = "paused";
const STATE_COMPLETED: &str = "completed";
const STATE_ROLLBACK_STARTED: &str = "rollback_started";
const STATE_ROLLBACK_PAUSED: &str = "rollback_paused";
const STATE_ROLLBACK_COMPLETED: &str = "rollback_completed";

/// Why an unconfirmed rollout is not this refresh's.
const SUPERSEDED: &str = "superseded by another update";
/// Why a rollout seen together with another update is not this refresh's.
const FOREIGN: &str = "another update ran during the rollout";
/// Why a terminal state cannot be told from an older one without the written version.
const NO_FLOOR: &str = "the agent did not report the version it wrote";
/// Why a pause or a rollback that does not match the refresh's images is not this refresh's.
const MISMATCHED: &str = "the service's images do not match the refresh";

/// An image as the rollout compares it: the normalized reference without its digest, and the
/// digest. `app:stable` is `(docker.io/library/app:stable, None)`, never a digest read off it.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ImageId {
    /// [`image::base_ref`], or the text itself when it does not parse.
    pub reference: String,
    /// The pinned digest, if any.
    pub digest: Option<String>,
}

impl ImageId {
    /// `text` as a comparable image.
    #[must_use]
    pub fn of(text: &str) -> Self {
        match image::parse(text) {
            Ok(parsed) => Self {
                reference: image::base_ref(&parsed),
                digest: parsed.has_digest.then_some(parsed.digest),
            },
            Err(_) => Self {
                reference: text.to_owned(),
                digest: None,
            },
        }
    }
}

/// How the dispatch itself read, which the rollout's verdict completes.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Dispatched {
    /// The agent answered that it wrote the refresh.
    Applied,
    /// Nobody knows whether it landed: the dispatch's own result and detail stand.
    Ambiguous {
        /// Its result (`failed` or `unresolved`).
        result: String,
        /// Its detail.
        detail: String,
    },
}

/// A refresh whose rollout is waited on.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Tracked {
    /// The service version the agent wrote at; only a later row shows this rollout. `None` when
    /// the agent did not say.
    pub floor: Option<i64>,
    /// The image the spec declared before the refresh.
    pub old: ImageId,
    /// The image the refresh wrote.
    pub new: ImageId,
    /// Another update was seen during the rollout.
    pub foreign: bool,
    /// How the dispatch read.
    pub dispatch: Dispatched,
}

/// How a rollout ended, as far as this refresh is concerned.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Verdict {
    /// The refresh's own rollout completed.
    Completed,
    /// Swarm rolled the refresh back.
    RolledBack,
    /// The refresh's rollout paused on a failure.
    Paused,
    /// A terminal state that cannot be attributed to this refresh, and why.
    Unconfirmed(&'static str),
    /// The service was removed.
    Gone,
    /// The rollout did not end within the run's timeout; the state it was last seen in.
    TimedOut {
        /// The timeout.
        after: Duration,
        /// The last update state seen, if any.
        state: Option<String>,
    },
}

/// One observation's reading.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Step {
    /// Not over yet, and why.
    Wait(&'static str),
    /// Another update is running: recorded, and the rollout is waited on until it is terminal.
    Foreign,
    /// Over.
    Done(Verdict),
}

/// Reads one observation of the refreshed service, `None` when its row is gone.
#[must_use]
pub fn rollout_step(tracked: &Tracked, row: Option<&Service>) -> Step {
    let Some(row) = row else {
        return Step::Done(Verdict::Gone);
    };
    if tracked.floor.is_some_and(|floor| row.version <= floor) {
        return Step::Wait("the inventory has not seen the written version yet");
    }
    let declared = ImageId::of(row.spec_ref());
    let previous = row
        .previous_image
        .as_deref()
        .filter(|image| !image.is_empty())
        .map(ImageId::of);
    let state = row.update_state.as_deref().unwrap_or_default();
    let terminal = matches!(
        state,
        STATE_COMPLETED | STATE_PAUSED | STATE_ROLLBACK_COMPLETED | STATE_ROLLBACK_PAUSED
    );
    let foreign = tracked.foreign || (declared != tracked.new && declared != tracked.old);
    if foreign {
        return match (terminal, tracked.foreign) {
            (true, _) => Step::Done(Verdict::Unconfirmed(FOREIGN)),
            (false, false) => Step::Foreign,
            (false, true) => Step::Wait("another update is rolling out"),
        };
    }
    if tracked.floor.is_none() {
        return without_floor(tracked, state, terminal, &declared);
    }
    match state {
        STATE_COMPLETED if declared == tracked.new => Step::Done(Verdict::Completed),
        STATE_COMPLETED => Step::Done(Verdict::Unconfirmed(SUPERSEDED)),
        STATE_PAUSED if declared == tracked.new && previous.as_ref() == Some(&tracked.old) => {
            Step::Done(Verdict::Paused)
        }
        STATE_ROLLBACK_COMPLETED | STATE_ROLLBACK_PAUSED
            if declared == tracked.old
                && previous
                    .as_ref()
                    .is_none_or(|previous| *previous == tracked.new) =>
        {
            Step::Done(Verdict::RolledBack)
        }
        STATE_PAUSED | STATE_ROLLBACK_COMPLETED | STATE_ROLLBACK_PAUSED => {
            Step::Done(Verdict::Unconfirmed(MISMATCHED))
        }
        // Still replacing tasks, a rollback included.
        "" | STATE_UPDATING | STATE_ROLLBACK_STARTED => Step::Wait("the rollout is under way"),
        // A state this build does not name is not an end: the timeout bounds it.
        _ => Step::Wait("the service is in an update state this build does not name"),
    }
}

/// Without the written version, an older terminal state cannot be told from this refresh's:
/// only a completed rollout of the new image is believed, and a row still on the old image is
/// waited on.
fn without_floor(tracked: &Tracked, state: &str, terminal: bool, declared: &ImageId) -> Step {
    if *declared == tracked.old {
        return Step::Wait("the service still declares the old image");
    }
    match (state, terminal) {
        (STATE_COMPLETED, _) => Step::Done(Verdict::Completed),
        (_, true) => Step::Done(Verdict::Unconfirmed(NO_FLOOR)),
        (_, false) => Step::Wait("the rollout is under way"),
    }
}

/// The run report's line of a refresh whose rollout ended with `verdict`: one reading for the
/// run that waited and the run that resumed the wait.
#[must_use]
pub fn rollout_line(dispatch: &Dispatched, verdict: &Verdict) -> (String, String) {
    match dispatch {
        Dispatched::Applied => {
            let (result, detail) = match verdict {
                Verdict::Completed => (RESULT_UPDATED, "refreshed to new digest".to_owned()),
                Verdict::RolledBack => (RESULT_FAILED, "the rollout rolled back".to_owned()),
                Verdict::Paused => (RESULT_FAILED, "the rollout paused on a failure".to_owned()),
                Verdict::Unconfirmed(why) => (RESULT_FAILED, format!("rollout unconfirmed: {why}")),
                Verdict::Gone => (
                    RESULT_FAILED,
                    "the service was removed during its rollout".to_owned(),
                ),
                Verdict::TimedOut { .. } => (RESULT_FAILED, format!("rollout {}", words(verdict))),
            };
            (result.to_owned(), detail)
        }
        // A lost answer never turns into `updated`: the dispatch's own line stands.
        Dispatched::Ambiguous { result, detail } => (
            result.clone(),
            format!("{detail}; rollout then {}", words(verdict)),
        ),
    }
}

/// A verdict in a few words, after "rollout".
fn words(verdict: &Verdict) -> String {
    match verdict {
        Verdict::Completed => "completed".to_owned(),
        Verdict::RolledBack => "rolled back".to_owned(),
        Verdict::Paused => "paused on a failure".to_owned(),
        Verdict::Unconfirmed(why) => format!("unconfirmed: {why}"),
        Verdict::Gone => "ended with the service removed".to_owned(),
        Verdict::TimedOut { after, state } => format!(
            "not finished within {} ({})",
            span(*after),
            state
                .as_deref()
                .filter(|state| !state.is_empty())
                .unwrap_or("no update state")
        ),
    }
}

/// A timeout in words: whole minutes when it is, seconds otherwise, and milliseconds under one.
fn span(after: Duration) -> String {
    let seconds = after.as_secs();
    match (seconds % 60, seconds / 60) {
        (0, 0) => format!("{} milliseconds", after.as_millis()),
        (1, 0) => "1 second".to_owned(),
        (0, 1) => "1 minute".to_owned(),
        (0, minutes) => format!("{minutes} minutes"),
        _ => format!("{seconds} seconds"),
    }
}
