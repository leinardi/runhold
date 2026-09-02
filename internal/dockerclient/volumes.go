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

	// CreatedAt is when the daemon created this volume, as it reports it.
	//
	// It is the only thing that tells one volume from another one wearing its name. A volume has no
	// ID: removing it and creating a new one with the same name yields an object that is identical
	// in every other field — same driver, same mountpoint — while the data that was in it is gone.
	// Anything that must notice a replacement rather than a rename has to compare this.
	CreatedAt string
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
			CreatedAt:   vol.CreatedAt,
		})
	}

	return result, nil
}
