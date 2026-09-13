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

import type { Network, Volume, SwarmConfig, SwarmSecret } from './mappers'
import { ALL_NETWORKS, ALL_VOLUMES, ALL_CONFIGS, ALL_SECRETS, NETWORK_BY_ID, CONFIG_BY_ID, SECRET_BY_ID } from './indexes'

export function listNetworksData(): { items: Network[]; total: number } {
  return { items: ALL_NETWORKS, total: ALL_NETWORKS.length }
}

export function getNetworkData(id: string): Network | undefined {
  return NETWORK_BY_ID.get(id)
}

export function listVolumesData(): { items: Volume[]; total: number } {
  return { items: ALL_VOLUMES, total: ALL_VOLUMES.length }
}

export function listConfigsData(): { items: SwarmConfig[]; total: number } {
  return { items: ALL_CONFIGS, total: ALL_CONFIGS.length }
}

export function getConfigData(id: string): SwarmConfig | undefined {
  return CONFIG_BY_ID.get(id)
}

export function listSecretsData(): { items: SwarmSecret[]; total: number } {
  return { items: ALL_SECRETS, total: ALL_SECRETS.length }
}

export function getSecretData(id: string): SwarmSecret | undefined {
  return SECRET_BY_ID.get(id)
}
