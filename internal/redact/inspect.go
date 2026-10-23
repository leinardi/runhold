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

package redact

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// Marker is what a redacted value is replaced with. A fixed string, never a hash: a hash of a short
// secret is a dictionary away from the secret, and two values that hash alike would tell a reader
// they are the same secret.
const Marker = "[redacted]"

// logOptionAllowlist is the log-driver options whose values are known to be settings rather than
// secrets. Everything else is redacted, so an option of a driver nobody listed here — a Splunk or
// Loki token, a URL carrying credentials — is hidden by default rather than shown until someone
// notices it.
var logOptionAllowlist = map[string]bool{
	"max-size":        true,
	"max-file":        true,
	"compress":        true,
	"mode":            true,
	"max-buffer-size": true,
	"tag":             true,
	"labels":          true,
	"labels-regex":    true,
	"env":             true,
	"env-regex":       true,
}

// InspectEnv redacts what a Docker inspect document must never carry out of the controller: the
// value of every environment variable, and every log-driver option that is not known to be safe.
//
// It walks the document as a generic tree, so every place the daemon puts them is covered without
// naming each one: a container's Config.Env and HostConfig.LogConfig.Config, and a service's
// TaskTemplate.ContainerSpec.Env and TaskTemplate.LogDriver.Options, in its Spec and PreviousSpec
// alike. An Env entry keeps its name, so an operator can still see which variables are set; an
// option keeps its key, for the same reason. Numbers keep their exact spelling.
//
// A document that does not parse is an error, never passed through: the caller has nothing it can
// safely send.
func InspectEnv(document []byte) ([]byte, error) {
	return rewriteDocument(document, redactTree)
}

// ConfigData replaces a Swarm config's payload, Spec.Data, with Marker. A config is where an
// operator puts a file a service reads, and that file is often a credential: Inspect shows the
// config's metadata, and the docker CLI stays the way to read its content. The rest of the
// document is kept as the daemon wrote it.
//
// A document that does not parse is an error, never passed through, as for InspectEnv.
func ConfigData(document []byte) ([]byte, error) {
	return rewriteDocument(document, func(tree any) {
		root, isObject := tree.(map[string]any)
		if !isObject {
			return
		}

		spec, hasSpec := root["Spec"].(map[string]any)
		if !hasSpec {
			return
		}

		if _, hasData := spec["Data"]; hasData {
			spec["Data"] = Marker
		}
	})
}

// rewriteDocument decodes document, lets rewrite change the tree in place and encodes it again.
func rewriteDocument(document []byte, rewrite func(tree any)) ([]byte, error) {
	decoder := json.NewDecoder(bytes.NewReader(document))
	decoder.UseNumber()

	var tree any

	err := decoder.Decode(&tree)
	if err != nil {
		return nil, fmt.Errorf("decode inspect document: %w", err)
	}

	rewrite(tree)

	var out bytes.Buffer

	encoder := json.NewEncoder(&out)
	// The document is served as JSON, never embedded in HTML, so "<" and "&" stay as they are.
	encoder.SetEscapeHTML(false)

	err = encoder.Encode(tree)
	if err != nil {
		return nil, fmt.Errorf("encode inspect document: %w", err)
	}

	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

func redactTree(node any) {
	switch value := node.(type) {
	case map[string]any:
		for key, child := range value {
			switch key {
			case "Env":
				redactEnv(child)
			case "LogConfig":
				redactLogOptions(child, "Config")
			case "LogDriver":
				redactLogOptions(child, "Options")
			}

			redactTree(child)
		}
	case []any:
		for _, child := range value {
			redactTree(child)
		}
	}
}

// redactEnv replaces the value of every NAME=value entry. An entry with no "=" names a variable
// without setting it, and has no value to hide.
func redactEnv(node any) {
	entries, isList := node.([]any)
	if !isList {
		return
	}

	for idx, entry := range entries {
		text, isString := entry.(string)
		if !isString {
			continue
		}

		name, _, hasValue := strings.Cut(text, "=")
		if hasValue {
			entries[idx] = name + "=" + Marker
		}
	}
}

// redactLogOptions replaces the value of every option under field that is not on the allowlist.
func redactLogOptions(node any, field string) {
	logging, isObject := node.(map[string]any)
	if !isObject {
		return
	}

	options, hasOptions := logging[field].(map[string]any)
	if !hasOptions {
		return
	}

	for key := range options {
		if !logOptionAllowlist[key] {
			options[key] = Marker
		}
	}
}
