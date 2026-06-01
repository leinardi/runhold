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

	"github.com/docker/docker/api/types/events"
	"github.com/docker/docker/api/types/filters"
)

// Subscribe returns channels for Docker events and subscription errors.
// Events are filtered to the resource types relevant for inventory collection.
// The returned channels are closed when ctx is canceled or the daemon connection drops.
func (cli *Client) Subscribe(
	ctx context.Context,
) (msgCh <-chan events.Message, errCh <-chan error) {
	filterArgs := filters.NewArgs()
	filterArgs.Add("type", string(events.ContainerEventType))
	filterArgs.Add("type", string(events.ServiceEventType))
	filterArgs.Add("type", string(events.NetworkEventType))
	filterArgs.Add("type", string(events.VolumeEventType))

	msgCh, errCh = cli.docker.Events(ctx, events.ListOptions{Filters: filterArgs})

	return msgCh, errCh
}
