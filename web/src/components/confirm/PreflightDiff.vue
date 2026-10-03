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

<!-- The running → resolved digest block of a preflight: two labelled rows on the shared .digline
     grid (styles/forensics.css), so "exactly what changes" reads the same here as in Forensics. -->
<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { ArrowRight } from '@lucide/vue'
import type { PreflightDiffData } from './types'

defineProps<{ diff: PreflightDiffData }>()

const { t } = useI18n()
</script>

<template>
  <div class="pf-diff">
    <div class="digline">
      <span class="tag">{{ t('dialogs.digestRefresh.running') }}</span>
      <code class="hash declared">{{ diff.from }}</code>
    </div>
    <div class="digline">
      <!-- The arrow lives inside the label, pointing from the label column at the digest the
           refresh resolved to. -->
      <span class="tag">
        {{ t('dialogs.digestRefresh.resolved') }}
        <span
          class="arrow"
          aria-hidden="true"
        >
          <ArrowRight :size="14" />
        </span>
      </span>
      <code :class="['hash', diff.same ? 'same' : 'diff']">{{ diff.to }}</code>
    </div>
    <p
      v-if="diff.reference"
      class="pf-diff-ref"
    >
      {{ t('dialogs.digestRefresh.reference') }}
      <code>{{ diff.reference }}</code>
      {{ t('dialogs.digestRefresh.unchanged') }}
    </p>
    <p
      v-if="diff.note"
      class="pf-diff-ref"
    >
      {{ diff.note }}
    </p>
  </div>
</template>
