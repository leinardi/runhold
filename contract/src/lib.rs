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

//! Response validation against `api/openapi.yaml`, for Runhold's tests.
//!
//! [`Contract::validate`] resolves a request to one rule, then checks the response against it:
//!
//! 1. a spec operation, matched in chi's order, the image wildcard dispatched as Go's
//!    `GetOrHistory` does ([`IMAGE_WILDCARD`]);
//! 2. a test-only route ([`TEST_ONLY`]), only when the caller says the debug endpoints are on;
//! 3. a transitional 501 `not_implemented`, only for a route on the caller's pending list;
//! 4. an answer the router gives itself: chi's bare 405 for an unknown method, the JSON 405 with
//!    `Allow`, `HEAD`, the JSON 404 of an unknown `/api` path, the SPA outside `/api`
//!    ([`SPA_ANSWERS`]), and hyper's 400 and 431 for a call that opts out by name (difference 7).
//!
//! Every exception lives here, in named tables; none is added to the contract itself.

mod keys;
mod paths;
mod rules;
mod spec;

use std::collections::HashMap;
use std::sync::{Arc, Mutex, OnceLock};

use http::HeaderMap;
use serde_json::Value;

pub use paths::{IMAGE_WILDCARD, ImageWildcard};
pub use rules::{
    SPA_ANSWERS, SpaAnswer, SpaRule, SpaScope, TEST_ONLY, TestOnlyBody, TestOnlyResponse,
    TestOnlyRoute,
};

/// A request, as the validator reads it.
#[derive(Debug, Clone, Copy)]
pub struct Request<'a> {
    /// The method, as sent.
    pub method: &'a str,
    /// The raw path, still escaped, with or without its query.
    pub path: &'a str,
    /// The request's headers.
    pub headers: &'a HeaderMap,
}

/// A response, as the validator reads it: its whole head and its body.
#[derive(Debug, Clone, Copy)]
pub struct Response<'a> {
    /// The status code.
    pub status: u16,
    /// Every header: `Content-Type`, `Allow` and `Cache-Control` are checked.
    pub headers: &'a HeaderMap,
    /// The body, empty for `HEAD`.
    pub body: &'a [u8],
}

/// Whether `RUNHOLD_DEBUG_ENDPOINTS` mounts the test-only routes.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub enum DebugEndpoints {
    /// Not mounted: their paths must answer 404.
    #[default]
    Off,
    /// Mounted, answering as [`TEST_ONLY`] says.
    On,
}

/// What the caller knows about the server that answered.
#[derive(Debug, Clone, Copy, Default)]
pub struct Options<'a> {
    /// Whether the test-only routes are mounted.
    pub debug_endpoints: DebugEndpoints,
    /// Where the spec's `/metrics` operation is mounted; `None` when Prometheus is off, so the
    /// path falls to the SPA.
    pub metrics_path: Option<&'a str>,
    /// The routes that may answer 501 `not_implemented`, as `(method, pattern)`: chi's syntax,
    /// `*` for every method. Empty for a finished server.
    pub pending: &'a [(&'a str, &'a str)],
    /// The name of a call that sends a deliberately malformed request, whose hyper-level 400 or
    /// 431 (difference 7) is then accepted.
    pub opt_out: Option<&'a str>,
}

/// The rule a response was accepted under.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Rule {
    /// A spec operation: its method, its path template and the documented status.
    Operation {
        /// The operation's method.
        method: String,
        /// Its path in the contract.
        path: String,
        /// The status it answered.
        status: u16,
    },
    /// A [`TEST_ONLY`] route.
    TestOnly {
        /// The status it answered.
        status: u16,
    },
    /// A 501 from a route on the pending list.
    Pending {
        /// The listed method.
        method: String,
        /// The listed pattern.
        pattern: String,
    },
    /// chi's bare 405 for a method it does not route.
    UnknownMethod,
    /// The JSON 405 of a known path, with the methods it allows.
    MethodNotAllowed {
        /// The `Allow` header.
        allow: String,
    },
    /// The JSON 404 of an `/api` path no route has.
    NotFound,
    /// The SPA, outside `/api`.
    Spa(SpaAnswer),
    /// hyper's answer to a malformed request, from a call that opted out.
    OptedOut {
        /// The call's name.
        call: String,
    },
}

/// A response the contract does not allow.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{method} {path} answered {status}: {problem}; body: {body}")]
pub struct Violation {
    /// The request's method.
    pub method: String,
    /// Its path.
    pub path: String,
    /// The status answered.
    pub status: u16,
    /// What is wrong.
    pub problem: String,
    /// The body, cut at 512 bytes.
    pub body: String,
}

/// Why the contract could not be loaded.
#[derive(Debug, thiserror::Error)]
pub enum LoadError {
    /// The file could not be read.
    #[error("read {path}: {source}")]
    Read {
        /// The file.
        path: String,
        /// The error.
        #[source]
        source: std::io::Error,
    },
    /// The text is not the contract's YAML.
    #[error("parse the contract: {0}")]
    Parse(String),
    /// The contract does not have a shape the validator relies on.
    #[error("the contract: {0}")]
    Shape(String),
}

/// The URI the contract is registered under, which every schema reference resolves against.
const BASE_URI: &str = "urn:runhold:openapi";

/// `api/openapi.yaml`, loaded, with each schema compiled on first use.
pub struct Contract {
    spec: Value,
    routes: Vec<paths::Template>,
    registry: jsonschema::Registry<'static>,
    validators: Mutex<HashMap<String, Arc<jsonschema::Validator>>>,
}

impl std::fmt::Debug for Contract {
    fn fmt(&self, formatter: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        formatter
            .debug_struct("Contract")
            .field("routes", &self.routes.len())
            .finish_non_exhaustive()
    }
}

impl Contract {
    /// The repository's `api/openapi.yaml`, loaded once.
    ///
    /// # Panics
    ///
    /// The contract cannot be read or does not load; every caller is a test.
    #[must_use]
    pub fn repository() -> &'static Self {
        static CONTRACT: OnceLock<Contract> = OnceLock::new();
        CONTRACT.get_or_init(|| {
            let path = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("../api/openapi.yaml");
            Self::load(&path).unwrap_or_else(|error| panic!("{error}"))
        })
    }

    /// The contract at `path`.
    ///
    /// # Errors
    ///
    /// The file cannot be read, or [`Contract::parse`] refuses it.
    pub fn load(path: &std::path::Path) -> Result<Self, LoadError> {
        let text = std::fs::read_to_string(path).map_err(|source| LoadError::Read {
            path: path.display().to_string(),
            source,
        })?;
        Self::parse(&text)
    }

    /// The contract in `text`.
    ///
    /// # Errors
    ///
    /// The text is not YAML, or lacks a shape the validator relies on: the paths, the Error
    /// schema, and the two image paths [`IMAGE_WILDCARD`] stands for.
    pub fn parse(text: &str) -> Result<Self, LoadError> {
        let spec: Value =
            serde_saphyr::from_str(text).map_err(|error| LoadError::Parse(error.to_string()))?;
        Self::from_value(spec)
    }

    /// The contract as a parsed document.
    ///
    /// # Errors
    ///
    /// As [`Contract::parse`].
    pub fn from_value(spec: Value) -> Result<Self, LoadError> {
        let routes = paths::templates(&spec)?;
        if spec.pointer(spec::ERROR_SCHEMA).is_none() {
            return Err(LoadError::Shape("no components.schemas.Error".to_owned()));
        }
        let registry = jsonschema::Registry::new()
            .draft(jsonschema::Draft::Draft202012)
            .add(BASE_URI, spec.clone())
            .and_then(jsonschema::RegistryBuilder::prepare)
            .map_err(|error| LoadError::Shape(format!("register the contract: {error}")))?;
        Ok(Self {
            spec,
            routes,
            registry,
            validators: Mutex::new(HashMap::new()),
        })
    }

    /// The parsed document.
    #[must_use]
    pub const fn document(&self) -> &Value {
        &self.spec
    }

    /// Checks `response` against the rule `request` resolves to.
    ///
    /// # Errors
    ///
    /// The response breaks that rule: a status the operation does not document, a body its
    /// schema refuses, a content type it does not list, or a router answer with the wrong
    /// headers.
    pub fn validate(
        &self,
        request: &Request<'_>,
        response: &Response<'_>,
        options: &Options<'_>,
    ) -> Result<Rule, Violation> {
        rules::validate(self, request, response, options)
    }

    /// The JSON path of every object key a 2xx-or-other JSON body carries that its schema does
    /// not declare (`TestOpenAPIResponseKeys`). An object schema with no properties, or one
    /// that says anything about `additionalProperties`, is a map, and its keys are not checked.
    ///
    /// # Errors
    ///
    /// `request` resolves to no spec operation, or the operation does not document the status.
    pub fn undeclared_keys(
        &self,
        request: &Request<'_>,
        response: &Response<'_>,
        options: &Options<'_>,
    ) -> Result<Vec<String>, Violation> {
        keys::undeclared(self, request, response, options)
    }

    /// The validator of the schema at `pointer` in the contract, compiled once.
    fn validator(&self, pointer: &str) -> Result<Arc<jsonschema::Validator>, String> {
        let mut cache = self
            .validators
            .lock()
            .map_err(|_poisoned| "the validator cache is poisoned".to_owned())?;
        if let Some(validator) = cache.get(pointer) {
            return Ok(Arc::clone(validator));
        }
        let reference =
            serde_json::json!({ "$ref": format!("{BASE_URI}#{}", spec::fragment(pointer)) });
        let validator = jsonschema::options()
            .with_draft(jsonschema::Draft::Draft202012)
            // Draft 2020-12 reads `format` as an annotation; kin-openapi, which Go's response
            // test used, asserts it, so a timestamp that is not RFC 3339 is refused here too.
            .should_validate_formats(true)
            .with_registry(&self.registry)
            .build(&reference)
            .map_err(|error| format!("compile the schema at {pointer}: {error}"))?;
        let validator = Arc::new(validator);
        cache.insert(pointer.to_owned(), Arc::clone(&validator));
        Ok(validator)
    }
}
