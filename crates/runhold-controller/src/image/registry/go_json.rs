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

//! JSON bodies decoded into structs as `encoding/json` decodes them: a key names its field
//! exactly or, failing that, by Go's case folding; a later key for the same field wins, in
//! document order; a `null` leaves the field as it is; an unknown key is skipped. serde's derive
//! matches names exactly and refuses a duplicate, so a body is first read in document order into
//! a [`Node`] tree, its keys rewritten to the field names its [`Shape`] declares, and only then
//! decoded.

use std::fmt;

use serde::Deserialize;
use serde::de::{self, DeserializeOwned, Deserializer, MapAccess, SeqAccess, Visitor};
use serde_json::{Map, Number, Value};

use crate::http::body::json::field;

/// The struct a body decodes into, as far as its keys matter: a struct's fields with their own
/// shapes, a list of one shape, or a value whose keys are data (a map, a scalar).
#[derive(Debug, Clone, Copy)]
pub(super) enum Shape {
    /// A struct's fields, by their JSON names.
    Object(&'static [(&'static str, Shape)]),
    /// A list of one shape.
    Array(&'static Shape),
    /// Anything else: decoded as it stands.
    Leaf,
}

/// A JSON value with every object's entries in document order, duplicates kept.
#[derive(Debug)]
enum Node {
    Object(Vec<(String, Node)>),
    Array(Vec<Node>),
    Scalar(Value),
}

impl<'de> Deserialize<'de> for Node {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        deserializer.deserialize_any(NodeVisitor)
    }
}

struct NodeVisitor;

impl<'de> Visitor<'de> for NodeVisitor {
    type Value = Node;

    fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str("a JSON value")
    }

    fn visit_bool<E: de::Error>(self, value: bool) -> Result<Node, E> {
        Ok(Node::Scalar(Value::Bool(value)))
    }

    fn visit_i64<E: de::Error>(self, value: i64) -> Result<Node, E> {
        Ok(Node::Scalar(Value::Number(value.into())))
    }

    fn visit_u64<E: de::Error>(self, value: u64) -> Result<Node, E> {
        Ok(Node::Scalar(Value::Number(value.into())))
    }

    fn visit_f64<E: de::Error>(self, value: f64) -> Result<Node, E> {
        Ok(Node::Scalar(
            Number::from_f64(value).map_or(Value::Null, Value::Number),
        ))
    }

    fn visit_str<E: de::Error>(self, value: &str) -> Result<Node, E> {
        Ok(Node::Scalar(Value::String(value.to_owned())))
    }

    fn visit_string<E: de::Error>(self, value: String) -> Result<Node, E> {
        Ok(Node::Scalar(Value::String(value)))
    }

    fn visit_unit<E: de::Error>(self) -> Result<Node, E> {
        Ok(Node::Scalar(Value::Null))
    }

    fn visit_none<E: de::Error>(self) -> Result<Node, E> {
        Ok(Node::Scalar(Value::Null))
    }

    fn visit_seq<A: SeqAccess<'de>>(self, mut seq: A) -> Result<Node, A::Error> {
        let mut items = Vec::new();
        while let Some(item) = seq.next_element()? {
            items.push(item);
        }
        Ok(Node::Array(items))
    }

    fn visit_map<A: MapAccess<'de>>(self, mut map: A) -> Result<Node, A::Error> {
        let mut entries = Vec::new();
        while let Some(entry) = map.next_entry::<String, Node>()? {
            entries.push(entry);
        }
        Ok(Node::Object(entries))
    }
}

impl Node {
    /// The value with every key of a struct in `shape` rewritten to its field's name.
    fn canonical(self, shape: Shape) -> Value {
        match (self, shape) {
            (Self::Object(entries), Shape::Object(fields)) => {
                let names: Vec<&str> = fields.iter().map(|(name, _)| *name).collect();
                let mut object = Map::new();
                for (key, node) in entries {
                    let Some((name, inner)) = field(&key, &names).and_then(|slot| fields.get(slot))
                    else {
                        continue;
                    };
                    if matches!(node, Self::Scalar(Value::Null)) {
                        continue;
                    }
                    object.insert((*name).to_owned(), node.canonical(*inner));
                }
                Value::Object(object)
            }
            (Self::Array(items), Shape::Array(inner)) => Value::Array(
                items
                    .into_iter()
                    .map(|item| item.canonical(*inner))
                    .collect(),
            ),
            (node, _) => node.plain(),
        }
    }

    /// The value as it stands: a later duplicate key wins.
    fn plain(self) -> Value {
        match self {
            Self::Object(entries) => Value::Object(
                entries
                    .into_iter()
                    .map(|(key, node)| (key, node.plain()))
                    .collect(),
            ),
            Self::Array(items) => Value::Array(items.into_iter().map(Self::plain).collect()),
            Self::Scalar(value) => value,
        }
    }
}

/// The node as `T`: a `null` is the zero value, as Go's decoder leaves its target.
fn into_struct<T: DeserializeOwned + Default>(
    node: Node,
    shape: Shape,
) -> Result<T, serde_json::Error> {
    let value = node.canonical(shape);
    if value.is_null() {
        return Ok(T::default());
    }
    serde_json::from_value(value)
}

/// The whole of `bytes` as `T` (`json.Unmarshal`): trailing data is an error.
pub(super) fn unmarshal<T: DeserializeOwned + Default>(
    bytes: &[u8],
    shape: Shape,
) -> Result<T, serde_json::Error> {
    into_struct(serde_json::from_slice(bytes)?, shape)
}

/// The first JSON value of `bytes` as `T` (`json.NewDecoder(r).Decode`): what follows it is never
/// read. `None` when `bytes` holds no value at all.
pub(super) fn decode_first<T: DeserializeOwned + Default>(
    bytes: &[u8],
    shape: Shape,
) -> Option<Result<T, serde_json::Error>> {
    let first = serde_json::Deserializer::from_slice(bytes)
        .into_iter::<Node>()
        .next()?;
    Some(first.and_then(|node| into_struct(node, shape)))
}
