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
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertCircle, ArrowDownCircle, ArrowUpCircle, CheckCircle, CircleHelp, Eye, HardDrive, KeyRound, Lock, Pin, ShieldAlert, Tag } from '@lucide/vue'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'
import { useLongPress } from '@/composables/useLongPress'
import type { ReleaseInfo } from '@/lib/releaseStatus'

type UpdateStatus =
  | 'current'
  | 'available'
  | 'update-available'
  | 'major-available'
  | 'pinned'
  | 'semver-pinned'
  | 'monitor'
  | 'auth-failed'
  | 'registry-auth'
  | 'forbidden'
  | 'registry-error'
  | 'manifest-mismatch'
  | 'no-credential'
  | 'unknown'
  | 'local-image'

export interface UpdateBadgeProps {
  updateStatus?: string
  stale?: boolean
  decision?: string
  // Operator-facing detail for the current state (Service/Image "reason" field). For
  // no-credential this names the registry host — the badge's own label/title text is
  // necessarily generic across every instance of that state, so the host can only come from
  // the caller's data. Shown in the tooltip only; the visible label stays state-generic.
  reason?: string
  // Names the running and newest versions, for major-available only: "Major available — 5.1.4 →
  // 6.0.0". Both or neither — a range with one end missing says less than the plain label does.
  release?: ReleaseInfo
  // Keeps the visible label to the state name and moves the version range into the tooltip, for a
  // dense table where the badge must stay one line and a neighbouring column already names the
  // newer version.
  compact?: boolean
}

const props = defineProps<UpdateBadgeProps>()

const { t } = useI18n()

// fallow-ignore-next-line complexity
const config = computed(() => {
  switch (props.updateStatus as UpdateStatus | undefined) {
    case 'current':
      return { icon: CheckCircle, cls: 'update--ok', label: t('badges.update.current.label'), title: t('badges.update.current.title') }
    case 'available':
    case 'update-available':
      return { icon: ArrowDownCircle, cls: 'update--warn', label: t('badges.update.available.label'), title: t('badges.update.available.title') }
    // Neutral, not violet: the violet --release family is for release-awareness pills and banners,
    // while in the update column the outcome is "Runhold will not act" (badges.md).
    case 'major-available':
      return { icon: ArrowUpCircle, cls: 'update--muted', label: t('badges.update.majorAvailable.label'), title: t('badges.update.majorAvailable.title') }
    case 'pinned':
      return { icon: Pin, cls: 'update--muted', label: t('badges.update.pinned.label'), title: t('badges.update.pinned.title') }
    case 'semver-pinned':
      return { icon: Tag, cls: 'update--muted', label: t('badges.update.semverPinned.label'), title: t('badges.update.semverPinned.title') }
    case 'monitor':
      return { icon: Eye, cls: 'update--muted', label: t('badges.update.monitor.label'), title: t('badges.update.monitor.title') }
    case 'auth-failed':
    case 'registry-auth':
      return { icon: Lock, cls: 'update--danger', label: t('badges.update.authFailed.label'), title: t('badges.update.authFailed.title') }
    case 'no-credential':
      return { icon: KeyRound, cls: 'update--danger', label: t('badges.update.noCredential.label'), title: t('badges.update.noCredential.title') }
    case 'forbidden':
      return { icon: ShieldAlert, cls: 'update--danger', label: t('badges.update.forbidden.label'), title: t('badges.update.forbidden.title') }
    // Neutral, not danger: nothing failed, the running digest could not be read, so nothing was
    // compared and Runhold will not act (Q-1).
    case 'unknown':
      return { icon: CircleHelp, cls: 'update--muted', label: t('badges.update.unknown.label'), title: t('badges.update.unknown.title') }
    // Neutral: nothing failed; no registry holds a locally built image, so there is nothing to check.
    case 'local-image':
      return { icon: HardDrive, cls: 'update--muted', label: t('badges.update.localImage.label'), title: t('badges.update.localImage.title') }
    case 'registry-error':
    case 'manifest-mismatch':
      return { icon: AlertCircle, cls: 'update--danger', label: t('badges.update.registryError.label'), title: t('badges.update.registryError.title') }
    default:
      return null
  }
})

// The visible label. Every state but major-available shows the state name alone; there the two
// versions are the whole point of the badge, so they are shown inline when the caller has both.
// The joining punctuation lives in the message rather than here — an em dash and an arrow are not
// universal, and a translation may want neither.
function withRange(text: string): string {
  const from = props.release?.runningTag
  const to = props.release?.latestMajor
  if (props.updateStatus !== 'major-available' || !from || !to) return text

  return t('badges.update.majorAvailable.range', { label: text, from, to })
}

// The one label that names its context ("Registry auth failed") has a short form for compact
// badges: in the Images table the Failure column beside it already names the registry's failure.
const COMPACT_AUTH_STATES = new Set<string | undefined>(['auth-failed', 'registry-auth'])

const label = computed(() => {
  if (!config.value) return ''
  if (!props.compact) return withRange(config.value.label)

  return COMPACT_AUTH_STATES.has(props.updateStatus) ? t('badges.update.authFailed.short') : config.value.label
})

// Computed so a mounted badge follows a locale change.
const decisionLabels = computed<Record<string, string>>(() => ({
  applied: t('badges.decision.applied'),
  allowed: t('badges.decision.allowed'),
  blocked: t('badges.decision.blocked'),
  informational: t('badges.decision.informational'),
  unknown: t('badges.decision.unknown'),
  skipped: t('badges.decision.skipped'),
  unsafe: t('badges.decision.unsafe'),
}))

const decisionLabel = computed(() => (props.decision ? (decisionLabels.value[props.decision] ?? props.decision) : ''))

const title = computed(() => {
  if (!config.value) return undefined
  const own = props.compact ? withRange(config.value.title) : config.value.title
  const base = props.stale ? t('badges.update.staleTooltip', { base: own }) : own
  const withReason = props.reason ? `${base} — ${props.reason}` : base
  return decisionLabel.value ? `${withReason} · ${decisionLabel.value}` : withReason
})

// A badge whose only explanation is a hover tooltip explains nothing on a phone. Long-press is the
// substitute viewports.md names, so the tooltip's open state is controlled here rather than left
// entirely to hover.
const tipOpen = ref(false)
const longPress = useLongPress(() => { tipOpen.value = true })
</script>

<template>
  <!-- disable-closing-trigger: Reka closes a tooltip on a click of its trigger, and the click that
       follows a long press would shut the tooltip the press just opened. Nothing is lost on a
       pointer that has hover — it still closes when the cursor leaves. -->
  <TooltipProvider
    v-if="config"
    :delay-duration="150"
    :disable-closing-trigger="true"
  >
    <Tooltip v-model:open="tipOpen">
      <TooltipTrigger as-child>
        <span
          class="update-badge"
          :class="[config.cls, stale && 'update-badge--stale']"
          tabindex="0"
          @click.stop
          @keydown.enter.stop
          @keydown.space.stop.prevent
          v-on="longPress.handlers"
        >
          <component
            :is="config.icon"
            :size="13"
            :stroke-width="1.75"
            aria-hidden="true"
          />
          <span>{{ label }}</span>
        </span>
      </TooltipTrigger>
      <TooltipContent side="top">
        {{ title }}
      </TooltipContent>
    </Tooltip>
  </TooltipProvider>
</template>

<style scoped>
.update-badge {
  /* A long press is a gesture here, not a text selection or a platform callout. */
  user-select: none;
  -webkit-touch-callout: none;
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  height: 21px;
  padding: 0 var(--space-2-5) 0 var(--space-2);
  border-radius: var(--radius-full);
  border: 1px solid transparent;
  font-family: var(--font-cond);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-caps-tight);
  text-transform: uppercase;
  white-space: nowrap;
}

.update--ok {
  background: var(--ok-bg);
  border-color: var(--ok-border);
  color: var(--ok);
}

.update--release {
  background: var(--release-bg);
  border-color: var(--release-border);
  color: var(--release);
}

.update--warn {
  background: var(--warn-bg);
  border-color: var(--warn-border);
  color: var(--warn);
}

.update--muted {
  background: var(--surface-3);
  border-color: var(--border-default);
  color: var(--fg-muted);
}

.update--info {
  background: var(--info-bg);
  border-color: var(--info-border);
  color: var(--info);
}

.update--danger {
  background: var(--danger-bg);
  border-color: var(--danger-border);
  color: var(--danger);
}

.update-badge--stale {
  background: transparent;
  border-color: var(--border-default);
  color: var(--fg-faint);
}
</style>
