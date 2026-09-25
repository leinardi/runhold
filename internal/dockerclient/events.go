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

	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"
)

// Subscribe returns channels for Docker events and subscription errors.
// Events are filtered to the resource types relevant for inventory collection.
// The returned channels are closed when ctx is canceled or the daemon connection drops.
func (cli *Client) Subscribe(
	ctx context.Context,
) (msgCh <-chan events.Message, errCh <-chan error) {
	// client.Filters is a map: its nil zero value panics on Add.
	filterArgs := make(client.Filters).Add(
		"type",
		string(events.ContainerEventType),
		string(events.ServiceEventType),
		string(events.NetworkEventType),
		string(events.VolumeEventType),
	)

	result := cli.docker.Events(ctx, client.EventsListOptions{Filters: filterArgs})

	return result.Messages, result.Err
}
