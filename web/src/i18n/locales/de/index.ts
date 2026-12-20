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

import type { MessageSchema } from '../../schema'
import activity from './activity.json'
import badges from './badges.json'
import common from './common.json'
import connection from './connection.json'
import containers from './containers.json'
import dashboard from './dashboard.json'
import detail from './detail.json'
import dialogs from './dialogs.json'
import drawer from './drawer.json'
import maintenance from './maintenance.json'
import nodes from './nodes.json'
import pickers from './pickers.json'
import resources from './resources.json'
import settings from './settings.json'
import shell from './shell.json'
import toast from './toast.json'
import workloads from './workloads.json'

const messages: MessageSchema = {
  ...activity,
  ...badges,
  ...common,
  ...connection,
  ...containers,
  ...dashboard,
  ...detail,
  ...dialogs,
  ...drawer,
  ...maintenance,
  ...nodes,
  ...pickers,
  ...resources,
  ...settings,
  ...shell,
  ...toast,
  ...workloads,
}

export default messages
