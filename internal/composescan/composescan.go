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

// Package composescan reads a Compose project's own files to answer one question: which local
// paths does this project depend on, and is it a shape Runhold can refresh at all.
//
// It exists because the Compose CLI cannot answer it. `--hash`, `--services`, `--networks` and
// `--volumes` say nothing about `include:`, `extends.file`, per-service `env_file`, file-backed
// `configs:`/`secrets:`, or bind-mount sources — so a refresh that trusted the CLI alone would be
// reading one set of files while the daemon read another.
//
// Everything here is bounded and fail-closed. The input is an operator's file, but it is also a
// file a compromised or merely careless repository can shape, so every limit below refuses rather
// than truncates: a scan that gave up halfway would report fewer paths than the project has, and a
// missing path is exactly the one nobody proves the agent and the daemon agree on.
//
// It never renders the project. Files are read un-interpolated, so no environment value is ever
// resolved, and no file's contents are logged — only the paths derived from them.
package composescan

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Limits bound the whole scan. Every one of them refuses on breach; none truncates.
type Limits struct {
	MaxFiles          int
	MaxBytesPerFile   int64
	MaxBytesAggregate int64
	MaxDepth          int
	MaxNodesPerFile   int
	MaxNodesAggregate int
	Deadline          time.Duration
	MaxPaths          int
	MaxPathBytes      int
}

// DefaultLimits are the values the milestone fixes. They are deliberately small: a Compose project
// that exceeds any of them is not a project this scanner can reason about within a bound, and
// "refuse with a reason" is the honest answer to that.
func DefaultLimits() Limits {
	return Limits{
		MaxFiles:          16,
		MaxBytesPerFile:   1 << 20,
		MaxBytesAggregate: 4 << 20,
		MaxDepth:          32,
		MaxNodesPerFile:   20_000,
		MaxNodesAggregate: 100_000,
		Deadline:          2 * time.Second,
		MaxPaths:          256,
		MaxPathBytes:      4096,
	}
}

// Project is what the agent's configuration says about one Compose project.
type Project struct {
	// WorkingDir is absolute; every other path here is relative to it.
	WorkingDir  string
	ConfigFiles []string
	EnvFiles    []string
}

// Result is what a project's own files say about it.
type Result struct {
	// Paths are every local path the project depends on, absolute and canonical, sorted. The
	// configured config and env files are included: they are paths the daemon reads too.
	Paths []string
	// Services are the service names seen, sorted. Used by the contract test that asserts each
	// resolves to exactly one image.
	Services []string
	// Images maps a service to the single image reference it names. A service that named more than
	// one image source would have been refused, so this is one entry per service or none.
	Images map[string]string
	// ExternalNetworks and ExternalVolumes map a declared model key to the real Docker name the
	// project expects to find, for resources declared `external: true`.
	//
	// They exist because Compose treats these differently in the one way that matters downstream:
	// it does not create them and does not stamp its own labels on them, so nothing may prove one
	// exists by looking for a Compose label. The name is the identity, which is exactly what
	// Compose itself matches on — and an external resource that is absent makes `up` fail rather
	// than making it create anything.
	ExternalNetworks map[string]string
	ExternalVolumes  map[string]string
}

// ErrRefused is the class of every refusal: the project is a shape this scanner does not support,
// or breaches a limit. It is never "scan failed, try again" — the answer will not change.
var ErrRefused = errors.New("compose project refused")

// errEmptyDocument says a config file parsed to nothing at all, which is a legitimate (if odd)
// Compose file rather than a refusal — it simply contributes no services and no paths.
var errEmptyDocument = errors.New("empty compose document")

func refuse(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrRefused, fmt.Sprintf(format, args...))
}

// Scan reads the project's configured files and returns the paths it depends on.
//
// A refusal is a decision, not a failure: the caller reports it as the reason Compose refresh is
// unavailable for that project, and refresh stays unavailable until the project changes.
func Scan(ctx context.Context, project Project, limits Limits) (*Result, error) {
	if !filepath.IsAbs(project.WorkingDir) {
		return nil, refuse("working_dir %q is not absolute", project.WorkingDir)
	}

	if len(project.ConfigFiles) == 0 {
		return nil, refuse("the project names no config files")
	}

	if len(project.ConfigFiles) > limits.MaxFiles {
		return nil, refuse("%d config files exceeds the limit of %d",
			len(project.ConfigFiles), limits.MaxFiles)
	}

	parent := ctx

	ctx, cancel := context.WithTimeout(ctx, limits.Deadline)
	defer cancel()

	scan := &scanner{
		project: project,
		limits:  limits,
		parent:  parent,
		result: &Result{
			Images:           map[string]string{},
			ExternalNetworks: map[string]string{},
			ExternalVolumes:  map[string]string{},
		},
		seen:         map[string]bool{},
		seenServices: map[string]bool{},
	}

	// The configured files themselves are paths the daemon reads, so they are proven like any
	// other. env_files are configuration, not discovery: they are added before scanning so a
	// project whose files list is already at the path limit fails on the limit, not silently.
	for _, rel := range append(append([]string{}, project.ConfigFiles...), project.EnvFiles...) {
		err := scan.addPath(rel, fmt.Sprintf("configured file %q", rel))
		if err != nil {
			return nil, err
		}
	}

	for _, rel := range project.ConfigFiles {
		err := scan.scanFile(ctx, rel)
		if err != nil {
			return nil, err
		}
	}

	// Every accepted service must resolve to exactly one image, and that is a property of the
	// merged project rather than of any one file: an override file routinely redeclares a service
	// to change its environment and names no image, which is not the same as the project naming
	// none. `image` is the only key that produces one — `build`, `extends` and `provider` are
	// refused — so a service still without one here is a service whose image nothing downstream
	// could name, bind a dispatch to, or verify afterwards. Where two files both name one, the
	// later file wins, which is Compose's own override order.
	for _, name := range scan.result.Services {
		if _, ok := scan.result.Images[name]; !ok {
			return nil, refuse("service %q names no image", name)
		}
	}

	sort.Strings(scan.result.Paths)
	sort.Strings(scan.result.Services)

	return scan.result, nil
}

type scanner struct {
	project Project
	limits  Limits
	// parent is the caller's context, kept apart from the deadline-bearing one so that a caller
	// going away — an agent shutting down — is reported as the transient thing it is rather than as
	// a refusal, which this package documents as permanent.
	parent context.Context //nolint:containedctx // separating the two is the point
	result *Result
	seen   map[string]bool
	// seenServices dedupes names across config files, since a service redeclared by an override is
	// one service.
	seenServices map[string]bool
	totalBytes   int64
	totalNodes   int
	// fileNodes is reset per file: the per-file and aggregate node limits are separate bounds, and
	// a single file at the aggregate limit is a different problem from sixteen that add up to it.
	fileNodes int
	// fileRel is the file currently being walked, so a structural refusal can name it.
	fileRel string
}

// checkContext separates the two ways a scan can run out of context.
//
// The derived deadline is a property of the project — it is too big to reason about within a bound
// — and refusing it is a decision that will not change. The caller's own context going away is not
// about the project at all, and reporting it as a refusal would have the caller record a shutdown
// as the project's permanent reason for being unrefreshable.
func (s *scanner) checkContext(ctx context.Context) error {
	err := s.parent.Err()
	if err != nil {
		return fmt.Errorf("compose scan interrupted: %w", err)
	}

	if ctx.Err() != nil {
		return refuse("scan deadline exceeded after %s", s.limits.Deadline)
	}

	return nil
}

func (s *scanner) scanFile(ctx context.Context, rel string) error {
	abs, err := s.resolve(rel)
	if err != nil {
		return err
	}

	doc, err := s.readDocument(ctx, abs, rel)
	if errors.Is(err, errEmptyDocument) {
		return nil
	}

	if err != nil {
		return err
	}

	s.fileNodes = 0
	s.fileRel = rel

	err = s.walk(ctx, doc, 0)
	if err != nil {
		return err
	}

	return s.inspectTopLevel(doc, rel)
}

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

// addMaybePath handles a value whose own shape decides whether it is a path at all — a volume
// source, which is either a bind path or the name of a named volume. A named volume is not a path
// and there is nothing to prove about it.
func (s *scanner) addMaybePath(raw, what string) error {
	err := rejectInterpolation(raw, what)
	if err != nil {
		return err
	}

	if !isLocalPath(raw) {
		return nil
	}

	return s.addPath(raw, what)
}

// addLiteralPath handles a value that is a path by definition — an env_file, a label_file, a
// file-backed config or secret, an explicitly bind-typed volume source. `.env` names a path even
// though its shape looks like a bare word, so no shape test is applied here.
func (s *scanner) addLiteralPath(raw, what string) error {
	err := rejectInterpolation(raw, what)
	if err != nil {
		return err
	}

	return s.addPath(raw, what)
}

func rejectInterpolation(raw, what string) error {
	if strings.Contains(raw, "$") {
		// Interpolation is not resolved here — resolving it would mean rendering the project, and
		// a path this scanner cannot read literally is a path it cannot prove.
		return refuse("%s is interpolated (%q), which this scanner does not resolve", what, raw)
	}

	return nil
}

// addOptionalPath handles a path Compose is explicitly told it may not find. Absent, there is
// nothing to prove — nothing reads it. Present, it is proven exactly like a required one.
func (s *scanner) addOptionalPath(raw, what string) error {
	err := rejectInterpolation(raw, what)
	if err != nil {
		return err
	}

	root, err := filepath.EvalSymlinks(s.project.WorkingDir)
	if err != nil {
		return refuse("working_dir %q cannot be resolved: %v", s.project.WorkingDir, err)
	}

	if !filepath.IsAbs(raw) && !strings.HasPrefix(raw, "~") {
		_, statErr := os.Lstat(filepath.Join(root, raw))
		if errors.Is(statErr, os.ErrNotExist) {
			return nil
		}
	}

	return s.addPath(raw, what)
}

func (s *scanner) addPath(raw, what string) error {
	if len(raw) > s.limits.MaxPathBytes {
		return refuse("%s exceeds the %d byte path limit", what, s.limits.MaxPathBytes)
	}

	if filepath.IsAbs(raw) {
		return refuse("%s is absolute (%q); every project path must resolve beneath working_dir",
			what, raw)
	}

	// `~` is expanded against the invoking user's home directory, which is a property of whoever
	// runs Compose rather than of the project — the agent and the operator need not share one.
	if strings.HasPrefix(raw, "~") {
		return refuse(
			"%s is home-relative (%q); every project path must resolve beneath working_dir",
			what,
			raw,
		)
	}

	abs, err := s.resolve(raw)
	if err != nil {
		return err
	}

	if s.seen[abs] {
		return nil
	}

	if len(s.result.Paths) >= s.limits.MaxPaths {
		return refuse("the project references more than %d paths", s.limits.MaxPaths)
	}

	s.seen[abs] = true
	s.result.Paths = append(s.result.Paths, abs)

	return nil
}

// resolve canonicalizes a project-relative path and proves it still lands beneath working_dir.
//
// Symlinks are resolved first, because `..` and a symlink escape a relative path equally well — and
// a path that resolves outside the project root is a path the agent and the daemon may not agree
// about, which is the whole thing this scan exists to prevent.
func (s *scanner) resolve(rel string) (string, error) {
	root, err := filepath.EvalSymlinks(s.project.WorkingDir)
	if err != nil {
		return "", refuse("working_dir %q cannot be resolved: %v", s.project.WorkingDir, err)
	}

	joined := filepath.Join(root, rel)

	resolved, err := filepath.EvalSymlinks(joined)
	if err != nil {
		// A path that does not exist cannot be proven; a project that names one is not refreshable.
		return "", refuse("%q cannot be resolved: %v", rel, err)
	}

	inside, err := filepath.Rel(root, resolved)
	if err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
		return "", refuse("%q resolves to %q, outside working_dir", rel, resolved)
	}

	return resolved, nil
}

// isLocalPath reports whether a Compose value denotes a path on this machine rather than a named
// volume or another Docker object.
//
// The test is Compose's own: a named volume is a bare word with no separator in it, so anything
// carrying one — or spelled `.`, `..`, or `~…` — is a path.
func isLocalPath(value string) bool {
	return value == "." || value == ".." ||
		strings.HasPrefix(value, "~") ||
		strings.Contains(value, "/")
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
