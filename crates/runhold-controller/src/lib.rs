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

//! The controller: the REST API, auth, inventory, audit log and agent hub.
//!
//! Ported in M4 and M5 (docs/features/technical-stack/rust.md, Workspace layout): M4 phase 1 brings
//! the binary, the command line, the configuration, the logger, the metric calls and the startup
//! and shutdown skeleton; the database, auth, the HTTP surface, the agent hub, the dispatcher and
//! the terminals plug into it in the phases after. It never links the Docker SDK: the Docker types
//! it needs live in `runhold-protocol`.

pub mod api;
pub mod audit;
pub mod auth;
pub mod cli;
pub mod clientip;
pub mod compose_plan;
pub mod config;
pub mod controller;
pub mod db;
pub mod dispatcher;
pub mod eventbus;
pub mod http;
pub mod hub;
pub mod image;
pub mod inventory;
pub mod logger;
pub mod maintenance;
pub mod metrics;
pub mod notify;
pub mod problems;
pub mod projections;
pub mod ratelimit;
pub mod shutdown;
pub mod terminal;
pub mod wsticket;
