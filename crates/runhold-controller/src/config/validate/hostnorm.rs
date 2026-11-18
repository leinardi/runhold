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

//! `internal/registry/hostnorm.Normalize`, the key the registry credential store files a host
//! under: lowercased, without a scheme or trailing slashes, Docker Hub's aliases folded into
//! `index.docker.io`, and otherwise a URI authority as go-containerregistry's `name.NewRegistry`
//! checks one (`url.Parse("//" + name)` parses, and its host is the name unchanged).

use super::url;

/// go-containerregistry's `name.DefaultRegistry`.
const DOCKER_HUB: &str = "index.docker.io";

/// The names of Docker Hub; the last is `https://index.docker.io/v1/` once stripped.
const DOCKER_HUB_ALIASES: &[&str] = &[
    "docker.io",
    "index.docker.io",
    "registry-1.docker.io",
    "index.docker.io/v1",
];

/// The registry `host` names.
///
/// # Errors
///
/// Go's reason, naming `host`, for a host that strips down to nothing or is not an authority.
pub(super) fn normalize(host: &str) -> Result<String, String> {
    let original = host.trim();
    let lower = original.to_lowercase();
    let without_scheme = lower.strip_prefix("https://").unwrap_or(&lower);
    let without_scheme = without_scheme
        .strip_prefix("http://")
        .unwrap_or(without_scheme);
    let trimmed = without_scheme.trim_end_matches('/');
    if trimmed.is_empty() {
        if original.is_empty() {
            return Ok(DOCKER_HUB.to_owned());
        }
        return Err(format!(
            "registry host {host:?}: strips down to an empty authority"
        ));
    }
    if DOCKER_HUB_ALIASES.contains(&trimmed) {
        return Ok(DOCKER_HUB.to_owned());
    }
    match url::parse(&format!("//{trimmed}")) {
        Ok(parsed) if parsed.host == trimmed.as_bytes() => Ok(trimmed.to_owned()),
        Ok(_) | Err(_) => Err(format!(
            "registry host {host:?}: registries must be valid RFC 3986 URI authorities: {trimmed}"
        )),
    }
}
