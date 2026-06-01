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

package dockerclient

import (
	"context"
	"fmt"
	"time"

	"github.com/docker/docker/api/types/volume"
)

// VolumeInfo holds Docker volume facts.
type VolumeInfo struct {
	VolumeName  string
	Driver      string
	Scope       string
	Mountpoint  string
	Labels      map[string]string
	Options     map[string]string
	CollectedAt string // RFC 3339 UTC
}

// ListVolumes returns all named volumes on this engine.
func (cli *Client) ListVolumes(ctx context.Context) ([]VolumeInfo, error) {
	resp, err := cli.docker.VolumeList(ctx, volume.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("volume list: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	result := make([]VolumeInfo, 0, len(resp.Volumes))

	for _, vol := range resp.Volumes {
		if vol == nil {
			continue
		}

		result = append(result, VolumeInfo{
			VolumeName:  vol.Name,
			Driver:      vol.Driver,
			Scope:       vol.Scope,
			Mountpoint:  vol.Mountpoint,
			Labels:      vol.Labels,
			Options:     vol.Options,
			CollectedAt: now,
		})
	}

	return result, nil
}
