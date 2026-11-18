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

//! Go's `validateAudit` and `validateRegistries`: where the controller sends audit events and
//! whose registry credentials it holds. A secret is never inline, and a URL that could never
//! deliver is refused at load rather than on every delivery.

use config_layer::text::quote;

use super::{Report, hostnorm, url};
use crate::config::AuditSinkKind;

pub(super) fn validate_audit(report: &mut Report<'_>) {
    for (index, sink) in report.config().audit.sinks.iter().enumerate() {
        let entry = format!("audit.sinks[{index}]");
        let fallback = [entry.as_str()];
        if !sink.token.is_empty() {
            report.push(
                &format!("{entry}.token"),
                &fallback,
                "inline token is not allowed — use token_file (Docker secret)",
            );
        }
        if report.decoded.is_refused(&format!("{entry}.type")) {
            continue;
        }
        match sink.kind {
            AuditSinkKind::Webhook => {
                let path = format!("{entry}.url");
                if let Some(rule) = webhook_url_rule(&sink.url) {
                    report.push(&path, &fallback, rule);
                }
            }
            AuditSinkKind::Syslog => {
                if sink.address.is_empty() {
                    report.push(
                        &format!("{entry}.address"),
                        &fallback,
                        "syslog sink requires address (udp://host:port or tcp://host:port)",
                    );
                }
            }
        }
    }
}

/// What is wrong with a webhook sink's URL, if anything. `url.Parse` alone accepts a relative
/// path, a URL without a host and any scheme; userinfo in it would leak through the
/// unauthenticated `/readyz` and the logs. The URL is not repeated in the text: it may carry a
/// credential (difference 5).
fn webhook_url_rule(raw: &str) -> Option<String> {
    if raw.is_empty() {
        return Some("webhook sink requires url".to_owned());
    }
    match url::parse(raw) {
        Err(reason) => Some(format!("webhook url cannot be parsed: {reason}")),
        Ok(parsed)
            if !matches!(parsed.scheme.as_str(), "http" | "https")
                || parsed.hostname().is_empty() =>
        {
            Some("webhook url must be an absolute http:// or https:// URL with a host".to_owned())
        }
        Ok(parsed) if parsed.has_user => {
            Some("webhook url must not embed credentials — use token_file".to_owned())
        }
        Ok(_) => None,
    }
}

/// A blank host is refused rather than read as Docker Hub, as the normalizer would: an operator
/// who writes a registry entry must name a registry. Duplicate aliases are the credential store's
/// to find, since it sees every host.
pub(super) fn validate_registries(report: &mut Report<'_>) {
    for (index, registry) in report.config().registries.iter().enumerate() {
        let path = format!("registries[{index}].host");
        let entry = format!("registries[{index}]");
        if registry.host.trim().is_empty() {
            report.push(&path, &[&entry], "must not be empty");
        } else if let Err(error) = hostnorm::normalize(&registry.host) {
            report.push(&path, &[], format!("{}: {error}", quote(&registry.host)));
        }
    }
}
