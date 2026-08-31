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
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { CheckCircle, AlertCircle } from '@lucide/vue'

// available is `boolean | null` rather than an optional boolean on purpose: Vue casts an absent
// Boolean-typed prop to false, so a caller that simply does not know — every one of them, since
// availability is derived from the driver — was reporting "Unsupported" and hiding the logs button.
// A nullable type disables that casting, and an absent value stays unknown.
const props = withDefaults(defineProps<{
  driver?: string | null
  available?: boolean | null
  blocked?: boolean
}>(), {
  driver: null,
  available: null,
})

const emit = defineEmits<{ 'open-logs': [] }>()

const { t } = useI18n()

const SUPPORTED_DRIVERS = ['json-file', 'journald', 'local']

function driverAvailable(driver: string | null | undefined): boolean | null {
  if (!driver) return null
  return SUPPORTED_DRIVERS.includes(driver)
}

const logStatus = computed<'available' | 'unsupported' | 'unknown'>(() => {
  const avail = props.available ?? driverAvailable(props.driver)
  if (avail === true) return 'available'
  if (avail === false) return 'unsupported'
  return 'unknown'
})
</script>

<template>
  <div class="logsupport">
    <div class="ls-row">
      <span class="ls-k">{{ t('detail.logs.driver') }}</span>
      <span class="ls-v mono">{{ driver ?? '—' }}</span>
    </div>
    <div class="ls-row">
      <span class="ls-k">{{ t('detail.logs.available') }}</span>
      <span
        v-if="logStatus === 'available'"
        class="ls-yes"
      >
        <CheckCircle :size="13" /> {{ t('detail.logs.yes') }}
      </span>
      <span
        v-else-if="logStatus === 'unsupported'"
        class="ls-no"
      >
        <AlertCircle :size="13" /> {{ t('detail.logs.no') }}
      </span>
      <span
        v-else
        class="ls-v"
      >—</span>
    </div>
    <p
      v-if="logStatus === 'unsupported' && driver"
      class="ls-note"
    >
      {{ t('detail.logs.unsupportedNote', { driver }) }}
    </p>
    <button
      v-if="logStatus !== 'unsupported' && !blocked"
      class="link-btn"
      @click="emit('open-logs')"
    >
      {{ t('detail.logs.open') }}
    </button>
  </div>
</template>

<style scoped>
.mono { font-family: var(--font-mono); font-size: var(--text-caption); }
</style>
