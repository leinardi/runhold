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

//! A webhook receiver on the host's loopback, adapted from Go's `newWebhookSink`
//! (`test/integration/helpers_webhook_test.go`) and the inline receiver of
//! `TestAudit_WebhookSink`: it answers every request 200 and keeps each body that decodes as
//! JSON, in arrival order. The controller under test runs on this host, so it reaches the
//! receiver at `127.0.0.1`.

use std::time::Duration;

use serde_json::Value;
use testenv_core::context::Context;
use tokio::sync::mpsc;

use crate::Error;
use crate::http_stub::{Response, StubServer};
use crate::wait::go_duration;

/// A running receiver; it stops accepting when dropped.
#[derive(Debug)]
pub struct WebhookReceiver {
    server: StubServer,
    received: mpsc::UnboundedReceiver<Value>,
}

impl WebhookReceiver {
    /// Listens on `127.0.0.1:<free port>`.
    ///
    /// # Errors
    ///
    /// The listener could not be bound.
    pub async fn start() -> Result<Self, Error> {
        let (sender, received) = mpsc::unbounded_channel();
        let server = StubServer::start(move |request| {
            // As Go's helpers: a body that is not JSON is answered and not kept.
            if let Ok(payload) = serde_json::from_slice::<Value>(&request.body) {
                // The receiver half lives as long as the server, so a send cannot fail first.
                let _ = sender.send(payload);
            }
            Response::new(200)
        })
        .await?;
        Ok(Self { server, received })
    }

    /// The URL to configure as the webhook: `http://127.0.0.1:<port>`.
    #[must_use]
    pub fn url(&self) -> String {
        self.server.base_url()
    }

    /// The next payload received, waiting up to `timeout` for it.
    ///
    /// # Errors
    ///
    /// Nothing arrived within `timeout`, or `ctx` ended.
    pub async fn next(&mut self, ctx: &Context, timeout: Duration) -> Result<Value, String> {
        match ctx
            .run(tokio::time::timeout(timeout, self.received.recv()))
            .await
        {
            Err(ended) => Err(format!("webhook: {ended}")),
            Ok(Err(_)) => Err(format!(
                "webhook: nothing received within {}",
                go_duration(timeout)
            )),
            Ok(Ok(None)) => Err("webhook: the receiver stopped".to_owned()),
            Ok(Ok(Some(payload))) => Ok(payload),
        }
    }
}

#[cfg(test)]
mod tests {
    use std::time::Duration;

    use testenv_core::context::Context;

    use super::WebhookReceiver;

    /// Each JSON body is answered 200 and handed out in arrival order; a body that is not JSON is
    /// answered 200 and not kept; with nothing left, `next` times out.
    #[tokio::test]
    async fn keeps_json_bodies_in_order_and_answers_200() {
        let mut receiver = WebhookReceiver::start().await.unwrap();
        let client = reqwest::Client::builder().no_proxy().build().unwrap();
        for body in [r#"{"n":1}"#, "not json", r#"{"n":2}"#] {
            let response = client.post(receiver.url()).body(body).send().await.unwrap();
            assert_eq!(response.status().as_u16(), 200, "body {body:?}");
        }
        let ctx = Context::background();
        let short = Duration::from_millis(50);
        assert_eq!(receiver.next(&ctx, short).await.unwrap()["n"], 1);
        assert_eq!(receiver.next(&ctx, short).await.unwrap()["n"], 2);
        let error = receiver.next(&ctx, short).await.unwrap_err();
        assert!(error.contains("nothing received within 50ms"), "{error}");
    }
}
