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
	_ "embed"
	"errors"
	"fmt"

	"gopkg.in/yaml.v3"
)

// ErrManifest is returned when the embedded classification manifest cannot be read as one. It is a
// programming error rather than an operator's: the file ships inside the binary.
var ErrManifest = errors.New("compose classification manifest")

//go:embed manifest.yaml
var manifestSource []byte

// Class is what the scanner does about one key of the pinned plugin's schema.
type Class string

const (
	// ClassAccept means the scanner reads the key: it carries an image reference or a local path.
	ClassAccept Class = "accept"
	// ClassDeny means the key's presence refuses the project.
	ClassDeny Class = "deny"
	// ClassInert means the scanner ignores the key, and ignoring it is safe.
	ClassInert Class = "inert"
)

// PinnedPlugin names the Compose plugin build the manifest classifies. "Outside the allowlist" is
// defined against this exact artifact rather than an abstract schema, because the Compose Spec
// carries no meaningful version key for a project file to be asserted against.
type PinnedPlugin struct {
	Version string `yaml:"version"`
	Image   string `yaml:"image"`
	Digest  string `yaml:"digest"`
}

// Manifest is the classification of every key of the pinned plugin's schema.
//
// It is not consulted at scan time — the scanner's own switch statements are what refuse and what
// read. The manifest exists so that a plugin bump has somewhere to be reconciled against, and the
// tests beside it are what tie the two together: every classification is checked against what the
// scanner actually does, and every key the scanner acts on must appear here.
type Manifest struct {
	Plugin   PinnedPlugin     `yaml:"plugin"`
	TopLevel map[string]Class `yaml:"topLevel"`
	Service  map[string]Class `yaml:"service"`
}

// LoadManifest parses the embedded classification manifest.
func LoadManifest() (*Manifest, error) {
	return ParseManifest(manifestSource)
}

// ParseManifest reads a classification manifest from bytes.
//
// Separate from LoadManifest so the validation below can be exercised against a manifest that
// breaks it. Testing it through the embedded file alone would only ever assert that the file we
// ship is well-formed, which says nothing about what happens to one that is not.
func ParseManifest(source []byte) (*Manifest, error) {
	var manifest Manifest

	err := yaml.Unmarshal(source, &manifest)
	if err != nil {
		return nil, fmt.Errorf("parse compose classification manifest: %w", err)
	}

	for scope, keys := range map[string]map[string]Class{
		"topLevel": manifest.TopLevel,
		"service":  manifest.Service,
	} {
		for key, class := range keys {
			switch class {
			case ClassAccept, ClassDeny, ClassInert:
			default:
				return nil, fmt.Errorf(
					"%w: %s.%s has unknown class %q",
					ErrManifest,
					scope,
					key,
					class,
				)
			}
		}
	}

	return &manifest, nil
}
