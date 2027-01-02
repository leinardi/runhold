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

//! The HTTP surface (`internal/server`): the route table and its router, the middleware in Go's
//! order, authentication per mode and the CSRF rule, the capped body reader, the WebSocket
//! upgrade, the embedded SPA, and service-kit's server with the controller's settings; and, for the
//! requests the controller makes itself, its HTTP [`client`].
//!
//! The pieces, outermost first, as `buildRouter` stacks them:
//!
//! 1. [`middleware`]: the request ID, panic recovery and the security headers on every answer,
//!    then `GET` for `HEAD`, and under `/api` `Cache-Control: no-store` and the JSON 404 and 405;
//! 2. [`router`]: the route table, each route in its Go group (public, ticket, protected, admin,
//!    or the SPA catch-all), every Go route listed and served;
//! 3. [`auth`]: the configured mode's check, then the CSRF header rule for ambient credentials,
//!    then the group's role.
//!
//! The operation tracker Go's router installs third (`withOperationTracker`) is no layer here:
//! `Services` hands the one tracker to the dispatcher and the revocation (finding 121).

pub mod auth;
pub mod body;
pub mod client;
pub mod middleware;
pub mod router;
pub mod server;
pub mod spa;
pub mod upgrade;

pub mod meta;

use axum::response::Response;

/// The answer that ends a request before its handler: a refused credential, CSRF header, role or
/// handshake. Boxed, as a [`Response`] is too large to travel in an `Err`.
#[derive(Debug)]
pub struct Rejection(Box<Response>);

impl Rejection {
    /// The response to send.
    #[must_use]
    pub fn into_response(self) -> Response {
        *self.0
    }
}

impl From<Response> for Rejection {
    fn from(response: Response) -> Self {
        Self(Box::new(response))
    }
}
