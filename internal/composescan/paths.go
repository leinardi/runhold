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
	"errors"
	"os"
	"path/filepath"
	"strings"
)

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
