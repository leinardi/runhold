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

import type { RouteRecordRaw } from 'vue-router'

// The route table on its own, so a test can build a router over it without importing the
// application's router — which creates browser history and installs guards when it is imported.
// Each route names its page title (meta.titleKey, router/documentTitle.ts); a detail page shares its
// list's, and adds the object's name itself.
export const routes: RouteRecordRaw[] = [
  { path: '/', name: 'dashboard', component: () => import('@/pages/DashboardPage.vue'), meta: { titleKey: 'shell.sidebar.nav.dashboard' } },
  { path: '/workloads', name: 'workloads', component: () => import('@/pages/WorkloadsPage.vue'), meta: { titleKey: 'shell.sidebar.nav.workloads' } },
  { path: '/workloads/:workloadId', name: 'workload-detail', component: () => import('@/pages/WorkloadDetailPage.vue'), meta: { titleKey: 'shell.sidebar.nav.workloads' } },
  { path: '/containers', name: 'containers', component: () => import('@/pages/ContainersPage.vue'), meta: { titleKey: 'shell.sidebar.nav.containers' } },
  { path: '/containers/:containerId', name: 'container-detail', component: () => import('@/pages/ContainerDetailPage.vue'), meta: { titleKey: 'shell.sidebar.nav.containers' } },
  { path: '/nodes', name: 'nodes', component: () => import('@/pages/NodesPage.vue'), meta: { titleKey: 'shell.sidebar.nav.nodes' } },
  { path: '/nodes/:nodeId', name: 'node-detail', component: () => import('@/pages/NodeDetailPage.vue'), meta: { titleKey: 'shell.sidebar.nav.nodes' } },
  { path: '/resources/:type?', name: 'resources', component: () => import('@/pages/ResourcesPage.vue'), meta: { titleKey: 'shell.sidebar.nav.resources' } },
  { path: '/maintenance', name: 'maintenance', component: () => import('@/pages/MaintenancePage.vue'), meta: { titleKey: 'shell.sidebar.nav.maintenance' } },
  { path: '/maintenance/:jobName', name: 'maintenance-detail', component: () => import('@/pages/MaintenanceJobDetailPage.vue'), meta: { titleKey: 'shell.sidebar.nav.maintenance' } },
  { path: '/activity', name: 'activity', component: () => import('@/pages/ActivityPage.vue'), meta: { titleKey: 'shell.sidebar.nav.activity' } },
  { path: '/settings', name: 'settings', component: () => import('@/pages/SettingsPage.vue'), meta: { titleKey: 'shell.sidebar.nav.settings' } },
  { path: '/:pathMatch(.*)*', name: 'not-found', component: () => import('@/pages/NotFoundPage.vue'), meta: { titleKey: 'shell.notFound.heading' } },
]
