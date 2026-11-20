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

//! Reading the contract: an operation's documented responses, with `$ref`s resolved.

use http::HeaderMap;
use serde_json::Value;

/// The Error schema's pointer.
pub(crate) const ERROR_SCHEMA: &str = "/components/schemas/Error";

/// The JSON body's media type.
pub(crate) const JSON: &str = "application/json";

/// A JSON pointer token for `text` (RFC 6901).
pub(crate) fn escape(text: &str) -> String {
    text.replace('~', "~0").replace('/', "~1")
}

const HEX_DIGITS: &[u8; 16] = b"0123456789ABCDEF";

/// `pointer` as a URI fragment: every byte a fragment may not hold percent-encoded
/// (RFC 3986 §3.5), so `{imageRef}` reads `%7BimageRef%7D`.
pub(crate) fn fragment(pointer: &str) -> String {
    let mut encoded = String::with_capacity(pointer.len());
    for byte in pointer.bytes() {
        if byte.is_ascii_alphanumeric() || b"-._~!$&'()*+,;=:@/?".contains(&byte) {
            encoded.push(char::from(byte));
        } else {
            encoded.push('%');
            encoded.push(char::from(HEX_DIGITS[usize::from(byte >> 4)]));
            encoded.push(char::from(HEX_DIGITS[usize::from(byte & 0x0f)]));
        }
    }
    encoded
}

/// One documented response, with its `$ref` to `components/responses` followed: where it
/// lives in the contract and what it says.
#[derive(Debug)]
pub(crate) struct Documented<'spec> {
    pub(crate) pointer: String,
    pub(crate) value: &'spec Value,
}

impl Documented<'_> {
    /// The documented content, by media type; `None` when the response has no body.
    pub(crate) fn content(&self) -> Option<&serde_json::Map<String, Value>> {
        self.value["content"]
            .as_object()
            .filter(|content| !content.is_empty())
    }

    /// The pointer of the schema of the content of `media`.
    pub(crate) fn schema_pointer(&self, media: &str) -> Option<String> {
        self.value["content"][media]
            .get("schema")
            .map(|_| format!("{}/content/{}/schema", self.pointer, escape(media)))
    }
}

/// The response `method path` documents for `status`.
///
/// # Errors
///
/// The text of the violation: the status is not documented, with the ones that are.
pub(crate) fn response<'spec>(
    spec: &'spec Value,
    path: &str,
    method: &str,
    status: u16,
) -> Result<Documented<'spec>, String> {
    let method = method.to_ascii_lowercase();
    let responses = &spec["paths"][path][&method]["responses"];
    let base = format!("/paths/{}/{method}/responses", escape(path));
    let code = status.to_string();
    let Some(value) = responses.get(&code) else {
        let documented: Vec<&str> = responses
            .as_object()
            .map(|responses| responses.keys().map(String::as_str).collect())
            .unwrap_or_default();
        return Err(format!(
            "status {status} is not documented for {} {path} (documented: {})",
            method.to_ascii_uppercase(),
            documented.join(", ")
        ));
    };
    let mut documented = Documented {
        pointer: format!("{base}/{code}"),
        value,
    };
    while let Some(target) = documented.value["$ref"]
        .as_str()
        .and_then(|reference| reference.strip_prefix('#'))
    {
        let Some(value) = spec.pointer(target) else {
            return Err(format!(
                "{} names {target}, which the contract lacks",
                documented.pointer
            ));
        };
        documented = Documented {
            pointer: target.to_owned(),
            value,
        };
    }
    Ok(documented)
}

/// `schema` with every `$ref` inside the contract followed.
pub(crate) fn deref<'spec>(spec: &'spec Value, mut schema: &'spec Value) -> &'spec Value {
    while let Some(target) = schema["$ref"]
        .as_str()
        .and_then(|reference| reference.strip_prefix('#'))
        .and_then(|target| spec.pointer(target))
    {
        schema = target;
    }
    schema
}

/// The value of header `name`, its repeats joined as one list; empty when absent.
pub(crate) fn header(headers: &HeaderMap, name: &str) -> String {
    headers
        .get_all(name)
        .iter()
        .map(|value| String::from_utf8_lossy(value.as_bytes()).into_owned())
        .collect::<Vec<_>>()
        .join(", ")
}

/// The media type of `Content-Type`, lower case, without its parameters; empty when absent.
pub(crate) fn media_type(headers: &HeaderMap) -> String {
    header(headers, "content-type")
        .split(';')
        .next()
        .unwrap_or_default()
        .trim()
        .to_ascii_lowercase()
}
