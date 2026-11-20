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

//! The contract's paths as chi routes them: a static segment before a parameter before a
//! wildcard, a parameter empty only when more of the path follows, and the image wildcard. The
//! matching is `crates/runhold-controller/src/http/router.rs`'s, over the contract's paths.

use std::cmp::Ordering;

use serde_json::Value;

use crate::LoadError;

/// The operation keys of a path item.
pub(crate) const OPERATIONS: [&str; 8] = [
    "get", "put", "post", "delete", "options", "head", "patch", "trace",
];

/// How chi serves the two image reads: one wildcard route, `GET /api/images/*`, whose handler
/// (`GetOrHistory`, `internal/api/images/handler.go`) unescapes the captured reference and
/// serves the refresh history when it ends with `/refresh-history`, the image otherwise. The
/// literal `GET /api/images/refresh-history/failed` is a static route, so it wins first.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct ImageWildcard {
    /// The route chi matches.
    pub pattern: &'static str,
    /// The contract's path for the image.
    pub image: &'static str,
    /// The contract's path for its refresh history.
    pub history: &'static str,
    /// The suffix that picks the history.
    pub suffix: &'static str,
}

/// The image wildcard ([`ImageWildcard`]).
pub const IMAGE_WILDCARD: ImageWildcard = ImageWildcard {
    pattern: "/api/images/*",
    image: "/api/images/{imageRef}",
    history: "/api/images/{imageRef}/refresh-history",
    suffix: "/refresh-history",
};

/// The contract's path of the Prometheus endpoint, mounted where the caller says.
pub(crate) const METRICS_PATH: &str = "/metrics";

/// What a matched route answers as.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) enum Target {
    /// The operation at this contract path.
    Spec(String),
    /// The image wildcard, dispatched by the raw path.
    Image,
    /// A test-only route.
    TestOnly,
}

/// One segment of a pattern.
#[derive(Debug, Clone, PartialEq, Eq)]
enum Segment {
    Static(String),
    /// `{name}`: one segment; empty only when more of the path follows (chi's rule).
    Param,
    /// A trailing `*`: the rest of the path, possibly empty.
    Wildcard,
}

impl Segment {
    const fn rank(&self) -> u8 {
        match self {
            Self::Static(_) => 0,
            Self::Param => 1,
            Self::Wildcard => 2,
        }
    }
}

/// One route: a pattern and what each of its methods answers as.
#[derive(Debug, Clone)]
pub(crate) struct Template {
    pub(crate) pattern: String,
    segments: Vec<Segment>,
    pub(crate) methods: Vec<(String, Target)>,
}

impl Template {
    pub(crate) fn new(pattern: &str, methods: Vec<(String, Target)>) -> Self {
        let segments = pattern
            .strip_prefix('/')
            .unwrap_or(pattern)
            .split('/')
            .map(|segment| match segment {
                "*" => Segment::Wildcard,
                param if param.starts_with('{') && param.ends_with('}') => Segment::Param,
                other => Segment::Static(other.to_owned()),
            })
            .collect();
        Self {
            pattern: pattern.to_owned(),
            segments,
            methods,
        }
    }

    /// Whether the pattern matches `path`, whatever the method.
    pub(crate) fn matches(&self, path: &str) -> bool {
        let Some(rest) = path.strip_prefix('/') else {
            return false;
        };
        let parts: Vec<&str> = rest.split('/').collect();
        for (index, segment) in self.segments.iter().enumerate() {
            let Some(part) = parts.get(index) else {
                return false;
            };
            match segment {
                Segment::Static(text) if text == part => {}
                Segment::Static(_) => return false,
                Segment::Param if part.is_empty() && index + 1 == parts.len() => return false,
                Segment::Param => {}
                Segment::Wildcard => return true,
            }
        }
        parts.len() == self.segments.len()
    }

    fn target(&self, method: &str) -> Option<&Target> {
        self.methods
            .iter()
            .find(|(own, _)| own == method)
            .map(|(_, target)| target)
    }

    fn priority(&self, other: &Self) -> Ordering {
        let ranks =
            |template: &Self| -> Vec<u8> { template.segments.iter().map(Segment::rank).collect() };
        ranks(self).cmp(&ranks(other))
    }

    pub(crate) fn is_api(&self) -> bool {
        is_api_path(&self.pattern)
    }
}

/// The routes of one scope, in chi's priority order.
#[derive(Debug)]
pub(crate) struct Scope {
    templates: Vec<Template>,
}

impl Scope {
    pub(crate) fn new(mut templates: Vec<Template>) -> Self {
        templates.sort_by(Template::priority);
        Self { templates }
    }

    /// The first route matching `path` that has `method`, and what it answers as.
    pub(crate) fn find(&self, method: &str, path: &str) -> Option<(&Template, &Target)> {
        self.templates.iter().find_map(|template| {
            if template.matches(path) {
                template.target(method).map(|target| (template, target))
            } else {
                None
            }
        })
    }

    /// Whether any route matches `path`.
    pub(crate) fn knows(&self, path: &str) -> bool {
        self.templates.iter().any(|template| template.matches(path))
    }
}

/// Whether `path` is under the `/api` mount (chi mounts `/api` and `/api/*`).
pub(crate) fn is_api_path(path: &str) -> bool {
    path.strip_prefix("/api")
        .is_some_and(|rest| rest.is_empty() || rest.starts_with('/'))
}

/// A route as `METHOD path`, each `{param}` and a trailing `*` written `{}`.
pub(crate) fn key(method: &str, pattern: &str) -> String {
    let path: Vec<&str> = pattern
        .split('/')
        .map(|segment| {
            if segment == "*" || (segment.starts_with('{') && segment.ends_with('}')) {
                "{}"
            } else {
                segment
            }
        })
        .collect();
    format!("{} {}", method.to_ascii_uppercase(), path.join("/"))
}

/// The contract path `GetOrHistory` serves for the raw `path` under the wildcard.
pub(crate) fn image_operation(path: &str) -> &'static str {
    let raw = path
        .strip_prefix(IMAGE_WILDCARD.pattern.trim_end_matches('*'))
        .unwrap_or(path);
    let decoded = path_unescape(raw).unwrap_or_else(|| raw.as_bytes().to_vec());
    if decoded.ends_with(IMAGE_WILDCARD.suffix.as_bytes()) {
        IMAGE_WILDCARD.history
    } else {
        IMAGE_WILDCARD.image
    }
}

/// Go's `url.PathUnescape`: every `%XX` decoded, `None` on a malformed escape.
fn path_unescape(raw: &str) -> Option<Vec<u8>> {
    let bytes = raw.as_bytes();
    let mut decoded = Vec::with_capacity(bytes.len());
    let mut index = 0;
    while let Some(&byte) = bytes.get(index) {
        if byte == b'%' {
            let high = hex(*bytes.get(index + 1)?)?;
            let low = hex(*bytes.get(index + 2)?)?;
            decoded.push(high << 4 | low);
            index += 3;
        } else {
            decoded.push(byte);
            index += 1;
        }
    }
    Some(decoded)
}

const fn hex(digit: u8) -> Option<u8> {
    match digit {
        b'0'..=b'9' => Some(digit - b'0'),
        b'a'..=b'f' => Some(digit - b'a' + 10),
        b'A'..=b'F' => Some(digit - b'A' + 10),
        _ => None,
    }
}

/// The routes of the contract: one per path, the two image paths as [`IMAGE_WILDCARD`].
pub(crate) fn templates(spec: &Value) -> Result<Vec<Template>, LoadError> {
    let paths = spec["paths"]
        .as_object()
        .filter(|paths| !paths.is_empty())
        .ok_or_else(|| LoadError::Shape("no paths".to_owned()))?;
    let mut templates = Vec::new();
    let mut image_paths = 0;
    for (path, item) in paths {
        let methods: Vec<(String, Target)> = OPERATIONS
            .iter()
            .filter(|operation| item.get(**operation).is_some())
            .map(|operation| (operation.to_ascii_uppercase(), Target::Spec(path.clone())))
            .collect();
        if path == IMAGE_WILDCARD.image || path == IMAGE_WILDCARD.history {
            if methods.len() != 1 || methods[0].0 != "GET" {
                return Err(LoadError::Shape(format!(
                    "{path}: the image wildcard serves GET only"
                )));
            }
            image_paths += 1;
            continue;
        }
        templates.push(Template::new(path, methods));
    }
    if image_paths != 2 {
        return Err(LoadError::Shape(format!(
            "the image wildcard stands for {} and {}, and the contract lacks one",
            IMAGE_WILDCARD.image, IMAGE_WILDCARD.history
        )));
    }
    templates.push(Template::new(
        IMAGE_WILDCARD.pattern,
        vec![("GET".to_owned(), Target::Image)],
    ));
    Ok(templates)
}
