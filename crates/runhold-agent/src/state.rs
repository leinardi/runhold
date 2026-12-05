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

//! The agent's enrolled identity (`internal/agentstate`): `agent-state.json` in the data
//! directory, the same bytes and modes as Go's (`0700` directory, `0600` file). It is written
//! through a temporary file and a rename in the same directory (decision 4), so a crash cannot
//! leave a torn file. This module is the agent's one file write
//! (`docs/features/technical-stack/rust.md`, Lint boundary).

use std::fmt;
use std::fs::{self, DirBuilder, OpenOptions};
use std::io::{self, Write as _};
use std::os::unix::fs::{DirBuilderExt as _, OpenOptionsExt as _};
use std::path::Path;

use serde::{Deserialize, Serialize};

const STATE_FILE_NAME: &str = "agent-state.json";
const TEMPORARY_NAME: &str = ".agent-state.json.tmp";
const DIR_MODE: u32 = 0o700;
const FILE_MODE: u32 = 0o600;

/// The identity enrollment established. The token is shown as its length only.
#[derive(Clone, PartialEq, Eq, Serialize, Deserialize)]
pub struct State {
    /// The agent's ID.
    #[serde(rename = "agentId")]
    pub agent_id: String,
    /// The agent's long-lived token. Never logged.
    pub token: String,
}

impl fmt::Debug for State {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter
            .debug_struct("State")
            .field("agent_id", &self.agent_id)
            .field("token", &format_args!("{} bytes", self.token.len()))
            .finish()
    }
}

/// Why the state could not be loaded.
#[derive(Debug, thiserror::Error)]
#[non_exhaustive]
pub enum LoadError {
    /// No state file: the agent is not enrolled yet.
    #[error("agent state not found")]
    NotFound,
    /// The file could not be read.
    #[error("read agent state: {0}")]
    Read(#[source] io::Error),
    /// The file is not the state's JSON.
    #[error("parse agent state: {0}")]
    Parse(#[source] serde_json::Error),
}

/// Why the state could not be saved.
#[derive(Debug, thiserror::Error)]
#[non_exhaustive]
pub enum SaveError {
    /// The data directory could not be created.
    #[error("create data dir: {0}")]
    CreateDir(#[source] io::Error),
    /// The file could not be written.
    #[error("write agent state: {0}")]
    Write(#[source] io::Error),
}

/// Reads the state from `data_dir`.
///
/// # Errors
///
/// [`LoadError::NotFound`] when no state file exists yet, else why it could not be read.
pub fn load(data_dir: &Path) -> Result<State, LoadError> {
    let data = match fs::read(data_dir.join(STATE_FILE_NAME)) {
        Ok(data) => data,
        Err(error) if error.kind() == io::ErrorKind::NotFound => return Err(LoadError::NotFound),
        Err(error) => return Err(LoadError::Read(error)),
    };
    serde_json::from_slice(&data).map_err(LoadError::Parse)
}

/// Writes `state` to `data_dir`, creating the directory (`0700`) if needed. The file (`0600`)
/// holds Go's `json.Marshal` bytes: `{"agentId":"…","token":"…"}`.
///
/// # Errors
///
/// [`SaveError`] when the directory or the file cannot be written.
#[expect(
    clippy::disallowed_methods,
    reason = "the agent's one file write: its state file (Lint boundary)"
)]
pub fn save(data_dir: &Path, state: &State) -> Result<(), SaveError> {
    DirBuilder::new()
        .recursive(true)
        .mode(DIR_MODE)
        .create(data_dir)
        .map_err(SaveError::CreateDir)?;
    let data = serde_json::to_vec(state).map_err(|error| SaveError::Write(error.into()))?;
    let temporary = data_dir.join(TEMPORARY_NAME);
    // A file left by a crash is removed, so the new one is created with the file mode.
    match fs::remove_file(&temporary) {
        Err(error) if error.kind() != io::ErrorKind::NotFound => {
            return Err(SaveError::Write(error));
        }
        Ok(()) | Err(_) => {}
    }
    let written = (|| {
        let mut file = OpenOptions::new()
            .write(true)
            .create_new(true)
            .mode(FILE_MODE)
            .open(&temporary)?;
        file.write_all(&data)?;
        file.sync_all()?;
        fs::rename(&temporary, data_dir.join(STATE_FILE_NAME))?;
        // The rename is durable once the directory is.
        fs::File::open(data_dir)?.sync_all()
    })();
    if written.is_err() {
        let _ = fs::remove_file(&temporary);
    }
    written.map_err(SaveError::Write)
}

#[cfg(test)]
mod tests {
    use std::fs;
    use std::os::unix::fs::PermissionsExt as _;

    use super::{LoadError, State, load, save};

    fn state() -> State {
        State {
            agent_id: "3f6c1e9a-0000-4000-8000-000000000001".to_owned(),
            token: "agent-token".to_owned(),
        }
    }

    #[test]
    fn a_missing_file_is_not_found() {
        let dir = tempfile::tempdir().expect("tempdir");
        assert!(matches!(load(dir.path()), Err(LoadError::NotFound)));
    }

    /// Go's bytes and modes, and a load reads them back.
    #[test]
    fn save_writes_go_s_bytes_and_modes() {
        let dir = tempfile::tempdir().expect("tempdir");
        let data_dir = dir.path().join("a/b");
        save(&data_dir, &state()).expect("save");
        let path = data_dir.join("agent-state.json");
        assert_eq!(
            fs::read_to_string(&path).expect("read"),
            r#"{"agentId":"3f6c1e9a-0000-4000-8000-000000000001","token":"agent-token"}"#
        );
        let mode = |path: &std::path::Path| {
            fs::metadata(path).expect("metadata").permissions().mode() & 0o777
        };
        assert_eq!(mode(&path), 0o600);
        assert_eq!(mode(&data_dir) & 0o700, 0o700);
        assert_eq!(
            mode(&data_dir) & 0o077,
            0,
            "the directory is the agent's only"
        );
        assert_eq!(load(&data_dir).expect("load"), state());
        let names: Vec<_> = fs::read_dir(&data_dir)
            .expect("list")
            .map(|entry| entry.expect("entry").file_name())
            .collect();
        assert_eq!(names, ["agent-state.json"], "no temporary file is left");
    }

    /// A second save replaces the file whole, and a stale temporary file does not get in the way.
    #[test]
    #[expect(clippy::disallowed_methods, reason = "a test writes the file it reads")]
    fn save_replaces_the_file() {
        let dir = tempfile::tempdir().expect("tempdir");
        save(dir.path(), &state()).expect("save");
        fs::write(dir.path().join(".agent-state.json.tmp"), "torn").expect("stale");
        let next = State {
            token: "rotated".to_owned(),
            ..state()
        };
        save(dir.path(), &next).expect("save again");
        assert_eq!(load(dir.path()).expect("load"), next);
    }

    #[test]
    #[expect(clippy::disallowed_methods, reason = "a test writes the file it reads")]
    fn a_file_that_is_not_the_state_is_a_parse_error() {
        let dir = tempfile::tempdir().expect("tempdir");
        fs::write(dir.path().join("agent-state.json"), "{").expect("write");
        let error = load(dir.path()).expect_err("refused");
        assert!(
            error.to_string().starts_with("parse agent state: "),
            "{error}"
        );
    }

    #[test]
    fn the_token_is_not_shown() {
        let shown = format!("{:?}", state());
        assert!(!shown.contains("agent-token"), "{shown}");
    }
}
