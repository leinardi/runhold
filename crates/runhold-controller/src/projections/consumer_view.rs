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
//! The consumer and removal block every resource reports (`api/consumerview`): whether anything
//! uses it, and separately whether Runhold removes that kind of resource at all. An unused
//! plugin-driver volume is safe and not eligible, which one enum could not say.

use runhold_protocol::removal;
use serde::Serialize;

use crate::inventory::consumers::{Safety, Verdict};

/// One consumer (`Consumer`, the spec's `ResourceConsumer`).
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Consumer {
    /// `container`, `service` or `compose-project`.
    #[serde(rename = "type")]
    pub consumer_type: &'static str,
    /// Its ID.
    pub id: String,
    /// Its name.
    pub name: String,
}

/// The shared response fields (`Fields`), served first in each resource's body.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Fields {
    /// Never null: empty means nothing uses it. Listed even when the answer is unknown, as the
    /// best context there is.
    pub used_by: Vec<Consumer>,
    /// `safe`, `in-use` or `unknown`.
    pub safe_to_remove: &'static str,
    /// Set only when the answer is unknown.
    pub unknown_reason: Option<String>,
    /// Whether Runhold supports removing this kind of resource.
    pub removal_eligible: bool,
    /// Set only when it does not.
    pub removal_blocked_reason: Option<String>,
}

/// The block for a consumer verdict and a removal verdict (`From`).
#[must_use]
pub fn from(verdict: &Verdict, removal: &removal::Verdict) -> Fields {
    Fields {
        used_by: verdict
            .used_by
            .iter()
            .map(|consumer| Consumer {
                consumer_type: consumer.consumer_type.as_str(),
                id: consumer.id.clone(),
                name: consumer.name.clone(),
            })
            .collect(),
        safe_to_remove: verdict.safe_to_remove.as_str(),
        unknown_reason: (!verdict.unknown_reason.is_empty())
            .then(|| verdict.unknown_reason.clone()),
        removal_eligible: removal.is_eligible(),
        removal_blocked_reason: removal.blocked_reason().map(str::to_owned),
    }
}

/// The block for a resource the projection returned no verdict for (`Missing`): created
/// between the projection's read and the handler's own listing. Unknown, never safe on an answer
/// nobody computed.
#[must_use]
pub fn missing(removal: &removal::Verdict) -> Fields {
    from(&missing_verdict(), removal)
}

/// [`missing`]'s consumer verdict (`MissingVerdict`), for the volume reads that wrap it with
/// their reclaim fields.
#[must_use]
pub fn missing_verdict() -> Verdict {
    Verdict {
        safe_to_remove: Safety::Unknown,
        used_by: Vec::new(),
        unknown_reason: "no consumer information has been computed for this resource yet"
            .to_owned(),
    }
}
