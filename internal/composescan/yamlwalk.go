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

package composescan

import (
	"context"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

func (s *scanner) readDocument(ctx context.Context, abs, rel string) (*yaml.Node, error) {
	err := s.checkContext(ctx)
	if err != nil {
		return nil, err
	}

	file, err := os.Open(abs)
	if err != nil {
		return nil, refuse("config file %q cannot be read: %v", rel, err)
	}

	defer func() { _ = file.Close() }()

	// One byte over the limit is read on purpose: it is how a file *at* the limit is told apart
	// from one that was truncated to it.
	data, err := io.ReadAll(io.LimitReader(file, s.limits.MaxBytesPerFile+1))
	if err != nil {
		return nil, refuse("config file %q cannot be read: %v", rel, err)
	}

	if int64(len(data)) > s.limits.MaxBytesPerFile {
		return nil, refuse(
			"config file %q exceeds the %d byte limit",
			rel,
			s.limits.MaxBytesPerFile,
		)
	}

	s.totalBytes += int64(len(data))
	if s.totalBytes > s.limits.MaxBytesAggregate {
		return nil, refuse("the project's config files exceed the %d byte aggregate limit",
			s.limits.MaxBytesAggregate)
	}

	var doc yaml.Node

	err = yaml.Unmarshal(data, &doc)
	if err != nil {
		return nil, refuse("config file %q is not valid YAML: %v", rel, err)
	}

	if len(doc.Content) == 0 {
		return nil, errEmptyDocument
	}

	return doc.Content[0], nil
}

// walk enforces the structural limits and the outright rejections.
//
// Anchors, aliases and merge keys are refused anywhere in the document rather than in path
// positions only: an alias can carry a path into a position this scanner does not inspect, and
// partial rejection cannot bound how much an alias expands to.
func (s *scanner) walk(ctx context.Context, node *yaml.Node, depth int) error {
	err := s.checkContext(ctx)
	if err != nil {
		return err
	}

	if depth > s.limits.MaxDepth {
		return refuse(
			"YAML nesting in %q exceeds the depth limit of %d",
			s.fileRel,
			s.limits.MaxDepth,
		)
	}

	s.fileNodes++
	if s.fileNodes > s.limits.MaxNodesPerFile {
		return refuse(
			"config file %q exceeds the %d node limit",
			s.fileRel,
			s.limits.MaxNodesPerFile,
		)
	}

	s.totalNodes++
	if s.totalNodes > s.limits.MaxNodesAggregate {
		return refuse("the project's config files exceed the %d node aggregate limit",
			s.limits.MaxNodesAggregate)
	}

	if node.Anchor != "" {
		return refuse("YAML anchors are not supported (&%s)", node.Anchor)
	}

	if node.Kind == yaml.AliasNode {
		return refuse("YAML aliases are not supported")
	}

	if node.Kind == yaml.MappingNode {
		err := checkMapping(node)
		if err != nil {
			return err
		}
	}

	for _, child := range node.Content {
		err := s.walk(ctx, child, depth+1)
		if err != nil {
			return err
		}
	}

	return nil
}

// checkMapping rejects a merge key or a repeated key. Both make the effective value ambiguous, and
// a scanner that guessed which one wins would be guessing about the file the daemon will read.
func checkMapping(node *yaml.Node) error {
	keys := make(map[string]bool, len(node.Content)/2)

	for idx := 0; idx+1 < len(node.Content); idx += 2 {
		key := node.Content[idx]

		if key.Tag == "!!merge" || key.Value == "<<" {
			return refuse("YAML merge keys are not supported")
		}

		if keys[key.Value] {
			return refuse("duplicate mapping key %q", key.Value)
		}

		keys[key.Value] = true
	}

	return nil
}

// inspectTopLevel applies the deny set and collects the paths the accepted shapes carry.
func (s *scanner) inspectTopLevel(doc *yaml.Node, rel string) error {
	if doc.Kind != yaml.MappingNode {
		return refuse("config file %q is not a Compose document", rel)
	}

	for _, entry := range mappingPairs(doc) {
		switch entry.key {
		case "include":
			// Supporting include means recursively scanning files this scanner never saw, each
			// with its own path-bearing constructs. Refused rather than partially followed.
			return refuse("`include:` is not supported; the project's sources are not all scanned")
		case "models":
			// A model names an OCI artifact that `up` resolves and pulls. It is a second image
			// source that is neither `services.*.image` nor an image-backed mount, so a refresh
			// would move content that the dispatch binding, the credential check, the audit record
			// and the postcondition all fail to account for.
			return refuse("`models:` declares an image source this refresh does not account for")
		case "jobs":
			// Run-to-completion containers, each with the full container definition a service has,
			// its own `image:` included: a second image source like `models:`, and containers the
			// refresh would neither start nor verify. Refused whole, as `pre_start:` is.
			return refuse("`jobs:` declares containers this refresh does not account for")
		case "services":
			err := s.inspectServices(entry.value)
			if err != nil {
				return err
			}
		case "configs", "secrets":
			err := s.inspectFileBacked(entry.key, entry.value)
			if err != nil {
				return err
			}
		case "networks", "volumes":
			err := s.inspectDeclaredResources(entry.key, entry.value)
			if err != nil {
				return err
			}
		}
	}

	return nil
}

func (s *scanner) inspectServices(services *yaml.Node) error {
	if services.Kind != yaml.MappingNode {
		return refuse("`services:` is not a mapping")
	}

	for _, entry := range mappingPairs(services) {
		name, service := entry.key, entry.value

		if service.Kind != yaml.MappingNode {
			return refuse("service %q is not a mapping", name)
		}

		// A service redeclared by an override file is one service, not two: counting it twice would
		// break the one-image-per-service invariant on the ordinary two-file project and inflate
		// every cardinality bound built on this list.
		if !s.seenServices[name] {
			s.seenServices[name] = true
			s.result.Services = append(s.result.Services, name)
		}

		err := s.inspectService(name, service)
		if err != nil {
			return err
		}
	}

	return nil
}

func (s *scanner) inspectService(name string, service *yaml.Node) error {
	for _, entry := range mappingPairs(service) {
		value := entry.value

		switch entry.key {
		case "extends":
			return refuse("service %q uses `extends:`, whose source file is not scanned", name)
		case "build":
			// --no-build stops it being used; its presence still means the project's source model
			// includes a build context this scanner does not follow.
			return refuse("service %q declares `build:`", name)
		case "models":
			// The service half of the same thing: it binds the service to a model artifact declared
			// at the top level, which is refused for the reason above.
			return refuse(
				"service %q uses `models:`, an image source this refresh does not account for",
				name,
			)
		case "provider":
			// A provider service is materialized by an external binary Runhold neither ships nor
			// reasons about, and it names no image for a refresh to act on.
			return refuse("service %q is provider-backed, which Runhold does not refresh", name)
		case "pre_start":
			// Init containers `up` runs before the service starts. Each step may name its own
			// `image:`, a second image source like `models:`; refused whole rather than per step,
			// because even an image-less step is a container the refresh would start unaccounted.
			return refuse(
				"service %q uses `pre_start:`, whose init containers this refresh does not account for",
				name,
			)
		case "image":
			if value.Kind != yaml.ScalarNode {
				return refuse("service %q has a non-literal image", name)
			}

			s.result.Images[name] = value.Value
		case "env_file":
			err := s.addEnvFile(name, value)
			if err != nil {
				return err
			}
		case "label_file":
			err := s.addStringOrList(value, "service "+name+" label_file")
			if err != nil {
				return err
			}
		case "volumes":
			err := s.inspectVolumes(name, value)
			if err != nil {
				return err
			}
		}
	}

	return nil
}

// inspectVolumes reads bind-mount sources, and refuses any mount that introduces a second image.
//
// `--pull always` refreshes every image source a service has, not just `services.*.image`. An
// image-backed mount would therefore pull a newer secondary image and change the mounted content,
// while the dispatch binding, the credential check, the audit record and the postcondition all
// reason about the service's single image — the change would pass every gate unnoticed, which is
// exactly the "only the image reference changed" claim failing.
func (s *scanner) inspectVolumes(service string, volumes *yaml.Node) error {
	if volumes.Kind != yaml.SequenceNode {
		return refuse("service %q has a non-list `volumes:`", service)
	}

	for _, entry := range volumes.Content {
		switch entry.Kind {
		case yaml.ScalarNode:
			err := s.addShortVolume(service, entry.Value)
			if err != nil {
				return err
			}
		case yaml.MappingNode:
			err := s.addLongVolume(service, entry)
			if err != nil {
				return err
			}
		case yaml.DocumentNode, yaml.SequenceNode, yaml.AliasNode:
			return refuse("service %q has an unreadable volume entry", service)
		default:
			return refuse("service %q has an empty volume entry", service)
		}
	}

	return nil
}

func (s *scanner) addShortVolume(service, value string) error {
	parts := strings.Split(value, ":")
	if len(parts) < 2 {
		// An anonymous volume: no source, nothing to prove.
		return nil
	}

	// In short syntax a source is a bind path or a named volume, and only its shape says which —
	// a named volume cannot contain a separator, and `.`/`..`/`~` are never volume names.
	return s.addMaybePath(parts[0], "service "+service+" volume")
}

func (s *scanner) addLongVolume(service string, entry *yaml.Node) error {
	fields := mappingEntries(entry)

	kind := fields["type"]
	if kind != nil && kind.Value == "image" {
		return refuse(
			"service %q mounts an image; a refresh would pull a second image nothing else accounts for",
			service,
		)
	}

	source := fields["source"]
	if source == nil {
		return nil
	}

	if source.Kind != yaml.ScalarNode {
		return refuse("service %q has a non-literal volume source", service)
	}

	// `type` is optional, and Compose infers it from the source's shape when it is absent — so an
	// absent type is inferred the same way here rather than skipped. Skipping would drop a bind
	// source from the proof, and an unproven path is the one failure this scan exists to prevent.
	if kind == nil {
		return s.addMaybePath(source.Value, "service "+service+" volume")
	}

	if kind.Value != "bind" {
		return nil
	}

	// An explicit bind names a path whatever its shape: `source: data` is a relative bind, not a
	// named volume, once the type says so.
	return s.addLiteralPath(source.Value, "service "+service+" volume")
}

func (s *scanner) addEnvFile(service string, value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		return s.addLiteralPath(value.Value, "service "+service+" env_file")
	case yaml.SequenceNode:
		for _, entry := range value.Content {
			err := s.addEnvFileEntry(service, entry)
			if err != nil {
				return err
			}
		}

		return nil
	case yaml.DocumentNode, yaml.MappingNode, yaml.AliasNode:
		return refuse("service %q has an unreadable env_file", service)
	default:
		return refuse("service %q has an empty env_file", service)
	}
}

func (s *scanner) addEnvFileEntry(service string, entry *yaml.Node) error {
	switch entry.Kind {
	case yaml.ScalarNode:
		return s.addLiteralPath(entry.Value, "service "+service+" env_file")
	case yaml.MappingNode:
		// The {path, required} form.
		fields := mappingEntries(entry)

		path := fields["path"]
		if path == nil || path.Kind != yaml.ScalarNode {
			return refuse("service %q has an env_file entry with no literal path", service)
		}

		// `required: false` says Compose carries on when the file is absent, so an absent one must
		// not make the project permanently unrefreshable. A present one is proven like any other —
		// where it resolves still matters.
		add := s.addLiteralPath

		required, boolErr := yamlBool(fields["required"])
		if boolErr != nil {
			return refuse("service %q has an env_file entry whose `required:` is not a boolean",
				service)
		}

		if required != nil && !*required {
			add = s.addOptionalPath
		}

		return add(path.Value, "service "+service+" env_file")
	case yaml.DocumentNode, yaml.SequenceNode, yaml.AliasNode:
		return refuse("service %q has an unreadable env_file entry", service)
	default:
		return refuse("service %q has an empty env_file entry", service)
	}
}

func (s *scanner) inspectFileBacked(kind string, node *yaml.Node) error {
	if node.Kind != yaml.MappingNode {
		return refuse("`%s:` is not a mapping", kind)
	}

	for _, entry := range mappingPairs(node) {
		name, def := entry.key, entry.value

		if def.Kind != yaml.MappingNode {
			continue
		}

		file := mappingEntries(def)["file"]
		if file == nil {
			continue
		}

		if file.Kind != yaml.ScalarNode {
			return refuse("%s %q has a non-literal file", kind, name)
		}

		err := s.addLiteralPath(file.Value, kind+" "+name)
		if err != nil {
			return err
		}
	}

	return nil
}

// inspectDeclaredResources records which of a project's declared networks and volumes are external.
//
// Only that distinction is taken from here. Everything else about a top-level `networks:` or
// `volumes:` entry is inert for a digest refresh: it names no local path, introduces no image, and
// changes nothing about what `up` recreates.
//
// A Compose-managed resource needs no entry — Compose creates it and labels it, and the label is
// how it is later proven to exist. An external one is never labeled, so its real name is recorded
// instead; absent a `name:` override, Compose uses the key itself.
func (s *scanner) inspectDeclaredResources(kind string, node *yaml.Node) error {
	// `networks:` with nothing under it is legal and declares nothing.
	if node.Kind != yaml.MappingNode {
		return nil
	}

	for _, entry := range mappingPairs(node) {
		key, body := entry.key, entry.value

		// `front:` with an empty body is a Compose-managed resource, which is the common case.
		if body.Kind != yaml.MappingNode {
			continue
		}

		external, name, err := externalDeclaration(kind, key, body)
		if err != nil {
			return err
		}

		if !external {
			continue
		}

		if kind == "networks" {
			s.result.ExternalNetworks[key] = name
		} else {
			s.result.ExternalVolumes[key] = name
		}
	}

	return nil
}

// yamlBool reads a YAML boolean, or reports that the node is not one.
//
// The written spelling is not the value. yaml.v3 resolves `true`, `True` and `TRUE` all to `!!bool`
// while keeping whichever was written in Node.Value, and compose-go decodes the same file with the
// same library — so comparing the raw text against "true" would agree with Compose for one spelling
// of three. Where that mattered most, an `external: True` network would have been read as
// Compose-managed, and the refresh's existence gate would then have demanded a Compose label on a
// resource Compose never creates or labels, refusing the project permanently and untruthfully.
//
// A nil node means the key is absent, which is not the same as false and is left to the caller.
func yamlBool(node *yaml.Node) (*bool, error) {
	if node == nil {
		return nil, nil //nolint:nilnil // absent is a third answer, distinct from true and false
	}

	if node.Kind != yaml.ScalarNode || node.Tag != "!!bool" {
		return nil, errNotBoolean
	}

	value, err := strconv.ParseBool(node.Value)
	if err != nil {
		return nil, errNotBoolean
	}

	return &value, nil
}

// errNotBoolean is internal: every caller turns it into its own refusal, naming the key it read.
var errNotBoolean = errors.New("not a YAML boolean")

// externalDeclaration reads one declared resource's `external:` and `name:` fields.
//
// `external:` must be a plain boolean. Compose v2 removed the legacy `external: {name: …}` mapping
// and errors on it, so accepting it here would mean this scanner understood a project the CLI does
// not — and an interpolated name is one nothing can resolve without rendering the project, which is
// the one thing this scanner will not do.
func externalDeclaration(
	kind, key string,
	body *yaml.Node,
) (external bool, name string, err error) {
	fields := mappingEntries(body)

	declared, boolErr := yamlBool(fields["external"])
	if boolErr != nil {
		return false, "", refuse("%s %q declares `external:` in a form Compose v2 does not accept",
			kind, key)
	}

	if declared == nil || !*declared {
		return false, "", nil
	}

	name = key

	override := fields["name"]
	if override != nil {
		if override.Kind != yaml.ScalarNode {
			return false, "", refuse("external %s %q has a non-literal name", kind, key)
		}

		nameErr := rejectInterpolation(override.Value, "external "+kind+" "+key+" name")
		if nameErr != nil {
			return false, "", nameErr
		}

		name = override.Value
	}

	if name == "" {
		return false, "", refuse("external %s %q names nothing", kind, key)
	}

	return true, name, nil
}

func (s *scanner) addStringOrList(node *yaml.Node, what string) error {
	switch node.Kind {
	case yaml.ScalarNode:
		return s.addLiteralPath(node.Value, what)
	case yaml.SequenceNode:
		for _, entry := range node.Content {
			if entry.Kind != yaml.ScalarNode {
				return refuse("%s has a non-literal entry", what)
			}

			err := s.addLiteralPath(entry.Value, what)
			if err != nil {
				return err
			}
		}

		return nil
	case yaml.DocumentNode, yaml.MappingNode, yaml.AliasNode:
		return refuse("%s is neither a string nor a list", what)
	default:
		return refuse("%s is empty", what)
	}
}

type mapEntry struct {
	key   string
	value *yaml.Node
}

// mappingPairs reads a YAML mapping in document order. Order matters wherever a refusal can come
// from more than one key: the reason an operator is shown should be the first offending key in
// their file, not whichever one a map iteration happened to reach first.
func mappingPairs(node *yaml.Node) []mapEntry {
	entries := make([]mapEntry, 0, len(node.Content)/2)

	for idx := 0; idx+1 < len(node.Content); idx += 2 {
		entries = append(
			entries,
			mapEntry{key: node.Content[idx].Value, value: node.Content[idx+1]},
		)
	}

	return entries
}

// mappingEntries reads a YAML mapping into a keyed lookup, for the places that need one key by
// name rather than every key in order. Duplicate keys were already refused, so a later key cannot
// silently replace an earlier one here.
func mappingEntries(node *yaml.Node) map[string]*yaml.Node {
	entries := make(map[string]*yaml.Node, len(node.Content)/2)

	for idx := 0; idx+1 < len(node.Content); idx += 2 {
		entries[node.Content[idx].Value] = node.Content[idx+1]
	}

	return entries
}
