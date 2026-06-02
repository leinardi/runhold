import { createRouter, createWebHistory, type RouteRecordRaw } from 'vue-router'
import DashboardPage from '@/pages/DashboardPage.vue'
import WorkloadsPage from '@/pages/WorkloadsPage.vue'
import WorkloadDetailPage from '@/pages/WorkloadDetailPage.vue'
import ContainersPage from '@/pages/ContainersPage.vue'
import ContainerDetailPage from '@/pages/ContainerDetailPage.vue'
import NodesPage from '@/pages/NodesPage.vue'
import NodeDetailPage from '@/pages/NodeDetailPage.vue'
import ResourcesPage from '@/pages/ResourcesPage.vue'
import MaintenancePage from '@/pages/MaintenancePage.vue'
import ActivityPage from '@/pages/ActivityPage.vue'
import SettingsPage from '@/pages/SettingsPage.vue'

const routes: RouteRecordRaw[] = [
  { path: '/', name: 'dashboard', component: DashboardPage },
  { path: '/workloads', name: 'workloads', component: WorkloadsPage },
  { path: '/workloads/:workloadId', name: 'workload-detail', component: WorkloadDetailPage },
  { path: '/containers', name: 'containers', component: ContainersPage },
  { path: '/containers/:containerId', name: 'container-detail', component: ContainerDetailPage },
  { path: '/nodes', name: 'nodes', component: NodesPage },
  { path: '/nodes/:nodeId', name: 'node-detail', component: NodeDetailPage },
  { path: '/resources/:type?', name: 'resources', component: ResourcesPage },
  { path: '/maintenance', name: 'maintenance', component: MaintenancePage },
  { path: '/activity', name: 'activity', component: ActivityPage },
  { path: '/settings', name: 'settings', component: SettingsPage },
]

export const router = createRouter({
  history: createWebHistory(),
  routes,
})
