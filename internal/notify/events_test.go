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

package notify_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/notify"
)

// TestEventNames_AreAllRoutableInConfig keeps the two registries in sync.
//
// internal/config duplicates the canonical event names rather than importing this package, because
// this package imports it. The duplication is only safe while it is checked: an event registered
// here but missing there is one an operator cannot route at all, and the config would reject their
// file with "unknown event" for a name the product documents.
func TestEventNames_AreAllRoutableInConfig(t *testing.T) {
	t.Parallel()

	var routes strings.Builder

	// auth.mode has no default, so any config that is to load needs one.
	routes.WriteString("auth:\n  mode: none\n")
	routes.WriteString("notifications:\n  routes:\n")

	for _, event := range notify.EventNames {
		routes.WriteString("    - match:\n        event: " + string(event) + "\n")
		routes.WriteString("      send_to: [ui-only]\n")
	}

	path := filepath.Join(t.TempDir(), "runhold.yaml")

	err := os.WriteFile(path, []byte(routes.String()), 0o600)
	if err != nil {
		t.Fatalf("write config: %v", err)
	}

	_, err = config.Load(path)
	if err != nil {
		t.Fatalf("config rejected a canonical event name: %v", err)
	}
}

// TestEventName_ReleaseSeverity: a newer release is information, not a problem. Classifying it as a
// warning would put it in the same bucket as a degradation an operator has to act on, and release
// detection never asks anyone to act.
func TestEventName_ReleaseSeverity(t *testing.T) {
	t.Parallel()

	for _, event := range []notify.EventName{
		notify.EventReleaseMajorAvailable,
		notify.EventReleaseMinorPatchAvailable,
	} {
		if got := event.DefaultSeverity(); got != notify.SeverityInfo {
			t.Errorf("%q.DefaultSeverity() = %q, want %q", event, got, notify.SeverityInfo)
		}
	}
}

// TestEventNames_AreUniqueAndNamed guards the registry itself: a duplicate or empty name would
// make routing ambiguous or unaddressable, and both are silent failures at config-load time.
func TestEventNames_AreUniqueAndNamed(t *testing.T) {
	t.Parallel()

	seen := make(map[notify.EventName]bool, len(notify.EventNames))

	for _, event := range notify.EventNames {
		if event == "" {
			t.Error("EventNames contains an empty event name")
		}

		if seen[event] {
			t.Errorf("EventNames contains %q twice", event)
		}

		seen[event] = true
	}
}
