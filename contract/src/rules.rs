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

//! The resolution rules, in order, and the named tables of every exception to the contract.

use serde_json::Value;

use crate::paths::{self, METRICS_PATH, Scope, Target, Template};
use crate::spec::{self, ERROR_SCHEMA, JSON};
use crate::{Contract, DebugEndpoints, Options, Request, Response, Rule, Violation};

/// The methods chi routes; any other gets its bare 405 before any route.
const CHI_METHODS: [&str; 9] = [
    "CONNECT", "DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT", "TRACE",
];

/// The methods a JSON 405's `Allow` is built from, in its order (`methodsToProbe`), `HEAD`
/// wherever `GET` is.
const PROBED: [&str; 6] = ["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"];

/// What a test-only route's response carries.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum TestOnlyBody {
    /// JSON matching this schema, written from Go's handler.
    Json(&'static str),
    /// The contract's Error envelope.
    Error,
    /// `http.Error`'s plain text.
    Text,
}

/// One status a test-only route answers.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct TestOnlyResponse {
    /// The status.
    pub status: u16,
    /// Its body.
    pub body: TestOnlyBody,
}

/// A route the contract leaves out because only a test harness mounts it.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct TestOnlyRoute {
    /// Its method.
    pub method: &'static str,
    /// Its path.
    pub path: &'static str,
    /// Every status it answers.
    pub responses: &'static [TestOnlyResponse],
}

/// `POST /api/_debug/audit` (`internal/server/meta_handlers.go` `debugAudit`), in the protected
/// group: 201 `{"status":"ok"}`, `http.Error`'s 500 when the row is not written, and the
/// group's refusals.
pub const TEST_ONLY: TestOnlyRoute = TestOnlyRoute {
    method: "POST",
    path: "/api/_debug/audit",
    responses: &[
        TestOnlyResponse {
            status: 201,
            body: TestOnlyBody::Json(
                r#"{"type":"object","required":["status"],"properties":{"status":{"const":"ok"}},"additionalProperties":false}"#,
            ),
        },
        TestOnlyResponse {
            status: 500,
            body: TestOnlyBody::Text,
        },
        TestOnlyResponse {
            status: 401,
            body: TestOnlyBody::Error,
        },
        TestOnlyResponse {
            status: 403,
            body: TestOnlyBody::Error,
        },
        TestOnlyResponse {
            status: 429,
            body: TestOnlyBody::Error,
        },
    ],
};

/// One of the SPA's answers outside `/api` (`internal/server/static.go`).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SpaAnswer {
    /// `index.html`, for any path that names no file of the build.
    Index,
    /// A file under `/assets/`, named after its content hash.
    Asset,
    /// A miss under `/assets/`.
    MissingAsset,
    /// Another file of the build (`favicon.svg`).
    BuildFile,
}

/// Where an SPA answer applies.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SpaScope {
    /// Any path outside `/api`.
    Any,
    /// Under `/assets/`.
    Assets,
    /// A path whose last segment names a file (holds a `.`).
    File,
}

/// What one SPA answer looks like.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct SpaRule {
    /// The answer.
    pub answer: SpaAnswer,
    /// Where it applies.
    pub scope: SpaScope,
    /// Its status.
    pub status: u16,
    /// Its `Cache-Control`, `None` for none at all.
    pub cache_control: Option<&'static str>,
    /// Its media type, `None` for whatever the file's is.
    pub media_type: Option<&'static str>,
}

/// The SPA's answers, from `spaHandlerFS` and `serveIndex`.
pub const SPA_ANSWERS: [SpaRule; 4] = [
    SpaRule {
        answer: SpaAnswer::Index,
        scope: SpaScope::Any,
        status: 200,
        cache_control: Some("no-cache"),
        media_type: Some("text/html"),
    },
    SpaRule {
        answer: SpaAnswer::Asset,
        scope: SpaScope::Assets,
        status: 200,
        cache_control: Some("public, max-age=31536000, immutable"),
        media_type: None,
    },
    SpaRule {
        answer: SpaAnswer::MissingAsset,
        scope: SpaScope::Assets,
        status: 404,
        cache_control: Some("no-store"),
        media_type: None,
    },
    SpaRule {
        answer: SpaAnswer::BuildFile,
        scope: SpaScope::File,
        status: 200,
        cache_control: None,
        media_type: None,
    },
];

/// The pending pattern of the SPA catch-all.
const SPA_PENDING: (&str, &str) = ("*", "/*");

/// A violation of `request`'s answer.
pub(crate) fn violation(
    request: &Request<'_>,
    response: &Response<'_>,
    problem: String,
) -> Violation {
    let body = String::from_utf8_lossy(response.body);
    let cut = body
        .char_indices()
        .map(|(index, _)| index)
        .find(|index| *index >= 512)
        .unwrap_or(body.len());
    Violation {
        method: request.method.to_owned(),
        path: request.path.to_owned(),
        status: response.status,
        problem,
        body: body[..cut].to_owned(),
    }
}

/// The routes of one mount as `options` say: the contract's, `/metrics` where it is mounted,
/// and the test-only route when the debug endpoints are on.
fn scope(contract: &Contract, options: &Options<'_>, api: bool) -> Scope {
    let mut templates: Vec<Template> = Vec::new();
    for template in &contract.routes {
        if template.pattern == METRICS_PATH {
            if let Some(path) = options.metrics_path
                && paths::is_api_path(path) == api
            {
                templates.push(Template::new(path, template.methods.clone()));
            }
        } else if template.is_api() == api {
            templates.push(template.clone());
        }
    }
    if api && options.debug_endpoints == DebugEndpoints::On {
        templates.push(Template::new(
            TEST_ONLY.path,
            vec![(TEST_ONLY.method.to_owned(), Target::TestOnly)],
        ));
    }
    Scope::new(templates)
}

/// The path without its query.
fn path_of<'path>(request: &Request<'path>) -> &'path str {
    request
        .path
        .split_once('?')
        .map_or(request.path, |(path, _)| path)
}

/// The contract operation `request` resolves to, as `(path, method)`, if any.
pub(crate) fn operation_of(
    contract: &Contract,
    request: &Request<'_>,
    options: &Options<'_>,
) -> Option<(String, String)> {
    let path = path_of(request);
    let api = paths::is_api_path(path);
    if !api && request.method == "HEAD" {
        return None;
    }
    let lookup = if request.method == "HEAD" {
        "GET"
    } else {
        request.method
    };
    let scope = scope(contract, options, api);
    match scope.find(lookup, path) {
        Some((_, Target::Spec(spec_path))) => Some((spec_path.clone(), lookup.to_owned())),
        Some((_, Target::Image)) => {
            Some((paths::image_operation(path).to_owned(), lookup.to_owned()))
        }
        Some((_, Target::TestOnly)) | None => None,
    }
}

/// Resolves `request` to its rule and checks `response` against it.
pub(crate) fn validate(
    contract: &Contract,
    request: &Request<'_>,
    response: &Response<'_>,
    options: &Options<'_>,
) -> Result<Rule, Violation> {
    let check = Check {
        contract,
        request,
        response,
        options,
    };
    if let Some(call) = options.opt_out
        && matches!(response.status, 400 | 431)
    {
        return Ok(Rule::OptedOut {
            call: call.to_owned(),
        });
    }
    let method = request.method;
    if !CHI_METHODS.contains(&method) {
        return check
            .bare_method_not_allowed()
            .map(|()| Rule::UnknownMethod);
    }
    let path = path_of(request);
    let api = paths::is_api_path(path);
    let head = method == "HEAD";
    let scope = scope(contract, options, api);
    if !api {
        // chi's root-mounted GET-for-HEAD reaches the SPA, never a probe's GET.
        if !head && let Some((template, target)) = scope.find(method, path) {
            return check.target(template, target, method);
        }
        return check.spa();
    }
    let lookup = if head { "GET" } else { method };
    match scope.find(lookup, path) {
        Some((template, target)) => check.target(template, target, lookup),
        None if scope.knows(path) => check.method_not_allowed(&scope),
        None => check.not_found().map(|()| Rule::NotFound),
    }
}

/// One response under check.
struct Check<'check> {
    contract: &'check Contract,
    request: &'check Request<'check>,
    response: &'check Response<'check>,
    options: &'check Options<'check>,
}

impl Check<'_> {
    fn fail<T>(&self, problem: String) -> Result<T, Violation> {
        Err(violation(self.request, self.response, problem))
    }

    fn head(&self) -> bool {
        self.request.method == "HEAD"
    }

    fn header(&self, name: &str) -> String {
        spec::header(self.response.headers, name)
    }

    fn expect_status(&self, status: u16) -> Result<(), Violation> {
        if self.response.status == status {
            Ok(())
        } else {
            self.fail(format!("want status {status}"))
        }
    }

    fn expect_header(&self, name: &str, want: &str) -> Result<(), Violation> {
        let got = self.header(name);
        if got == want {
            Ok(())
        } else {
            self.fail(format!("{name} is {got:?}, want {want:?}"))
        }
    }

    fn expect_empty_body(&self) -> Result<(), Violation> {
        if self.response.body.is_empty() {
            Ok(())
        } else {
            self.fail("want an empty body".to_owned())
        }
    }

    /// The body as JSON, checked against the schema at `pointer`.
    fn expect_schema(&self, pointer: &str) -> Result<Value, Violation> {
        let body: Value = match serde_json::from_slice(self.response.body) {
            Ok(body) => body,
            Err(error) => return self.fail(format!("the body is not JSON: {error}")),
        };
        let validator = match self.contract.validator(pointer) {
            Ok(validator) => validator,
            Err(error) => return self.fail(error),
        };
        let errors: Vec<String> = validator
            .iter_errors(&body)
            .take(5)
            .map(|error| format!("{}: {error}", error.instance_path()))
            .collect();
        if errors.is_empty() {
            Ok(body)
        } else {
            self.fail(format!(
                "the schema at {pointer} refuses the body: {}",
                errors.join("; ")
            ))
        }
    }

    /// The Error envelope with `code`, or an empty body for `HEAD`.
    fn expect_error(&self, code: &str) -> Result<(), Violation> {
        self.expect_header("content-type", JSON)?;
        if self.head() {
            return self.expect_empty_body();
        }
        let body = self.expect_schema(ERROR_SCHEMA)?;
        if body["code"] == code {
            Ok(())
        } else {
            self.fail(format!("want code {code:?}"))
        }
    }

    fn bare_method_not_allowed(&self) -> Result<(), Violation> {
        self.expect_status(405)?;
        self.expect_header("content-type", "")?;
        self.expect_header("allow", "")?;
        self.expect_empty_body()
    }

    fn method_not_allowed(&self, scope: &Scope) -> Result<Rule, Violation> {
        let path = path_of(self.request);
        let allow: Vec<&str> = PROBED
            .iter()
            .copied()
            .filter(|method| {
                let probe = if *method == "HEAD" { "GET" } else { method };
                scope.find(probe, path).is_some()
            })
            .collect();
        let allow = allow.join(", ");
        self.expect_status(405)?;
        self.expect_header("allow", &allow)?;
        self.expect_header("cache-control", "no-store")?;
        self.expect_error("method_not_allowed")?;
        Ok(Rule::MethodNotAllowed { allow })
    }

    fn not_found(&self) -> Result<(), Violation> {
        self.expect_status(404)?;
        self.expect_header("cache-control", "no-store")?;
        self.expect_header("allow", "")?;
        self.expect_error("not_found")
    }

    fn pending(&self, keys: &[String]) -> Option<(String, String)> {
        self.options
            .pending
            .iter()
            .find(|(method, pattern)| keys.contains(&paths::key(method, pattern)))
            .map(|(method, pattern)| ((*method).to_owned(), (*pattern).to_owned()))
    }

    fn expect_pending(&self, method: String, pattern: String) -> Result<Rule, Violation> {
        self.expect_header("allow", "")?;
        if paths::is_api_path(path_of(self.request)) {
            self.expect_header("cache-control", "no-store")?;
        }
        self.expect_error("not_implemented")?;
        Ok(Rule::Pending { method, pattern })
    }

    fn target(
        &self,
        template: &Template,
        target: &Target,
        lookup: &str,
    ) -> Result<Rule, Violation> {
        let spec_path = match target {
            Target::Spec(spec_path) => spec_path.as_str(),
            Target::Image => paths::image_operation(path_of(self.request)),
            Target::TestOnly => return self.test_only(),
        };
        if self.response.status == 501 {
            let keys = [
                paths::key(lookup, &template.pattern),
                paths::key(lookup, spec_path),
            ];
            if let Some((method, pattern)) = self.pending(&keys) {
                return self.expect_pending(method, pattern);
            }
        }
        self.operation(spec_path, lookup)
    }

    fn operation(&self, spec_path: &str, method: &str) -> Result<Rule, Violation> {
        let status = self.response.status;
        self.expect_header("allow", "")?;
        let documented = match spec::response(self.contract.document(), spec_path, method, status) {
            Ok(documented) => documented,
            Err(problem) => return self.fail(problem),
        };
        let rule = Rule::Operation {
            method: method.to_owned(),
            path: spec_path.to_owned(),
            status,
        };
        let Some(content) = documented.content() else {
            self.expect_empty_body()?;
            return Ok(rule);
        };
        let media = spec::media_type(self.response.headers);
        if !content.contains_key(&media) {
            let listed: Vec<&str> = content.keys().map(String::as_str).collect();
            return self.fail(format!(
                "content type {media:?} is not documented (documented: {})",
                listed.join(", ")
            ));
        }
        if self.head() {
            self.expect_empty_body()?;
        } else if media == JSON
            && let Some(pointer) = documented.schema_pointer(JSON)
        {
            self.expect_schema(&pointer)?;
        }
        Ok(rule)
    }

    fn test_only(&self) -> Result<Rule, Violation> {
        let status = self.response.status;
        let Some(documented) = TEST_ONLY
            .responses
            .iter()
            .find(|response| response.status == status)
        else {
            return self.fail(format!(
                "status {status} is not one {} answers",
                TEST_ONLY.path
            ));
        };
        match documented.body {
            TestOnlyBody::Json(schema) => {
                self.expect_header("content-type", JSON)?;
                self.expect_local_schema(schema)?;
            }
            TestOnlyBody::Error => self.expect_error_body()?,
            TestOnlyBody::Text => {
                if !spec::media_type(self.response.headers).starts_with("text/plain") {
                    return self.fail("want http.Error's text/plain".to_owned());
                }
            }
        }
        Ok(Rule::TestOnly { status })
    }

    /// The Error envelope, whatever its code.
    fn expect_error_body(&self) -> Result<(), Violation> {
        self.expect_header("content-type", JSON)?;
        if self.head() {
            return self.expect_empty_body();
        }
        self.expect_schema(ERROR_SCHEMA).map(|_| ())
    }

    fn expect_local_schema(&self, schema: &str) -> Result<(), Violation> {
        let schema: Value = match serde_json::from_str(schema) {
            Ok(schema) => schema,
            Err(error) => return self.fail(format!("the local schema is not JSON: {error}")),
        };
        let body: Value = match serde_json::from_slice(self.response.body) {
            Ok(body) => body,
            Err(error) => return self.fail(format!("the body is not JSON: {error}")),
        };
        match jsonschema::validator_for(&schema) {
            Ok(validator) if validator.is_valid(&body) => Ok(()),
            Ok(_) => self.fail(format!("the local schema {schema} refuses the body")),
            Err(error) => self.fail(format!("the local schema does not compile: {error}")),
        }
    }

    fn spa(&self) -> Result<Rule, Violation> {
        if self.response.status == 501
            && let Some((method, pattern)) =
                self.pending(&[paths::key(SPA_PENDING.0, SPA_PENDING.1)])
        {
            return self.expect_pending(method, pattern);
        }
        self.expect_header("allow", "")?;
        let path = path_of(self.request);
        let media = spec::media_type(self.response.headers);
        let cache_control = self.header("cache-control");
        let last = path.rsplit('/').next().unwrap_or_default();
        let fits = |rule: &SpaRule| {
            let in_scope = match rule.scope {
                SpaScope::Any => true,
                SpaScope::Assets => path.starts_with("/assets/"),
                SpaScope::File => last.contains('.'),
            };
            in_scope
                && rule.status == self.response.status
                && rule.cache_control.unwrap_or_default() == cache_control
                && rule.media_type.is_none_or(|want| want == media)
        };
        let Some(rule) = SPA_ANSWERS.iter().find(|rule| fits(rule)) else {
            return self.fail(format!(
                "not one of the SPA's answers (Cache-Control {cache_control:?}, media type {media:?})"
            ));
        };
        if self.head() {
            self.expect_empty_body()?;
        }
        Ok(Rule::Spa(rule.answer))
    }
}
