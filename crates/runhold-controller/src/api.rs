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

//! The REST API's handlers (`internal/api`): the shared answers every handler writes
//! ([`common`], Go's `apierr`), and each resource's handlers as the phase that ports it adds them.

pub mod agents;
pub mod common;
pub mod stream;

/// What the ported handlers run on, built once by the controller and shared by every request.
#[derive(Debug, Clone)]
pub struct Services {
    /// The agent hub: the agents' sockets.
    pub hub: crate::hub::Hub,
    /// Enrollment and the agents list.
    pub agents: agents::Handler,
    /// The ticket route.
    pub tickets: stream::Tickets,
    /// The event stream.
    pub events: stream::Events,
    /// The tickets the ticket routes redeem, the store [`Services::tickets`] issues from.
    pub tickets_store: crate::wsticket::Store,
}

#[cfg(test)]
impl Services {
    /// The bootstrap token of [`Services::for_tests`] (`bodies.json`'s).
    pub(crate) const TEST_BOOTSTRAP: &'static str = "test-bootstrap-token";

    /// Services over `db` for a router test: enrollment open with [`Self::TEST_BOOTSTRAP`] and
    /// never throttled, the hub on the test clock, a body deadline of `body_deadline`.
    pub(crate) fn for_tests(db: sqlx::SqlitePool, body_deadline: std::time::Duration) -> Self {
        use std::sync::Arc;
        let clock = crate::hub::testing::test_clock();
        let bus = crate::eventbus::Bus::new();
        let hub = crate::hub::Hub::new(
            db.clone(),
            Some(bus.clone()),
            Arc::clone(&clock),
            Arc::new(crate::metrics::Noop),
            crate::hub::PingConfig::default(),
        );
        let tickets_store = crate::wsticket::Store::new(Arc::clone(&clock));
        Self {
            hub,
            agents: agents::Handler::new(
                db,
                Arc::clone(&clock),
                crate::config::Secret::from(Self::TEST_BOOTSTRAP.to_owned()),
                Arc::new(agents::tests::AllowAll),
                body_deadline,
            ),
            tickets: stream::Tickets::new(tickets_store.clone(), body_deadline),
            events: stream::Events::new(bus, clock),
            tickets_store,
        }
    }

    /// Services whose database is never opened, for a router test that reaches no handler
    /// reading one.
    pub(crate) fn detached() -> Self {
        let db = sqlx::sqlite::SqlitePoolOptions::new()
            .connect_lazy("sqlite::memory:")
            .expect("a lazy pool");
        Self::for_tests(db, crate::http::body::DEADLINE)
    }
}
