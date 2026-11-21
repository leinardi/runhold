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
//! `image_checks`: the latest registry check per resolved reference and platform
//! (`db.ImageCheck`). The queries arrive with the engine that writes the rows and the handlers
//! that read them; the derivations that read a row (`crate::image::state`) need only its shape.

/// One platform's latest check of a resolved reference (`db.ImageCheck`).
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct ImageCheck {
    /// The reference the engine resolved, the row's key with `platform`.
    pub image_ref: String,
    /// `os/arch[/variant]`.
    pub platform: String,
    /// The platform manifest's digest, when the check resolved one.
    pub remote_digest: Option<String>,
    /// The manifest list's digest above it, when there is one.
    pub index_digest: Option<String>,
    /// The classified failure of the latest attempt; empty or absent on success.
    pub failure_class: Option<String>,
    /// The failure's redacted detail.
    pub failure_detail: Option<String>,
    /// The latest attempt, Unix seconds.
    pub last_check_at: i64,
    /// The latest success, Unix seconds.
    pub last_success_at: Option<i64>,
    /// Whether the check ran without a credential (0 or 1).
    pub anonymous: i64,
    /// The image's compressed size, when the registry reported it.
    pub size_bytes: Option<i64>,
}
