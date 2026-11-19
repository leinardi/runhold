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

//! The in-process publish and subscribe broker (`internal/eventbus`) for inventory, audit, log and
//! status events, which the browser's event stream forwards.
//!
//! [`Bus::publish`] never waits: a subscriber whose queue is full misses the event and stays
//! subscribed, as Go's non-blocking send drops it. [`Bus::publish_blocking`] waits for room, each
//! subscriber on its own budget, for the events a caller cannot afford to lose to a burst.

use std::any::Any;
use std::fmt;
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::{Arc, Mutex, PoisonError, Weak};
use std::time::Duration;

use runhold_protocol::go_json;
use serde::{Serialize, Serializer};
use serde_json::value::RawValue;
use tokio::sync::mpsc::error::TryRecvError;
use tokio::sync::mpsc::{self, Receiver, Sender};
use tokio::time::{Instant, timeout_at};

#[cfg(test)]
mod tests;

/// The queue of one subscriber (`subChanSize`): a subscriber that falls this far behind misses
/// events.
pub const SUBSCRIBER_QUEUE: usize = 64;

/// What a published event is about (`eventbus.EventType`), written as Go's constant.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
#[non_exhaustive]
pub enum EventType {
    /// `inventory.updated`: the current state changed.
    InventoryUpdated,
    /// `container.status_changed`.
    ContainerStatusChanged,
    /// `service.status_changed`: desired against running replica drift.
    ServiceStatusChanged,
    /// `service.update_status_changed`: Docker's own rollout state changed.
    ServiceUpdateStatusChanged,
    /// `agent.status_changed`: the agent's connection or its Docker daemon's health.
    AgentStatusChanged,
    /// `agent.revoked`: an admin withdrew the agent's credential, in place of an offline status.
    AgentRevoked,
    /// `node.status_changed`: Swarm's view of a node.
    NodeStatusChanged,
    /// `audit.event`: an audit event already persisted, as its non-secret projection.
    AuditEvent,
    /// `logs.chunk`.
    LogsChunk,
    /// `logs.end`.
    LogsEnd,
    /// `image.check_completed`.
    ImageCheckCompleted,
    /// `digest_refresh.applied`.
    DigestRefreshApplied,
    /// `digest_refresh.failed`.
    DigestRefreshFailed,
    /// `digest_refresh.skipped`.
    DigestRefreshSkipped,
    /// `registry.auth_failed`.
    RegistryAuthFailed,
    /// `image_check.stale`: every stale image check of a scan run, in one event.
    ImageCheckStale,
    /// `release.detected`: every image whose newest release is past its watermark, in one event.
    ReleaseDetected,
    /// `notification.ui`: a notification routed to the browser only.
    NotificationUi,
    /// `job.run_started`.
    JobRunStarted,
    /// `job.run_completed`.
    JobRunCompleted,
    /// `job.run_skipped`.
    JobRunSkipped,
    /// `docker.event`: one Docker daemon event an agent forwarded.
    DockerEvent,
    /// `notification.dispatched`: a dispatch attempt was persisted.
    NotificationDispatched,
    /// `terminal.session_changed`: never terminal output.
    TerminalSessionChanged,
}

impl EventType {
    /// Go's constant.
    #[must_use]
    pub const fn as_str(self) -> &'static str {
        match self {
            Self::InventoryUpdated => "inventory.updated",
            Self::ContainerStatusChanged => "container.status_changed",
            Self::ServiceStatusChanged => "service.status_changed",
            Self::ServiceUpdateStatusChanged => "service.update_status_changed",
            Self::AgentStatusChanged => "agent.status_changed",
            Self::AgentRevoked => "agent.revoked",
            Self::NodeStatusChanged => "node.status_changed",
            Self::AuditEvent => "audit.event",
            Self::LogsChunk => "logs.chunk",
            Self::LogsEnd => "logs.end",
            Self::ImageCheckCompleted => "image.check_completed",
            Self::DigestRefreshApplied => "digest_refresh.applied",
            Self::DigestRefreshFailed => "digest_refresh.failed",
            Self::DigestRefreshSkipped => "digest_refresh.skipped",
            Self::RegistryAuthFailed => "registry.auth_failed",
            Self::ImageCheckStale => "image_check.stale",
            Self::ReleaseDetected => "release.detected",
            Self::NotificationUi => "notification.ui",
            Self::JobRunStarted => "job.run_started",
            Self::JobRunCompleted => "job.run_completed",
            Self::JobRunSkipped => "job.run_skipped",
            Self::DockerEvent => "docker.event",
            Self::NotificationDispatched => "notification.dispatched",
            Self::TerminalSessionChanged => "terminal.session_changed",
        }
    }
}

impl fmt::Display for EventType {
    fn fmt(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str(self.as_str())
    }
}

impl Serialize for EventType {
    fn serialize<S: Serializer>(&self, serializer: S) -> Result<S::Ok, S::Error> {
        serializer.serialize_str(self.as_str())
    }
}

/// What an event carries (Go's `Payload any`): any serializable value, which a subscriber reads
/// back by its type ([`Event::payload`]) and the browser stream writes as Go's `json.Marshal`.
pub trait Payload: Any + Send + Sync + fmt::Debug {
    /// The payload as Go's `json.Marshal` writes it.
    ///
    /// # Errors
    ///
    /// What the payload's `Serialize` refuses.
    fn to_json(&self) -> Result<Box<RawValue>, serde_json::Error>;

    /// The payload as [`Any`], for a subscriber's downcast.
    fn as_any(&self) -> &dyn Any;
}

impl<T: Serialize + Any + Send + Sync + fmt::Debug> Payload for T {
    fn to_json(&self) -> Result<Box<RawValue>, serde_json::Error> {
        go_json::to_raw_value(self)
    }

    fn as_any(&self) -> &dyn Any {
        self
    }
}

/// One published message (`eventbus.Event`).
#[derive(Debug, Clone)]
pub struct Event {
    /// What it is about.
    pub event_type: EventType,
    /// What it carries; `None` is Go's nil payload, which the JSON form leaves out.
    pub payload: Option<Arc<dyn Payload>>,
}

impl Event {
    /// An event carrying `payload`.
    #[must_use]
    pub fn new(event_type: EventType, payload: impl Payload) -> Self {
        Self {
            event_type,
            payload: Some(Arc::new(payload)),
        }
    }

    /// An event with no payload.
    #[must_use]
    pub const fn bare(event_type: EventType) -> Self {
        Self {
            event_type,
            payload: None,
        }
    }

    /// The payload, when it is a `T` (Go's type assertion).
    #[must_use]
    pub fn payload<T: Any>(&self) -> Option<&T> {
        self.payload
            .as_deref()
            .and_then(|payload| payload.as_any().downcast_ref())
    }

    /// The event as Go's `json.Marshal` writes it: `{"type":…,"payload":…}`, the payload left out
    /// when there is none (`omitempty` on an interface skips only nil).
    ///
    /// # Errors
    ///
    /// What the payload's `Serialize` refuses.
    pub fn to_json(&self) -> Result<Vec<u8>, serde_json::Error> {
        #[derive(Serialize)]
        struct Wire<'event> {
            #[serde(rename = "type")]
            event_type: EventType,
            #[serde(skip_serializing_if = "Option::is_none")]
            payload: Option<&'event RawValue>,
        }
        let payload = self.payload.as_deref().map(Payload::to_json).transpose()?;
        go_json::to_vec(&Wire {
            event_type: self.event_type,
            payload: payload.as_deref(),
        })
    }
}

/// One subscriber's queue in the bus.
#[derive(Debug)]
struct Member {
    id: u64,
    sender: Sender<Event>,
}

/// The subscribers. Every change under the lock is one push or one retain, so a poisoned lock still
/// guards a consistent list.
#[derive(Debug, Default)]
struct Shared {
    members: Mutex<Vec<Member>>,
    next_id: AtomicU64,
}

impl Shared {
    fn remove(&self, id: u64) {
        self.members
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .retain(|member| member.id != id);
    }

    /// The queues to deliver to, taken under the lock and used without it.
    fn senders(&self, except: Option<u64>) -> Vec<Sender<Event>> {
        self.members
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .iter()
            .filter(|member| Some(member.id) != except)
            .map(|member| member.sender.clone())
            .collect()
    }
}

/// The broker (`eventbus.Bus`). Clones share the same subscribers.
#[derive(Debug, Clone, Default)]
pub struct Bus {
    shared: Arc<Shared>,
}

impl Bus {
    /// A bus with no subscriber.
    #[must_use]
    pub fn new() -> Self {
        Self::default()
    }

    /// A new subscription to every event published from now on.
    #[must_use]
    pub fn subscribe(&self) -> Subscription {
        let id = self.shared.next_id.fetch_add(1, Ordering::Relaxed);
        let (sender, receiver) = mpsc::channel(SUBSCRIBER_QUEUE);
        self.shared
            .members
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .push(Member { id, sender });
        Subscription {
            id,
            receiver,
            bus: Arc::downgrade(&self.shared),
            closed: false,
        }
    }

    /// How many subscriptions are registered: a test that hands the bus to a handler subscribing on
    /// its own task waits on this rather than on a guessed duration.
    #[must_use]
    pub fn subscriber_count(&self) -> usize {
        self.shared
            .members
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .len()
    }

    /// Sends `event` to every subscriber that has room; one that has none misses it and stays
    /// subscribed.
    pub fn publish(&self, event: &Event) {
        for sender in self.shared.senders(None) {
            // A full queue is a lagging subscriber: it misses this event (Go's default case).
            let _ = sender.try_send(event.clone());
        }
    }

    /// Like [`publish`](Self::publish), but waits up to `per_subscriber` for each subscriber's
    /// room, each on its own budget so a stuck one cannot starve the next, and never past
    /// `deadline` (Go's context) in all. Reports whether every subscriber received it.
    pub async fn publish_blocking(
        &self,
        event: &Event,
        per_subscriber: Duration,
        deadline: Instant,
    ) -> bool {
        self.publish_blocking_except(event, per_subscriber, deadline, None)
            .await
    }

    /// [`publish_blocking`](Self::publish_blocking) with `except` left out of both the delivery
    /// and the verdict: a publisher that is also a subscriber cannot accept its own event while it
    /// is publishing it.
    pub async fn publish_blocking_except(
        &self,
        event: &Event,
        per_subscriber: Duration,
        deadline: Instant,
        except: Option<&Subscription>,
    ) -> bool {
        let mut delivered = true;
        for sender in self
            .shared
            .senders(except.map(|subscription| subscription.id))
        {
            let budget = deadline.min(Instant::now() + per_subscriber);
            // A subscriber that unsubscribed meanwhile (a closed queue) no longer counts.
            if timeout_at(budget, sender.send(event.clone()))
                .await
                .is_err()
            {
                delivered = false;
            }
        }
        delivered
    }
}

/// A subscriber's handle (`eventbus.Subscription`). Dropping it unsubscribes.
#[derive(Debug)]
pub struct Subscription {
    id: u64,
    receiver: Receiver<Event>,
    bus: Weak<Shared>,
    closed: bool,
}

impl Subscription {
    /// The next event, waiting for one; `None` once the subscription is closed and drained.
    pub async fn recv(&mut self) -> Option<Event> {
        self.receiver.recv().await
    }

    /// The next event already queued, if any.
    ///
    /// # Errors
    ///
    /// [`TryRecvError::Empty`] when none is queued.
    pub fn try_recv(&mut self) -> Result<Event, TryRecvError> {
        self.receiver.try_recv()
    }

    /// Removes this subscription from the bus; a second call does nothing.
    pub fn unsubscribe(&mut self) {
        if self.closed {
            return;
        }
        self.closed = true;
        if let Some(shared) = self.bus.upgrade() {
            shared.remove(self.id);
        }
    }
}

impl Drop for Subscription {
    fn drop(&mut self) {
        self.unsubscribe();
    }
}
