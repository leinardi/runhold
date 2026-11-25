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
 * Adapted from bitgauge/src/cli.rs at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

//! The command line: `controller [--config <PATH>]`, read by clap behind a pre-scan (difference 2),
//! and `controller --version`, which prints `controller <version>` (difference 37).
//!
//! The pre-scan walks the arguments left to right before clap sees them. `--config` without `=`
//! takes the next argument as its value, whatever it starts with, and that value is not scanned;
//! `--config=<PATH>` is one argument; `--` ends the options, and clap refuses the positionals
//! after it as it refuses any. Any other single-dash argument longer than two characters
//! (`-config`, `-help`, `-hx`) is refused, naming its `--` spelling: Go's `flag` read those as
//! long options, and a refusal is clearer than clap reading `-config` as `-c -o ...`.

use std::ffi::OsString;
use std::path::PathBuf;

use clap::error::ErrorKind;
use clap::{ArgAction, CommandFactory as _, Parser};

/// The program name clap writes in the usage line and the refusals.
const NAME: &str = "controller";

/// A command line that can run.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct Options {
    /// The configuration file, which must exist when given; without it only the defaults and the
    /// environment are read, as Go's `-config ""`.
    pub config: Option<PathBuf>,
}

/// A parsed command line.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Parsed {
    /// Run with these options.
    Run(Options),
    /// `-h` or `--help`: print this on stdout and exit 0.
    Help(String),
    /// `--version`: print this, `<name> <version>` and a newline, on stdout and exit 0
    /// (difference 37).
    Version(String),
}

/// A command line that cannot run; the binary prints it on stderr and exits
/// [`CliError::EXIT_CODE`].
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[non_exhaustive]
pub enum CliError {
    /// A single-dash long option, which only Go's `flag` read.
    #[error("{NAME}: {argument} is not an option; write it as -{argument}\n{usage}")]
    SingleDash {
        /// The argument as given.
        argument: String,
        /// The usage line.
        usage: String,
    },
    /// What clap refused, as clap renders it, its usage line included.
    #[error("{0}")]
    Refused(String),
}

impl CliError {
    /// The exit status of a command line that cannot run.
    pub const EXIT_CODE: u8 = 2;

    /// What the binary writes on stderr, byte for byte: the text and one final newline.
    #[must_use]
    pub fn stderr(&self) -> String {
        let text = self.to_string();
        if text.ends_with('\n') {
            text
        } else {
            text + "\n"
        }
    }
}

/// The Runhold controller: the REST API, auth, inventory, audit log and agent hub.
#[derive(Debug, Parser)]
// clap's generated version flag stays disabled: it would add `-V`, and an explicit `--version`
// beside it is a duplicate long. The field below is the long-only flag (difference 37).
#[command(
    name = NAME,
    version = runhold_protocol::buildinfo::version(),
    disable_version_flag = true,
    about = None,
    args_override_self = true
)]
struct Cli {
    #[arg(
        long,
        value_name = "PATH",
        allow_hyphen_values = true,
        help = "Path to the YAML config file"
    )]
    config: Option<PathBuf>,
    #[arg(long, action = ArgAction::Version, help = "Print version")]
    version: (),
}

/// Parses the arguments after the program name.
///
/// # Errors
///
/// [`CliError`] for a single-dash long option, and for anything clap refuses: an unknown
/// option, a positional, `--config` without a value.
pub fn parse(args: impl IntoIterator<Item = OsString>) -> Result<Parsed, CliError> {
    let args: Vec<OsString> = args.into_iter().collect();
    prescan(&args)?;
    let cli = match Cli::try_parse_from(std::iter::once(OsString::from(NAME)).chain(args)) {
        Ok(cli) => cli,
        Err(error) if error.kind() == ErrorKind::DisplayVersion => {
            return Ok(Parsed::Version(error.render().to_string()));
        }
        Err(error) if !error.use_stderr() => return Ok(Parsed::Help(error.render().to_string())),
        Err(error) => return Err(CliError::Refused(error.render().to_string())),
    };
    Ok(Parsed::Run(Options { config: cli.config }))
}

/// Refuses a single-dash long option before clap reads the arguments.
fn prescan(args: &[OsString]) -> Result<(), CliError> {
    let mut arguments = args.iter();
    while let Some(argument) = arguments.next() {
        let text = argument.to_string_lossy();
        if text == "--config" {
            // Its value is the next argument, whatever it starts with.
            arguments.next();
        } else if text == "--" {
            break;
        } else if text.starts_with('-') && !text.starts_with("--") && text.chars().count() > 2 {
            return Err(CliError::SingleDash {
                argument: text.into_owned(),
                usage: Cli::command().render_usage().to_string(),
            });
        }
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use std::ffi::OsString;
    use std::path::PathBuf;

    use super::{CliError, Options, Parsed, parse};

    fn args(list: &[&str]) -> Vec<OsString> {
        list.iter().map(OsString::from).collect()
    }

    fn run(config: Option<&str>) -> Parsed {
        Parsed::Run(Options {
            config: config.map(PathBuf::from),
        })
    }

    /// `--config` only, its value free to start with `-` (difference 2).
    #[test]
    fn parse_accepts_the_command_lines_that_run() {
        for (line, want) in [
            (&[][..], run(None)),
            (&["--config", "/x.yaml"][..], run(Some("/x.yaml"))),
            (&["--config=/x.yaml"][..], run(Some("/x.yaml"))),
            (&["--config", "-local.yaml"][..], run(Some("-local.yaml"))),
            (&["--config=-local.yaml"][..], run(Some("-local.yaml"))),
            (&["--config", "-config"][..], run(Some("-config"))),
            // Go's `flag`: the last value wins.
            (&["--config", "a", "--config", "b"][..], run(Some("b"))),
        ] {
            assert_eq!(parse(args(line)), Ok(want), "{line:?}");
        }
    }

    /// `-h` and `--help` print the usage on stdout (difference 2).
    #[test]
    fn help_is_asked_with_h_and_help() {
        for line in [&["--help"][..], &["-h"]] {
            let Ok(Parsed::Help(text)) = parse(args(line)) else {
                panic!("{line:?} is not a help request");
            };
            assert!(text.contains("--config <PATH>"), "{line:?}: {text}");
            assert!(
                text.contains("Path to the YAML config file"),
                "{line:?}: {text}"
            );
            assert!(
                text.contains("--version        Print version"),
                "{line:?}: {text}"
            );
        }
    }

    /// `--version` prints `controller <version>` on stdout (difference 37).
    #[test]
    fn version_is_asked_with_double_dash_version() {
        assert_eq!(
            parse(args(&["--version"])),
            Ok(Parsed::Version(format!(
                "controller {}\n",
                runhold_protocol::buildinfo::version()
            )))
        );
    }

    /// The version flag is long only: `-V` is refused by clap and `-version` by the pre-scan,
    /// which names the `--` spelling (decision 2 of M6).
    #[test]
    fn version_has_no_short_or_single_dash_form() {
        let Err(CliError::Refused(text)) = parse(args(&["-V"])) else {
            panic!("-V was not refused by clap");
        };
        assert!(
            text.starts_with("error: unexpected argument '-V'"),
            "{text}"
        );
        let Err(error) = parse(args(&["-version"])) else {
            panic!("-version was accepted");
        };
        assert!(
            error
                .to_string()
                .starts_with("controller: -version is not an option; write it as --version\n"),
            "{error}"
        );
        assert!(
            matches!(parse(args(&["--version=x"])), Err(CliError::Refused(_))),
            "--version takes no value"
        );
    }

    /// With both `--help` and `--version`, the first one given wins, as clap reacts to it
    /// (decision 2 of M6).
    #[test]
    fn the_first_of_help_and_version_wins() {
        for line in [&["--help", "--version"][..], &["-h", "--version"]] {
            assert!(matches!(parse(args(line)), Ok(Parsed::Help(_))), "{line:?}");
        }
        for line in [&["--version", "--help"][..], &["--version", "-h"]] {
            assert!(
                matches!(parse(args(line)), Ok(Parsed::Version(_))),
                "{line:?}"
            );
        }
    }

    /// An unknown option, a positional, `--config` without a value, a positional after `--`.
    #[test]
    fn parse_refuses_what_cannot_run() {
        for line in [
            &["serve"][..],
            &["--config"],
            &["--verbose"],
            &["-c", "x"],
            &["--", "x"],
            &["-"],
        ] {
            let Err(CliError::Refused(text)) = parse(args(line)) else {
                panic!("{line:?} was not refused by clap");
            };
            assert!(text.starts_with("error: "), "{line:?}: {text}");
        }
    }

    /// A single-dash long option is refused, naming its `--` spelling; Go's `flag` read it.
    #[test]
    fn single_dash_long_options_are_refused() {
        for (line, argument) in [
            (&["-config", "x"][..], "-config"),
            (&["-config=x"][..], "-config=x"),
            (&["-help"][..], "-help"),
            (&["-hx"][..], "-hx"),
        ] {
            let Err(error) = parse(args(line)) else {
                panic!("{line:?} was accepted");
            };
            let text = error.to_string();
            assert!(
                text.starts_with(&format!(
                    "controller: {argument} is not an option; write it as -{argument}\n"
                )),
                "{line:?}: {text}"
            );
            assert!(
                text.ends_with("Usage: controller [OPTIONS]"),
                "{line:?}: {text}"
            );
        }
    }
}
