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
  ConfirmConsequences — the part of a confirmation that states the effect: the "What will happen"
  list, then (through the default slot) whatever the dialog puts between the effect and its limits,
  then where the action lands and the IaC reassurance.

  Several roots on purpose: the dialog lays its sections out on its own grid, and a wrapper here would
  make these four one grid row with no gap between them.
-->

<script setup lang="ts">
import { useI18n } from 'vue-i18n'

defineProps<{
  whatWillHappen?: Array<{ kind: 'info' | 'warning' | 'destructive'; text: string }> | null
  scope?: 'cluster' | 'node'
  scopeNode?: string
  mayBeRecreated?: boolean
  /** The IaC line is a promise about what the action leaves alone, so a blocked action makes none. */
  showIacNote: boolean
}>()

const { t } = useI18n()
</script>

<template>
  <div
    v-if="whatWillHappen?.length"
    class="pf-meta-section"
  >
    <p class="pf-meta-title">
      {{ t('dialogs.confirm.whatWillHappen.title') }}
    </p>
    <ul class="pf-consequences">
      <li
        v-for="(item, idx) in whatWillHappen"
        :key="idx"
        :class="['pf-consequence', `pf-consequence--${item.kind}`]"
      >
        {{ item.text }}
      </li>
    </ul>
  </div>

  <slot />

  <p
    v-if="scope"
    class="pf-scope"
  >
    {{
      scope === 'cluster'
        ? t('dialogs.confirm.scope.cluster')
        : t('dialogs.confirm.scope.node', { node: scopeNode ?? t('dialogs.confirm.scope.thisNode') })
    }}
  </p>

  <p
    v-if="showIacNote"
    class="iac-note"
  >
    {{ mayBeRecreated ? t('dialogs.confirm.iacRecreate') : t('dialogs.confirm.iacNote') }}
  </p>
</template>

<style scoped>
.pf-scope {
  font-size: var(--text-sm);
  color: var(--fg-muted);
  margin: 0;
}

.pf-consequences {
  list-style: none;
  padding: 0;
  margin: 0;
  display: flex;
  flex-direction: column;
  gap: var(--space-1);
}

.pf-consequence {
  font-size: var(--text-sm);
  padding-left: var(--space-3);
  position: relative;
}

.pf-consequence::before {
  content: '·';
  position: absolute;
  left: 0;
}

.pf-consequence--warning {
  color: var(--warn);
}

.pf-consequence--destructive {
  color: var(--danger);
}

.iac-note {
  font-size: var(--text-caption);
  color: var(--fg-faint);
  margin: 0;
}
</style>
