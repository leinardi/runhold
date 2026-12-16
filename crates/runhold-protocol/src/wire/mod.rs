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

//! The JSON messages between the controller and its agents (`internal/transport/wire`).
//!
//! Every payload encodes as Go's `encoding/json` writes it (see [`crate::go_json`]), and decodes
//! what Go writes: an absent field is its zero value, and a string type Go leaves open (a
//! `MessageType`, an `ActionType`, …) keeps a value this build does not know in its `Unknown` arm,
//! so a newer peer's message is read and ignored, never refused.

mod actions;
mod events;
mod inventory;
mod logs;
mod messages;
mod prune;
mod terminal;

use serde::de::DeserializeOwned;
use serde::{Deserialize, Deserializer, Serialize};
use serde_json::value::RawValue;

pub use self::actions::{
    ActionRequestPayload, ActionResultPayload, CAPABILITY_PINNED_REFRESH,
    COMPOSE_REFRESH_REQUEST_VERSION, COMPOSE_REFRESH_RESULT_VERSION, ComposeInstanceResult,
    ComposeRefreshBinding, ComposeRefreshRequest, ComposeRefreshResult, OutputRef,
    REFRESH_PARAM_DIGEST, REFRESH_PARAM_EXPECTED_OLD_DIGEST, REFRESH_PARAM_EXPECTED_REF,
    RolloutKind, ServiceUpdateResult, UpdateLanded,
};
pub use self::events::DockerEventPayload;
pub use self::inventory::{
    ConfigRecord, ContainerRecord, DeltaItem, InventoryDeltaPayload, InventoryKind,
    InventorySnapshotPayload, MountRef, NetworkRecord, ObjectRef, SecretRecord, ServiceRecord,
    TaskRecord, VolumeRecord,
};
pub use self::logs::{
    AGENT_LOGS_START_PARAM, AgentLogsStartPayload, LogLine, LogsChunkPayload, LogsEndPayload,
    valid_log_node, valid_swarm_object_id,
};
pub use self::messages::{
    AGENT_REPORT_VERSION, AgentReport, COMPOSE_CAPABILITY_VERSION,
    COMPOSE_PROJECTS_SNAPSHOT_VERSION, ComposeCapability, ComposeProjectCapability,
    ComposeProjectDeclarations, ComposeProjectInvocation, ComposeProjectsSnapshot, DiskTelemetry,
    ErrorPayload, HeartbeatPayload, HelloPayload, NodeRecord, PingPayload, ReclaimableBytes,
};
pub use self::prune::{PruneCategoryResult, PruneResult};
pub use self::terminal::{
    ProcessOutcome, TERMINAL_END_BUDGET, TERMINAL_FINAL_INSPECT_BUDGET,
    TERMINAL_OUTPUT_CHUNK_BYTES, TERMINAL_TEARDOWN_BUDGET, TerminalEndPayload,
    TerminalInputPayload, TerminalOutputPayload, TerminalResizePayload, TerminalShellProbe,
    TerminalStartParams, TerminalStartedPayload,
};
use crate::go_enum::go_string_enum;
use crate::go_json::{self, GoTime};

/// The largest JSON message accepted on an agent WebSocket (`wire.MaxMessageBytes`).
pub const MAX_MESSAGE_BYTES: usize = 4 * 1024 * 1024;

/// The protocol version this build's agent advertises in its hello and the only one the
/// controller accepts: a `hello` at any other version is refused
/// (docs/features/technical-stack/rust.md, difference 9, and `docs/features/wire-protocol.md`,
/// Versioning). Reset to 1 at the cutover, with no feature gates and no path for an older peer.
pub const PROTOCOL_VERSION: i64 = 1;

go_string_enum! {
    /// The kind of a wire message (`wire.MessageType`).
    MessageType {
        /// The agent's identity at connect time.
        Hello => "hello",
        /// The agent's periodic health and report.
        Heartbeat => "heartbeat",
        /// A full inventory of the kinds it lists.
        InventorySnapshot => "inventory.snapshot",
        /// Incremental inventory changes.
        InventoryDelta => "inventory.delta",
        /// One forwarded Docker event.
        DockerEvent => "docker.event",
        /// A controller request for an action or a read-only RPC.
        ActionRequest => "action.request",
        /// The agent's answer to an action request.
        ActionResult => "action.result",
        /// A batch of log lines.
        LogsChunk => "logs.chunk",
        /// The end of a log stream.
        LogsEnd => "logs.end",
        /// Terminal output.
        TerminalOutput => "terminal.output",
        /// Terminal input from the browser.
        TerminalInput => "terminal.input",
        /// A terminal resize.
        TerminalResize => "terminal.resize",
        /// A terminal session's process is running.
        TerminalStarted => "terminal.started",
        /// A terminal session has ended.
        TerminalEnd => "terminal.end",
        /// A structured error.
        Error => "error",
        /// The agent's whole configured Compose project set.
        ComposeProjectsSnapshot => "compose.projects_snapshot",
        /// The controller's liveness probe.
        Ping => "ping",
        /// The agent's answer to a ping.
        Pong => "pong",
    }
}

go_string_enum! {
    /// The operation an `action.request` asks for (`wire.ActionType`).
    ActionType {
        /// Restart a container.
        ContainerRestart => "container.restart",
        /// Stop a container.
        ContainerStop => "container.stop",
        /// Remove a container.
        ContainerRemove => "container.remove",
        /// Restart a Swarm service (`ForceUpdate + 1`).
        ServiceRestart => "service.restart",
        /// Remove a Swarm service.
        ServiceRemove => "service.remove",
        /// Stream a container's logs.
        LogsStart => "logs.start",
        /// Stop a log stream.
        LogsStop => "logs.stop",
        /// Stream the agent's own logs.
        AgentLogsStart => "agentlogs.start",
        /// Stream a Swarm service's logs.
        ServiceLogsStart => "servicelogs.start",
        /// Re-collect the inventory.
        InventoryRefresh => "inventory.refresh",
        /// Inspect a container.
        InspectContainer => "inspect.container",
        /// Inspect a service.
        InspectService => "inspect.service",
        /// Inspect a node.
        InspectNode => "inspect.node",
        /// Inspect a network.
        InspectNetwork => "inspect.network",
        /// Inspect a volume.
        InspectVolume => "inspect.volume",
        /// Inspect a config.
        InspectConfig => "inspect.config",
        /// Inspect a secret.
        InspectSecret => "inspect.secret",
        /// Sample the containers' stats once.
        StatsContainers => "stats.containers",
        /// Re-pin a Swarm service's image to its tag's current digest.
        ServiceDigestRefresh => "service.image_digest_refresh",
        /// [`ActionType::ServiceDigestRefresh`], refused with [`ErrorCode::SpecChanged`] unless the
        /// service still declares the reference and digest the controller checked; only for an
        /// agent whose hello lists [`CAPABILITY_PINNED_REFRESH`].
        ServiceDigestRefreshPinned => "service.image_digest_refresh_pinned",
        /// Start a terminal session.
        TerminalStart => "terminal.start",
        /// Stop a terminal session.
        TerminalStop => "terminal.stop",
        /// Prune a node.
        NodePrune => "node.prune",
        /// Remove a network.
        NetworkRemove => "network.remove",
        /// Remove a volume.
        VolumeRemove => "volume.remove",
        /// Remove a config.
        ConfigRemove => "config.remove",
        /// Remove a secret.
        SecretRemove => "secret.remove",
        /// Re-resolve a Compose service's tag through the Compose plugin.
        ComposeDigestRefresh => "compose.image_digest_refresh",
    }
}

go_string_enum! {
    /// The outcome an `action.result` reports (`wire.ActionStatus`).
    ActionStatus {
        /// The action succeeded.
        Success => "success",
        /// The action failed.
        Failure => "failure",
        /// Part of the action succeeded, or the agent could not tell.
        Partial => "partial",
    }
}

go_string_enum! {
    /// A classified wire error (`wire.ErrorCode`).
    ErrorCode {
        /// The Docker engine is unreachable.
        DockerUnavailable => "docker_unavailable",
        /// The target does not exist.
        NotFound => "not_found",
        /// The engine refused the change as a conflict.
        Conflict => "conflict",
        /// Anything else.
        Internal => "internal",
        /// The log driver cannot read logs back.
        LogDriverUnsupported => "log_driver_unsupported",
        /// The answer is larger than a message may be.
        TooLarge => "too_large",
        /// The action ran out of time.
        Timeout => "timeout",
        /// The agent already serves as many readers of the source as it allows.
        TooManyStreams => "too_many_streams",
        /// No terminal shell candidate started.
        ShellNotFound => "shell_not_found",
        /// The agent's terminal is disabled.
        TerminalDisabled => "terminal_disabled",
        /// A resource Runhold does not remove.
        RemovalUnsupported => "removal_unsupported",
        /// A service update that would change what the service declares.
        ServiceUpdateUnsupported => "service_update_unsupported",
        /// A service with no container has no logs.
        ServiceLogsUnsupported => "service_logs_unsupported",
        /// A pinned refresh found the service declaring another reference or digest than the one
        /// the controller checked; nothing was sent.
        SpecChanged => "spec_changed",
    }
}

/// The top-level wrapper of every message (`wire.Envelope`).
#[derive(Clone, Debug, Default, Serialize, Deserialize)]
#[serde(default)]
pub struct Envelope {
    /// The message kind.
    #[serde(rename = "type")]
    pub message_type: MessageType,
    /// The envelope ID; an action result and a pong carry their request's.
    pub id: String,
    /// When the sender built the message.
    pub ts: GoTime,
    /// The payload as raw JSON, absent when there is none (`json.RawMessage` with `omitempty`).
    #[serde(
        skip_serializing_if = "Option::is_none",
        deserialize_with = "raw_payload"
    )]
    pub payload: Option<Box<RawValue>>,
}

/// A raw payload as Go's `json.RawMessage` keeps it: `null` stays `null`.
fn raw_payload<'de, D: Deserializer<'de>>(
    deserializer: D,
) -> Result<Option<Box<RawValue>>, D::Error> {
    Box::<RawValue>::deserialize(deserializer).map(Some)
}

/// A payload that could not be read or written.
#[derive(Debug, thiserror::Error)]
pub enum PayloadError {
    /// The envelope has no payload where its type needs one.
    #[error("{0} message has no payload")]
    Missing(MessageType),
    /// The payload is not the JSON its type needs, or could not be encoded.
    #[error(transparent)]
    Json(#[from] serde_json::Error),
}

impl Envelope {
    /// An envelope carrying `payload`, encoded as Go encodes it.
    ///
    /// # Errors
    ///
    /// When the payload cannot be encoded (a [`GoTime`] outside the four-digit year).
    pub fn new<T: Serialize>(
        message_type: MessageType,
        id: String,
        ts: GoTime,
        payload: &T,
    ) -> Result<Self, PayloadError> {
        Ok(Self {
            message_type,
            id,
            ts,
            payload: Some(go_json::to_raw_value(payload)?),
        })
    }

    /// The payload decoded as `T`, as Go's `json.Unmarshal(env.Payload, &payload)`.
    ///
    /// # Errors
    ///
    /// When there is no payload, or it is not a `T`.
    pub fn payload<T: DeserializeOwned + Default>(&self) -> Result<T, PayloadError> {
        let raw = self
            .payload
            .as_ref()
            .ok_or_else(|| PayloadError::Missing(self.message_type.clone()))?;
        // Go's json.Unmarshal of a JSON null leaves the payload at its zero value.
        if raw.get() == "null" {
            return Ok(T::default());
        }
        Ok(serde_json::from_str(raw.get())?)
    }

    /// The payload decoded by the message type, or [`Message::Unknown`] for a type this build
    /// does not name, which the receiver ignores.
    ///
    /// # Errors
    ///
    /// When a known type's payload is missing or is not its payload.
    pub fn message(&self) -> Result<Message, PayloadError> {
        Ok(match &self.message_type {
            MessageType::Hello => Message::Hello(self.payload()?),
            MessageType::Heartbeat => Message::Heartbeat(self.payload()?),
            MessageType::InventorySnapshot => Message::InventorySnapshot(self.payload()?),
            MessageType::InventoryDelta => Message::InventoryDelta(self.payload()?),
            MessageType::DockerEvent => Message::DockerEvent(self.payload()?),
            MessageType::ActionRequest => Message::ActionRequest(self.payload()?),
            MessageType::ActionResult => Message::ActionResult(self.payload()?),
            MessageType::LogsChunk => Message::LogsChunk(self.payload()?),
            MessageType::LogsEnd => Message::LogsEnd(self.payload()?),
            MessageType::TerminalOutput => Message::TerminalOutput(self.payload()?),
            MessageType::TerminalInput => Message::TerminalInput(self.payload()?),
            MessageType::TerminalResize => Message::TerminalResize(self.payload()?),
            MessageType::TerminalStarted => Message::TerminalStarted(self.payload()?),
            MessageType::TerminalEnd => Message::TerminalEnd(self.payload()?),
            MessageType::Error => Message::Error(self.payload()?),
            MessageType::ComposeProjectsSnapshot => {
                Message::ComposeProjectsSnapshot(self.payload()?)
            }
            MessageType::Ping => Message::Ping(self.payload()?),
            MessageType::Pong => Message::Pong(self.payload()?),
            MessageType::Unknown(name) => Message::Unknown(name.clone()),
        })
    }
}

/// A decoded payload, one variant per [`MessageType`].
#[derive(Clone, Debug)]
pub enum Message {
    /// `hello`.
    Hello(HelloPayload),
    /// `heartbeat`.
    Heartbeat(HeartbeatPayload),
    /// `inventory.snapshot`.
    InventorySnapshot(InventorySnapshotPayload),
    /// `inventory.delta`.
    InventoryDelta(InventoryDeltaPayload),
    /// `docker.event`.
    DockerEvent(DockerEventPayload),
    /// `action.request`.
    ActionRequest(ActionRequestPayload),
    /// `action.result`.
    ActionResult(ActionResultPayload),
    /// `logs.chunk`.
    LogsChunk(LogsChunkPayload),
    /// `logs.end`.
    LogsEnd(LogsEndPayload),
    /// `terminal.output`.
    TerminalOutput(TerminalOutputPayload),
    /// `terminal.input`.
    TerminalInput(TerminalInputPayload),
    /// `terminal.resize`.
    TerminalResize(TerminalResizePayload),
    /// `terminal.started`.
    TerminalStarted(TerminalStartedPayload),
    /// `terminal.end`.
    TerminalEnd(TerminalEndPayload),
    /// `error`.
    Error(ErrorPayload),
    /// `compose.projects_snapshot`.
    ComposeProjectsSnapshot(ComposeProjectsSnapshot),
    /// `ping`.
    Ping(PingPayload),
    /// `pong`.
    Pong(PingPayload),
    /// A type this build does not name; the protocol says to ignore it.
    Unknown(String),
}

impl Message {
    /// The message type of this payload.
    #[must_use]
    pub fn message_type(&self) -> MessageType {
        match self {
            Self::Hello(_) => MessageType::Hello,
            Self::Heartbeat(_) => MessageType::Heartbeat,
            Self::InventorySnapshot(_) => MessageType::InventorySnapshot,
            Self::InventoryDelta(_) => MessageType::InventoryDelta,
            Self::DockerEvent(_) => MessageType::DockerEvent,
            Self::ActionRequest(_) => MessageType::ActionRequest,
            Self::ActionResult(_) => MessageType::ActionResult,
            Self::LogsChunk(_) => MessageType::LogsChunk,
            Self::LogsEnd(_) => MessageType::LogsEnd,
            Self::TerminalOutput(_) => MessageType::TerminalOutput,
            Self::TerminalInput(_) => MessageType::TerminalInput,
            Self::TerminalResize(_) => MessageType::TerminalResize,
            Self::TerminalStarted(_) => MessageType::TerminalStarted,
            Self::TerminalEnd(_) => MessageType::TerminalEnd,
            Self::Error(_) => MessageType::Error,
            Self::ComposeProjectsSnapshot(_) => MessageType::ComposeProjectsSnapshot,
            Self::Ping(_) => MessageType::Ping,
            Self::Pong(_) => MessageType::Pong,
            Self::Unknown(name) => MessageType::Unknown(name.clone()),
        }
    }

    /// The payload encoded as Go encodes it; `None` for an unknown type, which carries none.
    ///
    /// # Errors
    ///
    /// When the payload cannot be encoded.
    pub fn to_raw_value(&self) -> Result<Option<Box<RawValue>>, serde_json::Error> {
        let raw = match self {
            Self::Hello(payload) => go_json::to_raw_value(payload),
            Self::Heartbeat(payload) => go_json::to_raw_value(payload),
            Self::InventorySnapshot(payload) => go_json::to_raw_value(payload),
            Self::InventoryDelta(payload) => go_json::to_raw_value(payload),
            Self::DockerEvent(payload) => go_json::to_raw_value(payload),
            Self::ActionRequest(payload) => go_json::to_raw_value(payload),
            Self::ActionResult(payload) => go_json::to_raw_value(payload),
            Self::LogsChunk(payload) => go_json::to_raw_value(payload),
            Self::LogsEnd(payload) => go_json::to_raw_value(payload),
            Self::TerminalOutput(payload) => go_json::to_raw_value(payload),
            Self::TerminalInput(payload) => go_json::to_raw_value(payload),
            Self::TerminalResize(payload) => go_json::to_raw_value(payload),
            Self::TerminalStarted(payload) => go_json::to_raw_value(payload),
            Self::TerminalEnd(payload) => go_json::to_raw_value(payload),
            Self::Error(payload) => go_json::to_raw_value(payload),
            Self::ComposeProjectsSnapshot(payload) => go_json::to_raw_value(payload),
            Self::Ping(payload) | Self::Pong(payload) => go_json::to_raw_value(payload),
            Self::Unknown(_) => return Ok(None),
        };
        raw.map(Some)
    }
}
