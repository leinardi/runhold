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

import { apiFetch } from './client'
import type { components } from './types.gen'

export type ServerInfo = components['schemas']['ServerInfo']
export type ControllerStatus = components['schemas']['ControllerStatus']

export const serverKeys = {
  all: ['server'] as const,
  info: () => [...serverKeys.all, 'info'] as const,
  controllerStatus: () => [...serverKeys.all, 'controller-status'] as const,
}

export function getServerInfo(signal?: AbortSignal): Promise<ServerInfo> {
  return apiFetch<ServerInfo>('/api/server/info', { signal })
}

// The controller's own health. A rejected promise means the controller is unreachable; a resolved
// one carrying db.ok false means it is answering while something behind it is broken. The two are
// different states in the console, which is why this endpoint never reports a dependency failure
// as an HTTP error.
// fallow-ignore-next-line unused-export
export function getControllerStatus(signal?: AbortSignal): Promise<ControllerStatus> {
  return apiFetch<ControllerStatus>('/api/controller/status', { signal })
}
