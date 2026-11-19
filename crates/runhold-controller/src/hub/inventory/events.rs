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

//! The events an inventory write publishes once it has committed (`inventory.go`'s `publish*`).
//! Every payload is a string map, which Go's `json.Marshal` writes with sorted keys, as the
//! `BTreeMap` here does.

use std::collections::BTreeMap;

use runhold_protocol::wire::ServiceRecord;

use crate::eventbus::{Event, EventType};
use crate::hub::{Hub, PAYLOAD_KEY_NAME, PAYLOAD_KEY_PREVIOUS_STATUS, PAYLOAD_KEY_STATUS};

/// A `*.status_changed` payload: Go's `map[string]string`.
pub(crate) type StringPayload = BTreeMap<&'static str, String>;

impl Hub {
    /// Reports that an inventory snapshot or delta was applied, so caches of services, nodes and
    /// containers can be invalidated (`publishInventoryUpdated`).
    pub(crate) fn publish_inventory_updated(&self) {
        self.publish(&Event::bare(EventType::InventoryUpdated));
    }

    /// A container's status transition, a removal included (`publishContainerStatusChanged`).
    pub(crate) fn publish_container_status_changed(
        &self,
        container_id: &str,
        status: &str,
        previous_status: &str,
    ) {
        if self.bus().is_none() {
            return;
        }
        let payload: StringPayload = BTreeMap::from([
            ("containerId", container_id.to_owned()),
            (PAYLOAD_KEY_STATUS, status.to_owned()),
            (PAYLOAD_KEY_PREVIOUS_STATUS, previous_status.to_owned()),
        ]);
        self.publish(&Event::new(EventType::ContainerStatusChanged, payload));
    }

    /// A service's replica-derived status transition, `running/desired`
    /// (`publishServiceStatusChanged`); distinct from the rollout state below.
    pub(crate) fn publish_service_status_changed(
        &self,
        service_id: &str,
        name: &str,
        status: &str,
        previous_status: &str,
    ) {
        if self.bus().is_none() {
            return;
        }
        let payload: StringPayload = BTreeMap::from([
            ("serviceId", service_id.to_owned()),
            (PAYLOAD_KEY_NAME, name.to_owned()),
            (PAYLOAD_KEY_STATUS, status.to_owned()),
            (PAYLOAD_KEY_PREVIOUS_STATUS, previous_status.to_owned()),
        ]);
        self.publish(&Event::new(EventType::ServiceStatusChanged, payload));
    }

    /// A service's `UpdateStatus.State` transition, from which the notifier reads a failed or
    /// rolled-back update (`publishServiceUpdateStatus`).
    pub(crate) fn publish_service_update_status(
        &self,
        record: &ServiceRecord,
        previous_state: &str,
    ) {
        if self.bus().is_none() {
            return;
        }
        let payload: StringPayload = BTreeMap::from([
            ("serviceId", record.service_id.clone()),
            (PAYLOAD_KEY_NAME, record.name.clone()),
            ("state", record.update_state.clone()),
            ("previousState", previous_state.to_owned()),
            ("message", record.update_message.clone()),
        ]);
        self.publish(&Event::new(EventType::ServiceUpdateStatusChanged, payload));
    }

    /// A Swarm node's own status transition, Docker's `NodeState` (`publishNodeStatus`); not the
    /// agent's connection, which `agent.status_changed` reports.
    pub(crate) fn publish_node_status(&self, node_id: &str, previous_status: &str, status: &str) {
        if self.bus().is_none() {
            return;
        }
        let payload: StringPayload = BTreeMap::from([
            ("nodeId", node_id.to_owned()),
            (PAYLOAD_KEY_STATUS, status.to_owned()),
            (PAYLOAD_KEY_PREVIOUS_STATUS, previous_status.to_owned()),
        ]);
        self.publish(&Event::new(EventType::NodeStatusChanged, payload));
    }
}
