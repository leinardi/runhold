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
//! Read-time views the API handlers serve from more than one source (Go's `api/serviceview`,
//! `releaseview`, `consumerview`, `imageview` and the workloads derivation); each lands with
//! the phase whose routes read it.

pub mod consumer_view;
pub mod image_view;
pub mod release_view;
pub mod service_view;
pub mod workloads;
