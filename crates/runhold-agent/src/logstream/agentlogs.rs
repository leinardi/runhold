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

//! The agent's own log, from its ring (`agentlogs.go`).

use runhold_docker::CallContext;
use runhold_protocol::go_json::GoTime;
use runhold_protocol::wire::{ErrorCode, LogLine};

use super::{LogStreams, Stopper, send_chunk, send_end};
use crate::logger::{Line, Ring, Subscription};
use crate::outbound::Outbound;

/// The most line text one `logs.chunk` frame carries (`maxAgentLogsChunkBytes`), well under the
/// wire's message limit: the snapshot can be the whole ring.
const MAX_CHUNK_BYTES: usize = 256 << 10;

/// What every agent line reports as its source: the agent writes one stream, its stdout.
const AGENT_LOGS_STREAM: &str = "stdout";

impl LogStreams {
    /// Streams this agent's own log from `ring` (`StartAgentLogs`): the last `tail` retained
    /// lines (all of them for 0), then, with `follow`, every later line until stopped. A ring
    /// already feeding its most readers refuses with `too_many_streams`, rather than starting a
    /// reader that would slow the logger for everyone. A refusal's end is sent before this
    /// returns, as Go sends it before the action's result.
    pub async fn start_agent_logs(
        &self,
        cx: &CallContext,
        stream_id: &str,
        ring: Option<&Ring>,
        tail: usize,
        follow: bool,
        outbound: Outbound,
    ) {
        let Some(ring) = ring else {
            let refusal = "this agent does not retain its logs".to_owned();
            send_end(stream_id, "error", ErrorCode::Internal, refusal, &outbound).await;
            return;
        };
        let (snapshot, subscription) = if follow {
            let Ok((snapshot, subscription)) = ring.snapshot_and_subscribe(tail) else {
                send_end(
                    stream_id,
                    "refused",
                    ErrorCode::TooManyStreams,
                    "this agent already serves as many log readers as it allows".to_owned(),
                    &outbound,
                )
                .await;
                return;
            };
            (snapshot, Some(subscription))
        } else {
            (ring.snapshot(tail), None)
        };
        let stream = cx.with_cancel();
        // A stop frees the ring's reader slot at once: a controller reclaiming an abandoned
        // stream sends the stop and the next start back to back.
        self.register(
            stream_id,
            Stopper {
                cx: stream.clone(),
                reader: subscription.as_ref().map(Subscription::canceller),
            },
        );
        let (streams, stream_id) = (self.clone(), stream_id.to_owned());
        tokio::spawn(async move {
            follow_ring(&stream, &stream_id, snapshot, subscription, &outbound).await;
            streams.unregister(&stream_id, &stream);
        });
    }
}

/// The snapshot, then the followed lines. A failed send ends the stream without a log line:
/// this stream carries the agent's own log, and the line would be the next one it sends.
async fn follow_ring(
    cx: &CallContext,
    stream_id: &str,
    snapshot: Vec<Line>,
    subscription: Option<Subscription>,
    outbound: &Outbound,
) {
    if !send_lines(stream_id, &snapshot, outbound).await {
        return;
    }
    let Some(mut subscription) = subscription else {
        send_end(
            stream_id,
            "eof",
            ErrorCode::default(),
            String::new(),
            outbound,
        )
        .await;
        return;
    };
    loop {
        let line = tokio::select! {
            _ = cx.done() => {
                send_end(stream_id, "stopped", ErrorCode::default(), String::new(), outbound).await;
                return;
            }
            line = subscription.lines.recv() => line,
        };
        let Some(line) = line else {
            // Closed by a stop, or dropped for falling behind the logger; the second says so,
            // since resuming silently would hide the lines lost.
            let reason = if cx.err().is_none() && subscription.overflowed() {
                "overflow"
            } else {
                "stopped"
            };
            send_end(
                stream_id,
                reason,
                ErrorCode::default(),
                String::new(),
                outbound,
            )
            .await;
            return;
        };
        // The lines already waiting go in the same frame, so a burst is one frame.
        let mut batch = vec![line];
        while let Ok(line) = subscription.lines.try_recv() {
            batch.push(line);
        }
        if !send_lines(stream_id, &batch, outbound).await {
            return;
        }
    }
}

/// Sends `lines` as frames of at most [`MAX_CHUNK_BYTES`] of text; false when a send failed.
async fn send_lines(stream_id: &str, lines: &[Line], outbound: &Outbound) -> bool {
    let mut chunk = Vec::new();
    let mut chunk_bytes = 0;
    for line in lines {
        if chunk_bytes + line.text.len() > MAX_CHUNK_BYTES && !chunk.is_empty() {
            if send_chunk(stream_id, std::mem::take(&mut chunk), outbound)
                .await
                .is_err()
            {
                return false;
            }
            chunk_bytes = 0;
        }
        chunk.push(LogLine {
            ts: GoTime::utc(line.ts).rfc3339_nano(),
            stream: AGENT_LOGS_STREAM.to_owned(),
            line: line.text.clone(),
            ..LogLine::default()
        });
        chunk_bytes += line.text.len();
    }
    chunk.is_empty() || send_chunk(stream_id, chunk, outbound).await.is_ok()
}
