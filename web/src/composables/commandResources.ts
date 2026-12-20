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
import type { Image } from '@/api/images'
import type { Translate } from '@/lib/translate'
import type { CommandCandidate } from './useCommandRegistry'

// The command palette's entries for what Resources lists, each hinted with the kind of thing it is.

export function networkCandidate(net: { networkId: string; name: string; driver: string }, t: Translate): CommandCandidate {
  return {
    id: `network-${net.networkId}`,
    group: 'resources',
    label: net.name,
    hint: t('shell.commandPalette.hint.network', { driver: net.driver }),
    icon: Network,
    route: `/resources/networks?q=${encodeURIComponent(net.name)}`,
  }
}

export function volumeCandidate(vol: { volumeName: string; driver: string }, t: Translate): CommandCandidate {
  return {
    id: `volume-${vol.volumeName}`,
    group: 'resources',
    label: vol.volumeName,
    hint: t('shell.commandPalette.hint.volume', { driver: vol.driver }),
    icon: HardDrive,
    route: `/resources/volumes?q=${encodeURIComponent(vol.volumeName)}`,
  }
}

export function configCandidate(cfg: { configId: string; name: string }, t: Translate): CommandCandidate {
  return {
    id: `config-${cfg.configId}`,
    group: 'resources',
    label: cfg.name,
    hint: t('shell.commandPalette.hint.config'),
    icon: FileCog,
    route: `/resources/configs?q=${encodeURIComponent(cfg.name)}`,
  }
}

export function secretCandidate(sec: { secretId: string; name: string }, t: Translate): CommandCandidate {
  return {
    id: `secret-${sec.secretId}`,
    group: 'resources',
    label: sec.name,
    hint: t('shell.commandPalette.hint.secret'),
    icon: KeyRound,
    route: `/resources/secrets?q=${encodeURIComponent(sec.name)}`,
  }
}

const IMAGE_STATES: ReadonlySet<string> = new Set([
  'current', 'update-available', 'major-available', 'pinned', 'semver-pinned', 'monitor', 'auth-failed',
  'forbidden', 'registry-error', 'manifest-mismatch', 'no-credential', 'unknown', 'local-image',
])

// A state this build does not know is shown as the controller names it: this build can be older.
function imageHint(state: string | null | undefined, t: Translate): string {
  if (!state) return t('shell.commandPalette.hint.image')
  // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
  return IMAGE_STATES.has(state) ? t(`shell.commandPalette.hint.imageState.${state}`) : state
}

export function imageCandidate(img: Image, t: Translate): CommandCandidate {
  return {
    id: `image-${img.imageRef}`,
    group: 'resources',
    label: img.imageRef,
    hint: imageHint(img.updateState, t),
    // The raw state stays searchable in every language, as the controller and its logs name it.
    keywords: [img.runningDigest, img.remoteDigest, img.registry, img.repository, img.updateState].filter(value => !!value) as string[],
    icon: Layers,
    route: `/resources/images?q=${encodeURIComponent(img.imageRef)}`,
  }
}
