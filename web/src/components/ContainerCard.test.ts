import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ContainerCard from './ContainerCard.vue'
import type { Container } from '@/api/containers'

const push = vi.fn()

vi.mock('vue-router', () => ({
  useRouter: () => ({ push }),
}))

vi.mock('@tanstack/vue-query', () => ({
  useQueryClient: () => ({ invalidateQueries: vi.fn() }),
}))

vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ error: vi.fn(), success: vi.fn() }),
}))

vi.mock('@/api/mutations', () => ({
  restartContainer: vi.fn(),
}))

vi.mock('@/api/containers', () => ({
  containerKeys: { detail: (id: string) => ['containers', 'detail', id] },
}))

vi.mock('@/api/audit', () => ({
  auditKeys: { all: ['audit'] },
}))

vi.mock('@/api/client', () => ({
  errorMessage: (_err: unknown, fallback: string) => fallback,
}))

const container = {
  containerId: 'ctr-1',
  name: 'api.1.abcdef123456',
  imageRef: 'registry.example/api:latest',
  nodeId: 'node-1',
  status: 'running',
  startedAt: '2026-01-01T00:00:00Z',
} as Container

describe('ContainerCard', () => {
  it('routes swarm containers to workload detail by service id, not display name', async () => {
    push.mockClear()

    const wrapper = mount(ContainerCard, {
      props: {
        container,
        workload: {
          id: 'api-display-name',
          routeId: 'service-123',
          type: 'swarm',
        },
      },
      global: {
        stubs: {
          Button: { template: '<button><slot /></button>' },
          ConfirmDangerDialog: true,
          DriftBadge: true,
          NodeChip: true,
          RuntimeDrawer: true,
          StatusBadge: true,
          TypeChip: true,
          UpdateBadge: true,
        },
      },
    })

    await wrapper.get('[role="button"]').trigger('click')

    expect(push).toHaveBeenCalledWith('/workloads/service-123')
  })
})
