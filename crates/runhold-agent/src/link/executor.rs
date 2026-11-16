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

//! What answers an `action.request` (`executor.Executor`), and, for the link's tests, an
//! executor that knows no action.

use futures_util::future::BoxFuture;
use runhold_docker::CallContext;
use runhold_protocol::wire::{ActionRequestPayload, ActionResultPayload};

/// Runs one action and says how it went, its operation ID echoed.
pub trait Executor: Send + Sync {
    /// The action's result.
    fn execute<'call>(
        &'call self,
        cx: &'call CallContext,
        request: ActionRequestPayload,
    ) -> BoxFuture<'call, ActionResultPayload>;
}

#[cfg(test)]
pub use self::test_double::NoActions;

#[cfg(test)]
mod test_double {
    use futures_util::future::BoxFuture;
    use runhold_docker::CallContext;
    use runhold_protocol::go_text;
    use runhold_protocol::wire::{
        ActionRequestPayload, ActionResultPayload, ActionStatus, ErrorCode, ErrorPayload,
    };

    use super::Executor;

    /// Knows no action yet: every request fails as Go's executor fails one it does not know, with
    /// `unknown action "<name>"`. The link's tests run on it.
    #[derive(Debug, Clone, Copy, Default)]
    pub struct NoActions;

    impl Executor for NoActions {
        fn execute<'call>(
            &'call self,
            _cx: &'call CallContext,
            request: ActionRequestPayload,
        ) -> BoxFuture<'call, ActionResultPayload> {
            Box::pin(async move {
                ActionResultPayload {
                    status: ActionStatus::Failure,
                    error: Some(ErrorPayload {
                        code: ErrorCode::Internal,
                        message: format!(
                            "unknown action {}",
                            go_text::quote(request.action.as_str())
                        ),
                    }),
                    operation_id: request.operation_id,
                    ..ActionResultPayload::default()
                }
            })
        }
    }
}
