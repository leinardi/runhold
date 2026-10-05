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

// Every scenario runs the same steps on the console prototype and on the Vue demo, then the two
// rendered pages are compared. Steps name fixtures from data.js, never selectors: how each side
// reaches a fixture lives in drivers.ts, so a markup change on one side is one driver edit.

import { REGIONS, type Region } from './compare/content.ts'

export type View =
  | 'dashboard'
  | 'workloads'
  | 'containers'
  | 'resources'
  | 'nodes'
  | 'maintenance'
  | 'activity'
  | 'settings'

const RESOURCE_TABS = ['networks', 'volumes', 'configs', 'secrets', 'images'] as const
export type ResourceTab = (typeof RESOURCE_TABS)[number]

// The ids of SETTINGS_SECTIONS in the prototype's Settings.jsx, which the Vue page shares.
const SETTINGS_SECTIONS = [
  'authentication',
  'rbac',
  'agents',
  'registries',
  'notifications',
  'maintenance',
  'terminal',
  'audit',
  'appearance',
] as const
export type SettingsSection = (typeof SETTINGS_SECTIONS)[number]

// Maintenance jobs by their data.js id. The two sides label them differently (the prototype shows
// the title, the demo the config slug), so the driver resolves the id per side.
const JOBS = ['image-check'] as const
export type Job = (typeof JOBS)[number]

export type Step =
  | { goto: View }
  | { openWorkload: string }
  | { openNode: string }
  | { openContainer: string }
  | { openJob: Job }
  | { openResourceTab: ResourceTab }
  | { openSettingsSection: SettingsSection }
  | { openWorkloadAction: 'Restart' }
  | { setControllerLost: true }
  | { openPalette: true }

export interface Scenario {
  id: string
  steps: Step[]
  // The regions compared. A modal hides the page behind it from the accessibility tree on one side
  // and not on the other, so a scenario about an overlay compares the overlay alone.
  regions: Region[]
  // Leaves the style layer out. For a scenario whose computed styles are not stable from run to run,
  // so it is excluded rather than left to flap; say why where it is set.
  style?: false
}

// The sidebar and the top bar are the same on every page except for which view is current, so only
// the top-level views compare them; every other scenario compares what it is about.
const PAGE: Region[] = ['shell-alerts', 'main', 'dialogs']

const listViews: Scenario[] = (['dashboard', 'workloads', 'containers', 'nodes', 'maintenance', 'activity'] as const)
  .map((view) => ({ id: view, steps: [{ goto: view }], regions: [...REGIONS] }))

const resourceTabs: Scenario[] = RESOURCE_TABS.map((tab) => ({
  id: `resources/${tab}`,
  steps: [{ goto: 'resources' }, { openResourceTab: tab }],
  regions: PAGE,
}))

const settingsSections: Scenario[] = SETTINGS_SECTIONS.map((section) => ({
  id: `settings/${section}`,
  steps: [{ goto: 'settings' }, { openSettingsSection: section }],
  regions: PAGE,
}))

// traefik is a Swarm service with rollback forensics, jellyfin a Compose service, open-speed-test
// a standalone container and rabbitmq a workload on the offline node. The standalone one keeps the
// scenario id it had while data.js named it speedtest: the id is part of every baseline entry.
const workloadDetails: Scenario[] = [
  ['traefik', 'traefik'],
  ['jellyfin', 'jellyfin'],
  ['speedtest', 'open-speed-test'],
  ['rabbitmq', 'rabbitmq'],
].map(([id, name]) => ({
  id: `workload/${id}`,
  steps: [{ goto: 'workloads' }, { openWorkload: name }],
  regions: PAGE,
}))

// castor is the Swarm leader; helios is the offline node.
const nodeDetails: Scenario[] = ['castor', 'helios'].map((name) => ({
  id: `node/${name}`,
  steps: [{ goto: 'nodes' }, { openNode: name }],
  regions: PAGE,
}))

// Compose and standalone containers only: the demo opens a Swarm task's workload instead of the
// container, so a Swarm container would compare two different pages.
const containerDetails: Scenario[] = ['media-jellyfin-1', 'open-speed-test'].map((name) => ({
  id: `container/${name}`,
  steps: [{ goto: 'containers' }, { openContainer: name }],
  regions: PAGE,
}))

const jobDetails: Scenario[] = JOBS.map((job) => ({
  id: `job/${job}`,
  steps: [{ goto: 'maintenance' }, { openJob: job }],
  regions: PAGE,
}))

const states: Scenario[] = [
  // The top bar's connection state changes with the controller, so this one reads the shell too.
  { id: 'state/controller-lost', steps: [{ goto: 'dashboard' }, { setControllerLost: true }], regions: [...REGIONS] },
  { id: 'state/palette', steps: [{ goto: 'dashboard' }, { openPalette: true }], regions: ['dialogs'] },
  {
    // traefik, because its Restart is enabled on both sides.
    id: 'state/restart-confirm',
    steps: [{ goto: 'workloads' }, { openWorkload: 'traefik' }, { openWorkloadAction: 'Restart' }],
    regions: ['dialogs'],
  },
]

export const SCENARIOS: readonly Scenario[] = [
  ...listViews,
  ...resourceTabs,
  ...settingsSections,
  ...workloadDetails,
  ...nodeDetails,
  ...containerDetails,
  ...jobDetails,
  ...states,
]
