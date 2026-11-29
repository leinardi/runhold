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


import { FileCog, HardDrive, KeyRound, Layers, Network } from '@lucide/vue'
import type { ResTab } from '@/pages/resources/kinds'

/** Each Resources tab's icon: on its tab, and heading its empty state. */
export const RES_TAB_ICONS: Record<ResTab, typeof Network> = {
  networks: Network, volumes: HardDrive, configs: FileCog, secrets: KeyRound, images: Layers,
}
