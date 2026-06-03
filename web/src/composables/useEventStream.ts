import { onMounted, onUnmounted } from 'vue'
import { useQueryClient } from '@tanstack/vue-query'
import { useAuthToken } from '@/api/auth'
import { dispatchLogChunk, dispatchLogEnd } from '@/api/logs'
import { isConnected, isReconnecting } from './useConnectionState'
import { queryKeys } from './useQueryKeys'

const WS_URL = `${window.location.protocol === 'https:' ? 'wss' : 'ws'}://${window.location.host}/api/stream/events`

const BACKOFF_BASE = 1000
const BACKOFF_MAX = 30_000

interface EventEnvelope {
  type: string
  payload?: {
    id?: string
    serviceId?: string
    containerId?: string
    nodeId?: string
    agentId?: string
  }
}

let ws: WebSocket | null = null
let attempt = 0
let reconnectTimer: ReturnType<typeof setTimeout> | null = null
let refCount = 0

function backoffDelay(n: number): number {
  return Math.min(BACKOFF_BASE * 2 ** n, BACKOFF_MAX)
}

function connect(queryClient: ReturnType<typeof useQueryClient>, token: string | null) {
  if (ws && ws.readyState < WebSocket.CLOSING) return

  const url = token ? `${WS_URL}?token=${encodeURIComponent(token)}` : WS_URL
  ws = new WebSocket(url)

  ws.onopen = () => {
    isConnected.value = true
    isReconnecting.value = false
    attempt = 0
  }

  ws.onmessage = (event: MessageEvent<string>) => {
    let envelope: EventEnvelope
    try {
      envelope = JSON.parse(event.data) as EventEnvelope
    } catch {
      return
    }

    const { type, payload } = envelope

    switch (type) {
      case 'inventory.updated':
        void queryClient.invalidateQueries({ queryKey: queryKeys.services() })
        void queryClient.invalidateQueries({ queryKey: queryKeys.nodes() })
        void queryClient.invalidateQueries({ queryKey: queryKeys.containers() })
        break
      case 'service.status_changed':
        if (payload?.serviceId) {
          void queryClient.invalidateQueries({ queryKey: queryKeys.service(payload.serviceId) })
        }
        void queryClient.invalidateQueries({ queryKey: queryKeys.services() })
        break
      case 'container.status_changed':
        if (payload?.containerId) {
          void queryClient.invalidateQueries({ queryKey: queryKeys.container(payload.containerId) })
        }
        void queryClient.invalidateQueries({ queryKey: queryKeys.containers() })
        break
      case 'agent.status_changed':
        void queryClient.invalidateQueries({ queryKey: queryKeys.agents() })
        break
      case 'audit.event':
        void queryClient.invalidateQueries({ queryKey: queryKeys.audit() })
        break
      case 'logs.chunk': {
        const chunk = payload as unknown as { streamId: string; lines: { line: string }[] }
        if (chunk?.streamId) dispatchLogChunk(chunk.streamId, chunk.lines ?? [])
        break
      }
      case 'logs.end': {
        const end = payload as unknown as { streamId: string }
        if (end?.streamId) dispatchLogEnd(end.streamId)
        break
      }
    }
  }

  ws.onclose = () => {
    isConnected.value = false
    if (refCount > 0) {
      schedule(queryClient, token)
    }
  }

  ws.onerror = () => {
    ws?.close()
  }
}

function schedule(queryClient: ReturnType<typeof useQueryClient>, token: string | null) {
  if (reconnectTimer) return
  isReconnecting.value = true
  reconnectTimer = setTimeout(() => {
    reconnectTimer = null
    attempt++
    connect(queryClient, token)
  }, backoffDelay(attempt))
}

function disconnect() {
  if (reconnectTimer) {
    clearTimeout(reconnectTimer)
    reconnectTimer = null
  }
  ws?.close()
  ws = null
  isConnected.value = false
  isReconnecting.value = false
}

export function useEventStream() {
  if (import.meta.env.VITE_DEMO) {
    // No WebSocket in demo mode; mark connected so the error banner stays hidden.
    onMounted(() => { isConnected.value = true })
    return
  }

  const queryClient = useQueryClient()
  const { getToken } = useAuthToken()

  onMounted(() => {
    refCount++
    if (refCount === 1) {
      connect(queryClient, getToken())
    }
  })

  onUnmounted(() => {
    refCount--
    if (refCount === 0) {
      disconnect()
    }
  })
}
