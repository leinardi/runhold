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

// Demo-build connectivity simulation, driven by the sidebar's Demo state switch.
//
// It flips the real connection model rather than a parallel one, so what the switch shows — the
// connection-lost banner, the red health pill, disabled mutations over cached data — is the same
// code an operator hits when a controller actually goes away. Never imported outside demo builds:
// no operator-facing control may fake connectivity.

import {
  isReconnecting,
  recordHeartbeat,
  recordProbeFailure,
  recordProbeSuccess,
  resetRetry,
  scheduleRetry,
  streamConnected,
} from '@/composables/useConnectionState'
import { controllerStatus } from '@/composables/useControllerProbe'
import { controllerStatusData } from './adapter'
import { demoControllerLost } from './controllerLost'

export { demoControllerLost }

let retryTimer: ReturnType<typeof setTimeout> | null = null

// Stands in for the event stream's reconnect loop, which the demo never opens: each retry falls due
// and fails while the loss lasts, so the banner counts down and the attempt climbs as it would.
function scheduleDemoRetry(): void {
  retryTimer = setTimeout(scheduleDemoRetry, scheduleRetry())
}

function clearDemoRetry(): void {
  if (retryTimer) clearTimeout(retryTimer)
  retryTimer = null
  resetRetry()
}

export function setDemoControllerLost(lost: boolean): void {
  demoControllerLost.value = lost
  clearDemoRetry()

  if (lost) {
    // Immediate, rather than waiting out the probe's interval: demoFetch now fails every request,
    // so the probe keeps confirming this on its own timer.
    controllerStatus.value = null
    recordProbeFailure('demo: simulated controller loss')
    streamConnected.value = false
    isReconnecting.value = true
    scheduleDemoRetry()

    return
  }

  isReconnecting.value = false
  streamConnected.value = true
  recordHeartbeat()
  controllerStatus.value = controllerStatusData()
  recordProbeSuccess(true)
}
