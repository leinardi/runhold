import { useRouter } from 'vue-router'
import { toast } from 'vue-sonner'

export function useToast() {
  const router = useRouter()

  // fallow-ignore-next-line complexity
  function success(message: string, opts?: { actionLabel?: string; actionTo?: string }) {
    toast.success(message, {
      action:
        opts?.actionLabel && opts?.actionTo
          ? { label: opts.actionLabel, onClick: () => router.push(opts.actionTo!) }
          : undefined,
    })
  }

  function error(message: string) {
    toast.error(message)
  }

  return { success, error }
}
