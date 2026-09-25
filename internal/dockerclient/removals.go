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

package dockerclient

// Resource removal — networks, volumes, configs and secrets — kept in one file because it is the
// destructive half of this package's surface and is easier to review as a whole.
//
// Every removal re-checks internal/removal against the object's *live* facts, read from the engine
// immediately before acting, rather than trusting what the caller was told. The controller's
// inventory row is a cache: a volume that was "local" when it was collected may be a plugin volume
// now, and the row that authorized the request may be minutes old. Being the sole Docker SDK
// boundary is what makes this the right place for that check — nothing removes anything without
// passing through here.

import (
	"context"
	"errors"
	"fmt"

	"github.com/moby/moby/client"

	"github.com/leinardi/runhold/internal/removal"
)

// ErrRemovalUnsupported reports a resource Runhold does not support removing — a plugin driver, an
// unrecognized scope, one of Docker's predefined networks. It is not a failure of the removal: the
// removal was never attempted, and callers surface the reason rather than a Docker error.
var ErrRemovalUnsupported = errors.New("removal is not supported for this resource")

// RemoveNetwork removes a user-created network after re-checking that Runhold supports removing it.
//
// The daemon refuses to remove a network that still has endpoints attached, and that refusal is
// passed straight back: a network in use is a fact the operator needs to see.
func (cli *Client) RemoveNetwork(ctx context.Context, networkID string) error {
	inspected, err := cli.docker.NetworkInspect(ctx, networkID, client.NetworkInspectOptions{})
	if err != nil {
		return fmt.Errorf("inspect network %q: %w", networkID, err)
	}

	info := &inspected.Network

	verdict := removal.Network(info.Name, info.Driver, info.Scope, info.Ingress)
	if !verdict.Eligible {
		return fmt.Errorf("%w: %s", ErrRemovalUnsupported, verdict.BlockedReason)
	}

	_, err = cli.docker.NetworkRemove(ctx, networkID, client.NetworkRemoveOptions{})
	if err != nil {
		return fmt.Errorf("remove network %q: %w", networkID, err)
	}

	return nil
}

// RemoveVolume removes a named volume after re-checking that Runhold supports removing it.
//
// Never forced (edge-cases.md §15.10: a volume unused from Docker's point of view may still hold
// data someone needs, so removal is a deliberate, confirmed, single-volume action). Docker's force
// flag would not let this remove a mounted volume anyway — the daemon refuses that either way —
// what it changes is that removing a volume which is already gone would report success. Reporting
// success for a volume this call did not remove is exactly the kind of "it worked" an operator
// should not be told about their data.
func (cli *Client) RemoveVolume(ctx context.Context, volumeName string) error {
	inspected, err := cli.docker.VolumeInspect(ctx, volumeName, client.VolumeInspectOptions{})
	if err != nil {
		return fmt.Errorf("inspect volume %q: %w", volumeName, err)
	}

	vol := &inspected.Volume

	verdict := removal.Volume(vol.Driver, vol.Scope)
	if !verdict.Eligible {
		return fmt.Errorf("%w: %s", ErrRemovalUnsupported, verdict.BlockedReason)
	}

	_, err = cli.docker.VolumeRemove(ctx, volumeName, client.VolumeRemoveOptions{Force: false})
	if err != nil {
		return fmt.Errorf("remove volume %q: %w", volumeName, err)
	}

	return nil
}

// RemoveConfig removes a Swarm config. Manager-only, like every config operation.
//
// The config's *value* is never read here — not to check it, not to log it. Removal needs the ID
// and nothing else, and this package never handles config or secret payloads.
func (cli *Client) RemoveConfig(ctx context.Context, configID string) error {
	verdict := removal.SwarmObject()
	if !verdict.Eligible {
		return fmt.Errorf("%w: %s", ErrRemovalUnsupported, verdict.BlockedReason)
	}

	_, err := cli.docker.ConfigRemove(ctx, configID, client.ConfigRemoveOptions{})
	if err != nil {
		return fmt.Errorf("remove config %q: %w", configID, err)
	}

	return nil
}

// RemoveSecret removes a Swarm secret. Manager-only.
//
// As with configs, the secret value is never read, logged, or returned — only the ID is used.
func (cli *Client) RemoveSecret(ctx context.Context, secretID string) error {
	verdict := removal.SwarmObject()
	if !verdict.Eligible {
		return fmt.Errorf("%w: %s", ErrRemovalUnsupported, verdict.BlockedReason)
	}

	_, err := cli.docker.SecretRemove(ctx, secretID, client.SecretRemoveOptions{})
	if err != nil {
		return fmt.Errorf("remove secret %q: %w", secretID, err)
	}

	return nil
}
