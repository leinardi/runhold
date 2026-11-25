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

//! Go's `validateAuth`: each mode's own required fields, so a mode that would reject every
//! request (a missing password file, no tokens, no trusted proxy) fails at startup instead of at
//! the first login. The mode itself was read, or refused, by the decode.

use config_layer::text::quote;
use runhold_protocol::go_path;

use super::Report;
use crate::config::{ApiToken, AuthMode};

const ROLES_RULE: &str = "must be viewer or admin";

pub(super) fn validate(report: &mut Report<'_>) {
    if report.decoded.is_refused("auth.mode") {
        return;
    }
    let config = report.config();
    let auth = &config.auth;
    match auth.mode {
        AuthMode::None => {}
        AuthMode::ReverseProxy => {
            // The user header is believed only from a trusted peer, so with none every request
            // would be refused.
            if config.server.trusted_proxies.is_empty() {
                report.push(
                    "server.trusted_proxies",
                    &["server", "auth.mode"],
                    "required when auth.mode is reverse_proxy — list the CIDR networks of the \
                     proxies that set the user header; the header is ignored from any other peer",
                );
            }
            // An unknown role would otherwise be read as viewer, silently demoting an actor the
            // operator meant to promote.
            for (actor, role) in &auth.reverse_proxy.role_map {
                if !is_role(role) {
                    let path = format!("auth.reverse_proxy.role_map.{actor}");
                    report.push(&path, &[], format!("{}: {ROLES_RULE}", quote(role)));
                }
            }
        }
        AuthMode::LocalAdmin => {
            if auth
                .local_admin
                .password_file
                .to_string_lossy()
                .trim()
                .is_empty()
            {
                report.push(
                    "auth.local_admin.password_file",
                    &["auth.local_admin", "auth.mode"],
                    "required when auth.mode is local_admin",
                );
            }
        }
        AuthMode::ApiTokens => {
            if auth.api_tokens.is_empty() {
                report.push(
                    "auth.api_tokens",
                    &["auth", "auth.mode"],
                    "at least one token is required when auth.mode is api_tokens",
                );
            }
            for (index, token) in auth.api_tokens.iter().enumerate() {
                let entry = format!("auth.api_tokens[{index}]");
                if token.name.trim().is_empty() {
                    report.push(&format!("{entry}.name"), &[&entry], "must not be empty");
                }
                if token.token_file.to_string_lossy().trim().is_empty() {
                    report.push(
                        &format!("{entry}.token_file"),
                        &[&entry],
                        "must not be empty",
                    );
                }
                if !is_role(&token.role) {
                    let message = format!("{}: {ROLES_RULE}", quote(&token.role));
                    report.push(&format!("{entry}.role"), &[&entry], message);
                }
            }
            validate_token_clashes(report, &auth.api_tokens);
        }
    }
}

/// Refuses an ambiguous token table (difference 39): two entries with one name, which the audit
/// log could not tell apart, and one token file under two roles, which would grant whichever
/// entry matches first. Each clash is reported at the later entry and names the earlier one. A
/// file is compared by its lexically cleaned path here; the token load compares the files
/// themselves, which also catches links and other spellings.
fn validate_token_clashes(report: &mut Report<'_>, tokens: &[ApiToken]) {
    for (index, token) in tokens.iter().enumerate() {
        let entry = format!("auth.api_tokens[{index}]");
        let earlier = tokens.get(..index).unwrap_or_default();
        if !token.name.trim().is_empty()
            && let Some(first) = earlier.iter().position(|other| other.name == token.name)
        {
            let message = format!(
                "{}: duplicate name; auth.api_tokens[{first}] has the same name",
                quote(&token.name)
            );
            report.push(&format!("{entry}.name"), &[&entry], message);
        }
        let Some(file) = cleaned_file(token).filter(|_| is_role(&token.role)) else {
            continue;
        };
        let clash = earlier.iter().enumerate().find(|(_, other)| {
            is_role(&other.role)
                && other.role != token.role
                && cleaned_file(other).as_deref() == Some(file.as_str())
        });
        if let Some((first, other)) = clash {
            let message = format!(
                "{}: the token file of auth.api_tokens[{first}] ({}, role {}) under role {}; one \
                 token file holds one role",
                quote(&token.token_file.to_string_lossy()),
                quote(&other.name),
                other.role,
                token.role,
            );
            report.push(&format!("{entry}.token_file"), &[&entry], message);
        }
    }
}

/// The entry's token file, lexically cleaned (Go's `filepath.Clean`); none when it is unset.
fn cleaned_file(token: &ApiToken) -> Option<String> {
    let path = token.token_file.to_string_lossy();
    (!path.trim().is_empty()).then(|| go_path::clean(&path))
}

fn is_role(role: &str) -> bool {
    matches!(role, "viewer" | "admin")
}
