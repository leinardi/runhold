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
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  Shield,
  Users,
  Radio,
  Package,
  Bell,
  GitBranch,
  SquareTerminal,
  Archive,
  Palette,
} from '@lucide/vue'
import { useQuery } from '@tanstack/vue-query'
import EmptyState from '@/components/EmptyState.vue'
import SettingsAgentsSection from '@/components/settings/SettingsAgentsSection.vue'
import SettingsAppearanceSection from '@/components/settings/SettingsAppearanceSection.vue'
import SettingsAuditSection from '@/components/settings/SettingsAuditSection.vue'
import SettingsAuthenticationSection from '@/components/settings/SettingsAuthenticationSection.vue'
import SettingsMaintenanceSection from '@/components/settings/SettingsMaintenanceSection.vue'
import SettingsNotificationsSection from '@/components/settings/SettingsNotificationsSection.vue'
import SettingsRbacSection from '@/components/settings/SettingsRbacSection.vue'
import SettingsRegistriesSection from '@/components/settings/SettingsRegistriesSection.vue'
import SettingsTerminalSection from '@/components/settings/SettingsTerminalSection.vue'
import PageHead from '@/components/PageHead.vue'
import { serverKeys, getServerInfo } from '@/api/server'
import { agentKeys, listAgents } from '@/api/agents'
import { useSession } from '@/composables/useSession'
// The shell's own poll result, read rather than polled again: AppShell owns the probe, and a second
// poller here would give a second, disagreeing answer.
import { controllerStatus } from '@/composables/useControllerProbe'

const { t } = useI18n()
const { isAdmin } = useSession()

// Both reads feed admin sections only, so a viewer never asks: server info answers a viewer 403.
const { data: serverInfo, isError: serverInfoError } = useQuery({
  queryKey: serverKeys.info(),
  queryFn: ({ signal }) => getServerInfo(signal),
  staleTime: 60_000,
  enabled: isAdmin,
})

const { data: agentsData } = useQuery({
  queryKey: agentKeys.list(),
  queryFn: ({ signal }) => listAgents(signal),
  enabled: isAdmin,
})

type Section = 'authentication' | 'rbac' | 'agents' | 'registries' | 'notifications' | 'maintenance' | 'terminal' | 'audit' | 'appearance'

const SECTIONS: { id: Section; icon: typeof Shield }[] = [
  { id: 'authentication', icon: Shield },
  { id: 'rbac', icon: Users },
  { id: 'agents', icon: Radio },
  { id: 'registries', icon: Package },
  { id: 'notifications', icon: Bell },
  { id: 'maintenance', icon: GitBranch },
  { id: 'terminal', icon: SquareTerminal },
  { id: 'audit', icon: Archive },
  { id: 'appearance', icon: Palette },
]

// Settings is admin-only (security.md), except Appearance: theme and density are the reader's own
// preference, kept in the browser, so a viewer's Settings is that one section.
const visibleSections = computed(() => (isAdmin.value ? SECTIONS : SECTIONS.filter((s) => s.id === 'appearance')))

const route = useRoute()
const router = useRouter()

const activeSection = ref<Section>('appearance')

function sectionFromQuery(value: unknown): Section {
  return visibleSections.value.find((s) => s.id === value)?.id ?? 'appearance'
}

// ?section= makes a section linkable: an agent problem with no node to point at lands on Agents,
// the only surface listing enrolled-but-unbound agents and their last error. Watched rather than read
// once so a link followed while Settings is already open still switches section, and against the
// role too, so a section asked for before the session loaded opens once it says admin.
//
// A section no Settings page has is a stale or mistyped link, and the URL is corrected to the
// section shown so it is not passed on as it was. One the role hides is left as asked: the session
// may not have said admin yet, and the watch opens it once it does.
watch(
  [() => route.query.section, isAdmin],
  ([section]) => {
    activeSection.value = sectionFromQuery(section)
    if (section !== undefined && !SECTIONS.some((s) => s.id === section)) {
      void router.replace({ query: { ...route.query, section: activeSection.value } })
    }
  },
  { immediate: true },
)

function selectSection(section: Section) {
  activeSection.value = section
  void router.replace({ query: { ...route.query, section } })
}

const currentSection = computed(() => SECTIONS.find((s) => s.id === activeSection.value))
// eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys
const currentSectionLabel = computed(() => currentSection.value ? t(`settings.page.sections.${currentSection.value.id}`) : activeSection.value)

const mq = window.matchMedia('(prefers-reduced-motion: reduce)')
const reducedMotion = ref(mq.matches)

function applyReducedMotion(value: boolean) {
  if (value) {
    document.documentElement.setAttribute('data-reduce-motion', 'true')
  } else {
    document.documentElement.removeAttribute('data-reduce-motion')
  }
}

function onMqChange(e: MediaQueryListEvent) {
  reducedMotion.value = e.matches
  applyReducedMotion(e.matches)
}

onMounted(() => {
  applyReducedMotion(reducedMotion.value)
  mq.addEventListener('change', onMqChange)
})

onBeforeUnmount(() => {
  mq.removeEventListener('change', onMqChange)
})

function toggleReducedMotion() {
  reducedMotion.value = !reducedMotion.value
  applyReducedMotion(reducedMotion.value)
}
</script>

<template>
  <div class="settings">
    <PageHead
      :heading="t('settings.page.heading')"
      :sub="visibleSections.length === 1 ? t('settings.page.subViewer') : t('settings.page.sub')"
    />

    <div class="settings-grid">
      <!-- Left nav -->
      <nav
        class="settings-nav"
        :aria-label="t('settings.page.navAriaLabel')"
      >
        <button
          v-for="s in visibleSections"
          :key="s.id"
          class="set-item"
          :class="{ active: activeSection === s.id }"
          :aria-current="activeSection === s.id ? 'true' : undefined"
          @click="selectSection(s.id)"
        >
          <component
            :is="s.icon"
            :size="16"
            :stroke-width="1.75"
          />
          <!-- eslint-disable-next-line @intlify/vue-i18n/no-dynamic-keys -->
          {{ t(`settings.page.sections.${s.id}`) }}
        </button>
      </nav>

      <!-- Panel -->
      <div class="card settings-panel">
        <!-- Appearance section -->
        <SettingsAppearanceSection
          v-if="activeSection === 'appearance'"
          :reduced-motion="reducedMotion"
          @toggle-reduced-motion="toggleReducedMotion"
        />

        <!-- Authentication section -->
        <SettingsAuthenticationSection
          v-else-if="activeSection === 'authentication'"
          :server-info="serverInfo"
          :server-info-error="serverInfoError"
        />

        <!-- RBAC section -->
        <SettingsRbacSection
          v-else-if="activeSection === 'rbac'"
          :server-info="serverInfo"
          :server-info-error="serverInfoError"
        />

        <!-- Agents section -->
        <SettingsAgentsSection
          v-else-if="activeSection === 'agents'"
          :agents-data="agentsData"
          :target-version="controllerStatus?.targetAgentVersion ?? null"
        />

        <!-- Registries section -->
        <SettingsRegistriesSection
          v-else-if="activeSection === 'registries'"
          :server-info="serverInfo"
          :server-info-error="serverInfoError"
        />

        <!-- Audit section -->
        <SettingsAuditSection v-else-if="activeSection === 'audit'" />

        <!-- Notifications (file-defined config, no UI editor — see notify docs) -->
        <SettingsNotificationsSection v-else-if="activeSection === 'notifications'" />

        <!-- Maintenance config source (file-defined config, no UI job editor) -->
        <SettingsMaintenanceSection v-else-if="activeSection === 'maintenance'" />

        <!-- Terminal policy: policy itself is file-defined, so what this section offers is the
             live sessions that policy produced, and the one intervention over them. -->
        <SettingsTerminalSection v-else-if="activeSection === 'terminal'" />

        <!-- Fallback (should never render given exhaustive section list above) -->
        <template v-else>
          <div class="card-b">
            <EmptyState
              variant="plain"
              :heading="currentSectionLabel"
              :body="t('settings.page.placeholderBody')"
            >
              <template #icon>
                <component
                  :is="currentSection?.icon"
                  :size="20"
                  :stroke-width="1.75"
                />
              </template>
            </EmptyState>
          </div>
        </template>
      </div>
    </div>
  </div>
</template>

<style scoped>
.settings {
  display: flex;
  flex-direction: column;
}

.settings-grid {
  display: grid;
  grid-template-columns: 232px minmax(0, 1fr);
  gap: var(--space-4-5);
  align-items: start;
}

.settings-nav {
  display: flex;
  flex-direction: column;
  gap: var(--space-0-5);
}

.set-item {
  display: flex;
  align-items: center;
  gap: var(--space-2-5);
  height: 34px;
  padding: 0 var(--space-3);
  border-radius: var(--radius-md);
  font-size: var(--text-sm);
  font-weight: var(--weight-medium);
  color: var(--fg-muted);
  background: none;
  border: 1px solid transparent;
  text-align: left;
  cursor: pointer;
  width: 100%;
}

.set-item:hover {
  background: var(--surface-2);
  color: var(--fg);
}

.set-item.active {
  background: var(--surface-2);
  color: var(--fg);
  border-color: var(--border-subtle);
}

/* Tablet: the panel takes the full width and the nav becomes a wrapped row above it, as
   viewports.md says; a 232px side column would leave a settings table too narrow for its cells.
   minmax(0, 1fr), as the desktop grid has, so a wide table scrolls in its wrap instead of widening
   the page. */
@media (max-width: 1024px) {
  .settings-grid {
    grid-template-columns: minmax(0, 1fr);
  }

  .settings-nav {
    flex-direction: row;
    flex-wrap: wrap;
    gap: var(--space-1-5);
  }

  .set-item {
    width: auto;
  }
}

/* Phone: the nav goes back to a column of full-width items. */
@media (max-width: 768px) {
  .settings-nav {
    flex-direction: column;
  }

  .set-item {
    width: 100%;
  }
}

.card {
  background: var(--surface-2);
  border: 1px solid var(--border-subtle);
  border-radius: var(--radius-lg);
  overflow: hidden;
}

/* Panel height is content-driven — it grows and shrinks with the active
   section. Empty states supply their own vertical rhythm via .card-b padding. */
.settings-panel {
  align-self: start;
}

.card-b {
  padding: var(--space-4);
}
</style>
