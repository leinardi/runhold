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

import { ref, reactive } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { makeTestI18n } from '@/test/i18n'
import ResourcesPage from './ResourcesPage.vue'

const push = vi.fn()
const route = reactive({ params: { type: 'volumes' as string | undefined } })

vi.mock('vue-router', () => ({
  useRoute: () => route,
  useRouter: () => ({ push }),
}))

vi.mock('@tanstack/vue-query', () => ({
  useQuery: () => ({ data: ref({ items: [] }), isLoading: ref(false), error: ref(null) }),
  useQueryClient: () => ({ invalidateQueries: vi.fn() }),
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

const stubs = {
  EmptyState: true,
  SearchInput: true,
}

describe('ResourcesPage routing', () => {
  it('uses the route type param as the active tab', () => {
    const wrapper = mount(ResourcesPage, { global: { stubs, plugins: [makeTestI18n()] } })
    expect(wrapper.get('button.active').text()).toContain('Volumes')
  })

  it('pushes a resource route when clicking the Configs tab', async () => {
    push.mockClear()
    const wrapper = mount(ResourcesPage, { global: { stubs, plugins: [makeTestI18n()] } })
    const configsTab = wrapper.findAll('button.tab').find((b) => b.text().includes('Configs'))
    await configsTab!.trigger('click')
    expect(push).toHaveBeenCalledWith('/resources/configs')
  })

  it('pushes a resource route when clicking the Networks tab', async () => {
    push.mockClear()
    const wrapper = mount(ResourcesPage, { global: { stubs, plugins: [makeTestI18n()] } })
    const networksTab = wrapper.findAll('button.tab').find((b) => b.text().includes('Networks'))
    await networksTab!.trigger('click')
    expect(push).toHaveBeenCalledWith('/resources/networks')
  })
})
