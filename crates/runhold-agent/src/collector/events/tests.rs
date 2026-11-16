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

use std::collections::BTreeMap;

use jiff::Timestamp;
use runhold_docker::Event;

use super::payload;

fn event(event_type: &str, action: &str, actor_id: &str, attributes: &[(&str, &str)]) -> Event {
    Event {
        event_type: event_type.to_owned(),
        action: action.to_owned(),
        actor_id: actor_id.to_owned(),
        attributes: attributes
            .iter()
            .map(|(key, value)| ((*key).to_owned(), (*value).to_owned()))
            .collect::<BTreeMap<_, _>>(),
        ..Event::default()
    }
}

fn received() -> Timestamp {
    Timestamp::from_second(1_800_000_000).expect("in range")
}

/// Go: `TestDockerEventPayload_ContainerEventCorrelatesService`
#[test]
fn docker_event_payload_container_event_correlates_service() {
    let occurred: Timestamp = "2026-01-02T03:04:05Z".parse().expect("time");
    let mut message = event(
        "container",
        "die",
        "cnt-1",
        &[
            ("name", "web.1.abc"),
            ("image", "nginx:1.27"),
            ("exitCode", "137"),
            ("com.docker.swarm.service.id", "svc-1"),
        ],
    );
    message.scope = "local".to_owned();
    message.time_nano = i64::try_from(occurred.as_nanosecond()).expect("fits");
    let found = payload(&message, received()).expect("a container event");
    assert_eq!(
        (found.container_id.as_str(), found.service_id.as_str()),
        ("cnt-1", "svc-1")
    );
    assert_eq!(found.actor_name, "web.1.abc");
    assert_eq!(found.occurred_at.timestamp(), Some(occurred));
}

/// Go: `TestDockerEventPayload_DropsNonAllowlistedAttributes`
#[test]
fn docker_event_payload_drops_non_allowlisted_attributes() {
    let message = event(
        "service",
        "update",
        "svc-1",
        &[
            ("name", "web"),
            ("updatestate.new", "rollback_started"),
            ("com.acme.secret", "hunter2"),
        ],
    );
    let found = payload(&message, received()).expect("a service event");
    assert!(!found.attributes.contains_key("com.acme.secret"));
    assert_eq!(
        found.attributes.get("updatestate.new").map(String::as_str),
        Some("rollback_started")
    );
    assert_eq!(
        (found.service_id.as_str(), found.container_id.as_str()),
        ("svc-1", "")
    );
}

/// Go: `TestDockerEventPayload_IgnoresUntrackedTypes`
#[test]
fn docker_event_payload_ignores_untracked_types() {
    assert_eq!(
        payload(&event("image", "pull", "nginx:1.27", &[]), received()),
        None
    );
}

/// Go: `TestDockerEventPayload_DropsExecActionsAndKeepsHealthStatus`
#[test]
fn docker_event_payload_drops_exec_actions_and_keeps_health_status() {
    let cases = [
        ("health_status: healthy", true),
        ("health_status: unhealthy", true),
        ("die", true),
        ("start", true),
        ("exec_create: /bin/sh -c healthcheck", false),
        ("exec_start: /bin/sh -c healthcheck", false),
        ("exec_die", false),
        ("exec_detach", false),
    ];
    for (action, forwarded) in cases {
        let found = payload(
            &event("container", action, "cnt-1", &[("name", "web")]),
            received(),
        );
        if forwarded {
            assert_eq!(found.map(|found| found.action).as_deref(), Some(action));
        } else {
            assert_eq!(found, None, "{action}");
        }
    }
}

/// An event without a time is stamped when it was received; one with only seconds keeps them.
#[test]
fn docker_event_payload_falls_back_to_seconds_then_the_receive_time() {
    let message = event("volume", "create", "v1", &[]);
    let found = payload(&message, received()).expect("a volume event");
    assert_eq!(found.occurred_at.timestamp(), Some(received()));
    let mut seconds = message;
    seconds.time = 1_700_000_000;
    let found = payload(&seconds, received()).expect("a volume event");
    assert_eq!(
        found.occurred_at.timestamp(),
        Some(Timestamp::from_second(1_700_000_000).expect("in range"))
    );
}
