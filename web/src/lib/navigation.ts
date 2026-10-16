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

import type { Component } from 'vue'
import { Boxes, CalendarClock, Container, History, LayoutDashboard, Network, Server, Settings } from '@lucide/vue'

type Translate = (key: string) => string

/** One top-level section of the console, as the sidebar lists it and the palette's Go to offers it. */
export interface NavItem {
  routeName: string
  to: string
  icon: Component
  /** The sidebar's label. */
  name: string
  /** The palette's "Go to …" label. */
  gotoLabel: string
}

/**
 * The console's navigation, in the sidebar's order: the one list the sidebar renders and the command
 * palette's Go to group is generated from (command-search.md), so the two cannot disagree on order,
 * label or icon. Every key is spelled out so the i18n linter sees it.
 *
 * Settings is listed for every role: its admin sections are gated on the page itself, and a viewer's
 * Settings is Appearance alone (security.md), so the entry never leads a viewer to a refusal.
 */
export function navItems(t: Translate): NavItem[] {
  return [
    { routeName: 'dashboard', to: '/', icon: LayoutDashboard, name: t('shell.sidebar.nav.dashboard'), gotoLabel: t('shell.commandPalette.goto.dashboard') },
    { routeName: 'workloads', to: '/workloads', icon: Boxes, name: t('shell.sidebar.nav.workloads'), gotoLabel: t('shell.commandPalette.goto.workloads') },
    { routeName: 'containers', to: '/containers', icon: Container, name: t('shell.sidebar.nav.containers'), gotoLabel: t('shell.commandPalette.goto.containers') },
    { routeName: 'resources', to: '/resources/networks', icon: Network, name: t('shell.sidebar.nav.resources'), gotoLabel: t('shell.commandPalette.goto.resources') },
    { routeName: 'nodes', to: '/nodes', icon: Server, name: t('shell.sidebar.nav.nodes'), gotoLabel: t('shell.commandPalette.goto.nodes') },
    { routeName: 'maintenance', to: '/maintenance', icon: CalendarClock, name: t('shell.sidebar.nav.maintenance'), gotoLabel: t('shell.commandPalette.goto.maintenance') },
    { routeName: 'activity', to: '/activity', icon: History, name: t('shell.sidebar.nav.activity'), gotoLabel: t('shell.commandPalette.goto.activity') },
    { routeName: 'settings', to: '/settings', icon: Settings, name: t('shell.sidebar.nav.settings'), gotoLabel: t('shell.commandPalette.goto.settings') },
  ]
}
