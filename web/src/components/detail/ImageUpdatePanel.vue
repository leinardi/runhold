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
import { ArrowRight, RefreshCw } from '@lucide/vue'
import { formatDigest } from '@/lib/digest'
import { isRolloutMoving } from '@/lib/workloadStatus'
import { releaseLatestTag, releaseStatusLabelKey, releaseStatusNoteKey, type ReleaseInfo } from '@/lib/releaseStatus'
import { controllerText } from '@/lib/controllerText'
import { registryStateText } from '@/lib/registryFailure'
import type { ActionState } from '@/composables/useWorkloadActionReasons'
import ActionBtn from './ActionBtn.vue'
import ReleaseBadge from '../ReleaseBadge.vue'
import UpdateBadge from '../UpdateBadge.vue'

// The body of a workload's Image & update card (ui/workloads.md § Image and Update Information):
// the declared reference, the running and remote digests, what the update state means and the
// action it offers, and — separately, because it is only ever informational — what upstream
// published. Shared by the Swarm and the container-backed details so the two read the same.
const props = defineProps<{
  /** The declared reference; several when the instances disagree, and then no single digest. */
  imageRefs: string[]
  runningDigest?: string | null
  /** Where that digest was read: a running task's image, or the service spec when no task runs. */
  digestSource?: 'running' | 'spec'
  /**
   * A Swarm service's running tasks by digest. When given, RUNNING lists these rather than the
   * declared digest, which mid-rollout is not yet what runs.
   */
  runningDigests?: { digest: string; count: number }[]
  /** Docker's rollout state, shown apart from the update state it is independent of. */
  rolloutState?: string | null
  remoteDigest?: string | null
  updateState?: string | null
  decision?: string | null
  reason?: string | null
  release?: ReleaseInfo
  /** The Refresh digest action's gate, from the page's action bar. */
  refresh: ActionState
  /** The server's sentence for why a digest refresh is unavailable here. */
  refreshUnavailable?: string | null
}>()

const emit = defineEmits<{ refresh: [] }>()

const { t } = useI18n()

const available = computed(() => props.updateState === 'update-available')

const running = computed(() => props.runningDigests ?? [])

const rollout = computed(() => {
  if (!isRolloutMoving(props.rolloutState)) return null

  return props.rolloutState === 'rollback_started'
    ? t('workloads.detail.rollout.rollingBack')
    : t('workloads.detail.rollout.rollingOut')
})

// What each update state means, in the console's words.
const notes = computed<Record<string, string>>(() => ({
  'current': t('workloads.detail.updateNote.current'),
  'update-available': t('workloads.detail.updateNote.available'),
  'major-available': t('workloads.detail.updateNote.majorAvailable'),
  'semver-pinned': t('workloads.detail.updateNote.semverPinned'),
  'pinned': t('workloads.detail.updateNote.pinned'),
  'monitor': t('workloads.detail.updateNote.monitor'),
  'local-image': t('workloads.detail.updateNote.localImage'),
}))

// A registry failure is explained by the server's own reason when it gave one (controllerText).
const registryNote = computed(() => {
  const text = registryStateText(t, props.updateState ?? '')

  return text === null ? null : controllerText(props.reason, props.reason ? text : t('workloads.detail.updateNote.checkFailed'))
})

const note = computed(() => {
  const state = props.updateState ?? ''
  // Nothing Runhold can run applies it here (a standalone container, a blocked Compose refresh), so
  // the note does not offer it; the reason below says why, once (QA-192).
  if (state === 'update-available' && props.refreshUnavailable) return t('workloads.detail.updateNote.availableBlocked')
  if (registryNote.value) return registryNote.value.text

  return notes.value[state] ?? props.reason ?? ''
})

// A newer major is already named by the update badge, so it gets the one chip that says it needs
// an IaC change rather than a second release line.
const majorChip = computed(() => {
  if (props.updateState !== 'major-available') return null
  const tag = releaseLatestTag(props.release)

  return tag ? t('workloads.detail.release.majorNote', { tag }) : null
})

const latest = computed(() => (majorChip.value === null ? releaseLatestTag(props.release) : null))

// A check that could not answer says so; nothing newer, a digest pin or detection turned off say
// nothing, since the update state above already covers them.
const unanswered = computed(() => {
  const status = props.release?.status
  if (status !== 'check-failed' && status !== 'scheme-not-understood') return null
  const labelKey = releaseStatusLabelKey(status)
  const noteKey = releaseStatusNoteKey(status)
  if (!labelKey || !noteKey) return null

  // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
  return t('workloads.detail.release.unanswered', { label: t(labelKey), note: t(noteKey) })
})

// More than one newer version is listed in full; one is named by the badge and its sentence.
const candidates = computed(() =>
  latest.value && (props.release?.candidates?.length ?? 0) > 1 ? props.release!.candidates! : [],
)
</script>

<template>
  <div class="digest">
    <div
      v-for="(ref, idx) in imageRefs.length ? imageRefs : ['']"
      :key="idx"
      class="digline"
    >
      <!-- Mixed instances list every reference in play, each numbered, since a repeated label is a
           repeated key to a screen reader's table of contents. -->
      <span class="tag">{{ imageRefs.length > 1 ? t('workloads.detail.fields.imageNth', { n: idx + 1, total: imageRefs.length }) : t('workloads.detail.fields.declaredRef') }}</span>
      <span class="hash declared">{{ ref && ref !== '—' ? ref : t('workloads.detail.fields.noDeclaredRef') }}</span>
    </div>
    <div
      v-for="(entry, idx) in running"
      :key="entry.digest"
      class="digline"
    >
      <span class="tag">{{ running.length > 1 ? t('workloads.detail.fields.runningNth', { n: idx + 1, total: running.length }) : t('workloads.detail.fields.running') }}</span>
      <span class="hash same">{{ formatDigest(entry.digest) }}</span>
      <span
        v-if="running.length > 1"
        class="rel-text"
      >{{ t('workloads.detail.fields.taskCount', { count: entry.count }, entry.count) }}</span>
    </div>
    <div
      v-if="!running.length && runningDigest"
      class="digline"
    >
      <span class="tag">{{ digestSource === 'spec' ? t('workloads.detail.fields.specDigest') : t('workloads.detail.fields.running') }}</span>
      <span class="hash same">{{ formatDigest(runningDigest) }}</span>
    </div>
    <div
      v-if="available && remoteDigest"
      class="digline"
    >
      <span class="tag">{{ t('workloads.detail.fields.remote') }}</span>
      <span class="arrow"><ArrowRight :size="14" /></span>
      <span class="hash diff">{{ formatDigest(remoteDigest) }}</span>
    </div>
    <div
      v-if="rollout"
      class="digline"
    >
      <span class="tag">{{ t('workloads.detail.fields.rollout') }}</span>
      <span class="hash declared">{{ rollout }}</span>
    </div>
    <slot />
    <div
      v-if="updateState"
      class="updnote"
    >
      <div class="us">
        <UpdateBadge
          :update-status="updateState"
          :decision="decision ?? undefined"
          :reason="reason ?? undefined"
          :release="release"
        />
      </div>
      <div
        class="um"
        :title="registryNote?.original"
      >
        {{ note }}
      </div>
      <div
        v-if="majorChip"
        class="rel-list"
      >
        <span class="rel-chip">{{ majorChip }}</span>
      </div>
      <div
        v-else-if="latest"
        class="rel-list"
      >
        <ReleaseBadge :release="release" />
        <span class="rel-text">{{ t('workloads.detail.release.upstream', { latest, running: release?.runningTag || '—' }) }}</span>
        <div
          v-if="candidates.length"
          class="rel-all"
        >
          <span class="rel-text">{{ t('workloads.detail.release.visible') }}</span>
          <span
            v-for="candidate in candidates"
            :key="candidate.tag"
            class="rel-chip"
          >{{ candidate.kind === 'major' ? t('workloads.detail.release.majorChip', { tag: candidate.tag }) : candidate.tag }}</span>
        </div>
      </div>
      <div
        v-else-if="unanswered"
        class="rel-list rel-text"
      >
        {{ unanswered }}
      </div>
    </div>
    <ActionBtn
      v-if="available && !refreshUnavailable"
      :icon="RefreshCw"
      :label="t('workloads.detail.action.refreshDigest')"
      primary
      :disabled="refresh.disabled"
      :reason="refresh.reason"
      @click="emit('refresh')"
    />
    <p
      v-if="refreshUnavailable"
      class="spec-note"
    >
      {{ refreshUnavailable }}
    </p>
  </div>
</template>

<style scoped>
/* The update note, as the console's .updnote: the state, what it means, and what upstream published
   beside it — never in place of it. */
.updnote {
  margin-top: var(--space-3-5);
  padding: var(--space-3) var(--space-3-5);
  background: var(--surface-1);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-md);
}

.updnote .us {
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
}

.updnote .um {
  font-size: var(--text-caption);
  color: var(--fg-subtle);
  margin-top: var(--space-1);
  line-height: 1.5;
}

.rel-list {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-1-5);
  margin-top: var(--space-2-5);
}

.rel-all {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-1-5);
  width: 100%;
}

.rel-chip {
  font-family: var(--font-mono);
  font-size: var(--text-micro);
  color: var(--fg-muted);
  background: var(--surface-3);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-xs);
  padding: 1px var(--space-2);
}

.rel-text {
  font-size: var(--text-micro);
  color: var(--fg-faint);
}
</style>
