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

import { defineComponent, h } from 'vue'

type RouteLocation = string | { path: string; query?: Record<string, unknown> }

/** Renders a RouterLink target as the href a real router would produce, query included. */
function toHref(to: RouteLocation): string {
  if (typeof to === 'string') return to
  const qs = Object.entries(to.query ?? {}).map(([k, v]) => `${k}=${String(v)}`).join('&')
  return qs ? `${to.path}?${qs}` : to.path
}

/**
 * RouterLink for tests that do not install the router plugin: a plain anchor whose href is the link
 * target, so a test can read where a link points.
 */
export const routerLinkStub = defineComponent({
  name: 'RouterLink',
  props: { to: { type: [String, Object], required: true } },
  setup(props, { slots }) {
    return () => h('a', { href: toHref(props.to as RouteLocation) }, slots.default?.())
  },
})

/** A stub that renders only its default slot, so the children of a stubbed wrapper still mount. */
export const passThrough = { template: '<div><slot /></div>' }

/**
 * Dropdown menu parts for pages with an action menu. The containers pass their slot through so a
 * leaf DropdownMenuItem stub actually mounts and can be inspected with findAllComponents; an opaque
 * stub on DropdownMenu would not render its slot at all.
 */
export const dropdownStubs = {
  DropdownMenu: passThrough,
  DropdownMenuTrigger: passThrough,
  DropdownMenuContent: passThrough,
  DropdownMenuItem: true,
  DropdownMenuSeparator: true,
}

/** The heavy children every detail page mounts beside its own content. */
export const baseStubs = {
  ConfirmDangerDialog: true,
  ConfirmDialog: true,
  ContainerActionDialog: true,
  ServiceRemoveDialog: true,
  LogsSupport: true,
}
