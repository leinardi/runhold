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

//! The deny set and the accepted shapes: which keys refuse the project, and which carry the
//! image and the paths it depends on. `manifest.yaml` classifies every key matched here, and a
//! test reads these `match` arms to hold the two together.

use runhold_protocol::go_text::quote;

use super::paths::reject_interpolation;
use super::yaml::{Kind, Node, Tag};
use super::{Error, Scanner, refuse};

impl Scanner<'_> {
    /// Applies the deny set and collects the paths the accepted shapes carry.
    pub(super) fn inspect_top_level(&mut self, doc: &Node, rel: &str) -> Result<(), Error> {
        if doc.kind != Kind::Mapping {
            return Err(refuse(format!(
                "config file {} is not a Compose document",
                quote(rel)
            )));
        }
        for (key, value) in pairs(doc) {
            match key {
                // Supporting include means recursively scanning files this scanner never saw,
                // each with its own path-bearing constructs. Refused rather than partially
                // followed.
                "include" => {
                    return Err(refuse(
                        "`include:` is not supported; the project's sources are not all scanned",
                    ));
                }
                // A model names an OCI artifact that `up` resolves and pulls: a second image
                // source that is neither `services.*.image` nor an image-backed mount, so a
                // refresh would move content the dispatch binding, the credential check, the
                // audit record and the postcondition all fail to account for.
                "models" => {
                    return Err(refuse(
                        "`models:` declares an image source this refresh does not account for",
                    ));
                }
                // Run-to-completion containers, each with the full container definition a service
                // has, its own `image:` included: a second image source like `models:`, and
                // containers the refresh would neither start nor verify. Refused whole, as
                // `pre_start:` is.
                "jobs" => {
                    return Err(refuse(
                        "`jobs:` declares containers this refresh does not account for",
                    ));
                }
                "services" => self.inspect_services(value)?,
                "configs" | "secrets" => self.inspect_file_backed(key, value)?,
                "networks" | "volumes" => self.inspect_declared_resources(key, value)?,
                _ => {}
            }
        }
        Ok(())
    }

    fn inspect_services(&mut self, services: &Node) -> Result<(), Error> {
        if services.kind != Kind::Mapping {
            return Err(refuse("`services:` is not a mapping"));
        }
        for (name, service) in pairs(services) {
            if service.kind != Kind::Mapping {
                return Err(refuse(format!("service {} is not a mapping", quote(name))));
            }
            // A service redeclared by an override file is one service, not two: counting it twice
            // would break the one-image-per-service invariant on the ordinary two-file project and
            // inflate every cardinality bound built on this list.
            if self.seen_services.insert(name.to_owned()) {
                self.findings.services.push(name.to_owned());
            }
            self.inspect_service(name, service)?;
        }
        Ok(())
    }

    fn inspect_service(&mut self, name: &str, service: &Node) -> Result<(), Error> {
        let quoted = quote(name);
        for (key, value) in pairs(service) {
            match key {
                "extends" => {
                    return Err(refuse(format!(
                        "service {quoted} uses `extends:`, whose source file is not scanned"
                    )));
                }
                // --no-build stops it being used; its presence still means the project's source
                // model includes a build context this scanner does not follow.
                "build" => return Err(refuse(format!("service {quoted} declares `build:`"))),
                // The service half of the same thing: it binds the service to a model artifact
                // declared at the top level, which is refused for the reason above.
                "models" => {
                    return Err(refuse(format!(
                        "service {quoted} uses `models:`, an image source this refresh does not \
                         account for"
                    )));
                }
                // A provider service is materialized by an external binary Runhold neither ships
                // nor reasons about, and it names no image for a refresh to act on.
                "provider" => {
                    return Err(refuse(format!(
                        "service {quoted} is provider-backed, which Runhold does not refresh"
                    )));
                }
                // Init containers `up` runs before the service starts. Each step may name its own
                // `image:`, a second image source like `models:`; refused whole rather than per
                // step, because even an image-less step is a container the refresh would start
                // unaccounted.
                "pre_start" => {
                    return Err(refuse(format!(
                        "service {quoted} uses `pre_start:`, whose init containers this refresh \
                         does not account for"
                    )));
                }
                "image" => {
                    if value.kind != Kind::Scalar {
                        return Err(refuse(format!("service {quoted} has a non-literal image")));
                    }
                    self.findings
                        .images
                        .insert(name.to_owned(), value.value.clone());
                }
                "env_file" => self.add_env_file(name, value)?,
                "label_file" => {
                    self.add_string_or_list(value, &format!("service {name} label_file"))?;
                }
                "volumes" => self.inspect_volumes(name, value)?,
                _ => {}
            }
        }
        Ok(())
    }

    /// Reads bind-mount sources, and refuses any mount that introduces a second image.
    ///
    /// `--pull always` refreshes every image source a service has, not just `services.*.image`.
    /// An image-backed mount would therefore pull a newer secondary image and change the mounted
    /// content, while the dispatch binding, the credential check, the audit record and the
    /// postcondition all reason about the service's single image: the change would pass every
    /// gate unnoticed, which is exactly the "only the image reference changed" claim failing.
    fn inspect_volumes(&mut self, service: &str, volumes: &Node) -> Result<(), Error> {
        if volumes.kind != Kind::Sequence {
            return Err(refuse(format!(
                "service {} has a non-list `volumes:`",
                quote(service)
            )));
        }
        for entry in &volumes.content {
            match entry.kind {
                Kind::Scalar => self.add_short_volume(service, &entry.value)?,
                Kind::Mapping => self.add_long_volume(service, entry)?,
                Kind::Sequence | Kind::Alias => {
                    return Err(refuse(format!(
                        "service {} has an unreadable volume entry",
                        quote(service)
                    )));
                }
            }
        }
        Ok(())
    }

    fn add_short_volume(&mut self, service: &str, value: &str) -> Result<(), Error> {
        let mut parts = value.split(':');
        let source = parts.next().unwrap_or_default();
        if parts.next().is_none() {
            // An anonymous volume: no source, nothing to prove.
            return Ok(());
        }
        // In short syntax a source is a bind path or a named volume, and only its shape says
        // which: a named volume cannot contain a separator, and `.`/`..`/`~` are never volume
        // names.
        self.add_maybe_path(source, &format!("service {service} volume"))
    }

    fn add_long_volume(&mut self, service: &str, entry: &Node) -> Result<(), Error> {
        let kind = field(entry, "type");
        if kind.is_some_and(|kind| kind.value == "image") {
            return Err(refuse(format!(
                "service {} mounts an image; a refresh would pull a second image nothing else \
                 accounts for",
                quote(service)
            )));
        }
        let Some(source) = field(entry, "source") else {
            return Ok(());
        };
        if source.kind != Kind::Scalar {
            return Err(refuse(format!(
                "service {} has a non-literal volume source",
                quote(service)
            )));
        }
        let what = format!("service {service} volume");
        match kind {
            // `type` is optional, and Compose infers it from the source's shape when it is
            // absent, so an absent type is inferred the same way here rather than skipped.
            // Skipping would drop a bind source from the proof, and an unproven path is the one
            // failure this scan exists to prevent.
            None => self.add_maybe_path(&source.value, &what),
            // An explicit bind names a path whatever its shape: `source: data` is a relative
            // bind, not a named volume, once the type says so.
            Some(kind) if kind.value == "bind" => self.add_literal_path(&source.value, &what),
            Some(_) => Ok(()),
        }
    }

    fn add_env_file(&mut self, service: &str, value: &Node) -> Result<(), Error> {
        let what = format!("service {service} env_file");
        match value.kind {
            Kind::Scalar => self.add_literal_path(&value.value, &what),
            Kind::Sequence => {
                for entry in &value.content {
                    self.add_env_file_entry(service, entry, &what)?;
                }
                Ok(())
            }
            Kind::Mapping | Kind::Alias => Err(refuse(format!(
                "service {} has an unreadable env_file",
                quote(service)
            ))),
        }
    }

    fn add_env_file_entry(&mut self, service: &str, entry: &Node, what: &str) -> Result<(), Error> {
        match entry.kind {
            Kind::Scalar => self.add_literal_path(&entry.value, what),
            // The {path, required} form.
            Kind::Mapping => {
                let path = field(entry, "path").filter(|path| path.kind == Kind::Scalar);
                let Some(path) = path else {
                    return Err(refuse(format!(
                        "service {} has an env_file entry with no literal path",
                        quote(service)
                    )));
                };
                // `required: false` says Compose carries on when the file is absent, so an absent
                // one must not make the project permanently unrefreshable. A present one is
                // proven like any other: where it resolves still matters.
                let Ok(required) = yaml_bool(field(entry, "required")) else {
                    return Err(refuse(format!(
                        "service {} has an env_file entry whose `required:` is not a boolean",
                        quote(service)
                    )));
                };
                if required == Some(false) {
                    self.add_optional_path(&path.value, what)
                } else {
                    self.add_literal_path(&path.value, what)
                }
            }
            Kind::Sequence | Kind::Alias => Err(refuse(format!(
                "service {} has an unreadable env_file entry",
                quote(service)
            ))),
        }
    }

    fn inspect_file_backed(&mut self, kind: &str, node: &Node) -> Result<(), Error> {
        if node.kind != Kind::Mapping {
            return Err(refuse(format!("`{kind}:` is not a mapping")));
        }
        for (name, definition) in pairs(node) {
            if definition.kind != Kind::Mapping {
                continue;
            }
            let Some(file) = field(definition, "file") else {
                continue;
            };
            if file.kind != Kind::Scalar {
                return Err(refuse(format!(
                    "{kind} {} has a non-literal file",
                    quote(name)
                )));
            }
            self.add_literal_path(&file.value, &format!("{kind} {name}"))?;
        }
        Ok(())
    }

    /// Records which of a project's declared networks and volumes are external.
    ///
    /// Only that distinction is taken from here. Everything else about a top-level `networks:`
    /// or `volumes:` entry is inert for a digest refresh: it names no local path, introduces no
    /// image, and changes nothing about what `up` recreates.
    ///
    /// A Compose-managed resource needs no entry: Compose creates it and labels it, and the label
    /// is how it is later proven to exist. An external one is never labeled, so its real name is
    /// recorded instead; absent a `name:` override, Compose uses the key itself.
    fn inspect_declared_resources(&mut self, kind: &str, node: &Node) -> Result<(), Error> {
        // `networks:` with nothing under it is legal and declares nothing.
        if node.kind != Kind::Mapping {
            return Ok(());
        }
        for (key, body) in pairs(node) {
            // `front:` with an empty body is a Compose-managed resource, the common case.
            if body.kind != Kind::Mapping {
                continue;
            }
            let Some(name) = external_declaration(kind, key, body)? else {
                continue;
            };
            let declared = if kind == "networks" {
                &mut self.findings.external_networks
            } else {
                &mut self.findings.external_volumes
            };
            declared.insert(key.to_owned(), name);
        }
        Ok(())
    }

    fn add_string_or_list(&mut self, node: &Node, what: &str) -> Result<(), Error> {
        match node.kind {
            Kind::Scalar => self.add_literal_path(&node.value, what),
            Kind::Sequence => {
                for entry in &node.content {
                    if entry.kind != Kind::Scalar {
                        return Err(refuse(format!("{what} has a non-literal entry")));
                    }
                    self.add_literal_path(&entry.value, what)?;
                }
                Ok(())
            }
            Kind::Mapping | Kind::Alias => {
                Err(refuse(format!("{what} is neither a string nor a list")))
            }
        }
    }
}

/// Reads a YAML boolean: `Ok(None)` for an absent key (a third answer, distinct from true and
/// false, left to the caller), `Err(())` for a node that is not a boolean.
///
/// The written spelling is not the value. yaml.v3 resolves `true`, `True` and `TRUE` all to
/// `!!bool` while keeping whichever was written, and compose-go decodes the same file with the
/// same library, so comparing the raw text against "true" would agree with Compose for one
/// spelling of three. Where that mattered most, an `external: True` network would have been read
/// as Compose-managed, and the refresh's existence gate would then have demanded a Compose label
/// on a resource Compose never creates or labels, refusing the project permanently and
/// untruthfully. An explicit `!!bool` takes whatever Go's `strconv.ParseBool` reads (`1`, `t`).
fn yaml_bool(node: Option<&Node>) -> Result<Option<bool>, ()> {
    let Some(node) = node else {
        return Ok(None);
    };
    if node.kind != Kind::Scalar || node.tag != Tag::Bool {
        return Err(());
    }
    runhold_protocol::go_text::parse_bool(&node.value)
        .map(Some)
        .map_err(|_| ())
}

/// Reads one declared resource's `external:` and `name:` fields: `Some(name)` for an external
/// resource.
///
/// `external:` must be a plain boolean. Compose v2 removed the legacy `external: {name: …}`
/// mapping and errors on it, so accepting it here would mean this scanner understood a project
/// the CLI does not; and an interpolated name is one nothing can resolve without rendering the
/// project, which is the one thing this scanner will not do.
fn external_declaration(kind: &str, key: &str, body: &Node) -> Result<Option<String>, Error> {
    let Ok(declared) = yaml_bool(field(body, "external")) else {
        return Err(refuse(format!(
            "{kind} {} declares `external:` in a form Compose v2 does not accept",
            quote(key)
        )));
    };
    if declared != Some(true) {
        return Ok(None);
    }
    let mut name = key.to_owned();
    if let Some(over) = field(body, "name") {
        if over.kind != Kind::Scalar {
            return Err(refuse(format!(
                "external {kind} {} has a non-literal name",
                quote(key)
            )));
        }
        reject_interpolation(&over.value, &format!("external {kind} {key} name"))?;
        over.value.clone_into(&mut name);
    }
    if name.is_empty() {
        return Err(refuse(format!(
            "external {kind} {} names nothing",
            quote(key)
        )));
    }
    Ok(Some(name))
}

/// A mapping's entries in document order. Order matters wherever a refusal can come from more
/// than one key: the reason an operator is shown should be the first offending key in their
/// file, not whichever one a map iteration happened to reach first.
fn pairs(node: &Node) -> impl Iterator<Item = (&str, &Node)> {
    node.content
        .as_chunks::<2>()
        .0
        .iter()
        .map(|[key, value]| (key.value.as_str(), value))
}

/// One key of a mapping by name. Duplicate keys were already refused, so the first is the only.
fn field<'node>(node: &'node Node, key: &str) -> Option<&'node Node> {
    pairs(node).find_map(|(name, value)| (name == key).then_some(value))
}
