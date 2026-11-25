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

//! The browser's terminal socket (`internal/api/terminal`): `GET /api/stream/terminal`, and the
//! session list and end in [`sessions`].
//!
//! Closing the socket detaches; it does not end the session, whose PTY lives until it is ended,
//! times out, or its agent goes away. Nothing written here is logged or stored: the bytes go from
//! the session's ring to the socket and nowhere else.

use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use axum::body::Body;
use futures_util::stream::{SplitSink, SplitStream};
use futures_util::{SinkExt as _, StreamExt as _};
use http::{Request, StatusCode};
use runhold_protocol::wire::MAX_MESSAGE_BYTES;
use service_kit::tokio_util::task::TaskTracker;
use tokio::sync::mpsc;
use tokio::time::{Instant, timeout, timeout_at};
use tokio_tungstenite::tungstenite::protocol::frame::CloseFrame;
use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;
use tokio_tungstenite::tungstenite::{Error as WsError, Message, error::CapacityError};

use crate::api::common::{self, Response};
use crate::auth::identity::Identity;
use crate::dispatcher::Tracker;
use crate::http::upgrade::{self, Options, Socket, read_limited};
use crate::terminal::{AttachParams, Attachment, Manager, StartParams, TerminalError, reason};

mod frames;
pub mod sessions;

#[cfg(test)]
pub(crate) mod tests;

use frames::{ErrorFrame, decode_client_frame, translate};

/// How long the server waits for a valid browser frame before treating the socket as gone and
/// detaching (`BrowserReadDeadline`). The browser's own ping refreshes it; a socket-level ping
/// does not. A throttled background tab can pass it, which detaches rather than ends.
pub const BROWSER_READ_DEADLINE: Duration = Duration::from_secs(120);

/// One write's bound (`writeTimeout`): the narrow case of a write that never completes, where the
/// acknowledgements catch a browser that stopped reading.
const WRITE_TIMEOUT: Duration = Duration::from_secs(10);

/// How long a close waits for the peer's answer (coder/websocket's close timeout).
const CLOSE_WAIT: Duration = Duration::from_secs(5);

/// The size a start or attach asks for when the query has none (`defaultCols`, `defaultRows`).
const DEFAULT_COLS: u16 = 80;
const DEFAULT_ROWS: u16 = 24;

/// Pending pongs (`pongBufSize`): a keepalive, so a stale duplicate is dropped.
const PONG_BUFFER: usize = 1;

/// Handler-originated notices waiting for the writer (`sideBufSize`).
const SIDE_BUFFER: usize = 4;

/// The terminal routes (`Handler`).
#[derive(Clone)]
pub struct Handler {
    manager: Manager,
    tracker: TaskTracker,
    operations: Tracker,
    read_deadline: Duration,
}

impl std::fmt::Debug for Handler {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Handler")
            .field("read_deadline", &self.read_deadline)
            .finish_non_exhaustive()
    }
}

/// What a socket's request asked for, read from its query before the upgrade.
#[derive(Debug, Clone, Default)]
struct OpenRequest {
    container_id: String,
    cmd: String,
    session_id: String,
    previous_attachment_id: String,
    takeover: bool,
    cols: u16,
    rows: u16,
}

impl OpenRequest {
    fn from_query(query: Option<&str>) -> Self {
        let value = |name| common::query_value(query, name).unwrap_or_default();
        Self {
            container_id: value("containerId"),
            cmd: value("cmd"),
            session_id: value("sessionId"),
            previous_attachment_id: value("previousAttachmentId"),
            takeover: value("takeover") == "true",
            cols: parse_dimension(&value("cols"), DEFAULT_COLS),
            rows: parse_dimension(&value("rows"), DEFAULT_ROWS),
        }
    }
}

/// A dimension as `strconv.ParseUint(raw, 10, 16)` reads it, `fallback` when it does not
/// (`parseDimension`).
fn parse_dimension(raw: &str, fallback: u16) -> u16 {
    if raw.is_empty() || !raw.bytes().all(|byte| byte.is_ascii_digit()) {
        return fallback;
    }
    raw.parse().unwrap_or(fallback)
}

/// The browser's code and message for an open that failed (`classifyStartErr`): the browser's
/// whole basis for retrying, prompting or stopping, so each outcome has its own.
fn classify(error: &TerminalError) -> (String, String) {
    let (code, message) = match error {
        TerminalError::PreviousAborted(why) => {
            return (
                why.clone(),
                format!("the previous attachment was replaced: {why}"),
            );
        }
        TerminalError::ContainerNotFound => ("not_found", "container not found"),
        TerminalError::NoAgent => ("no_agent", "no agent is managing this container"),
        TerminalError::Disabled => ("terminal_disabled", "terminal sessions are disabled"),
        TerminalError::SessionNotFound => ("session_not_found", "terminal session not found"),
        TerminalError::NotOwner => (
            "not_owner",
            "this terminal session belongs to another identity",
        ),
        TerminalError::SessionStarting => {
            ("session_starting", "the terminal session is still starting")
        }
        TerminalError::SessionEnding => ("session_ending", "the terminal session is ending"),
        TerminalError::AlreadyAttached => (
            "already_attached",
            "the terminal session is attached elsewhere",
        ),
        TerminalError::SessionLimit => (
            "session_limit",
            "the terminal session limit has been reached",
        ),
        TerminalError::Closing => ("closing", "the controller is shutting down"),
        TerminalError::StaleAttachment
        | TerminalError::OutboundFull
        | TerminalError::Lookup { .. }
        | TerminalError::Audit { .. }
        | TerminalError::Send { .. }
        | TerminalError::Build(_)
        | TerminalError::Timeout => ("internal", "failed to start terminal session"),
    };
    (code.to_owned(), message.to_owned())
}

impl Handler {
    /// The routes over `manager`, the end route's work admitted by `operations`.
    #[must_use]
    pub fn new(manager: Manager, operations: Tracker) -> Self {
        Self {
            manager,
            tracker: TaskTracker::new(),
            operations,
            read_deadline: BROWSER_READ_DEADLINE,
        }
    }

    /// The routes with a shorter read deadline, for a test of it.
    #[cfg(test)]
    #[must_use]
    pub(crate) fn with_read_deadline(mut self, read_deadline: Duration) -> Self {
        self.read_deadline = read_deadline;
        self
    }

    /// The session manager.
    #[must_use]
    pub const fn manager(&self) -> &Manager {
        &self.manager
    }

    /// `GET /api/stream/terminal` (`StreamHandler`): a new session with `containerId`, or a
    /// re-attach with `sessionId`. The same client reconnecting names the attachment it held in
    /// `previousAttachmentId`; another connection of the owner claims a live one with
    /// `takeover=true`. Refused before the upgrade when terminals are off.
    pub fn connect(&self, identity: Option<&Identity>, request: &mut Request<Body>) -> Response {
        if !self.manager.enabled() {
            return common::error(
                StatusCode::FORBIDDEN,
                "terminal_disabled",
                "terminal sessions are disabled",
            );
        }
        let Some(identity) = identity.cloned() else {
            return common::unauthenticated();
        };
        let open = OpenRequest::from_query(request.uri().query());
        let handler = self.clone();
        let response = upgrade::accept(
            request,
            Options {
                read_limit: MAX_MESSAGE_BYTES,
            },
            &self.tracker,
            move |socket| async move { handler.serve(socket, identity, open).await },
        );
        if response.status() != StatusCode::SWITCHING_PROTOCOLS {
            tracing::warn!(
                status = response.status().as_u16(),
                "terminal: websocket accept failed"
            );
        }
        response
    }

    /// Starts or attaches (`open`).
    async fn open(
        &self,
        identity: &Identity,
        open: OpenRequest,
    ) -> Result<Attachment, TerminalError> {
        if open.session_id.is_empty() {
            return self
                .manager
                .start(
                    identity,
                    StartParams {
                        container_id: open.container_id,
                        cmd: open.cmd,
                        cols: open.cols,
                        rows: open.rows,
                    },
                )
                .await;
        }
        self.manager
            .attach(
                identity,
                AttachParams {
                    session_id: open.session_id,
                    previous_attachment_id: open.previous_attachment_id,
                    takeover: open.takeover,
                    cols: open.cols,
                    rows: open.rows,
                },
            )
            .await
    }

    async fn serve(self, socket: Socket, identity: Identity, open: OpenRequest) {
        let (mut sink, mut stream) = socket.split();
        let attachment = match self.open(&identity, open).await {
            Ok(attachment) => attachment,
            Err(error) => {
                let (code, message) = classify(&error);
                if let Some(text) = frames::encode(&ErrorFrame::new(&code, &message))
                    && let Err(failure) = sink.send(Message::text(text)).await
                {
                    tracing::warn!(err = %failure, "terminal: write start error frame");
                }
                close(
                    &mut sink,
                    CloseFrame {
                        code: CloseCode::Normal,
                        reason: "".into(),
                    },
                )
                .await;
                let _ = timeout(CLOSE_WAIT, drain_until_close(&mut stream)).await;
                return;
            }
        };
        let (pongs, pong_queue) = mpsc::channel(PONG_BUFFER);
        let (notices, notice_queue) = mpsc::channel(SIDE_BUFFER);
        let closing = Arc::new(Mutex::new(None));
        let peer_closed = Arc::new(AtomicBool::new(false));
        let mut reading = tokio::spawn(read_loop(
            self.manager.clone(),
            stream,
            attachment.clone(),
            Channels {
                pongs,
                notices,
                closing: Arc::clone(&closing),
                peer_closed: Arc::clone(&peer_closed),
            },
            self.read_deadline,
        ));
        write_loop(
            &mut sink,
            &attachment,
            pong_queue,
            notice_queue,
            &mut reading,
        )
        .await;
        attachment.writer_done();
        // Detach, not stop: the session outlives the socket. Naming the attachment makes it
        // nothing when this connection was already replaced.
        self.manager
            .detach(
                &attachment.session_id,
                &attachment.id,
                reason::CLIENT_DISCONNECTED,
            )
            .await;
        let close_frame = closing
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
            .take();
        if let Some(frame) = close_frame {
            close(&mut sink, frame).await;
        } else if peer_closed.load(Ordering::Acquire) {
            // The browser closed: tungstenite queued the echo of its close frame when it read it
            // and sends it on the next flush, as coder/websocket's read answers a close.
            let _ = timeout(CLOSE_WAIT, sink.flush()).await;
        }
        reading.abort();
    }
}

/// Where the reader hands the writer what it must answer.
struct Channels {
    pongs: mpsc::Sender<()>,
    notices: mpsc::Sender<(&'static str, &'static str)>,
    /// The close the read ended on, set before the reader detaches: the detach aborts the
    /// writer, which then writes it.
    closing: Arc<Mutex<Option<CloseFrame>>>,
    /// Whether the read ended on the browser's own close frame, whose echo is still to be sent.
    peer_closed: Arc<AtomicBool>,
}

/// Browser to controller (`readLoop`). Each message is awaited until a deadline set before it,
/// which a control frame does not move, so a socket whose peer vanished without a reset is
/// noticed. Its end detaches at once, with why: a writer blocked on a socket nobody reads must
/// be released now.
async fn read_loop(
    manager: Manager,
    mut stream: SplitStream<Socket>,
    attachment: Attachment,
    channels: Channels,
    read_deadline: Duration,
) {
    let (why, close_frame) = loop {
        let deadline = Instant::now() + read_deadline;
        let message = loop {
            match timeout_at(deadline, stream.next()).await {
                Err(_) => break Err((reason::READ_DEADLINE, None)),
                Ok(Some(Ok(Message::Text(text)))) => break Ok(text.as_bytes().to_vec()),
                // wsjson.Read decodes a binary message as it does a text one.
                Ok(Some(Ok(Message::Binary(bytes)))) => break Ok(bytes.to_vec()),
                Ok(Some(Ok(Message::Ping(_) | Message::Pong(_) | Message::Frame(_)))) => {}
                Ok(Some(Err(WsError::Capacity(CapacityError::MessageTooLong { .. })))) => {
                    break Err((
                        reason::CLIENT_DISCONNECTED,
                        Some(read_limited(MAX_MESSAGE_BYTES)),
                    ));
                }
                Ok(Some(Ok(Message::Close(_)))) => {
                    channels.peer_closed.store(true, Ordering::Release);
                    break Err((reason::CLIENT_DISCONNECTED, None));
                }
                Ok(Some(Err(_)) | None) => {
                    break Err((reason::CLIENT_DISCONNECTED, None));
                }
            }
        };
        let message = match message {
            Ok(message) => message,
            Err(ended) => break ended,
        };
        let Some(frame) = decode_client_frame(&message) else {
            break (
                reason::CLIENT_DISCONNECTED,
                Some(CloseFrame {
                    code: CloseCode::Invalid,
                    reason: "failed to unmarshal JSON".into(),
                }),
            );
        };
        handle_client_frame(&manager, &attachment, frame, &channels).await;
    };
    *channels
        .closing
        .lock()
        .unwrap_or_else(std::sync::PoisonError::into_inner) = close_frame;
    manager
        .detach(&attachment.session_id, &attachment.id, why)
        .await;
}

/// One browser frame (`handleClientFrame`); an unknown type is ignored.
async fn handle_client_frame(
    manager: &Manager,
    attachment: &Attachment,
    frame: frames::ClientFrame,
    channels: &Channels,
) {
    match frame.kind.as_str() {
        "stdin" => {
            let sent = manager
                .input(&attachment.session_id, &attachment.id, frame.data)
                .await;
            if matches!(sent, Err(TerminalError::OutboundFull)) {
                // The chunk is gone; saying so beats freezing this loop until the agent's socket
                // recovers.
                let _ = channels.notices.try_send((
                    "input_dropped",
                    "input dropped: the connection to the node is saturated",
                ));
            }
        }
        "resize" => {
            let _ = manager
                .resize(
                    &attachment.session_id,
                    &attachment.id,
                    frame.cols,
                    frame.rows,
                )
                .await;
        }
        "ping" => {
            let _ = channels.pongs.try_send(());
        }
        _ => {}
    }
}

/// The socket's one writer (`writeLoop`): session frames, pongs and notices. It acknowledges only
/// what reached the socket, which is how the session notices a reader falling out of the ring.
/// An abort interrupts a write in flight; the reader's end ends it too.
async fn write_loop(
    sink: &mut SplitSink<Socket, Message>,
    attachment: &Attachment,
    mut pongs: mpsc::Receiver<()>,
    mut notices: mpsc::Receiver<(&'static str, &'static str)>,
    reading: &mut tokio::task::JoinHandle<()>,
) {
    loop {
        let more = tokio::select! {
            () = attachment.aborted() => return,
            _ = &mut *reading => return,
            () = attachment.notified() => drain(sink, attachment).await,
            Some(()) = pongs.recv() => match frames::pong() {
                Some(text) => write(sink, attachment, text).await,
                None => true,
            },
            Some((code, message)) = notices.recv() => {
                match frames::encode(&ErrorFrame::new(code, message)) {
                    Some(text) => write(sink, attachment, text).await,
                    None => true,
                }
            }
        };
        if !more {
            return;
        }
    }
}

/// Writes everything the attachment has (`drainFrames`); false once the socket is finished: a
/// write failed or the last frame went out.
async fn drain(sink: &mut SplitSink<Socket, Message>, attachment: &Attachment) -> bool {
    while let Some(frame) = attachment.poll() {
        let (text, last) = translate(&frame, attachment);
        let Some(text) = text else {
            continue;
        };
        if !write(sink, attachment, text).await {
            return false;
        }
        if let crate::terminal::Frame::Output { offset, .. } = frame {
            attachment.ack(offset);
        }
        if last {
            return false;
        }
    }
    true
}

/// One write, bounded by [`WRITE_TIMEOUT`] and cut by the attachment's abort.
async fn write(
    sink: &mut SplitSink<Socket, Message>,
    attachment: &Attachment,
    text: String,
) -> bool {
    tokio::select! {
        written = timeout(WRITE_TIMEOUT, sink.send(Message::text(text))) => {
            matches!(written, Ok(Ok(())))
        }
        () = attachment.aborted() => false,
    }
}

/// Writes `frame`, waiting at most [`CLOSE_WAIT`].
async fn close(sink: &mut SplitSink<Socket, Message>, frame: CloseFrame) {
    let _ = timeout(CLOSE_WAIT, sink.send(Message::Close(Some(frame)))).await;
}

/// Reads until the peer's close or the socket's end, as coder/websocket's `Close` awaits the
/// peer's answer.
async fn drain_until_close(stream: &mut SplitStream<Socket>) {
    while let Some(Ok(message)) = stream.next().await {
        if matches!(message, Message::Close(_)) {
            return;
        }
    }
}
