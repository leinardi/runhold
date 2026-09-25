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

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/moby/moby/client"
)

// Raw inspect reads for the four resource kinds the Resources view can open.
//
// Reads, not mutations: each one is the exact `docker <kind> inspect` document the daemon returns,
// passed through untouched so the console shows what Docker says rather than a projection of it.
// Nothing here writes, so nothing here touches the IaC-safety boundary.

// InspectNetworkJSON returns the raw JSON from docker network inspect.
func (cli *Client) InspectNetworkJSON(
	ctx context.Context,
	networkID string,
) (json.RawMessage, error) {
	inspected, err := cli.docker.NetworkInspect(ctx, networkID, client.NetworkInspectOptions{})
	if err != nil {
		return nil, fmt.Errorf("inspect network %q: %w", networkID, err)
	}

	return inspected.Raw, nil
}

// InspectVolumeJSON returns the raw JSON from docker volume inspect.
//
// A volume name identifies a volume only together with the node it lives on, so the caller must
// already have decided which node's volume it means; this runs on that node's agent.
func (cli *Client) InspectVolumeJSON(
	ctx context.Context,
	volumeName string,
) (json.RawMessage, error) {
	inspected, err := cli.docker.VolumeInspect(ctx, volumeName, client.VolumeInspectOptions{})
	if err != nil {
		return nil, fmt.Errorf("inspect volume %q: %w", volumeName, err)
	}

	return inspected.Raw, nil
}

// InspectConfigJSON returns the raw JSON from docker config inspect.
//
// Unlike a secret, a config's payload is not private and Docker returns it in Spec.Data. It is
// still what `docker config inspect` prints, so the console shows exactly what the CLI would.
func (cli *Client) InspectConfigJSON(
	ctx context.Context,
	configID string,
) (json.RawMessage, error) {
	inspected, err := cli.docker.ConfigInspect(ctx, configID, client.ConfigInspectOptions{})
	if err != nil {
		return nil, fmt.Errorf("inspect config %q: %w", configID, err)
	}

	return inspected.Raw, nil
}

// InspectSecretJSON returns the raw JSON from docker secret inspect.
//
// Metadata only, and not because this function strips anything: the daemon never returns a
// secret's value on any read path — Spec.Data is write-only — so what comes back is the name,
// labels, driver and timestamps. Runhold does not read, store or export secret values, and this
// endpoint is not an exception to that.
func (cli *Client) InspectSecretJSON(
	ctx context.Context,
	secretID string,
) (json.RawMessage, error) {
	inspected, err := cli.docker.SecretInspect(ctx, secretID, client.SecretInspectOptions{})
	if err != nil {
		return nil, fmt.Errorf("inspect secret %q: %w", secretID, err)
	}

	return inspected.Raw, nil
}
