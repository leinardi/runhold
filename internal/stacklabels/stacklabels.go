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

// Package stacklabels names the com.docker.stack.* labels `docker stack deploy` stamps on the
// services, networks, configs and secrets it creates. They are the Docker CLI's, not Runhold's:
// Runhold only reads them, to tell which stack a resource belongs to and which image reference the
// stack file declared.
package stacklabels

const (
	// Namespace is the stack a resource belongs to.
	Namespace = "com.docker.stack.namespace"
	// Image is the image reference as the stack file wrote it, before the CLI resolved the tag to
	// the digest it pins into the service spec.
	Image = "com.docker.stack.image"
)
