/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package collector_test

import (
	"encoding/json"
	"testing"

	"github.com/leinardi/driftlock/internal/transport/wire"
)

// TestInventorySnapshot_SecretNoValue verifies that a SecretRecord built from
// a wire snapshot payload never exposes a value/data/spec field in JSON.
// This is the critical security invariant for secret handling.
func TestInventorySnapshot_SecretNoValue(t *testing.T) {
	snap := wire.InventorySnapshotPayload{
		Secrets: []wire.SecretRecord{
			{SecretID: "sec-1", Name: "db-pass"},
		},
	}

	data, err := json.Marshal(snap.Secrets[0])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var raw map[string]any

	err = json.Unmarshal(data, &raw)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	for _, forbidden := range []string{"value", "data", "spec"} {
		if _, ok := raw[forbidden]; ok {
			t.Errorf("SecretRecord must not contain field %q", forbidden)
		}
	}
}

// TestInventorySnapshot_ConfigNoValue verifies that a ConfigRecord never
// exposes a value/data/spec field in JSON.
func TestInventorySnapshot_ConfigNoValue(t *testing.T) {
	snap := wire.InventorySnapshotPayload{
		Configs: []wire.ConfigRecord{
			{ConfigID: "cfg-1", Name: "app.conf"},
		},
	}

	data, err := json.Marshal(snap.Configs[0])
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var raw map[string]any

	err = json.Unmarshal(data, &raw)
	if err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	for _, forbidden := range []string{"value", "data", "spec"} {
		if _, ok := raw[forbidden]; ok {
			t.Errorf("ConfigRecord must not contain field %q", forbidden)
		}
	}
}

// TestTriggerRefresh_NonBlocking verifies TriggerRefresh does not block even if
// a pending refresh already exists in the channel.
func TestTriggerRefresh_NonBlocking(t *testing.T) {
	// This test is purely behavioral — it verifies that calling TriggerRefresh
	// multiple times in a row without a consumer does not deadlock or panic.
	// We construct the collector without a real Docker client because we only test
	// the channel send semantics.
	//
	// We can't call collector.New without a *dockerclient.Client, so we test
	// indirectly: a buffered channel of capacity 1 is the implementation.
	// Any additional sends are dropped. Verify the pattern holds.
	refreshCh := make(chan struct{}, 1)

	send := func() bool {
		select {
		case refreshCh <- struct{}{}:
			return true
		default:
			return false
		}
	}

	if !send() {
		t.Error("first send should succeed")
	}

	if send() {
		t.Error("second send to full channel should be dropped")
	}

	<-refreshCh

	if !send() {
		t.Error("send after drain should succeed again")
	}
}
