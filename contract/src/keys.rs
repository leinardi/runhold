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

//! Every key a body carries, held to a property its schema declares
//! (`internal/server/openapi_response_keys_test.go`). The contract's object schemas are open, so
//! a key it never names passes the schema check; this walk names it.

use std::collections::BTreeMap;

use serde_json::Value;

use crate::spec::{self, deref};
use crate::{Contract, Options, Request, Response, Violation};

/// The JSON path of every undeclared key in `response`'s JSON body.
pub(crate) fn undeclared(
    contract: &Contract,
    request: &Request<'_>,
    response: &Response<'_>,
    options: &Options<'_>,
) -> Result<Vec<String>, Violation> {
    let violation = |problem: String| crate::rules::violation(request, response, problem);
    let (path, method) = crate::rules::operation_of(contract, request, options)
        .ok_or_else(|| violation("no operation of the contract serves it".to_owned()))?;
    let documented =
        spec::response(contract.document(), &path, &method, response.status).map_err(violation)?;
    let Some(schema) = documented.value["content"][spec::JSON].get("schema") else {
        return Ok(Vec::new());
    };
    // Not JSON (the metrics and health endpoints answer text): the content-type check holds it.
    let Ok(body) = serde_json::from_slice::<Value>(response.body) else {
        return Ok(Vec::new());
    };
    let mut found = keys(contract.document(), schema, &body, "$");
    found.sort();
    Ok(found)
}

/// Walks `value` against `schema`: `allOf`, `oneOf` and `anyOf` branches are read as one
/// record, since which branch a body matches is the schema check's question.
fn keys(spec: &Value, schema: &Value, value: &Value, path: &str) -> Vec<String> {
    match value {
        Value::Object(object) => object_keys(spec, schema, object, path),
        Value::Array(items) => items
            .iter()
            .enumerate()
            .flat_map(|(index, item)| {
                branches(spec, schema)
                    .into_iter()
                    .filter_map(|branch| branch.get("items"))
                    .flat_map(move |items| keys(spec, items, item, &format!("{path}[{index}]")))
                    .collect::<Vec<_>>()
            })
            .collect(),
        Value::Null | Value::Bool(_) | Value::Number(_) | Value::String(_) => Vec::new(),
    }
}

fn object_keys(
    spec: &Value,
    schema: &Value,
    object: &serde_json::Map<String, Value>,
    path: &str,
) -> Vec<String> {
    let mut properties: BTreeMap<&str, &Value> = BTreeMap::new();
    for branch in branches(spec, schema) {
        if branch.get("additionalProperties").is_some() {
            return Vec::new();
        }
        if let Some(declared) = branch["properties"].as_object() {
            for (name, property) in declared {
                properties.entry(name.as_str()).or_insert(property);
            }
        }
    }
    // No property anywhere: a map, not a record.
    if properties.is_empty() {
        return Vec::new();
    }
    object
        .iter()
        .flat_map(|(key, child)| match properties.get(key.as_str()) {
            Some(property) => keys(spec, property, child, &format!("{path}.{key}")),
            None => vec![format!("{path}.{key}")],
        })
        .collect()
}

/// `schema` and every `allOf`, `oneOf` and `anyOf` branch under it, references followed.
fn branches<'spec>(spec: &'spec Value, schema: &'spec Value) -> Vec<&'spec Value> {
    let schema = deref(spec, schema);
    let mut found = vec![schema];
    for keyword in ["allOf", "oneOf", "anyOf"] {
        if let Some(items) = schema[keyword].as_array() {
            for item in items {
                found.extend(branches(spec, item));
            }
        }
    }
    found
}
