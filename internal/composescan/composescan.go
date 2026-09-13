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
	"path/filepath"
	"sort"
	"time"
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
