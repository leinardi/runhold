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

//! A read-only inspect on an agent, its document written back redacted (`inspectdispatch`).
//!
//! Every `/inspect` route asks the same question and fails the same ways: the agent may not
//! answer, the daemon may refuse, or the agent may answer with nothing at all, which is not an
//! empty object. Inspects are reads: they go through [`Dispatcher::call`], which takes no lease and
//! records no audit event.

use axum::body::Body;
use http::header::CONTENT_TYPE;
use http::{HeaderValue, StatusCode};
use runhold_protocol::redact;
use runhold_protocol::wire::ActionStatus;

use super::{CODE_ACTION_FAILED, CONTENT_TYPE_JSON, Response, dispatch_error, error};
use crate::dispatcher::{CallOptions, Dispatcher};

/// Dispatches the inspect `options` describe and answers its redacted document (`Write`).
pub async fn write(dispatcher: &Dispatcher, options: &CallOptions) -> Response {
    match fetch(dispatcher, options).await {
        Ok(document) => {
            let mut response = Response::new(Body::from(document));
            response
                .headers_mut()
                .insert(CONTENT_TYPE, HeaderValue::from_static(CONTENT_TYPE_JSON));
            response
        }
        Err(refused) => *refused,
    }
}

/// Dispatches the inspect `options` describe and returns the agent's document, every
/// environment value and every log-driver option not known to be safe redacted
/// (`redact::inspect_env`) (`Fetch`).
///
/// # Errors
///
/// The answer to write instead: the dispatch's failure, the agent's refusal (500 with its own
/// code), no output (502 `no_output`), or a document that is not JSON (502 `bad_agent_output`,
/// never sent, since one that cannot be read cannot be redacted either).
pub async fn fetch(
    dispatcher: &Dispatcher,
    options: &CallOptions,
) -> Result<Vec<u8>, Box<Response>> {
    let result = dispatcher.call(options).await.map_err(|failure| {
        Box::new(dispatch_error(
            &format!("dispatch {}", options.action.as_str()),
            &failure,
        ))
    })?;
    if result.status == ActionStatus::Failure {
        return Err(Box::new(match &result.error {
            Some(failure) => error(
                StatusCode::INTERNAL_SERVER_ERROR,
                failure.code.as_str(),
                &failure.message,
            ),
            None => error(
                StatusCode::INTERNAL_SERVER_ERROR,
                CODE_ACTION_FAILED,
                "action failed",
            ),
        }));
    }
    let inline = result
        .output_ref
        .as_ref()
        .map(|output| output.inline.as_slice())
        .filter(|inline| !inline.is_empty())
        .ok_or_else(|| {
            Box::new(error(
                StatusCode::BAD_GATEWAY,
                "no_output",
                "agent returned empty inspect payload",
            ))
        })?;
    redact::inspect_env(inline).map_err(|_| {
        Box::new(error(
            StatusCode::BAD_GATEWAY,
            "bad_agent_output",
            "agent returned an inspect payload that is not a JSON document",
        ))
    })
}
