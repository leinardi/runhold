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
  RunOutcome — shared icon+label vocabulary for maintenance run/target results.
  Never conveys meaning via color alone (icon + label always present). Styled by
  .run-outcome in styles/badges.css, which the "Running" placeholders share.
-->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { CheckCircle, AlertTriangle, MinusCircle, XCircle, CircleDashed } from '@lucide/vue'
import type { Outcome } from '@/lib/maintenanceOutcome'

const props = defineProps<{
  outcome: Outcome
  label?: string
}>()

const { t } = useI18n()

const icon = computed(() => ({
  ok: CheckCircle,
  warn: AlertTriangle,
  skip: MinusCircle,
  fail: XCircle,
  would: CircleDashed,
  interrupted: AlertTriangle,
  notStarted: MinusCircle,
  unresolved: AlertTriangle,
}[props.outcome]))

// The shutdown's outcomes borrow an existing tone; only their labels are their own.
const tone = computed(() => ({
  ok: 'ok',
  warn: 'warn',
  skip: 'skip',
  fail: 'fail',
  would: 'would',
  interrupted: 'warn',
  notStarted: 'skip',
  unresolved: 'warn',
}[props.outcome]))

// eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
const defaultLabel = computed(() => t(`maintenance.outcome.${props.outcome}`))
</script>

<template>
  <span
    class="run-outcome"
    :class="tone"
  >
    <component
      :is="icon"
      :size="13"
      aria-hidden="true"
    />
    {{ label ?? defaultLabel }}
  </span>
</template>
