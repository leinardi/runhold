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

//! The wire types against what Go wrote: the corpus (`testenv/fixtures/wire/`), the zero, empty
//! and edge shapes (`testenv/fixtures/wire-encoding.json`), and the constants the index lists.

use std::collections::BTreeSet;
use std::fs;
use std::path::PathBuf;

use runhold_protocol::go_json;
use runhold_protocol::wire::{ActionStatus, ActionType, Envelope, MessageType, PROTOCOL_VERSION};
use serde_json::Value;
use serde_json::value::RawValue;

fn fixtures() -> PathBuf {
    PathBuf::from(env!("CARGO_MANIFEST_DIR")).join("../../testenv/fixtures")
}

fn read(relative: &str) -> String {
    let path = fixtures().join(relative);
    fs::read_to_string(&path).unwrap_or_else(|error| panic!("{}: {error}", path.display()))
}

fn index() -> Value {
    serde_json::from_str(&read("wire/index.json"))
        .unwrap_or_else(|error| panic!("wire/index.json: {error}"))
}

/// Decodes `json` as an envelope, decodes its payload by type, encodes both again and returns
/// the bytes.
fn round_trip(json: &str) -> String {
    round_trip_as(json, Payload::Typed)
}

/// How [`round_trip_as`] treats the payload.
#[derive(Clone, Copy)]
enum Payload {
    /// Decoded into the type the message type names.
    Typed,
    /// Kept as the raw message it is.
    Raw,
}

fn round_trip_as(json: &str, mode: Payload) -> String {
    let envelope: Envelope =
        serde_json::from_str(json).unwrap_or_else(|error| panic!("decode {json}: {error}"));
    let payload = match (mode, &envelope.message_type) {
        (Payload::Raw, _) | (Payload::Typed, MessageType::Unknown(_)) => envelope.payload.clone(),
        (Payload::Typed, _) => envelope
            .message()
            .and_then(|message| message.to_raw_value().map_err(Into::into))
            .unwrap_or_else(|error| panic!("payload of {json}: {error}")),
    };
    let rebuilt = Envelope {
        payload,
        ..envelope
    };
    go_json::to_string(&rebuilt).unwrap_or_else(|error| panic!("encode {json}: {error}"))
}

/// Every corpus file decodes into its typed payload and encodes back to Go's exact bytes.
#[test]
fn corpus_round_trips_byte_for_byte() {
    let index = index();
    let mut count = 0;
    for section in ["messageTypes", "actionTypes", "actionStatuses"] {
        for (name, file) in index[section].as_object().unwrap() {
            let file = file.as_str().unwrap();
            let original = read(&format!("wire/{file}"));
            let original = original.strip_suffix('\n').unwrap_or(&original);
            assert_eq!(round_trip(original), original, "{section} {name}");
            count += 1;
        }
    }
    assert_eq!(count, 18 + 27 + 3);
}

/// The index lists exactly the enum variants, in both directions.
#[test]
fn index_lists_exactly_the_variants() {
    let index = index();
    let listed = |section: &str| -> BTreeSet<String> {
        index[section]
            .as_object()
            .unwrap()
            .keys()
            .cloned()
            .collect()
    };
    let messages: BTreeSet<String> = MessageType::KNOWN
        .iter()
        .map(|known| known.as_str().to_owned())
        .collect();
    let actions: BTreeSet<String> = ActionType::KNOWN
        .iter()
        .map(|known| known.as_str().to_owned())
        .collect();
    let statuses: BTreeSet<String> = ActionStatus::KNOWN
        .iter()
        .map(|known| known.as_str().to_owned())
        .collect();
    assert_eq!(messages, listed("messageTypes"));
    assert_eq!(actions, listed("actionTypes"));
    assert_eq!(statuses, listed("actionStatuses"));
    assert_eq!(MessageType::KNOWN.len(), 18);
    assert_eq!(ActionType::KNOWN.len(), 27);
    assert_eq!(ActionStatus::KNOWN.len(), 3);
    for known in MessageType::KNOWN {
        assert_eq!(&MessageType::from_text(known.as_str()), known);
    }
    for known in ActionType::KNOWN {
        assert_eq!(&ActionType::from_text(known.as_str()), known);
    }
    assert_eq!(index["protocolVersion"], PROTOCOL_VERSION);
}

/// The zero, empty and edge shapes Go wrote: nil against empty, omitempty, escapes, times,
/// base64 and raw payloads, each decoded and encoded back to the same bytes.
#[test]
fn go_encoding_shapes_round_trip() {
    let fixture: Value = serde_json::from_str(&read("wire-encoding.json")).unwrap();
    let cases = fixture["cases"].as_array().unwrap();
    assert!(cases.len() > 50, "{} cases", cases.len());
    for case in cases {
        let name = case["name"].as_str().unwrap();
        let json = case["json"].as_str().unwrap();
        // The raw-payload cases carry no message type of their own: their payload is not a
        // heartbeat's, and is kept as it is.
        let mode = if case["type"] == "" {
            Payload::Raw
        } else {
            Payload::Typed
        };
        assert_eq!(round_trip_as(json, mode), json, "{name}");
    }
}

/// Go's `json.RawMessage` is compacted and its strings escaped when the envelope is marshalled.
#[test]
fn raw_payload_is_compacted_and_escaped() {
    let fixture: Value = serde_json::from_str(&read("wire-encoding.json")).unwrap();
    let want = |name: &str| -> String {
        fixture["cases"]
            .as_array()
            .unwrap()
            .iter()
            .find(|case| case["name"] == name)
            .unwrap_or_else(|| panic!("no case {name}"))["json"]
            .as_str()
            .unwrap()
            .to_owned()
    };
    let stamp = |json: &str| -> Envelope { serde_json::from_str(json).unwrap() };
    // The generator's input, as TestPortGenWireEncoding passes it.
    let raw = "{ \"a\" : \"<x>&\u{2028}\" ,\n \"b\":[ 1 , 2.50 ] }";
    let mut envelope = stamp(&want("no payload"));
    envelope.payload = Some(RawValue::from_string(raw.to_owned()).unwrap());
    assert_eq!(
        go_json::to_string(&envelope).unwrap(),
        want("raw payload compacted")
    );
    envelope.payload = None;
    assert_eq!(go_json::to_string(&envelope).unwrap(), want("no payload"));
}

/// Go's `MarshalJSON` refuses a year outside four digits and an offset of 24 hours or more.
#[test]
fn times_go_cannot_write_are_refused() {
    use jiff::Timestamp;
    use jiff::tz::Offset;
    use runhold_protocol::go_json::GoTime;

    let fixture: Value = serde_json::from_str(&read("wire-encoding.json")).unwrap();
    // jiff stops at the year 9999, so the year Go refuses here is a negative one; Go's text is
    // the same for both ends of the range.
    let year = GoTime::utc("-000001-06-01T00:00:00Z".parse::<Timestamp>().unwrap());
    let error = go_json::to_string(&year).unwrap_err().to_string();
    assert_eq!(error, fixture["refused"]["year 10000"].as_str().unwrap());
    let offset = GoTime::with_offset(
        "2026-01-01T00:00:00Z".parse::<Timestamp>().unwrap(),
        Offset::from_seconds(24 * 3600).unwrap(),
    );
    let error = go_json::to_string(&offset).unwrap_err().to_string();
    assert_eq!(error, fixture["refused"]["offset +24:00"].as_str().unwrap());
}

/// A `"payload":null` decodes to the zero payload, as Go's `json.Unmarshal` of `null` into a
/// fresh value leaves it (go1.26.11 run); a missing payload is still refused.
#[test]
fn null_payload_is_the_zero_payload() {
    let null = r#"{"type":"hello","id":"x","ts":"2026-01-01T00:00:00Z","payload":null}"#;
    let envelope: Envelope =
        serde_json::from_str(null).unwrap_or_else(|error| panic!("decode {null}: {error}"));
    let hello: runhold_protocol::wire::HelloPayload = envelope
        .payload()
        .unwrap_or_else(|error| panic!("payload of {null}: {error}"));
    assert_eq!(hello, runhold_protocol::wire::HelloPayload::default());

    let missing = r#"{"type":"hello","id":"x","ts":"2026-01-01T00:00:00Z"}"#;
    let envelope: Envelope =
        serde_json::from_str(missing).unwrap_or_else(|error| panic!("decode {missing}: {error}"));
    assert!(
        envelope
            .payload::<runhold_protocol::wire::HelloPayload>()
            .is_err()
    );
}

/// An open string type compares, orders and hashes by its wire text, so an `Unknown` holding a
/// named text is that value, as the same string is in Go.
#[test]
fn open_string_types_are_equal_by_text() {
    use std::collections::HashSet;

    let named = runhold_protocol::wire::InventoryKind::from_text("node");
    let built = runhold_protocol::wire::InventoryKind::Unknown("node".to_owned());
    assert_eq!(named, built);
    assert_eq!(named.cmp(&built), std::cmp::Ordering::Equal);
    assert_eq!(
        BTreeSet::from([named.clone(), built.clone()]).len(),
        1,
        "one key in an ordered set"
    );
    assert_eq!(
        HashSet::from([named, built]).len(),
        1,
        "one key in a hashed set"
    );
    assert_ne!(
        MessageType::Hello,
        MessageType::Unknown("hello.v2".to_owned())
    );
}
