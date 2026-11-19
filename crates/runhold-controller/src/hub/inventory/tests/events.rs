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

//! The bytes of every inventory event and error text against a Go run (portgen of
//! `inventory.go`'s `publish*` and its error wrapping).

use std::time::Duration;

use runhold_protocol::wire::ServiceRecord;

use crate::eventbus::Bus;
use crate::hub::inventory::InventoryError;
use crate::hub::testing::{Options, setup};

/// Each event as Go's `json.Marshal` of the published `eventbus.Event` wrote it.
const GO_EVENTS: [&str; 5] = [
    r#"{"type":"inventory.updated"}"#,
    r#"{"type":"container.status_changed","payload":{"containerId":"c-1","previousStatus":"","status":"removed"}}"#,
    r#"{"type":"service.status_changed","payload":{"name":"web \u003c\u0026\u003e","previousStatus":"1/1","serviceId":"svc-1","status":"0/1"}}"#,
    r#"{"type":"service.update_status_changed","payload":{"message":"update paused: \"x\"\n","name":"web","previousState":"updating","serviceId":"svc-1","state":"paused"}}"#,
    r#"{"type":"node.status_changed","payload":{"nodeId":"node-1","previousStatus":"ready","status":"down"}}"#,
];

/// The inventory events marshal as Go's (no Go test: portgen reference values).
#[tokio::test]
async fn published_events_marshal_as_go_does() {
    let fixture = setup(Options {
        with_bus: true,
        ..Options::default()
    })
    .await;
    let bus: &Bus = fixture.bus.as_ref().unwrap();
    let mut subscription = bus.subscribe();
    let hub = &fixture.hub;
    hub.publish_inventory_updated();
    hub.publish_container_status_changed("c-1", "removed", "");
    hub.publish_service_status_changed("svc-1", "web <&>", "0/1", "1/1");
    hub.publish_service_update_status(
        &ServiceRecord {
            service_id: "svc-1".to_owned(),
            name: "web".to_owned(),
            update_state: "paused".to_owned(),
            update_message: "update paused: \"x\"\n".to_owned(),
            ..ServiceRecord::default()
        },
        "updating",
    );
    hub.publish_node_status("node-1", "ready", "down");
    for want in GO_EVENTS {
        let event = tokio::time::timeout(Duration::from_secs(1), subscription.recv())
            .await
            .unwrap()
            .unwrap();
        assert_eq!(String::from_utf8(event.to_json().unwrap()).unwrap(), want);
    }
}

/// The error texts Go's wrapping writes, where no foreign error is inside (no Go test: portgen
/// reference values).
#[test]
fn errors_read_as_go_writes_them() {
    assert_eq!(
        InventoryError::UnknownKind("bogus-kind-xyz".to_owned()).to_string(),
        r#"inventory snapshot: kind "bogus-kind-xyz": unknown inventory kind"#
    );
    assert_eq!(
        InventoryError::ArrayMissing {
            kind: "service".to_owned(),
            field: "services",
        }
        .to_string(),
        r#"inventory snapshot: kind "service", field "services": declared authoritative kind has a missing or null array"#
    );
    let invalid = runhold_protocol::go_json::GoTime::parse_rfc3339("").unwrap_err();
    let text = InventoryError::InvalidCollectedAt {
        collected_at: String::new(),
        source: invalid,
    }
    .to_string();
    // Go goes on with time.Parse's own text, which the port does not reproduce (finding).
    assert!(
        text.starts_with(r#"inventory snapshot: collectedAt "": invalid or missing collectedAt: "#),
        "{text}"
    );
}
