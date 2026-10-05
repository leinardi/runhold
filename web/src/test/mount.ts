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

import { afterEach } from 'vitest'
import { mount, type ComponentMountingOptions, type VueWrapper } from '@vue/test-utils'
import type { Component, Plugin } from 'vue'
import { makeTestI18n } from '@/test/i18n'

/** What a test varies when it mounts a component; everything else is the shared default. */
export interface MountOptions {
  props?: Record<string, unknown>
  /** Attributes a parent would pass through, for components that forward them by hand. */
  attrs?: Record<string, unknown>
  slots?: ComponentMountingOptions<Component>['slots']
  stubs?: NonNullable<ComponentMountingOptions<Component>['global']>['stubs']
  /**
   * Attach the wrapper to document.body. Keyboard shortcuts are located by where their component
   * sits in the document, and portalled dialogs render into the body, so only the tests that
   * exercise either need it.
   */
  attach?: boolean
  /** Further plugins to install, such as the real router from test/router.ts. */
  plugins?: PluginEntry[]
}

/** A plugin as `global.plugins` takes it: the plugin alone, or the plugin with its options. */
export type PluginEntry = Plugin | [Plugin, ...unknown[]]

// Every wrapper mounted through these helpers is unmounted after its test. Portalled dialogs and
// shortcut registrations live in the document, so a wrapper left mounted would keep answering for
// the next test: an open dialog leaked from an earlier test decides which surface owns the
// keyboard, and the next test's page would answer no keys at all.
const mounted: VueWrapper[] = []

afterEach(() => {
  // A test that unmounts on purpose (to prove the page stops answering) has already done it.
  for (const wrapper of mounted.splice(0)) {
    if (!wrapper.vm.$.isUnmounted) wrapper.unmount()
  }
})

/**
 * Mounts component with the test i18n instance plus extraPlugins, and registers the wrapper for
 * unmounting after the test. The query-aware entry point in mountQuery.ts builds on this.
 */
export function mountTracked(
  component: Component,
  options: MountOptions = {},
  extraPlugins: PluginEntry[] = [],
): VueWrapper {
  const wrapper = mount(component, {
    props: options.props,
    attrs: options.attrs,
    slots: options.slots,
    attachTo: options.attach ? document.body : undefined,
    global: {
      stubs: options.stubs,
      plugins: [makeTestI18n(), ...extraPlugins, ...(options.plugins ?? [])] as never,
    },
  }) as VueWrapper

  mounted.push(wrapper)

  return wrapper
}

/**
 * Mounts component with only the test i18n instance installed. For tests that mock
 * @tanstack/vue-query wholesale, or whose component reads no queries.
 */
export function mountWithI18n(component: Component, options: MountOptions = {}): VueWrapper {
  return mountTracked(component, options)
}
