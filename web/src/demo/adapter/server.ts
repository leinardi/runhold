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

import { slugToId } from '../ids'
import { relativeToISO } from '../time'
import { DL } from '../dataset'
import { maintRunId, type Me, type ActionAccepted, type ServerInfo, type ControllerStatus } from './mappers'
import { ALL_AGENTS } from './indexes'
import { mapRunStatus } from './maintenance'

export function getMeData(): Me {
  return {
    subject: 'demo-admin',
    displayName: 'roberto',
    role: 'admin',
    source: 'demo',
  }
}

/**
 * Two live terminal sessions, one attached and one detached — the state the Settings list exists
 * to make visible, since a detached session is exactly the one nobody is looking at.
 *
 * No terminal output appears here, and none ever will: session contents leave the controller only
 * through an authenticated owner's terminal WebSocket.
 */
export function demoActionData(): ActionAccepted {
  return {
    operationId: slugToId('op:' + Date.now()),
    status: 'accepted',
    message: 'Demo mode — no action taken',
  }
}

// The controller's own health, in demo: healthy, because the fixture controller is not broken and
// the console's three connection states are shown by the states of the data, not by pretending the
// demo backend is failing. Agent counts come from the same fixtures the Nodes page reads, so the
// popover and that page cannot disagree.
export function controllerStatusData(): ControllerStatus {
  const counts = ALL_AGENTS.reduce(
    (acc, agent) => {
      if (agent.status === 'online') acc.online += 1
      else if (agent.status === 'degraded') acc.degraded += 1
      else acc.offline += 1

      return acc
    },
    { online: 0, degraded: 0, offline: 0 },
  )

  // Matched on the job id, not the label: `job` holds display text ("Scan images (monitor-only)").
  const lastScanRun = DL.maintenanceRuns.find(run => run.jobId === 'image-scan')

  return {
    // The fixture's agents report bare build numbers, and the controller expects its own build.
    version: '0.9.0',
    targetAgentVersion: '0.9.0',
    startedAt: relativeToISO('6h'),
    uptimeSeconds: 6 * 60 * 60,
    db: { ok: true, latencyMs: 0.8 },
    // The fixture holds no revoked agent: every demo host is one an operator is still watching,
    // and a revoked row would be a retired credential nothing in the tour refers to.
    agents: { total: ALL_AGENTS.length, ...counts, revoked: 0 },
    lastScan: lastScanRun
      ? {
        runId: maintRunId(`${lastScanRun.jobId}:status`),
        // The API vocabulary, through the same mapping the run projection uses: the fixture's own
        // ok/warn/fail is not a word this endpoint ever emits.
        status: mapRunStatus(lastScanRun.outcome),
        finishedAt: relativeToISO('12m'),
      }
      : null,
    auditSinks: [{ type: 'file', target: '/var/log/runhold/audit.jsonl', healthy: true }],
    stream: { heartbeatIntervalSeconds: 15 },
  }
}

export function getServerInfoData(): ServerInfo {
  return {
    authMode: 'api_tokens',
    apiTokens: [
      { name: 'admin-token', role: 'admin' },
      { name: 'ci-viewer', role: 'viewer' },
    ],
    imagePolicyDefault: 'digest-refresh',
    registryHosts: ['registry.example.com', 'ghcr.io'],
  }
}
