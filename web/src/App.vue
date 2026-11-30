<!--
  - This file is part of Runhold.
  -
  - Copyright (c) 2026 Roberto Leinardi
  -
  - Runhold is free software: you can redistribute it and/or modify
  - it under the terms of the GNU General Public License as published by
  - the Free Software Foundation, either version 3 of the License, or
  - (at your option) any later version.
  -
  - Runhold is distributed in the hope that it will be useful,
  - but WITHOUT ANY WARRANTY; without even the implied warranty of
  - MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
  - GNU General Public License for more details.
  -
  - You should have received a copy of the GNU General Public License
  - along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
  -->

<script setup lang="ts">
import { onMounted } from 'vue'
import AppShell from '@/layouts/AppShell.vue'
import { Toaster } from '@/components/ui/sonner'
import { useTheme } from '@/composables/useTheme'
import { useDensity } from '@/composables/useDensity'
import { useReducedMotion } from '@/composables/useReducedMotion'
import { useLocale } from '@/composables/useLocale'
import { useSession } from '@/composables/useSession'

const { initTheme } = useTheme()
const { initDensity } = useDensity()
const { initReducedMotion } = useReducedMotion()
const { initLocale } = useLocale()
const { loadSession } = useSession()

// Before the first render, not on mount, so a stored Italian never paints a frame in English.
initLocale()

onMounted(() => {
  initTheme()
  initDensity()
  initReducedMotion()
  void loadSession()
})
</script>

<template>
  <AppShell>
    <RouterView />
  </AppShell>
  <Toaster
    close-button
    close-button-position="top-right"
    position="bottom-right"
    offset="var(--space-5)"
    mobile-offset="var(--space-4)"
  />
</template>
