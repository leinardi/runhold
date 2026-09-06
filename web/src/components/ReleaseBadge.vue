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
  ReleaseBadge — the repository publishes a newer version TAG than the one running.

  Informational in its entirety (principles.md § 2.4): adopting a release means editing a declared
  image reference, which is the deployment's change to make, so this badge offers nothing to click.
  It wears the violet --release family and NEVER amber — a newly published tag is awareness, not a
  warning (docs/design_system/components/badges.md).

  It sits BESIDE the update badge rather than replacing it: `updateState` is what Runhold may do to
  the declared reference, `release` is only what upstream published. The one exception is a
  major-available update badge, which already names the newer version — the caller suppresses this
  badge there rather than saying it twice.

  Renders nothing for any status that does not name a newer version. `none`, `check-failed`,
  `scheme-not-understood`, `digest-pinned` and `disabled` are answers the detail panel explains in
  a sentence; a badge is the wrong shape for them, and an absent badge is not a claim.
-->

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { ArrowUpCircle } from '@lucide/vue'
import type { ReleaseInfo } from '@/lib/releaseStatus'

const props = defineProps<{ release?: ReleaseInfo }>()

const { t } = useI18n()

// The newest tag this status names, read from the field that status refers to. The API reports one
// per kind, so there is no single "latest" to fall back on — asking for the wrong one would show a
// patch version beside a badge saying Major.
const KINDS = {
  'patch-available': { key: 'patch', pick: (r: ReleaseInfo) => r.latestPatch },
  'minor-available': { key: 'minor', pick: (r: ReleaseInfo) => r.latestMinor ?? r.latestPatch },
  'major-available': {
    key: 'major',
    pick: (r: ReleaseInfo) => r.latestMajor ?? r.latestMinor ?? r.latestPatch,
  },
} as const

const kind = computed(() => {
  const status = props.release?.status
  if (!status) return null

  return KINDS[status as keyof typeof KINDS] ?? null
})

const label = computed(() =>
  // eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
  kind.value ? t(`badges.release.kind.${kind.value.key}`) : '',
)

const version = computed(() =>
  kind.value && props.release ? (kind.value.pick(props.release) ?? null) : null,
)

const title = computed(() =>
  version.value
    ? t('badges.release.badgeTitle', { version: version.value })
    : t('badges.release.badgeTitleNoVersion', { kind: label.value.toLowerCase() }),
)
</script>

<template>
  <span
    v-if="kind"
    class="release-badge"
    :title="title"
  >
    <ArrowUpCircle
      :size="12"
      :stroke-width="1.75"
      aria-hidden="true"
    />
    {{ label }}
    <span
      v-if="version"
      class="release-badge__version"
    >{{ version }}</span>
  </span>
</template>

<style scoped>
.release-badge {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1);
  height: 20px;
  padding: 0 var(--space-2);
  font-size: var(--text-micro);
  font-weight: var(--weight-semibold);
  border-radius: var(--radius-xs);
  background: var(--release-bg);
  border: 1px solid var(--release-border);
  color: var(--release-fg);
  white-space: nowrap;
}

.release-badge__version {
  font-family: var(--font-mono);
  font-weight: var(--weight-regular);
  opacity: 0.85;
}
</style>
