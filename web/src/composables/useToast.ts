import { ref } from 'vue'

export type ToastVariant = 'success' | 'error'

export interface Toast {
  id: number
  variant: ToastVariant
  message: string
  actionLabel?: string
  actionTo?: string
}

let _nextId = 0
const toasts = ref<Toast[]>([])

export function useToast() {
  function add(toast: Omit<Toast, 'id'>, autoDismiss = true) {
    const id = _nextId++
    toasts.value.push({ ...toast, id })
    if (autoDismiss && toast.variant !== 'error') {
      setTimeout(() => remove(id), 4000)
    }
    return id
  }

  function success(message: string, opts?: { actionLabel?: string; actionTo?: string }) {
    return add({ variant: 'success', message, ...opts })
  }

  function error(message: string) {
    return add({ variant: 'error', message }, false)
  }

  function remove(id: number) {
    const idx = toasts.value.findIndex((t) => t.id === id)
    if (idx !== -1) toasts.value.splice(idx, 1)
  }

  return { toasts, add, success, error, remove }
}
