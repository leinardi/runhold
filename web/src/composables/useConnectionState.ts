import { ref } from 'vue'

export const isConnected = ref(false)
export const isReconnecting = ref(false)

export function useConnectionState() {
  return { isConnected, isReconnecting }
}
