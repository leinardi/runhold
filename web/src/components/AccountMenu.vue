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
  AccountMenu — the top bar's user chip and the popover it opens: who the console is signed in as,
  with which role, through which authentication mode. There is deliberately no sign-out: the
  session belongs to that mode (a reverse proxy, the browser's credentials), not to the console,
  so a button here could only pretend to end it (navigation.md, Top Bar).
-->

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { ChevronDown, Shield } from '@lucide/vue'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { useSession } from '@/composables/useSession'
import { isAuthRequired } from '@/composables/useConnectionState'
import { NO_VALUE } from '@/lib/statsFormat'

const { t } = useI18n()
const { user, userInitials, isAdmin } = useSession()
const open = ref(false)

// While sign-in is required the console is signed in as nobody (navigation.md): the chip and the
// popover say so, rather than naming an identity whose every field is empty.
const signedOut = computed(() => isAuthRequired.value && !user.value)

const name = computed(() => user.value?.displayName ?? NO_VALUE)
const chipLabel = computed(() => (
  signedOut.value
    ? t('shell.topbar.accountSignedOutAriaLabel')
    : t('shell.topbar.accountAriaLabel', { name: name.value, role: role.value })
))
const role = computed(() => user.value?.role ?? NO_VALUE)

// The modes the controller names an identity by (identity.Source); anything newer reads as sent.
const source = computed(() => {
  switch (user.value?.source) {
    case 'local_admin': return t('shell.topbar.account.sources.localAdmin')
    case 'reverse_proxy': return t('shell.topbar.account.sources.reverseProxy')
    case 'api_token': return t('shell.topbar.account.sources.apiToken')
    case 'none': return t('shell.topbar.account.sources.none')
    default: return user.value?.source ?? NO_VALUE
  }
})
</script>

<template>
  <Popover v-model:open="open">
    <PopoverTrigger as-child>
      <button
        class="topbar__user-chip"
        type="button"
        aria-haspopup="dialog"
        :aria-expanded="open"
        :aria-label="chipLabel"
        :title="chipLabel"
      >
        <span
          class="topbar__avatar"
          aria-hidden="true"
        >{{ userInitials() }}</span>
        <span class="topbar__who">
          <span class="topbar__name">{{ signedOut ? t('shell.topbar.account.notSignedIn') : name }}</span>
          <span class="topbar__role">{{ user?.role ?? '' }}</span>
        </span>
        <ChevronDown
          :size="14"
          :stroke-width="1.75"
          class="topbar__chevron"
          aria-hidden="true"
        />
      </button>
    </PopoverTrigger>
    <PopoverContent
      class="topbar__status-pop"
      side="bottom"
      align="end"
      :aria-label="t('shell.topbar.account.dialogLabel')"
    >
      <h3 class="account-pop__head">
        {{ signedOut ? t('shell.topbar.account.notSignedIn') : t('shell.topbar.account.signedInAs') }}
      </h3>
      <dl
        v-if="!signedOut"
        class="account-pop__rows"
      >
        <dt>{{ t('shell.topbar.account.name') }}</dt>
        <dd>{{ name }}</dd>
        <dt>{{ t('shell.topbar.account.role') }}</dt>
        <dd>{{ role }}</dd>
        <dt>{{ t('shell.topbar.account.source') }}</dt>
        <dd>{{ source }}</dd>
      </dl>
      <RouterLink
        v-if="isAdmin"
        class="account-pop__link"
        to="/settings?section=authentication"
        @click="open = false"
      >
        <Shield
          :size="14"
          :stroke-width="1.75"
          aria-hidden="true"
        />
        {{ t('shell.topbar.account.authSettings') }}
      </RouterLink>
    </PopoverContent>
  </Popover>
</template>

<style scoped>
.topbar__user-chip {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  height: 34px;
  padding: 0 var(--space-2-5) 0 var(--space-1-5);
  border: 1px solid var(--border-default);
  border-radius: var(--radius-full);
  background: var(--surface-2);
  cursor: pointer;
  transition:
    background var(--dur-fast) var(--ease-out),
    border-color var(--dur-fast) var(--ease-out);
}

.topbar__user-chip:hover {
  background: var(--surface-3);
  border-color: var(--border-default);
}

.topbar__user-chip:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: 0;
}

.topbar__avatar {
  width: 26px;
  height: 26px;
  border-radius: var(--radius-full);
  background: var(--primary-bg);
  color: var(--primary);
  display: flex;
  align-items: center;
  justify-content: center;
  font-size: var(--text-nano);
  font-weight: var(--weight-bold);
  font-family: var(--font-sans);
  text-transform: uppercase;
  flex-shrink: 0;
}

.topbar__who {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  line-height: 1.15;
}

.topbar__name {
  font-size: var(--text-sm);
  font-weight: var(--weight-semibold);
  color: var(--fg);
}

.topbar__role {
  font-size: var(--text-nano);
  color: var(--fg-subtle);
}

.topbar__chevron {
  color: var(--fg-faint);
}

/* The rows mirror the controller status popover beside it (ControllerStatusPopover.vue). */
.account-pop__head {
  margin: 0;
  padding: var(--space-1) var(--space-2);
  font-size: var(--text-nano);
  font-weight: var(--weight-semibold);
  letter-spacing: var(--tracking-caps-tight);
  text-transform: uppercase;
  color: var(--fg-faint);
}

.account-pop__rows {
  display: grid;
  grid-template-columns: auto 1fr;
  align-items: baseline;
  margin: 0;
}

.account-pop__rows dt {
  padding: var(--space-1) 0 var(--space-1) var(--space-2);
  font-size: var(--text-sm);
  color: var(--fg-muted);
}

.account-pop__rows dd {
  margin: 0;
  padding: var(--space-1) var(--space-2) var(--space-1) var(--space-3);
  font-family: var(--font-mono);
  font-size: var(--text-micro);
  color: var(--fg);
  text-align: right;
}

.account-pop__link {
  display: flex;
  align-items: center;
  gap: var(--space-2);
  margin-top: var(--space-1-5);
  padding: var(--space-2);
  border-top: 1px solid var(--border-subtle);
  font-size: var(--text-sm);
  color: var(--fg-muted);
  text-decoration: none;
}

.account-pop__link:hover {
  color: var(--fg);
}

.account-pop__link:focus-visible {
  outline: 2px solid var(--ring);
  outline-offset: -2px;
  border-radius: var(--radius-sm);
}

@media (max-width: 768px) {
  /* A 44px touch target, as every top-bar control is at this width (viewports.md). */
  .topbar__user-chip {
    min-width: 44px;
    height: 44px;
    justify-content: center;
    padding: 0 var(--space-1-5);
  }

  .topbar__who,
  .topbar__chevron {
    display: none;
  }
}
</style>
