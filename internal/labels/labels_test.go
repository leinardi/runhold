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

package labels_test

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/logger"
)

func TestRead_UpdatePolicy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		lbls        map[string]string
		defaults    labels.Defaults
		wantUpdate  labels.UpdatePolicy
		wantSource  labels.PolicySource
		wantManaged bool
		wantProtect bool
	}{
		{
			name: "explicit digest-refresh label",
			lbls: map[string]string{
				labels.KeyManaged: "true",
				labels.KeyUpdate:  "digest-refresh",
			},
			wantManaged: true,
			wantUpdate:  labels.UpdateDigestRefresh,
			wantSource:  labels.SourceLabel,
		},
		{
			name:       "explicit monitor-only label",
			lbls:       map[string]string{labels.KeyUpdate: "monitor-only"},
			wantUpdate: labels.UpdateMonitorOnly,
			wantSource: labels.SourceLabel,
		},
		{
			name:       "explicit disabled label",
			lbls:       map[string]string{labels.KeyUpdate: "disabled"},
			wantUpdate: labels.UpdateDisabled,
			wantSource: labels.SourceLabel,
		},
		{
			name:       "no label, config default digest-refresh",
			lbls:       map[string]string{},
			defaults:   labels.Defaults{Update: labels.UpdateDigestRefresh},
			wantUpdate: labels.UpdateDigestRefresh,
			wantSource: labels.SourceConfig,
		},
		{
			name:       "no label, no config default — built-in default",
			lbls:       map[string]string{},
			wantUpdate: labels.UpdateUnspecified,
			wantSource: labels.SourceDefault,
		},
		{
			name: "prune-protect label",
			lbls: map[string]string{
				labels.KeyPruneProtect: "true",
				labels.KeyUpdate:       "monitor-only",
			},
			wantUpdate:  labels.UpdateMonitorOnly,
			wantSource:  labels.SourceLabel,
			wantProtect: true,
		},
		{
			name:       "label beats config default",
			lbls:       map[string]string{labels.KeyUpdate: "monitor-only"},
			defaults:   labels.Defaults{Update: labels.UpdateDigestRefresh},
			wantUpdate: labels.UpdateMonitorOnly,
			wantSource: labels.SourceLabel,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			pol := labels.Read(tc.lbls, tc.defaults)
			assert.Equal(t, tc.wantUpdate, pol.Update)
			assert.Equal(t, tc.wantSource, pol.UpdateSource)
			assert.Equal(t, tc.wantManaged, pol.Managed)
			assert.Equal(t, tc.wantProtect, pol.PruneProtected)
		})
	}
}

func TestRead_OptionalFields(t *testing.T) {
	t.Parallel()

	pol := labels.Read(map[string]string{
		labels.KeyScope:         "core",
		labels.KeyDeclaredImage: "ghcr.io/myorg/app:3",
		labels.KeyUpdate:        "digest-refresh",
		labels.KeyGroup:         "edge",
		labels.KeyDescription:   "Internal reverse proxy",
	}, labels.Defaults{})

	assert.Equal(t, "core", pol.Scope)
	assert.Equal(t, "ghcr.io/myorg/app:3", pol.DeclaredImage)
	assert.Equal(t, "edge", pol.Group)
	assert.Equal(t, "Internal reverse proxy", pol.Description)
}

// TestRead_GroupAndDescriptionAreVerbatim: both labels are surfaced read-only, so whatever the
// declaration says is what an operator sees. Runhold gives them no vocabulary of its own to
// validate against -- there is nothing to reject, and rejecting would hide the declaration.
func TestRead_GroupAndDescriptionAreVerbatim(t *testing.T) {
	t.Parallel()

	pol := labels.Read(map[string]string{
		labels.KeyGroup:       "  Edge / DMZ  ",
		labels.KeyDescription: "multi\nline",
	}, labels.Defaults{})

	assert.Equal(t, "  Edge / DMZ  ", pol.Group)
	assert.Equal(t, "multi\nline", pol.Description)

	// Unset is empty, which is what every reader treats as "no group" and "no description".
	absent := labels.Read(map[string]string{}, labels.Defaults{})

	assert.Empty(t, absent.Group)
	assert.Empty(t, absent.Description)
}

func TestIsProtected(t *testing.T) {
	t.Parallel()

	assert.True(t, labels.IsProtected(map[string]string{labels.KeyPruneProtect: "true"}))
	assert.False(t, labels.IsProtected(map[string]string{labels.KeyPruneProtect: "false"}))
	assert.False(t, labels.IsProtected(map[string]string{}))
	assert.False(t, labels.IsProtected(nil))
}

// TestRead_ReleaseCheckPolicy covers the precedence chain and the source it records. The source is
// not decoration: a projection reports it to the operator as where the policy came from, so a
// label-set target and a config-default target must not look alike.
func TestRead_ReleaseCheckPolicy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		lbls       map[string]string
		defaults   labels.Defaults
		wantPolicy labels.ReleaseCheckPolicy
		wantSource labels.PolicySource
	}{
		{
			name:       "no label and no config default is the built-in default",
			wantPolicy: labels.ReleaseCheckSemver,
			wantSource: labels.SourceDefault,
		},
		{
			name:       "config default applies when no label is set",
			defaults:   labels.Defaults{ReleaseCheck: labels.ReleaseCheckOff},
			wantPolicy: labels.ReleaseCheckOff,
			wantSource: labels.SourceConfig,
		},
		{
			name:       "label wins over the config default",
			lbls:       map[string]string{labels.KeyReleaseCheck: "semver"},
			defaults:   labels.Defaults{ReleaseCheck: labels.ReleaseCheckOff},
			wantPolicy: labels.ReleaseCheckSemver,
			wantSource: labels.SourceLabel,
		},
		{
			name:       "off via label",
			lbls:       map[string]string{labels.KeyReleaseCheck: "off"},
			wantPolicy: labels.ReleaseCheckOff,
			wantSource: labels.SourceLabel,
		},
		{
			// A typo means the operator asked for release detection and misspelled how; falling
			// back to off would hide releases while looking like a repository that has none.
			name:       "an unrecognized value falls back to semver, still from the label",
			lbls:       map[string]string{labels.KeyReleaseCheck: "latest-tag"},
			defaults:   labels.Defaults{ReleaseCheck: labels.ReleaseCheckOff},
			wantPolicy: labels.ReleaseCheckSemver,
			wantSource: labels.SourceLabel,
		},
		{
			name:       "an empty label value is still a value, and an unrecognized one",
			lbls:       map[string]string{labels.KeyReleaseCheck: ""},
			wantPolicy: labels.ReleaseCheckSemver,
			wantSource: labels.SourceLabel,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			pol := labels.Read(tc.lbls, tc.defaults)
			assert.Equal(t, tc.wantPolicy, pol.ReleaseCheck)
			assert.Equal(t, tc.wantSource, pol.ReleaseCheckSource)
		})
	}
}

// TestRead_ReleaseCheckIsIndependentOfUpdate keeps the two policies separate at the label layer.
// runhold.update=disabled does suppress release status, but that is the projection's rule applied
// to both resolved policies — not something Read may bake into one of them, since the two are
// reported to the operator as different fields.
func TestRead_ReleaseCheckIsIndependentOfUpdate(t *testing.T) {
	t.Parallel()

	pol := labels.Read(map[string]string{labels.KeyUpdate: "disabled"}, labels.Defaults{})

	assert.Equal(t, labels.UpdateDisabled, pol.Update)
	assert.Equal(t, labels.ReleaseCheckSemver, pol.ReleaseCheck)
	assert.Equal(t, labels.SourceDefault, pol.ReleaseCheckSource)

	monitor := labels.Read(map[string]string{labels.KeyUpdate: "monitor-only"}, labels.Defaults{})

	assert.Equal(t, labels.ReleaseCheckSemver, monitor.ReleaseCheck)
}

// releaseWarnCapture collects the warnings Read emits, so the warn-once rule can be asserted
// rather than assumed.
type releaseWarnCapture struct {
	mu   sync.Mutex
	msgs []string
}

func (*releaseWarnCapture) Enabled(context.Context, slog.Level) bool { return true }

//nolint:gocritic // slog.Handler requires slog.Record by value; the signature is not ours.
func (rwc *releaseWarnCapture) Handle(_ context.Context, rec slog.Record) error {
	var line strings.Builder

	line.WriteString(rec.Message)

	rec.Attrs(func(attr slog.Attr) bool {
		line.WriteString(" " + attr.Key + "=" + attr.Value.String())

		return true
	})

	rwc.mu.Lock()
	defer rwc.mu.Unlock()

	rwc.msgs = append(rwc.msgs, line.String())

	return nil
}

func (rwc *releaseWarnCapture) WithAttrs(_ []slog.Attr) slog.Handler { return rwc }
func (rwc *releaseWarnCapture) WithGroup(_ string) slog.Handler      { return rwc }

func (rwc *releaseWarnCapture) matching(value string) []string {
	rwc.mu.Lock()
	defer rwc.mu.Unlock()

	var found []string

	for _, msg := range rwc.msgs {
		if strings.Contains(msg, "value="+value) {
			found = append(found, msg)
		}
	}

	return found
}

// TestRead_UnknownReleaseCheckWarnsOnce pins the "once per distinct value" rule. Read runs per
// target on every projection, so a warning per call would drown the log for one mislabeled
// service; a warning that never repeats for a *different* typo would hide the second one.
//
// The warned-value set is process-global and never reset, so these values are unique to this test.
func TestRead_UnknownReleaseCheckWarnsOnce(t *testing.T) {
	capture := &releaseWarnCapture{}
	original := logger.L()

	logger.Set(slog.New(capture))
	t.Cleanup(func() { logger.Set(original) })

	const (
		firstTypo  = "warn-once-probe-a"
		secondTypo = "warn-once-probe-b"
	)

	labels.Read(map[string]string{labels.KeyReleaseCheck: firstTypo}, labels.Defaults{})
	labels.Read(map[string]string{labels.KeyReleaseCheck: firstTypo}, labels.Defaults{})

	assert.Len(t, capture.matching(firstTypo), 1, "the same bad value must warn once")

	labels.Read(map[string]string{labels.KeyReleaseCheck: secondTypo}, labels.Defaults{})

	assert.Len(t, capture.matching(secondTypo), 1, "a different bad value must warn on its own")

	// A recognized value never warns, however often it is read.
	labels.Read(map[string]string{labels.KeyReleaseCheck: "off"}, labels.Defaults{})

	assert.Empty(t, capture.matching("off"))
}
