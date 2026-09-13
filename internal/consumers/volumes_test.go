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

package consumers_test

import (
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestMarkVolumeUsed_NeverMovesBackwards: a delayed or re-delivered snapshot must not age a
// recently-mounted volume past the idle threshold by rewinding its last-used stamp.
func TestMarkVolumeUsed_NeverMovesBackwards(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.addVolume("vol-monotonic", agentA, w.now.Add(-testReclaimAfter-time.Hour), w.now, nil)

	err := w.queries.MarkVolumeUsed(w.ctx, "vol-monotonic", agentA,
		w.now.Add(-2*testReclaimAfter).Format(time.RFC3339))
	if err != nil {
		t.Fatalf("mark volume used: %v", err)
	}

	vol, err := w.queries.GetVolumeByNameAndAgent(w.ctx, "vol-monotonic", agentA)
	if err != nil {
		t.Fatalf("get volume: %v", err)
	}

	if vol.LastSeenUsedAt.String != w.now.Format(time.RFC3339) {
		t.Errorf("last_seen_used_at must not move backwards, got %q want %q",
			vol.LastSeenUsedAt.String, w.now.Format(time.RFC3339))
	}

	// Forward still works.
	forward := w.now.Add(time.Hour).Format(time.RFC3339)

	err = w.queries.MarkVolumeUsed(w.ctx, "vol-monotonic", agentA, forward)
	if err != nil {
		t.Fatalf("mark volume used forward: %v", err)
	}

	vol, err = w.queries.GetVolumeByNameAndAgent(w.ctx, "vol-monotonic", agentA)
	if err != nil {
		t.Fatalf("get volume after forward: %v", err)
	}

	if vol.LastSeenUsedAt.String != forward {
		t.Errorf("last_seen_used_at should advance, got %q want %q",
			vol.LastSeenUsedAt.String, forward)
	}
}

// TestProject_VolumeCoverageIsOwnerScoped: only containers on a volume's own node can mount it, so
// another node being offline says nothing about it.
func TestProject_VolumeCoverageIsOwnerScoped(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.addAgent(agentB, "offline", "")
	w.cover(agentA, sessA, wire.KindContainer, wire.KindVolume)
	w.addVolume("vol-a", agentA, w.now.Add(-testReclaimAfter-time.Hour), time.Time{}, nil)
	w.addVolume("vol-b", agentB, w.now.Add(-testReclaimAfter-time.Hour), time.Time{}, nil)

	projection := w.project()

	gotA := projection.Volumes[consumers.VolumeKey{VolumeName: "vol-a", AgentID: agentA}]
	if gotA.SafeToRemove != consumers.SafetySafe {
		t.Errorf("covered agent's volume: got %q (%s), want safe",
			gotA.SafeToRemove, gotA.UnknownReason)
	}

	gotB := projection.Volumes[consumers.VolumeKey{VolumeName: "vol-b", AgentID: agentB}]
	if gotB.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("offline agent's volume: got %q, want unknown", gotB.SafeToRemove)
	}

	if gotB.ReclaimCandidate {
		t.Error("unknown is never a reclaim candidate")
	}
}

func TestProject_VolumeMountMakesItInUse(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA, wire.KindContainer, wire.KindVolume)
	w.addVolume("vol-mounted", agentA, w.now.Add(-testReclaimAfter-time.Hour), w.now, nil)
	w.addContainer("ctr-db", "db", agentA, nil,
		[]wire.MountRef{{Type: "volume", Name: "vol-mounted", Destination: "/data"}})

	got := w.project().Volumes[consumers.VolumeKey{VolumeName: "vol-mounted", AgentID: agentA}]

	if got.SafeToRemove != consumers.SafetyInUse {
		t.Fatalf("mounted volume: got %q, want in-use", got.SafeToRemove)
	}

	if got.ReclaimCandidate {
		t.Error("an in-use volume is never a reclaim candidate")
	}
}

// TestProject_BindMountsDoNotConsumeVolumes: only `volume` mounts name a volume; a bind mount has
// no name and no volume to consume.
func TestProject_BindMountsDoNotConsumeVolumes(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA, wire.KindContainer, wire.KindVolume)
	w.addVolume("vol-untouched", agentA, w.now.Add(-testReclaimAfter-time.Hour), time.Time{}, nil)
	w.addContainer("ctr-bind", "bind", agentA, nil,
		[]wire.MountRef{{Type: "bind", Destination: "/etc/localtime"}})

	got := w.project().Volumes[consumers.VolumeKey{VolumeName: "vol-untouched", AgentID: agentA}]

	if got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("bind mount must not consume a volume: got %q", got.SafeToRemove)
	}
}

func TestProject_ReclaimCandidateBoundaries(t *testing.T) {
	justOver := testReclaimAfter + time.Hour
	justUnder := testReclaimAfter - time.Hour

	tests := []struct {
		name        string
		observedAgo time.Duration
		lastUsedAgo time.Duration // 0 means never observed in use
		protected   bool
		want        bool
	}{
		{name: "observed long enough, never used", observedAgo: justOver, want: true},
		{
			name:        "observed long enough, unused long enough",
			observedAgo: justOver,
			lastUsedAgo: justOver,
			want:        true,
		},
		{
			name:        "only just discovered, never seen in use",
			observedAgo: justUnder,
			want:        false,
		},
		{
			name:        "observed long enough but used recently",
			observedAgo: justOver,
			lastUsedAgo: justUnder,
			want:        false,
		},
		{
			name:        "protected",
			observedAgo: justOver,
			protected:   true,
			want:        false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			w.addAgent(agentA, "online", sessA)
			w.cover(agentA, sessA, wire.KindContainer, wire.KindVolume)

			var lbls map[string]string
			if tc.protected {
				lbls = map[string]string{labels.KeyPruneProtect: "true"}
			}

			lastUsed := time.Time{}
			if tc.lastUsedAgo != 0 {
				lastUsed = w.now.Add(-tc.lastUsedAgo)
			}

			w.addVolume("vol-x", agentA, w.now.Add(-tc.observedAgo), lastUsed, lbls)

			got := w.project().Volumes[consumers.VolumeKey{VolumeName: "vol-x", AgentID: agentA}]

			if got.ReclaimCandidate != tc.want {
				t.Errorf("reclaimCandidate: got %v, want %v (safety %q, protected %v)",
					got.ReclaimCandidate, tc.want, got.SafeToRemove, got.Protected)
			}
		})
	}
}

// TestProject_VolumeWithNoFirstSeenAtIsNotReclaimable: a row predating migration 029 has no
// observation age at all, and guessing one would be the unsafe direction.
func TestProject_VolumeWithNoFirstSeenAtIsNotReclaimable(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA, wire.KindContainer, wire.KindVolume)
	w.addVolume("vol-legacy", agentA, time.Time{}, time.Time{}, nil)

	got := w.project().Volumes[consumers.VolumeKey{VolumeName: "vol-legacy", AgentID: agentA}]

	if got.SafeToRemove != consumers.SafetySafe {
		t.Fatalf("precondition: expected safe, got %q", got.SafeToRemove)
	}

	if got.ReclaimCandidate {
		t.Error("a volume with no observation age must not be a reclaim candidate")
	}
}
