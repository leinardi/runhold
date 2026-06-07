import { computed } from 'vue'
import { useRouter } from 'vue-router'
import { useQuery } from '@tanstack/vue-query'
import { WifiOff } from '@lucide/vue'
import { serviceKeys, listServices } from '@/api/services'
import type { Service } from '@/api/services'
import { agentKeys, listAgents } from '@/api/agents'
import type { Agent } from '@/api/agents'

type Problem = {
  icon: typeof WifiOff
  severity: 'danger' | 'warn'
  title: string
  detail: string
  kind: string
  navigate: () => void
}

// fallow-ignore-next-line complexity
function replicaDeficitProblems(services: Service[], navigate: (id: string) => void): Problem[] {
  return services.flatMap((svc) => {
    const desired = svc.replicasDesired ?? 0
    const running = svc.replicasRunning ?? 0
    if (desired <= 0 || running >= desired) return []
    return [{
      icon: WifiOff,
      severity: 'danger' as const,
      title: svc.name,
      detail: `${running}/${desired} replicas running`,
      kind: 'replica deficit',
      navigate: () => navigate(svc.serviceId),
    }]
  })
}

function agentOfflineProblems(agents: Agent[], navigate: () => void): Problem[] {
  return agents
    .filter((a) => a.status === 'offline')
    .map((a) => ({
      icon: WifiOff,
      severity: 'warn' as const,
      title: a.displayName || a.hostname,
      detail: 'agent offline',
      kind: 'agent offline',
      navigate,
    }))
}

export function useProblems() {
  const router = useRouter()

  const { data: servicesData } = useQuery({
    queryKey: serviceKeys.list(),
    queryFn: ({ signal }) => listServices({ limit: 200 }, signal),
  })

  const { data: agentsData } = useQuery({
    queryKey: agentKeys.list(),
    queryFn: ({ signal }) => listAgents(signal),
  })

  const problems = computed<Problem[]>(() => [
    ...replicaDeficitProblems(
      servicesData.value?.items ?? [],
      (id) => { void router.push(`/workloads/${id}`) },
    ),
    ...agentOfflineProblems(
      agentsData.value ?? [],
      () => { void router.push('/nodes') },
    ),
  ])

  return { problems, count: computed(() => problems.value.length) }
}
