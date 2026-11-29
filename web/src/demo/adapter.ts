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

// Maps the data.js prototype dataset to the real OpenAPI schema types.
// One-way only: prototype shape → API shape. Called from handlers.ts.
//
// The implementation lives in ./adapter/, one module per resource; this module is the public
// surface handlers.ts and the tests import.

export {
  listAgentsData,
  getAgentData,
  listNodesData,
  getNodeData,
  inspectNodeData,
  nodePrunePlanData,
} from './adapter/nodes'
export {
  listWorkloadsData,
  getWorkloadData,
  demoComposeRefreshData,
} from './adapter/workloads'
export {
  listServicesData,
  getServiceData,
  inspectServiceData,
  listServiceRefreshHistoryData,
  listServiceTimelineData,
  getServiceStatsData,
} from './adapter/services'
export {
  listTasksData,
  getTaskData,
} from './adapter/tasks'
export {
  listContainersData,
  getContainerData,
  inspectContainerData,
  getContainerStatsData,
  getContainerHealthData,
} from './adapter/containers'
export {
  listNetworksData,
  getNetworkData,
  listVolumesData,
  listConfigsData,
  getConfigData,
  listSecretsData,
  getSecretData,
} from './adapter/resources'
export {
  listImagesData,
  demoImageSweepData,
  listImageRefreshHistoryData,
  listFailedRefreshHistoryData,
} from './adapter/images'
export {
  listAuditData,
  getAuditData,
  exportAuditData,
} from './adapter/audit'
export {
  listJobsData,
  listMaintenanceRunsData,
  getMaintenanceRunData,
  runJobData,
} from './adapter/maintenance'
export {
  listTerminalSessionsData,
} from './adapter/terminal'
export {
  getMeData,
  demoActionData,
  controllerStatusData,
  getServerInfoData,
} from './adapter/server'
