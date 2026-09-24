/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Square } from '@lucide/vue'

/**
 * The End session confirmation's account, for a v-bind on ConfirmDangerDialog. Ending a session means
 * the same thing wherever it is ended from — the runtime panel or Settings → Terminal — so both
 * state it from here; only the title and description name the target.
 *
 * Laid out like the agent revoke: the wide modal, the consequences as steps with what matters most
 * set in bold, and the action's own icon on the header and on the confirm button (the kit's End
 * session uses the square).
 */
export function useTerminalEndConfirm() {
  const { t } = useI18n()

  return computed(() => ({
    wide: true,
    icon: Square,
    confirmIcon: Square,
    steps: [
      { lead: t('drawer.terminal.endNoteLead'), text: t('drawer.terminal.endNote') },
      { lead: t('drawer.terminal.endNoteIacLead'), text: t('drawer.terminal.endNoteIac') },
      { text: t('drawer.terminal.endNoteAudit') },
    ],
  }))
}
