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

import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'

const routes: RouteRecordRaw[] = [
  { path: '/', name: 'dashboard', component: () => import('@/pages/DashboardPage.vue') },
  { path: '/workloads', name: 'workloads', component: () => import('@/pages/WorkloadsPage.vue') },
  { path: '/workloads/:workloadId', name: 'workload-detail', component: () => import('@/pages/WorkloadDetailPage.vue') },
  { path: '/containers', name: 'containers', component: () => import('@/pages/ContainersPage.vue') },
  { path: '/containers/:containerId', name: 'container-detail', component: () => import('@/pages/ContainerDetailPage.vue') },
  { path: '/nodes', name: 'nodes', component: () => import('@/pages/NodesPage.vue') },
  { path: '/nodes/:nodeId', name: 'node-detail', component: () => import('@/pages/NodeDetailPage.vue') },
  { path: '/resources/:type?', name: 'resources', component: () => import('@/pages/ResourcesPage.vue') },
  { path: '/maintenance', name: 'maintenance', component: () => import('@/pages/MaintenancePage.vue') },
  { path: '/maintenance/:jobName', name: 'maintenance-detail', component: () => import('@/pages/MaintenanceJobDetailPage.vue') },
  { path: '/activity', name: 'activity', component: () => import('@/pages/ActivityPage.vue') },
  { path: '/settings', name: 'settings', component: () => import('@/pages/SettingsPage.vue') },
  { path: '/:pathMatch(.*)*', name: 'not-found', component: () => import('@/pages/NotFoundPage.vue') },
]

export const router = createRouter({
  history: createWebHistory(),
  routes,
  scrollBehavior(_to, _from, saved) {
    return saved ?? { top: 0 }
  },
})

// Navigation guard following Vue Router 4 best practices (no deprecated next())
router.beforeEach((to) => {
  const name = to.name ? String(to.name) : ''
  const formattedName = name ? name.charAt(0).toUpperCase() + name.slice(1) : ''
  document.title = formattedName ? `Runhold - ${formattedName}` : 'Runhold'
})
