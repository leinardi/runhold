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

//! The images' build contexts: each Dockerfile has a `<name>.Dockerfile.dockerignore` beside it,
//! which `BuildKit` reads in place of the root `.dockerignore`. Each is an allow-list that starts
//! by excluding everything and ends by excluding every target directory, so no re-include above
//! it can bring a host build of gigabytes back in. Both agent files take the same context, and the
//! controller's is theirs plus exactly [`CONTROLLER_EXTRAS`], so a workspace member re-included
//! for one image is re-included for all of them. Cargo reads every workspace member's manifest even
//! to build one binary, so a member a context does not re-include fails that image's build alone,
//! which no host build or test sees (`contract/` went missing so, finding 207): every context
//! re-includes every member, by its own directory or one above it.
//!
//! The rules are read as `BuildKit` reads them, in order with the last match deciding, for the
//! forms these files use; a rule this reader cannot take apart fails the check rather than be
//! guessed. Each check is a function of the text, with negative controls.

use std::sync::LazyLock;

use regex::Regex;
use repo_meta::workspace;

/// The controller's Dockerfile, whose context adds the web sources and the sqlx offline data.
const CONTROLLER: &str = "deployments/docker/controller.Dockerfile";
/// The agents' Dockerfiles, which build the same binary from the same context.
const AGENTS: [&str; 2] = [
    "deployments/docker/agent.Dockerfile",
    "deployments/docker/agent-compose.Dockerfile",
];

/// The rules the controller's context adds to the agents': the web sources its web stage builds
/// the SPA from, the sqlx offline data its queries are checked against, and the host's web builds,
/// tool caches and `node_modules` kept out of it.
const CONTROLLER_EXTRAS: [&str; 8] = [
    "!.sqlx/**",
    "!web/**",
    "web/dist",
    "web/dist-demo",
    "web/.dist-staging",
    "web/.cache",
    "web/.fallow",
    "**/node_modules",
];

/// The files of a member the build needs: its manifest and its sources.
const MEMBER_PROBES: [&str; 2] = ["Cargo.toml", "src/lib.rs"];

/// A character class or an escape, which [`rule_pattern`] does not read.
static UNSUPPORTED: LazyLock<Regex> = LazyLock::new(|| repo_meta::pattern(r"[\[\\]"));

/// A `.dockerignore`'s rules, comments and blank lines dropped.
fn rules(content: &str) -> Vec<String> {
    content
        .lines()
        .map(str::trim)
        .filter(|line| !line.is_empty() && !line.starts_with('#'))
        .map(str::to_owned)
        .collect()
}

fn context_rules(dockerfile: &str) -> Vec<String> {
    rules(&meta::repo().read(&format!("{dockerfile}.dockerignore")))
}

/// A `.dockerignore` pattern compiled as moby's patternmatcher reads the forms these files use:
/// `**` spans any number of path elements, `*` and `?` stay within one, and a pattern matching
/// a directory matches everything below it.
fn rule_pattern(pattern: &str) -> Result<Regex, String> {
    if UNSUPPORTED.is_match(pattern) {
        return Err(format!(
            "{pattern:?}: a character class or an escape this reader does not read"
        ));
    }
    let pattern = pattern.trim_start_matches('/').trim_end_matches('/');
    let mut expression = String::from("^");
    let mut rest = pattern;
    while let Some(character) = rest.chars().next() {
        let (piece, length) = if rest.starts_with("**/") {
            ("(.*/)?".to_owned(), 3)
        } else if rest.starts_with("**") {
            (".*".to_owned(), 2)
        } else if character == '*' {
            ("[^/]*".to_owned(), 1)
        } else if character == '?' {
            ("[^/]".to_owned(), 1)
        } else {
            (regex::escape(&character.to_string()), character.len_utf8())
        };
        expression.push_str(&piece);
        rest = &rest[length..];
    }
    expression.push_str("(/.*)?$");
    Regex::new(&expression).map_err(|error| format!("{pattern:?}: {error}"))
}

/// Whether `file` reaches the context the rules leave: a path no rule matches is sent, and
/// otherwise the last matching rule decides, a `!` rule re-including what an earlier one excluded.
fn sent(rules: &[String], file: &str) -> Result<bool, String> {
    let mut kept = true;
    for rule in rules {
        let (pattern, negated) = rule
            .strip_prefix('!')
            .map_or((rule.as_str(), false), |pattern| (pattern, true));
        if rule_pattern(pattern)?.is_match(file) {
            kept = negated;
        }
    }
    Ok(kept)
}

/// Whether every probe file of `member` reaches the context.
fn reincluded(rules: &[String], member: &str) -> Result<bool, String> {
    for probe in MEMBER_PROBES {
        if !sent(rules, &format!("{member}/{probe}"))? {
            return Ok(false);
        }
    }
    Ok(true)
}

/// What is wrong with the three contexts (`controller`, then each agent's): each an allow-list
/// from `*` that ends with `**/target`, the agents' the same, and the controller's theirs plus
/// exactly [`CONTROLLER_EXTRAS`], in that order.
fn shape_problems(controller: &[String], agents: &[Vec<String>]) -> Vec<String> {
    let mut problems = Vec::new();
    let named = std::iter::once((CONTROLLER, controller))
        .chain(AGENTS.iter().copied().zip(agents.iter().map(Vec::as_slice)));
    for (path, rules) in named {
        if rules.first().map(String::as_str) != Some("*")
            || rules.last().map(String::as_str) != Some("**/target")
        {
            problems.push(format!(
                "{path}.dockerignore is not an allow-list from * that ends with **/target: {rules:?}"
            ));
        }
    }
    let Some((first, others)) = agents.split_first() else {
        return vec!["no agent context to compare".to_owned()];
    };
    for (path, rules) in AGENTS.iter().skip(1).zip(others) {
        if rules != first {
            problems.push(format!(
                "{path}.dockerignore differs from {}.dockerignore: {rules:?} against {first:?}",
                AGENTS[0]
            ));
        }
    }
    let (extras, shared): (Vec<&String>, Vec<&String>) = controller
        .iter()
        .partition(|rule| CONTROLLER_EXTRAS.contains(&rule.as_str()));
    if shared.into_iter().ne(first.iter()) {
        problems.push(format!(
            "{CONTROLLER}.dockerignore, without its own rules, differs from {}.dockerignore",
            AGENTS[0]
        ));
    }
    if extras.into_iter().map(String::as_str).ne(CONTROLLER_EXTRAS) {
        problems.push(format!(
            "{CONTROLLER}.dockerignore does not add exactly {CONTROLLER_EXTRAS:?}, in that order"
        ));
    }
    problems
}

/// The workspace members the root manifest lists.
fn members() -> Vec<String> {
    let root: toml::Table = meta::repo()
        .read("Cargo.toml")
        .parse()
        .unwrap_or_else(|error| panic!("Cargo.toml: {error}"));
    workspace::members(&root).unwrap_or_else(|problem| panic!("{problem}"))
}

/// The members a context (`path`, its rules) does not re-include.
fn member_problems(path: &str, rules: &[String], members: &[String]) -> Vec<String> {
    members
        .iter()
        .filter_map(|member| match reincluded(rules, member) {
            Ok(true) => None,
            Ok(false) => Some(format!(
                "{path}.dockerignore does not re-include the workspace member {member}"
            )),
            Err(problem) => Some(format!("{path}.dockerignore: {problem}")),
        })
        .collect()
}

/// Go: `TestRustImagesHaveTheirOwnContext`.
#[test]
fn each_image_has_its_own_context() {
    let agents: Vec<Vec<String>> = AGENTS.iter().map(|path| context_rules(path)).collect();
    let problems = shape_problems(&context_rules(CONTROLLER), &agents);
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

/// Go: `TestRustContextsKeepEveryWorkspaceMember`.
#[test]
fn every_context_keeps_every_workspace_member() {
    let members = members();
    assert!(!members.is_empty(), "Cargo.toml lists no workspace member");
    let problems: Vec<String> = std::iter::once(CONTROLLER)
        .chain(AGENTS)
        .flat_map(|path| member_problems(path, &context_rules(path), &members))
        .collect();
    assert!(problems.is_empty(), "{}", problems.join("\n"));
}

fn owned(rules: &[&str]) -> Vec<String> {
    rules.iter().map(|rule| (*rule).to_owned()).collect()
}

/// Go: `TestReincludedReadsTheRulesInOrder`. The member check is only as good as its reading of
/// the rules, so a later rule excluding the member again, or its sources, must fail it, and a rule
/// it cannot read is an error.
#[test]
fn reincluded_reads_the_rules_in_order() {
    for (name, rules, member, wanted) in [
        (
            "a directory above it",
            &["*", "!crates/**"][..],
            "crates/runhold-agent",
            true,
        ),
        ("the member itself", &["*", "!meta/**"][..], "meta", true),
        (
            "never re-included",
            &["*", "!crates/**"][..],
            "testenv",
            false,
        ),
        (
            "excluded again later",
            &["*", "!crates/**", "crates/runhold-agent"][..],
            "crates/runhold-agent",
            false,
        ),
        (
            "its sources excluded later",
            &["*", "!crates/**", "**/src"][..],
            "crates/runhold-agent",
            false,
        ),
        (
            "re-included after that",
            &["*", "!crates/**", "crates/*", "!crates/runhold-agent/**"][..],
            "crates/runhold-agent",
            true,
        ),
        (
            "an unrelated later rule",
            &["*", "!crates/**", "**/target", "web/dist"][..],
            "crates/runhold-agent",
            true,
        ),
        (
            "a lookalike directory",
            &["*", "!crates/runhold/**"][..],
            "crates/runhold-agent",
            false,
        ),
    ] {
        assert_eq!(
            reincluded(&owned(rules), member),
            Ok(wanted),
            "{name}: {rules:?} for {member}"
        );
    }
    assert!(
        reincluded(&owned(&["[ab]"]), "crates/x").is_err(),
        "a character class is read"
    );
}

/// The controls of the context shape: a context that does not start from `*`, one whose
/// `**/target` is not last, two agent contexts apart, a member re-included for the controller
/// alone, and a controller extra missing are each found; a member dropped from a real context is
/// found by the member check.
#[test]
fn the_context_controls_fail() {
    let controller = context_rules(CONTROLLER);
    let agents: Vec<Vec<String>> = AGENTS.iter().map(|path| context_rules(path)).collect();
    assert!(
        shape_problems(&controller, &agents).is_empty(),
        "the baseline"
    );
    let mut no_star = agents.clone();
    no_star[0].remove(0);
    let mut target_early = agents.clone();
    target_early[1].rotate_right(1);
    let mut apart = agents.clone();
    apart[1].insert(1, "!docs/**".to_owned());
    let mut controller_only = controller.clone();
    controller_only.insert(1, "!docs/**".to_owned());
    let mut no_extra = controller.clone();
    no_extra.retain(|rule| rule != "web/.cache");
    for (what, controller, agents) in [
        ("no leading *", &controller, &no_star),
        ("**/target not last", &controller, &target_early),
        ("the agents apart", &controller, &apart),
        ("a controller-only member", &controller_only, &agents),
        ("a missing extra", &no_extra, &agents),
    ] {
        assert!(
            !shape_problems(controller, agents).is_empty(),
            "the control with {what} found nothing"
        );
    }
    let mut dropped = agents[0].clone();
    dropped.retain(|rule| rule != "!contract/**");
    assert_ne!(
        dropped, agents[0],
        "the agent context re-includes no contract/"
    );
    assert_eq!(
        member_problems(AGENTS[0], &dropped, &members()).len(),
        1,
        "a context without contract/"
    );
}
