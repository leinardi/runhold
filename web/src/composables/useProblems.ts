import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { useQuery } from '@tanstack/vue-query'
import { WifiOff } from '@lucide/vue'
import { queryKeys } from '@/composables/useQueryKeys'
import { listServices } from '@/api/services'
import { listAgents } from '@/api/agents'

export type Problem = {
  icon: typeof WifiOff
  severity: 'danger' | 'warn'
  title: string
  detail: string
  kind: string
  navigate: () => void
}

export function useProblems() {
  const router = useRouter()

  const { data: servicesData } = useQuery({
    queryKey: queryKeys.services(),
    queryFn: () => listServices({ limit: 200 }),
  })

  const { data: agentsData } = useQuery({
    queryKey: queryKeys.agents(),
    queryFn: () => listAgents(),
  })

  const problems = computed<Problem[]>(() => {
    const out: Problem[] = []

    for (const svc of servicesData.value?.items ?? []) {
      const desired = svc.replicasDesired ?? 0
      const running = svc.replicasRunning ?? 0
      if (desired > 0 && running < desired) {
        out.push({
          icon: WifiOff,
          severity: 'danger',
          title: svc.name,
          detail: `${running}/${desired} replicas running`,
          kind: 'replica deficit',
          navigate: () => router.push(`/workloads/${svc.serviceId}`),
        })
      }
    }

    for (const agent of agentsData.value ?? []) {
      if (agent.status === 'offline') {
        out.push({
          icon: WifiOff,
          severity: 'warn',
          title: agent.displayName || agent.hostname,
          detail: 'agent offline',
          kind: 'agent offline',
          navigate: () => router.push('/nodes'),
        })
      }
    }

    return out
  })

  return { problems, count: computed(() => problems.value.length) }
}
