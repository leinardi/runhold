import { onMounted, onUnmounted } from 'vue'
import { useQueryClient } from '@tanstack/vue-query'
import { useAuthToken } from '@/api/auth'
import { serviceKeys } from '@/api/services'
import { nodeKeys } from '@/api/nodes'
import { containerKeys } from '@/api/containers'
import { agentKeys } from '@/api/agents'
import { auditKeys } from '@/api/audit'
import { dispatchLogChunk, dispatchLogEnd } from '@/api/logEvents'
import { isConnected, isReconnecting } from './useConnectionState'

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

type Payload = EventEnvelope['payload']
type EventHandler = (payload: Payload) => void

function buildHandlers(queryClient: ReturnType<typeof useQueryClient>): Record<string, EventHandler> {
  return {
    'inventory.updated': () => {
      void queryClient.invalidateQueries({ queryKey: serviceKeys.all })
      void queryClient.invalidateQueries({ queryKey: nodeKeys.all })
      void queryClient.invalidateQueries({ queryKey: containerKeys.all })
    },
    'service.status_changed': (p) => {
      if (p?.serviceId) void queryClient.invalidateQueries({ queryKey: serviceKeys.detail(p.serviceId) })
      void queryClient.invalidateQueries({ queryKey: serviceKeys.all })
    },
    'container.status_changed': (p) => {
      if (p?.containerId) void queryClient.invalidateQueries({ queryKey: containerKeys.detail(p.containerId) })
      void queryClient.invalidateQueries({ queryKey: containerKeys.all })
    },
    'agent.status_changed': () => void queryClient.invalidateQueries({ queryKey: agentKeys.all }),
    'audit.event': () => void queryClient.invalidateQueries({ queryKey: auditKeys.all }),
    'logs.chunk': (p) => {
      const chunk = p as unknown as { streamId: string; lines: { line: string }[] }
      if (chunk?.streamId) dispatchLogChunk(chunk.streamId, chunk.lines ?? [])
    },
    'logs.end': (p) => {
      const end = p as unknown as { streamId: string }
      if (end?.streamId) dispatchLogEnd(end.streamId)
    },
  }
}

function connect(queryClient: ReturnType<typeof useQueryClient>, token: string | null) {
  if (ws && ws.readyState < WebSocket.CLOSING) return

  const url = token ? `${WS_URL}?token=${encodeURIComponent(token)}` : WS_URL
  ws = new WebSocket(url)
  const handlers = buildHandlers(queryClient)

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
    handlers[envelope.type]?.(envelope.payload)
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
