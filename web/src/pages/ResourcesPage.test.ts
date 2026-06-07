import { reactive } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import ResourcesPage from './ResourcesPage.vue'

const push = vi.fn()
const route = reactive({ params: { type: 'volumes' as string | undefined } })

vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => ({ push }),
}))

vi.mock('@tanstack/vue-query', () => ({
  useQuery: () => ({ data: { value: { items: [] } } }),
}))

vi.mock('@/api/swarmResources', () => ({
  configKeys: { list: () => ['configs', 'list'] },
  listConfigs: vi.fn(),
  listNetworks: vi.fn(),
  listSecrets: vi.fn(),
  networkKeys: { list: () => ['networks', 'list'] },
  secretKeys: { list: () => ['secrets', 'list'] },
}))

vi.mock('@/api/volumes', () => ({
  listVolumes: vi.fn(),
  volumeKeys: { list: () => ['volumes', 'list'] },
}))

describe('ResourcesPage routing', () => {
  it('uses the route type param as the active tab', () => {
    const wrapper = mount(ResourcesPage, {
      global: {
        stubs: {
          EmptyState: true,
          SearchInput: true,
        },
      },
    })

    expect(wrapper.get('button.active').text()).toContain('Volumes')
  })

  it('pushes a resource route when changing tabs', async () => {
    push.mockClear()
    const wrapper = mount(ResourcesPage, {
      global: {
        stubs: {
          EmptyState: true,
          SearchInput: true,
        },
      },
    })

    await wrapper.get('button:nth-of-type(3)').trigger('click')

    expect(push).toHaveBeenCalledWith('/resources/configs')
  })
})
