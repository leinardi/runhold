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

//! Go's `[]byte` on the wire: standard base64 with padding, `null` for nil.

use std::fmt;

use base64::Engine as _;
use base64::alphabet;
use base64::engine::{DecodePaddingMode, GeneralPurpose, GeneralPurposeConfig};
use serde::Deserializer;
use serde::de::{self, Visitor};

/// Go's `base64.StdEncoding`: padded, and lenient about the unused bits of the last character.
const STD: GeneralPurpose = GeneralPurpose::new(
    &alphabet::STANDARD,
    GeneralPurposeConfig::new()
        .with_decode_allow_trailing_bits(true)
        .with_decode_padding_mode(DecodePaddingMode::RequireCanonical),
);

fn decode<E: de::Error>(text: &str) -> Result<Vec<u8>, E> {
    // StdEncoding.Decode skips carriage returns and newlines.
    let cleaned: String = text
        .chars()
        .filter(|&ch| ch != '\r' && ch != '\n')
        .collect();
    STD.decode(cleaned).map_err(E::custom)
}

struct BytesVisitor;

impl<'de> Visitor<'de> for BytesVisitor {
    type Value = Option<Vec<u8>>;

    fn expecting(&self, formatter: &mut fmt::Formatter<'_>) -> fmt::Result {
        formatter.write_str("base64 text or null")
    }

    fn visit_str<E: de::Error>(self, text: &str) -> Result<Self::Value, E> {
        decode(text).map(Some)
    }

    fn visit_unit<E: de::Error>(self) -> Result<Self::Value, E> {
        Ok(None)
    }

    fn visit_none<E: de::Error>(self) -> Result<Self::Value, E> {
        Ok(None)
    }

    fn visit_some<D: Deserializer<'de>>(self, deserializer: D) -> Result<Self::Value, D::Error> {
        deserializer.deserialize_any(self)
    }
}

/// serde `with` module for a `[]byte` Go never leaves nil, or one with `omitempty`.
pub mod base64_bytes {
    use super::{BytesVisitor, STD};
    use base64::Engine as _;
    use serde::{Deserializer, Serializer};

    /// Writes the bytes as padded base64.
    ///
    /// # Errors
    ///
    /// Never, beyond the serializer's own.
    pub fn serialize<S: Serializer>(bytes: &[u8], serializer: S) -> Result<S::Ok, S::Error> {
        serializer.serialize_str(&STD.encode(bytes))
    }

    /// Reads padded base64; `null` reads as no bytes.
    ///
    /// # Errors
    ///
    /// When the text is not base64.
    pub fn deserialize<'de, D: Deserializer<'de>>(deserializer: D) -> Result<Vec<u8>, D::Error> {
        Ok(deserializer
            .deserialize_option(BytesVisitor)?
            .unwrap_or_default())
    }
}

/// serde `with` module for a `[]byte` without `omitempty` that Go may leave nil: `None` is `null`.
pub mod base64_bytes_opt {
    use super::{BytesVisitor, STD};
    use base64::Engine as _;
    use serde::{Deserializer, Serializer};

    /// Writes the bytes as padded base64, or `null`.
    ///
    /// # Errors
    ///
    /// Never, beyond the serializer's own.
    pub fn serialize<S: Serializer>(
        bytes: &Option<Vec<u8>>,
        serializer: S,
    ) -> Result<S::Ok, S::Error> {
        match bytes {
            Some(bytes) => serializer.serialize_str(&STD.encode(bytes)),
            None => serializer.serialize_none(),
        }
    }

    /// Reads padded base64, or `null` as `None`.
    ///
    /// # Errors
    ///
    /// When the text is not base64.
    pub fn deserialize<'de, D: Deserializer<'de>>(
        deserializer: D,
    ) -> Result<Option<Vec<u8>>, D::Error> {
        deserializer.deserialize_option(BytesVisitor)
    }
}
