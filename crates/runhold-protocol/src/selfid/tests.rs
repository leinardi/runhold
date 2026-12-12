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

use super::{Evidence, SelfIdentity, is_container_id};
use crate::wire::{AgentReport, HelloPayload};

const ID: &str = "3f2b1c4d5e6f708192a3b4c5d6e7f8091a2b3c4d5e6f708192a3b4c5d6e7f809";

fn resolv_line() -> Vec<u8> {
    format!(
        "665 657 254:1 /var/lib/docker/containers/{ID}/resolv.conf /etc/resolv.conf \
         rw,relatime - ext4 /dev/sda1 rw\n"
    )
    .into_bytes()
}

#[test]
fn identity_is_native_only_on_complete_evidence_without_a_container_signal() {
    let clean = Evidence {
        mountinfo: b"653 652 0:59 / / rw,relatime - ext4 /dev/sda1 rw\n".to_vec(),
        cgroup: b"0::/user.slice/user-1000.slice\n".to_vec(),
        ..Evidence::default()
    };
    assert_eq!(clean.identity(), SelfIdentity::Native);

    let unreadable = Evidence {
        unreadables: vec!["read /proc/self/cgroup: permission denied".to_owned()],
        ..Evidence::default()
    };
    assert_eq!(unreadable.identity(), SelfIdentity::Undetermined);
}

#[test]
fn identity_names_the_container_the_evidence_names() {
    let mounted = Evidence {
        mountinfo: resolv_line(),
        ..Evidence::default()
    };
    assert_eq!(
        mounted.identity(),
        SelfIdentity::Container { id: ID.to_owned() }
    );

    let scoped = Evidence {
        cgroup: format!("0::/system.slice/docker-{ID}.scope\n").into_bytes(),
        ..Evidence::default()
    };
    assert_eq!(
        scoped.identity(),
        SelfIdentity::Container { id: ID.to_owned() }
    );

    // A positive signal wins over unreadable evidence, as in the Compose probe.
    let partly_unreadable = Evidence {
        mountinfo: resolv_line(),
        unreadables: vec!["read /proc/self/cgroup: permission denied".to_owned()],
        ..Evidence::default()
    };
    assert_eq!(
        partly_unreadable.identity(),
        SelfIdentity::Container { id: ID.to_owned() }
    );
}

#[test]
fn identity_in_an_unnamed_container_is_undetermined() {
    let dockerenv_only = Evidence {
        dockerenv: true,
        ..Evidence::default()
    };
    assert_eq!(dockerenv_only.identity(), SelfIdentity::Undetermined);

    let kubepods = Evidence {
        cgroup: b"0::/kubepods/besteffort/pod1234\n".to_vec(),
        ..Evidence::default()
    };
    assert_eq!(kubepods.identity(), SelfIdentity::Undetermined);
}

#[test]
fn the_stored_form_round_trips_and_names_what_proves_nothing_as_such() {
    for identity in [
        SelfIdentity::Native,
        SelfIdentity::Undetermined,
        SelfIdentity::Unrecognized,
        SelfIdentity::Container { id: ID.to_owned() },
    ] {
        let column = identity.to_column();
        assert_eq!(
            SelfIdentity::from_column(Some(&column)),
            Some(identity),
            "{column:?}"
        );
    }
    // A container ID that names nothing is a container the peer did not identify.
    for id in ["short".to_owned(), ID.to_uppercase()] {
        assert_eq!(SelfIdentity::Container { id }.to_column(), "undetermined");
    }
    for stored in [
        None,
        Some(""),
        Some("container:"),
        Some("container:abc"),
        Some("pod"),
    ] {
        assert_eq!(SelfIdentity::from_column(stored), None, "{stored:?}");
    }
    assert!(is_container_id(ID));
    assert!(!is_container_id(&ID[1..]));
}

#[test]
fn the_wire_form_is_tagged_by_kind() {
    let container = SelfIdentity::Container { id: ID.to_owned() };
    let json = serde_json::to_string(&container).expect("encode");
    assert_eq!(json, format!(r#"{{"kind":"container","id":"{ID}"}}"#));
    assert_eq!(
        serde_json::to_string(&SelfIdentity::Native).expect("encode"),
        r#"{"kind":"native"}"#
    );
    assert_eq!(
        serde_json::to_string(&SelfIdentity::Undetermined).expect("encode"),
        r#"{"kind":"undetermined"}"#
    );
    let back: SelfIdentity = serde_json::from_str(&json).expect("decode");
    assert_eq!(back, container);
}

#[test]
fn a_hello_without_the_fields_or_with_a_new_kind_still_decodes() {
    let old: HelloPayload =
        serde_json::from_str(r#"{"hostname":"h","protocolVersion":1}"#).expect("decode");
    assert_eq!(old.self_identity, None);
    assert!(old.capabilities.is_empty());

    let newer: HelloPayload = serde_json::from_str(
        r#"{"hostname":"h","protocolVersion":1,"selfIdentity":{"kind":"vm","id":"x"},"capabilities":["later"]}"#,
    )
    .expect("decode");
    assert_eq!(newer.self_identity, Some(SelfIdentity::Unrecognized));
    assert_eq!(newer.capabilities, vec!["later".to_owned()]);

    let report: AgentReport =
        serde_json::from_str(r#"{"version":1,"selfIdentity":{"kind":"native"}}"#).expect("decode");
    assert_eq!(report.self_identity, Some(SelfIdentity::Native));

    // Absent fields stay absent on the wire, so an older controller reads what it always read.
    let encoded = serde_json::to_string(&HelloPayload::default()).expect("encode");
    assert!(!encoded.contains("selfIdentity"), "{encoded}");
    assert!(!encoded.contains("capabilities"), "{encoded}");
}
/// A process that joined another container's network carries that container's injected files,
/// so its mount table names the donor: the cgroup, the process's own, decides, and two sources
/// that disagree prove nothing.
#[test]
fn a_donor_s_injected_files_never_name_this_process() {
    let donor = "d".repeat(64);
    let donor_mounts = format!(
        "665 657 254:1 /var/lib/docker/containers/{donor}/hosts /etc/hosts rw,relatime - ext4 \
         /dev/sda1 rw\n"
    )
    .into_bytes();
    let own_cgroup = Evidence {
        mountinfo: donor_mounts.clone(),
        cgroup: format!("0::/system.slice/docker-{ID}.scope\n").into_bytes(),
        ..Evidence::default()
    };
    assert_eq!(own_cgroup.container_id(), "");
    assert_eq!(own_cgroup.identity(), SelfIdentity::Undetermined);

    let agreeing = Evidence {
        mountinfo: resolv_line(),
        cgroup: format!("0::/system.slice/docker-{ID}.scope\n").into_bytes(),
        ..Evidence::default()
    };
    assert_eq!(
        agreeing.identity(),
        SelfIdentity::Container { id: ID.to_owned() }
    );
}
