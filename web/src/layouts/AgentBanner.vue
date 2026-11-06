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
import { RouterLink } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ArrowRight, TriangleAlert } from '@lucide/vue'
import type { AgentBannerState } from '@/composables/useAgentBanner'

defineProps<{ banner: AgentBannerState }>()

const { t } = useI18n()
</script>

<template>
  <div
    class="agent-banner"
    :class="`agent-banner--${banner.severity}`"
    role="alert"
  >
    <TriangleAlert
      :size="16"
      :stroke-width="1.75"
      aria-hidden="true"
      class="agent-banner__icon"
    />
    <span class="agent-banner__message">
      <!-- One static keypath per sentence, so the catalog lint sees each key in use. -->
      <i18n-t
        v-if="banner.messageKey === 'shell.banner.agentSingleOffline'"
        keypath="shell.banner.agentSingleOffline"
      >
        <template #subject>
          <span class="agent-banner__node">{{ banner.subject }}</span>
        </template>
      </i18n-t>
      <i18n-t
        v-else-if="banner.messageKey === 'shell.banner.agentMultiOffline'"
        keypath="shell.banner.agentMultiOffline"
      >
        <template #subject>
          <span class="agent-banner__node">{{ banner.subject }}</span>
        </template>
      </i18n-t>
      <i18n-t
        v-else-if="banner.messageKey === 'shell.banner.agentSingleDegraded'"
        keypath="shell.banner.agentSingleDegraded"
      >
        <template #subject>
          <span class="agent-banner__node">{{ banner.subject }}</span>
        </template>
      </i18n-t>
      <i18n-t
        v-else
        keypath="shell.banner.agentMultiDegraded"
      >
        <template #subject>
          <span class="agent-banner__node">{{ banner.subject }}</span>
        </template>
      </i18n-t>
      <span
        v-if="banner.lastError"
        class="agent-banner__faint agent-banner__last-error"
        :title="banner.lastError"
      > — {{ banner.lastError }}</span>
      <span
        v-if="banner.lastContact"
        class="agent-banner__faint"
      >{{ ` ${t('shell.banner.lastContact', { time: banner.lastContact })}` }}</span>
    </span>
    <RouterLink
      v-if="banner.to"
      :to="banner.to"
      class="agent-banner__link"
    >
      {{ banner.linkLabel }}
      <ArrowRight
        :size="14"
        :stroke-width="1.75"
        aria-hidden="true"
      />
    </RouterLink>
  </div>
</template>

<style scoped>
.agent-banner {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  padding: var(--space-2-5) var(--space-6);
  background: var(--warn-bg);
  border-bottom: 1px solid var(--warn-border);
  color: var(--warn-fg);
  font-size: var(--text-sm);
}

.agent-banner__icon {
  flex: none;
}

.agent-banner__message {
  flex: 1;
}

.agent-banner__node {
  color: var(--fg);
  font-family: var(--font-mono);
  font-weight: var(--weight-semibold);
}

.agent-banner__faint {
  color: var(--fg-faint);
}

.agent-banner__last-error {
  display: inline-block;
  max-width: 40ch;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  vertical-align: bottom;
}

.agent-banner__link {
  display: inline-flex;
  align-items: center;
  gap: var(--space-1-5);
  flex: none;
  padding: var(--space-1) var(--space-2-5);
  border: 1px solid var(--warn-border);
  border-radius: var(--radius-md);
  background: transparent;
  color: var(--warn-fg);
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  text-decoration: none;
  white-space: nowrap;
}

.agent-banner__link:hover {
  background: var(--warn-bg);
}

.agent-banner__link:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 0;
}

@media (max-width: 768px) {
  .agent-banner {
    flex-wrap: wrap;
    padding-left: var(--space-3-5);
    padding-right: var(--space-3-5);
  }
}
</style>
