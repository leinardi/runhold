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
import { releaseStatusNoteKey, type ReleaseInfo } from '@/lib/releaseStatus'

// The "Newer release visible" half of an Image panel (ui/workloads.md). Every version named here
// exists somewhere else and Runhold will not adopt any of them — moving a workload onto one means
// changing a declared reference, which is the deployment's change to make. The chips are violet
// (.pill.release), the family reserved for release awareness, and carry no action.
const props = defineProps<{ release?: ReleaseInfo }>()

const { t } = useI18n()

// A target that turned detection off shows no chips even though the row it shares with other
// targets still carries them: the API overrides only the status for that target (releaseview.Build),
// so suppressing the versions is this panel's job. Showing them would answer a question this
// workload's policy says not to ask.
const candidates = computed(() => {
  if (props.release?.status === 'disabled') return []

  return props.release?.candidates ?? []
})

// The note replaces the chip list when there is nothing to list, so an operator is never left
// guessing whether detection ran. "Nothing newer" and "could not find out" are different answers
// and each gets its own sentence.
const note = computed(() => {
  if (candidates.value.length) return null

  const key = releaseStatusNoteKey(props.release?.status)

  // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
  return key ? t(key) : null
})

// Nothing to show is not a panel. A state with neither chips nor a sentence — a status this build
// has no message for — would otherwise render a heading with empty space under it.
const shown = computed(() => !!candidates.value.length || !!note.value)
</script>

<template>
  <div
    v-if="shown"
    class="release-panel"
  >
    <!-- The heading claims a newer release is visible, so it appears only when one is: a state with
         nothing newer says so in its own sentence instead. -->
    <div
      v-if="candidates.length"
      class="section-label"
    >
      {{ t('workloads.detail.release.title') }}
    </div>
    <div
      v-if="candidates.length"
      class="chiplist"
    >
      <span
        v-for="candidate in candidates"
        :key="candidate.tag"
        class="pill release"
      >
        <span class="d" />
        <!-- A major is the one candidate whose adoption Runhold can never help with, so the chip
             says so rather than leaving the operator to infer it from the version numbers. -->
        {{ candidate.kind === 'major'
          ? t('workloads.detail.release.majorNote', { tag: candidate.tag })
          : t('workloads.detail.release.available', { tag: candidate.tag }) }}
      </span>
    </div>
    <p
      v-else
      class="release-note"
    >
      {{ note }}
    </p>
  </div>
</template>

<style scoped>
.release-panel {
  margin-top: var(--space-3-5);
}

/* Same label treatment the other panel sub-headings use (ForensicsPanel, both detail pages);
   scoped styles do not cross components, so it is restated rather than shared by accident. */
.section-label {
  font-size: var(--text-xs);
  font-family: var(--font-cond);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-caps-tight);
  text-transform: uppercase;
  color: var(--fg-muted);
}

.chiplist {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-1-5);
  margin-top: var(--space-1-5);
}

.release-note {
  margin: var(--space-1-5) 0 0;
  font-size: var(--text-caption);
  color: var(--fg-muted);
}

/* A release chip carries a sentence, not a one-word status, so it wraps and grows instead of
   running off the panel on a 375px viewport. The token family is unchanged — only the fixed height
   and nowrap of the shared .pill geometry are lifted. */
.chiplist .pill {
  height: auto;
  min-height: 22px;
  padding-block: 2px;
  white-space: normal;
  text-align: left;
}
</style>
