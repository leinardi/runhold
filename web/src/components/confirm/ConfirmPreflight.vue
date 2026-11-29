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

<!--
  The dangerous-action preflight (actions-and-edge-cases.md): the blast radius named BEFORE anything
  runs. The caller's rows (or its slot) come first; the Blocked? verdict is always the last row, so
  the answer sits directly above the switch that can change it.
-->
<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import PreflightDiff from './PreflightDiff.vue'
import PreflightRow from './PreflightRow.vue'
import type { ConfirmOverride, PreflightRows } from './types'

withDefaults(defineProps<{
  rows?: PreflightRows | null
  verdict: 'ok' | 'bad' | 'overridden'
  /** The reason shown after "Yes —" on a bad verdict. */
  reason?: string
  remedy?: string
  /** Renders the switch. ConfirmDialog leaves it out whenever a hard block is present. */
  override?: ConfirmOverride | null
}>(), {
  rows: null,
  reason: undefined,
  remedy: undefined,
  override: null,
})

const overridden = defineModel<boolean>('overridden', { required: true })

const { t } = useI18n()
</script>

<template>
  <div class="preflight">
    <slot>
      <template v-if="rows">
        <PreflightRow
          v-if="rows.usedBy"
          :label="t('dialogs.confirm.preflight.usedBy')"
          :value="rows.usedBy"
        />
        <PreflightRow
          v-if="rows.protectedLabels"
          :label="t('dialogs.confirm.preflight.protectedLabels')"
          :value="rows.protectedLabels"
          mono
        />
        <PreflightRow
          v-if="rows.policy"
          :label="t('dialogs.confirm.preflight.policy')"
          :value="rows.policy"
        />
        <PreflightRow
          v-if="rows.lastSeen"
          :label="t('dialogs.confirm.preflight.lastSeen')"
          :value="rows.lastSeen"
        />
        <PreflightDiff
          v-if="rows.diff"
          :diff="rows.diff"
        />
        <PreflightRow
          v-if="rows.willHappen?.length"
          :label="t('dialogs.confirm.preflight.willHappen')"
        >
          <template v-if="Array.isArray(rows.willHappen)">
            <span
              v-for="(line, idx) in rows.willHappen"
              :key="idx"
              class="pf-line"
            >{{ line }}</span>
          </template>
          <template v-else>
            {{ rows.willHappen }}
          </template>
        </PreflightRow>
      </template>
    </slot>

    <div
      class="pf-row"
      :class="{ 'is-blocked': verdict === 'bad' }"
    >
      <span class="pf-k">{{ t('dialogs.confirm.preflight.blocked') }}</span>
      <span
        v-if="verdict === 'bad'"
        class="pf-v bad"
      >
        {{ t('dialogs.confirm.verdict.blocked', { reason }) }}
        <span
          v-if="remedy"
          class="pf-remedy"
        >{{ remedy }}</span>
      </span>
      <span
        v-else
        class="pf-v ok"
      >
        {{ verdict === 'overridden' ? t('dialogs.confirm.verdict.overridden') : t('dialogs.confirm.verdict.ok') }}
      </span>
    </div>

    <label
      v-if="override"
      class="pf-override"
    >
      <input
        v-model="overridden"
        type="checkbox"
      >
      <span>
        <b>{{ override.label }}</b>
        <span class="pf-audit">{{ override.detail ?? t('dialogs.confirm.preflight.overrideDetail') }}</span>
      </span>
    </label>
  </div>
</template>
