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

// Package composelabels names the com.docker.compose.* labels Docker Compose stamps on the
// containers, networks and volumes it creates. They are Compose's, not Runhold's: Runhold only
// reads them, to tell which project and service a resource belongs to.
package composelabels

const (
	// Project is the Compose project a resource belongs to.
	Project = "com.docker.compose.project"
	// Service is the Compose service a container runs.
	Service = "com.docker.compose.service"
	// OneOff marks a container started by `compose run` rather than as an instance of its service.
	OneOff = "com.docker.compose.oneoff"
	// ConfigHash is the hash of the service configuration a container was created from.
	ConfigHash = "com.docker.compose.config-hash"
	// ContainerNumber is a container's replica number within its service.
	ContainerNumber = "com.docker.compose.container-number"
	// Network is a network's name within its Compose project.
	Network = "com.docker.compose.network"
	// Volume is a volume's name within its Compose project.
	Volume = "com.docker.compose.volume"
)
